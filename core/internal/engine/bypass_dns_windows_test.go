//go:build windows

package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/netip"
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
	if failing.calls.Load() != 1 || truncated.calls.Load() != 1 || stub.calls.Load() != 1 || doh.calls.Load() != 1 {
		t.Fatal("not every step was asked in order")
	}
	// a sticky step that answered is asked first now
	_ = chain.exchange(context.Background(), query)
	if failing.calls.Load() != 1 || doh.calls.Load() != 2 {
		t.Fatalf("second: %d %d", failing.calls.Load(), doh.calls.Load())
	}
	// and only for a while
	chain.until = time.Now().Add(-time.Second)
	_ = chain.exchange(context.Background(), query)
	if failing.calls.Load() != 2 {
		t.Fatalf("after the stick: %d", failing.calls.Load())
	}
	// a step past the sticky ones does not stick
	chain = &dnsChain{steps: []dnsStep{failing, doh}, sticky: 1}
	_ = chain.exchange(context.Background(), query)
	if !chain.until.IsZero() {
		t.Fatal("a plain UDP step stuck")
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
