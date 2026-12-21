//go:build windows

package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func dnsAnswerA(t *testing.T, query []byte, address string) []byte {
	t.Helper()
	var p dnsmessage.Parser
	header, err := p.Start(query)
	if err != nil {
		t.Fatal(err)
	}
	question, err := p.Question()
	if err != nil {
		t.Fatal(err)
	}
	header.Response = true
	b := dnsmessage.NewBuilder(nil, header)
	_ = b.StartQuestions()
	_ = b.Question(question)
	_ = b.StartAnswers()
	_ = b.AResource(dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.AResource{A: netip.MustParseAddr(address).As4()})
	out, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type fakeStep struct {
	calls  atomic.Int32
	answer func(query []byte) []byte
}

func (s *fakeStep) ask(_ context.Context, query []byte) []byte {
	s.calls.Add(1)
	return s.answer(query)
}

func TestStubAnswer(t *testing.T) {
	query := dnsQuery(t, 1, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	for address, want := range map[string]bool{"0.0.0.0": true, "127.0.0.1": true, "10.1.2.3": true, "198.18.0.5": true, "93.184.215.14": false} {
		if got := stubAnswer(dnsAnswerA(t, query, address)); got != want {
			t.Errorf("stubAnswer(%s) = %t", address, got)
		}
	}
	if stubAnswer(query) || stubAnswer([]byte{1, 2}) {
		t.Error("a question or garbage counted as a stub answer")
	}
}

// withRcode is an answer with its RCODE and TC set as given.
func withRcode(answer []byte, rcode byte, truncated bool) []byte {
	answer = append([]byte(nil), answer...)
	answer[3] = answer[3]&0xf0 | rcode
	if truncated {
		answer[2] |= 0x02
	}
	return answer
}

func TestDNSChainOrderStubsAndStick(t *testing.T) {
	query := dnsQuery(t, 7, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	good := func(q []byte) []byte { return dnsAnswerA(t, q, "93.184.215.14") }
	failing := &fakeStep{answer: func(q []byte) []byte { return withRcode(good(q), 2, false) }}  // SERVFAIL
	truncated := &fakeStep{answer: func(q []byte) []byte { return withRcode(good(q), 0, true) }} // TC
	stub := &fakeStep{answer: func(q []byte) []byte { return dnsAnswerA(t, q, "0.0.0.0") }}
	doh := &fakeStep{answer: good}
	chain := &dnsChain{steps: []dnsStep{failing, truncated, stub, doh}, sticky: 4}
	if answer := chain.exchange(context.Background(), query); gradeAnswer(answer) != dnsGood {
		t.Fatalf("answer = %v", answer)
	}
	// the race returns on the good answer; the others are counted as their goroutines run
	settled := func(want func() bool) bool {
		for range 100 {
			if want() {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}
	if !settled(func() bool {
		return failing.calls.Load() == 1 && truncated.calls.Load() == 1 && stub.calls.Load() == 1 && doh.calls.Load() == 1
	}) {
		t.Fatal("not every sticky step was asked")
	}
	// a sticky step that answered is asked first now
	_ = chain.exchange(context.Background(), query)
	if failing.calls.Load() != 1 || doh.calls.Load() != 2 {
		t.Fatalf("second: %d %d", failing.calls.Load(), doh.calls.Load())
	}
	// and only for a while
	chain.until = time.Now().Add(-time.Second)
	_ = chain.exchange(context.Background(), query)
	if !settled(func() bool { return failing.calls.Load() == 2 }) {
		t.Fatalf("after the stick: %d", failing.calls.Load())
	}
	// a step past the sticky ones does not stick
	chain = &dnsChain{steps: []dnsStep{failing, doh}, sticky: 1}
	_ = chain.exchange(context.Background(), query)
	if !chain.until.IsZero() {
		t.Fatal("a plain UDP step stuck")
	}

	// a sticky step that hangs (DoH cut by the network) does not hold the others' answer
	hang := &fakeStep{answer: func([]byte) []byte { time.Sleep(time.Hour); return nil }}
	raced := &dnsChain{steps: []dnsStep{hang, doh}, sticky: 2}
	done := make(chan []byte, 1)
	go func() { done <- raced.exchange(context.Background(), query) }()
	select {
	case answer := <-done:
		if gradeAnswer(answer) != dnsGood || raced.first != 1 {
			t.Fatalf("raced = %v, stuck to %d", answer, raced.first)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a hanging sticky step held the answer")
	}

	// nothing good: the best seen comes back, a stub over NXDOMAIN (a local name the physical resolver knows)
	noName := &fakeStep{answer: func(q []byte) []byte { return withRcode(good(q), 3, false) }}
	if answer := (&dnsChain{steps: []dnsStep{noName, stub, failing}}).exchange(context.Background(), query); gradeAnswer(answer) != dnsStub {
		t.Fatalf("best = %v", answer)
	}
	if answer := (&dnsChain{steps: []dnsStep{failing, noName}}).exchange(context.Background(), query); gradeAnswer(answer) != dnsNoName {
		t.Fatalf("NXDOMAIN = %v", answer)
	}
	if (&dnsChain{steps: []dnsStep{failing, truncated}}).exchange(context.Background(), query) != nil {
		t.Fatal("failures came back as an answer")
	}

	// full slots: no step is asked
	full := &dnsChain{steps: []dnsStep{doh}, slots: make(chan struct{}, 1)}
	full.slots <- struct{}{}
	before := doh.calls.Load()
	if full.exchange(context.Background(), query) != nil || doh.calls.Load() != before {
		t.Fatal("a question past the slots was asked")
	}
	// and the program gets SERVFAIL with its id and question
	reply := full.answer(context.Background(), append([]byte(nil), query...))
	if len(reply) != len(query) || reply[0] != 0 || reply[1] != 7 || reply[3]&0x0f != 2 || reply[2]&0x80 == 0 || !bytes.Equal(reply[12:], query[12:]) {
		t.Fatalf("SERVFAIL = %v", reply)
	}
}

func TestNoTunnelOutbound(t *testing.T) {
	good := &fakeStep{answer: func(q []byte) []byte {
		answer := dnsAnswerA(t, q, "93.184.215.14")
		answer[0], answer[1] = 0, 0 // a resolver may answer with id 0
		return answer
	}}
	out := noTunnelOutbound{chain: &dnsChain{steps: []dnsStep{good}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := out.DialTCP(ctx, netip.MustParseAddrPort("192.0.2.1:443")); err != ErrNoTunnel {
		t.Fatalf("DialTCP 443: %v", err)
	}

	// UDP: the answer comes back from where the question went, with the question's id
	flow, err := out.ListenUDP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := flow.WriteTo([]byte("x"), netip.MustParseAddrPort("192.0.2.1:443")); err != ErrNoTunnel {
		t.Fatalf("WriteTo 443: %v", err)
	}
	server := netip.MustParseAddrPort("198.18.0.2:53")
	query := dnsQuery(t, 0x1234, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	if err := flow.WriteTo(query, server); err != nil {
		t.Fatal(err)
	}
	answer, from, err := flow.ReadFrom()
	if err != nil || from != server || answer[0] != 0x12 || answer[1] != 0x34 || stubAnswer(answer) {
		t.Fatalf("ReadFrom = %v, %v, %v", answer, from, err)
	}
	_ = flow.Close()
	if _, _, err := flow.ReadFrom(); err == nil {
		t.Fatal("a closed flow reads")
	}

	// TCP: two questions on one connection
	conn, err := out.DialTCP(ctx, netip.MustParseAddrPort("198.18.0.2:53"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	for _, id := range []uint16{1, 2} {
		query := dnsQuery(t, id, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
		if _, err := conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(query))), query...)); err != nil {
			t.Fatal(err)
		}
		var size [2]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			t.Fatal(err)
		}
		answer := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(conn, answer); err != nil {
			t.Fatal(err)
		}
		if binary.BigEndian.Uint16(answer) != id || !bytes.Equal(answer[12:len(query)], query[12:]) {
			t.Fatalf("tcp answer %d = %v", id, answer)
		}
	}
}

func TestNoTunnelOutboundSendsOtherTCPDirect(t *testing.T) {
	server := newLoopServer(t, true)
	direct := &loopOutbound{addr: server.ln.Addr().String()}
	out := noTunnelOutbound{chain: &dnsChain{}, direct: direct}
	conn, err := out.DialTCP(context.Background(), netip.MustParseAddrPort("10.1.2.3:8080"))
	if err != nil || direct.dials.Load() != 1 {
		t.Fatalf("DialTCP to a private address: %v, %d direct dials", err, direct.dials.Load())
	}
	_ = conn.Close()
}

// The same question asked while the chain works on it (another id, another case: Windows repeats a question and asks
// its second server) waits for that answer: the chain runs once, and each asker gets a copy of its own.
func TestDNSChainSharesAQuestionInFlight(t *testing.T) {
	release := make(chan struct{})
	step := &fakeStep{answer: func(q []byte) []byte {
		<-release
		return dnsAnswerA(t, q, "93.184.215.14")
	}}
	chain := &dnsChain{steps: []dnsStep{step}, slots: make(chan struct{}, dnsChainSlots)}
	first := dnsQuery(t, 1, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	again := dnsQuery(t, 2, "EXAMPLE.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	other := dnsQuery(t, 3, "example.com", dnsmessage.TypeAAAA, dnsmessage.ClassINET)
	answers := make(chan []byte, 3)
	go func() { answers <- chain.answer(context.Background(), first) }()
	for deadline := time.Now().Add(time.Second); step.calls.Load() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the first question never reached the step")
		}
		time.Sleep(time.Millisecond)
	}
	go func() { answers <- chain.answer(context.Background(), again) }()
	go func() { answers <- chain.answer(context.Background(), other) }()
	for deadline := time.Now().Add(time.Second); step.calls.Load() < 2; {
		if time.Now().After(deadline) {
			t.Fatal("another question was held back")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // time for the repeated question to start a round of its own, if it would
	close(release)
	ids := map[uint16]bool{}
	for range 3 {
		answer := <-answers
		if gradeAnswer(answer) != dnsGood {
			t.Fatalf("answer %x", answer)
		}
		ids[binary.BigEndian.Uint16(answer)] = true
	}
	if got := step.calls.Load(); got != 2 {
		t.Fatalf("the step was asked %d times; want 2 (the repeat shares the first round)", got)
	}
	if !ids[1] || !ids[2] || !ids[3] {
		t.Fatalf("ids of the answers %v: each asker must get its own id", ids)
	}
	chain.mu.Lock()
	left := len(chain.calls)
	chain.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d questions still counted in flight", left)
	}
}

// A resolver that keeps failing rests longer each time up to dohPauseMax; questions that failed together count once,
// and an answer starts the count again.
func TestDoHRestLonger(t *testing.T) {
	d := &dohResolver{}
	rest := func() time.Duration {
		d.down.Store(0) // the rest is over
		d.restLonger()
		return time.Duration(d.down.Load() - time.Now().UnixNano())
	}
	near := func(got, want time.Duration) bool { return got <= want && got > want-time.Second }
	for i := range 7 {
		want := min(dohPause<<i, dohPauseMax)
		if got := rest(); !near(got, want) {
			t.Fatalf("failure %d rests %s; want %s", i+1, got, want)
		}
	}
	d.answered()
	if got := rest(); !near(got, dohPause) {
		t.Fatalf("after an answer the rest is %s; want %s", got, dohPause)
	}
	misses := d.misses.Load()
	d.restLonger() // another question of the same round, failing while the resolver already rests
	if d.misses.Load() != misses {
		t.Fatal("a failure while resting counted")
	}
}

// The resolver Windows is given in the bypass is the adapter's own neighbour, never a public one a browser would
// upgrade to DoH.
func TestBypassAdapterDNS(t *testing.T) {
	adapter := netip.MustParsePrefix("198.18.0.1/30")
	for _, server := range bypassAdapterDNS {
		if !adapter.Masked().Contains(server) || server == adapter.Addr() || server == adapter.Masked().Addr() {
			t.Errorf("%s is not a host of the adapter's /30 other than its own address", server)
		}
	}
}

// The names of a check go to the chain the bypass answers with, framed as DNS over TCP, and not to the system's
// resolver (the adapter's own address, which the chain answers too, or the machine's): a step of the chain that answers
// 192.0.2.1 is what the check gets.
func TestBypassProbeResolvesThroughTheChain(t *testing.T) {
	step := &fakeStep{answer: func(q []byte) []byte {
		var p dnsmessage.Parser
		header, err := p.Start(q)
		if err != nil {
			t.Error(err)
			return nil
		}
		question, err := p.Question()
		if err != nil {
			t.Error(err)
			return nil
		}
		// The resolver may retry for each configured DNS server. Check every
		// question inline so a full test channel cannot block its own reply.
		if name := question.Name.String(); name != "example.com." {
			t.Errorf("the chain was asked for %q", name)
		}
		if question.Type != dnsmessage.TypeA { // nothing of the other kinds: NOERROR, no answers
			header.Response = true
			b := dnsmessage.NewBuilder(nil, header)
			_ = b.StartQuestions()
			_ = b.Question(question)
			out, _ := b.Finish()
			return out
		}
		return dnsAnswerA(t, q, "192.0.2.1")
	}}
	chain := &dnsChain{steps: []dnsStep{step}, slots: make(chan struct{}, dnsChainSlots)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addrs, err := bypassProbe(chain).Resolve(ctx, "example.com")
	if err != nil || len(addrs) != 1 || addrs[0] != netip.MustParseAddr("192.0.2.1") {
		t.Fatalf("Resolve = %v, %v", addrs, err)
	}
	if step.calls.Load() == 0 {
		t.Fatal("the chain's step was not asked")
	}
	// the name is asked for rooted, so no suffix of the machine's is tried after it: one name, whatever the answer
	seen := map[string]bool{}
	var seenMu sync.Mutex
	noName := &dnsChain{steps: []dnsStep{&fakeStep{answer: func(q []byte) []byte {
		var p dnsmessage.Parser
		if _, err := p.Start(q); err == nil {
			if question, err := p.Question(); err == nil {
				seenMu.Lock()
				seen[question.Name.String()] = true
				seenMu.Unlock()
			}
		}
		return withRcode(dnsAnswerA(t, q, "192.0.2.1"), 3, false)
	}}}}
	if _, err := bypassProbe(noName).Resolve(ctx, "example.com"); err == nil {
		t.Fatal("a name that does not exist resolved")
	}
	seenMu.Lock()
	defer seenMu.Unlock()
	if len(seen) != 1 || !seen["example.com."] {
		t.Fatalf("names asked = %v, want only the rooted one", seen)
	}
	// a name the chain has nothing for is an error, with no address and no name of the resolver in it
	nothing := &dnsChain{steps: []dnsStep{&fakeStep{answer: func([]byte) []byte { return nil }}}}
	if addrs, err := bypassProbe(nothing).Resolve(ctx, "example.com"); err == nil || len(addrs) != 0 {
		t.Fatalf("Resolve with no answer = %v, %v", addrs, err)
	}
}

// Some networks send plain UDP to 8.8.8.8 or 1.1.1.1 to the national resolver, which answers NXDOMAIN for blocked names
// first and fast: a slower server's addresses still win, and a NXDOMAIN every server gives stays NXDOMAIN.
func TestDirectStepForgedNXDOMAIN(t *testing.T) {
	query := dnsQuery(t, 1, "youtube.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	real := dnsAnswerA(t, query, "142.250.74.46")
	noName := withRcode(real, 3, false)
	noName[7] = 0 // no answer records
	forged := append([]byte(nil), noName...)
	forged[2] |= 0x04 // AA, as the redirector sets it
	at := func(answers map[string][]byte, slow string) directStep {
		var servers []netip.Addr
		for s := range answers {
			servers = append(servers, netip.MustParseAddr(s))
		}
		return directStep{
			servers: func() []netip.Addr { return servers },
			via: func(ctx context.Context, server netip.AddrPort, _ []byte) []byte {
				if server.Addr().String() == slow {
					time.Sleep(50 * time.Millisecond)
				}
				return answers[server.Addr().String()]
			},
		}
	}
	for _, c := range []struct {
		name    string
		answers map[string][]byte
		slow    string
		want    int
	}{
		{"forged with AA, real later", map[string][]byte{"1.1.1.1": forged, "8.8.8.8": forged, "9.9.9.9": real}, "9.9.9.9", dnsGood},
		{"redirected without AA, real later", map[string][]byte{"8.8.8.8": noName, "9.9.9.9": real}, "9.9.9.9", dnsGood},
		{"no such name anywhere", map[string][]byte{"1.1.1.1": noName, "9.9.9.9": noName}, "9.9.9.9", dnsNoName},
		{"only the redirected ones, without AA", map[string][]byte{"1.1.1.1": noName, "8.8.8.8": nil}, "8.8.8.8", dnsNoName},
		{"only forged answers", map[string][]byte{"1.1.1.1": forged, "8.8.8.8": forged}, "", dnsNone},
	} {
		if got := gradeAnswer(at(c.answers, c.slow).ask(context.Background(), query)); got != c.want {
			t.Errorf("%s: grade %d, want %d", c.name, got, c.want)
		}
	}
	// NXDOMAIN from a server no path redirects is taken at once, without the wait for the rest
	start := time.Now()
	step := directStep{
		servers: func() []netip.Addr {
			return []netip.Addr{netip.MustParseAddr("9.9.9.9"), netip.MustParseAddr("192.0.2.1")}
		},
		via: func(ctx context.Context, server netip.AddrPort, _ []byte) []byte {
			if server.Addr().String() == "9.9.9.9" {
				return noName
			}
			<-ctx.Done()
			return nil
		},
	}
	if got := gradeAnswer(step.ask(context.Background(), query)); got != dnsNoName || time.Since(start) > time.Second {
		t.Errorf("grade %d after %s", got, time.Since(start))
	}
}
