//go:build windows

package engine

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"golang.org/x/net/dns/dnsmessage"
)

// scriptFlow is a packetFlow the test drives: it records what is written and hands out what the test queues.
type scriptFlow struct {
	sent    chan []byte
	targets chan netip.AddrPort
	recv    chan scriptPacket
	closed  chan struct{}
	once    sync.Once
	fail    atomic.Bool // WriteTo fails
}

type scriptPacket struct {
	payload []byte
	source  netip.AddrPort
}

func newScriptFlow() *scriptFlow {
	return &scriptFlow{sent: make(chan []byte, 8), targets: make(chan netip.AddrPort, 8), recv: make(chan scriptPacket, 8), closed: make(chan struct{})}
}

func (f *scriptFlow) WriteTo(payload []byte, target netip.AddrPort) error {
	if f.fail.Load() {
		return errors.New("blocked")
	}
	f.sent <- append([]byte(nil), payload...)
	f.targets <- target
	return nil
}

func (f *scriptFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	select {
	case p := <-f.recv:
		return p.payload, p.source, nil
	case <-f.closed:
		return nil, netip.AddrPort{}, net.ErrClosed
	}
}

func (f *scriptFlow) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

var (
	testResolver = netip.MustParseAddrPort("77.88.8.8:53")
	testTarget   = netip.MustParseAddrPort("1.1.1.1:53")
)

// The tests do not ask the PC which resolver its network has.
var testOwnDNS atomic.Value

func init() {
	testOwnDNS.Store(netip.MustParseAddr("192.168.1.1"))
	ownDNS = func() netip.Addr { return testOwnDNS.Load().(netip.Addr) }
}

type dnsRig struct {
	flow   *udpFlow
	app    net.Conn
	vpn    *scriptFlow
	direct *scriptFlow
	out    *countOutbound
	asked  atomic.Int32
}

// newDNSRig runs a udpFlow to 1.1.1.1:53 between a pipe (the app) and two fake exits. names gets every name asked.
func newDNSRig(t *testing.T, names func(string) (bool, dnsTarget)) *dnsRig {
	t.Helper()
	return newDNSRigDoH(t, names, nil)
}

// newDNSRigDoH is newDNSRig with the preset's DoH resolver for the questions that go through the VPN.
func newDNSRigDoH(t *testing.T, names func(string) (bool, dnsTarget), doh dnsAsker) *dnsRig {
	t.Helper()
	return newDNSRigWith(t, names, doh, nil)
}

// newDNSRigWith is newDNSRigDoH in a run with no server when bypass is set.
func newDNSRigWith(t *testing.T, names func(string) (bool, dnsTarget), doh dnsAsker, bypass *bypassDNS) *dnsRig {
	t.Helper()
	rig := &dnsRig{vpn: newScriptFlow(), direct: newScriptFlow()}
	rig.out = &countOutbound{flow: rig.direct}
	app, local := net.Pipe()
	rig.app = app
	ctx, cancel := context.WithCancel(context.Background())
	rig.flow = &udpFlow{
		local: local, remote: rig.vpn, target: testTarget, ctx: ctx, cancel: cancel, dns: &dnsMemory{},
		names: func(name string) (bool, dnsTarget) {
			rig.asked.Add(1)
			return names(name)
		},
		direct: rig.out, down: new(atomic.Int64), doh: doh, bypass: func() *bypassDNS { return bypass },
	}
	rig.flow.lastActivity.Store(time.Now().UnixNano())
	done := make(chan struct{})
	go func() { rig.flow.run(); close(done) }()
	t.Cleanup(func() {
		rig.flow.close()
		_ = app.Close()
		<-done
	})
	return rig
}

func (r *dnsRig) ask(t *testing.T, packet []byte) {
	t.Helper()
	_ = r.app.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := r.app.Write(packet); err != nil {
		t.Fatal(err)
	}
}

func (r *dnsRig) heard(t *testing.T) []byte {
	t.Helper()
	buf := make([]byte, 4096)
	_ = r.app.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := r.app.Read(buf)
	if err != nil {
		t.Fatalf("the app heard nothing: %v", err)
	}
	return buf[:n]
}

func (r *dnsRig) silent(t *testing.T) {
	t.Helper()
	buf := make([]byte, 4096)
	_ = r.app.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	if n, err := r.app.Read(buf); err == nil {
		t.Fatalf("the app heard %d bytes; want silence", n)
	}
}

func recvPacket(t *testing.T, f *scriptFlow) ([]byte, netip.AddrPort) {
	t.Helper()
	select {
	case p := <-f.sent:
		return p, <-f.targets
	case <-time.After(2 * time.Second):
		t.Fatal("nothing was sent")
		return nil, netip.AddrPort{}
	}
}

func nothingSent(t *testing.T, f *scriptFlow) {
	t.Helper()
	select {
	case p := <-f.sent:
		t.Fatalf("an unexpected packet of %d bytes", len(p))
	case <-time.After(100 * time.Millisecond):
	}
}

// replyFor is the answer to query: the given id, the same question, one A record.
func replyFor(t *testing.T, query []byte, id uint16, address [4]byte) []byte {
	t.Helper()
	var parser dnsmessage.Parser
	if _, err := parser.Start(query); err != nil {
		t.Fatal(err)
	}
	q, err := parser.Question()
	if err != nil {
		t.Fatal(err)
	}
	builder := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, Response: true, RecursionDesired: true, RecursionAvailable: true})
	_ = builder.StartQuestions()
	_ = builder.Question(q)
	_ = builder.StartAnswers()
	if err := builder.AResource(dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 300}, dnsmessage.AResource{A: address}); err != nil {
		t.Fatal(err)
	}
	message, err := builder.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return message
}

func TestUDPFlowAnswersBlockedNamesItself(t *testing.T) {
	rig := newDNSRig(t, func(name string) (bool, dnsTarget) { return name == "ads.example", dnsTarget{AddrPort: testResolver} })
	query := dnsQuery(t, 0x0102, "ads.example", dnsmessage.TypeAAAA, dnsmessage.ClassINET)
	rig.ask(t, query)
	var parser dnsmessage.Parser
	header, err := parser.Start(rig.heard(t))
	if err != nil || header.ID != 0x0102 || !header.Response || header.RCode != dnsmessage.RCodeSuccess {
		t.Fatalf("answer header = %+v, %v", header, err)
	}
	nothingSent(t, rig.vpn)
	nothingSent(t, rig.direct)
	if rig.out.udp.Load() != 0 {
		t.Fatal("a blocked name opened a direct flow")
	}
}

func TestUDPFlowSendsDirectNamesToTheRegionalResolver(t *testing.T) {
	rig := newDNSRig(t, func(name string) (bool, dnsTarget) { return false, dnsTarget{AddrPort: testResolver} })
	query := dnsQuery(t, 0x0A0B, "yandex.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	got, target := recvPacket(t, rig.direct)
	if string(got) != string(query) || target != testResolver {
		t.Fatalf("direct write = %d bytes to %v", len(got), target)
	}
	nothingSent(t, rig.vpn)

	// not the id, not the question, not the resolver: none of these is the answer
	other := dnsQuery(t, 0x0A0B, "other.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.direct.recv <- scriptPacket{replyFor(t, query, 0x0A0C, [4]byte{5, 255, 255, 5}), testResolver}
	rig.direct.recv <- scriptPacket{replyFor(t, other, 0x0A0B, [4]byte{5, 255, 255, 5}), testResolver}
	rig.direct.recv <- scriptPacket{replyFor(t, query, 0x0A0B, [4]byte{5, 255, 255, 5}), netip.MustParseAddrPort("203.0.113.9:53")}
	rig.direct.recv <- scriptPacket{[]byte{1}, testResolver}
	rig.silent(t)

	answer := replyFor(t, query, 0x0A0B, [4]byte{5, 255, 255, 5})
	rig.direct.recv <- scriptPacket{answer, testResolver}
	if string(rig.heard(t)) != string(answer) {
		t.Fatal("the app got another answer")
	}
	if name := rig.flow.dns.lookup(netip.MustParseAddr("5.255.255.5")); name != "yandex.ru" {
		t.Fatalf("the address was remembered as %q", name)
	}
	// the same answer again is a late duplicate
	rig.direct.recv <- scriptPacket{answer, testResolver}
	rig.silent(t)
	nothingSent(t, rig.vpn)
}

func TestUDPFlowFallsBackToTheVPNAndPausesTheRegionalResolver(t *testing.T) {
	oldWait := dnsDirectWait
	dnsDirectWait = 60 * time.Millisecond
	t.Cleanup(func() { dnsDirectWait = oldWait })
	rig := newDNSRig(t, func(name string) (bool, dnsTarget) { return false, dnsTarget{AddrPort: testResolver} })

	query := dnsQuery(t, 1, "slow.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	if got, _ := recvPacket(t, rig.direct); string(got) != string(query) {
		t.Fatal("the question did not go direct first")
	}
	got, target := recvPacket(t, rig.vpn)
	if string(got) != string(query) || target != testTarget {
		t.Fatalf("fallback = %d bytes to %v; want the same question to the app's resolver", len(got), target)
	}
	// the resolver answers too late: the app already has its answer from the VPN
	rig.direct.recv <- scriptPacket{replyFor(t, query, 1, [4]byte{5, 255, 255, 5}), testResolver}
	rig.silent(t)

	// it is resting now: the next question does not wait for it
	next := dnsQuery(t, 2, "next.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, next)
	if got, _ := recvPacket(t, rig.vpn); string(got) != string(next) {
		t.Fatal("the next question did not go through the VPN")
	}
	nothingSent(t, rig.direct)

	// and when the rest is over it is tried again
	rig.flow.down.Store(0)
	again := dnsQuery(t, 3, "again.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, again)
	if got, _ := recvPacket(t, rig.direct); string(got) != string(again) {
		t.Fatal("the resolver was not tried again")
	}
}

func TestUDPFlowSendFailureGoesStraightToTheVPN(t *testing.T) {
	rig := newDNSRig(t, func(name string) (bool, dnsTarget) { return false, dnsTarget{AddrPort: testResolver} })
	rig.direct.fail.Store(true)
	query := dnsQuery(t, 9, "blocked-network.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	if got, target := recvPacket(t, rig.vpn); string(got) != string(query) || target != testTarget {
		t.Fatalf("VPN write = %d bytes to %v", len(got), target)
	}
	if rig.flow.down.Load() <= time.Now().UnixNano() {
		t.Fatal("a failed direct send did not pause the regional resolver")
	}
}

func TestUDPFlowLeavesOtherPacketsAlone(t *testing.T) {
	rig := newDNSRig(t, func(name string) (bool, dnsTarget) { return true, dnsTarget{AddrPort: testResolver} })
	for i, packet := range [][]byte{
		dnsQuery(t, 1, "a.example", dnsmessage.TypeTXT, dnsmessage.ClassINET), // a type this code does not take
		dnsQuery(t, 2, "a.example", dnsmessage.TypeA, dnsmessage.ClassCHAOS),
		{0x12, 0x34, 0x01}, // junk
	} {
		rig.ask(t, packet)
		if got, target := recvPacket(t, rig.vpn); string(got) != string(packet) || target != testTarget {
			t.Fatalf("packet %d: VPN write = %d bytes to %v", i, len(got), target)
		}
	}
	if rig.asked.Load() != 0 {
		t.Fatalf("names was asked %d times about packets that are not questions", rig.asked.Load())
	}
	nothingSent(t, rig.direct)
}

func TestUDPFlowWithoutRegionalResolverUsesTheVPN(t *testing.T) {
	rig := newDNSRig(t, func(name string) (bool, dnsTarget) { return false, dnsTarget{} })
	query := dnsQuery(t, 5, "nobody.example", dnsmessage.TypeHTTPS, dnsmessage.ClassINET)
	rig.ask(t, query)
	if got, target := recvPacket(t, rig.vpn); string(got) != string(query) || target != testTarget {
		t.Fatalf("VPN write = %d bytes to %v", len(got), target)
	}
	if rig.out.udp.Load() != 0 {
		t.Fatal("a direct flow was opened without a resolver")
	}
}

// A name that goes through a VPN without IPv6 gets no IPv6 addresses: AAAA is answered here with no data, A goes on.
func TestUDPFlowAnswersAAAAWithNoDataWhenTheVPNHasNoIPv6(t *testing.T) {
	rig := newDNSRig(t, func(string) (bool, dnsTarget) { return false, dnsTarget{} })
	rig.flow.noVPN6 = func() bool { return true }
	rig.ask(t, dnsQuery(t, 0x0C0D, "site.example", dnsmessage.TypeAAAA, dnsmessage.ClassINET))
	var parser dnsmessage.Parser
	header, err := parser.Start(rig.heard(t))
	if err != nil || header.ID != 0x0C0D || !header.Response || header.RCode != dnsmessage.RCodeSuccess {
		t.Fatalf("answer header = %+v, %v", header, err)
	}
	if err := parser.SkipAllQuestions(); err != nil {
		t.Fatal(err)
	}
	if _, err := parser.AnswerHeader(); err != dnsmessage.ErrSectionDone {
		t.Fatalf("the answer has a record: %v", err)
	}
	nothingSent(t, rig.vpn)

	query := dnsQuery(t, 0x0C0E, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	if got, _ := recvPacket(t, rig.vpn); string(got) != string(query) {
		t.Fatal("the A question did not go through the VPN")
	}
}

func TestUDPFlowWithoutServerSendsStubAnswersToTheChain(t *testing.T) {
	rig := newDNSRigWith(t, func(string) (bool, dnsTarget) { return false, dnsTarget{AddrPort: testResolver} }, nil, &bypassDNS{})
	query := dnsQuery(t, 0x0C0D, "blocked.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	recvPacket(t, rig.direct)
	rig.direct.recv <- scriptPacket{replyFor(t, query, 0x0C0D, [4]byte{0, 0, 0, 0}), testResolver}
	// at once, not after dnsDirectWait, and the app does not see the stub
	select {
	case got := <-rig.vpn.sent:
		<-rig.vpn.targets
		if string(got) != string(query) {
			t.Fatal("another question went to the chain")
		}
	case <-time.After(dnsDirectWait / 2):
		t.Fatal("the stub answer did not send the question to the chain")
	}
	rig.silent(t)
	if rig.flow.down.Load() != 0 {
		t.Fatal("one stub rested the provider's resolver")
	}
	// a real answer is the app's as before
	query = dnsQuery(t, 0x0C0E, "fine.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	recvPacket(t, rig.direct)
	answer := replyFor(t, query, 0x0C0E, [4]byte{93, 184, 215, 14})
	rig.direct.recv <- scriptPacket{answer, testResolver}
	if string(rig.heard(t)) != string(answer) {
		t.Fatal("the app got another answer")
	}
	nothingSent(t, rig.vpn)
}

func TestUDPFlowStubAnswersStayInTheVPNModes(t *testing.T) {
	rig := newDNSRig(t, func(string) (bool, dnsTarget) { return false, dnsTarget{AddrPort: testResolver} })
	query := dnsQuery(t, 0x0C0F, "blocked.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	recvPacket(t, rig.direct)
	answer := replyFor(t, query, 0x0C0F, [4]byte{0, 0, 0, 0})
	rig.direct.recv <- scriptPacket{answer, testResolver}
	if string(rig.heard(t)) != string(answer) {
		t.Fatal("a VPN mode changed what the regional resolver said")
	}
}

// The resolver of the person's network blocks names and does not know some: what it cannot say is asked through the VPN at
// once, and the app does not see it. A real answer is the app's.
func TestUDPFlowAsksTheVPNWhatTheOwnResolverCannotSay(t *testing.T) {
	own := netip.AddrPortFrom(ownDNS(), 53)
	names := func(string) (bool, dnsTarget) { return false, dnsTarget{own, true} }
	query := dnsQuery(t, 0x0D01, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	failed := func(code byte) []byte {
		answer := append([]byte(nil), query...)
		answer[2] |= 0x80
		answer[3] = 0x80 | code
		return answer
	}
	for name, answer := range map[string][]byte{
		"unspecified": replyFor(t, query, 0x0D01, [4]byte{0, 0, 0, 0}), "loopback": replyFor(t, query, 0x0D01, [4]byte{127, 0, 0, 1}),
		"private": replyFor(t, query, 0x0D01, [4]byte{10, 1, 2, 3}), "no such name": failed(3), "refused": failed(5), "server failure": failed(2),
	} {
		t.Run(name, func(t *testing.T) {
			rig := newDNSRig(t, names)
			rig.ask(t, query)
			recvPacket(t, rig.direct)
			rig.direct.recv <- scriptPacket{answer, own}
			select {
			case got := <-rig.vpn.sent:
				<-rig.vpn.targets
				if string(got) != string(query) {
					t.Fatal("another question went through the VPN")
				}
			case <-time.After(dnsDirectWait / 2):
				t.Fatal("the question did not go through the VPN at once")
			}
			rig.silent(t)
			if rig.flow.down.Load() != 0 {
				t.Fatal("one such answer rested the resolver")
			}
			said := replyFor(t, query, 0x0D01, [4]byte{93, 184, 215, 14})
			rig.vpn.recv <- scriptPacket{said, testTarget}
			if string(rig.heard(t)) != string(said) {
				t.Fatal("the app did not get the VPN's answer")
			}
		})
	}
	rig := newDNSRig(t, names)
	rig.ask(t, query)
	recvPacket(t, rig.direct)
	answer := replyFor(t, query, 0x0D01, [4]byte{93, 184, 215, 14})
	rig.direct.recv <- scriptPacket{answer, own}
	if string(rig.heard(t)) != string(answer) {
		t.Fatal("the app got another answer")
	}
	nothingSent(t, rig.vpn)
}

// The VPN owner may have set the very resolver the network has, for the names of an office: what it says is the app's, a
// private address too.
func TestUDPFlowTakesThePanelsResolverAtItsWord(t *testing.T) {
	split := []profile.DNSSplit{{Suffixes: []string{"corp.ru"}, Servers: []netip.Addr{ownDNS()}}}
	rig := newDNSRig(t, func(name string) (bool, dnsTarget) {
		return false, nameResolver(name, "ru", split, func(string) bool { return false }, ownDNS)
	})
	resolver := netip.AddrPortFrom(ownDNS(), 53)
	query := dnsQuery(t, 0x0D05, "wiki.corp.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	recvPacket(t, rig.direct)
	answer := replyFor(t, query, 0x0D05, [4]byte{192, 168, 1, 20})
	rig.direct.recv <- scriptPacket{answer, resolver}
	if string(rig.heard(t)) != string(answer) {
		t.Fatal("the app got another answer")
	}
	nothingSent(t, rig.vpn)
	// the next name on the same socket is the network's to answer, and its private address is not taken
	query = dnsQuery(t, 0x0D06, "other.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, query)
	recvPacket(t, rig.direct)
	rig.direct.recv <- scriptPacket{replyFor(t, query, 0x0D06, [4]byte{192, 168, 1, 20}), resolver}
	if got, _ := recvPacket(t, rig.vpn); string(got) != string(query) {
		t.Fatal("another question went through the VPN")
	}
}

// With the preset's DoH the second question goes there, as every question of the VPN does.
func TestUDPFlowAsksTheDoHWhatTheOwnResolverCannotSay(t *testing.T) {
	own := netip.AddrPortFrom(ownDNS(), 53)
	query := dnsQuery(t, 0x0D02, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	said := replyFor(t, query, 0x0D02, [4]byte{93, 184, 215, 14})
	rig := newDNSRigDoH(t, func(string) (bool, dnsTarget) { return false, dnsTarget{own, true} }, doHSaying(said))
	rig.ask(t, query)
	recvPacket(t, rig.direct)
	rig.direct.recv <- scriptPacket{replyFor(t, query, 0x0D02, [4]byte{0, 0, 0, 0}), own}
	if string(rig.heard(t)) != string(said) {
		t.Fatal("the app did not get the answer of the DoH")
	}
	nothingSent(t, rig.vpn)
}

type doHSaying []byte

func (d doHSaying) ready() bool                        { return true }
func (d doHSaying) rest()                              {}
func (d doHSaying) close()                             {}
func (d doHSaying) ask(context.Context, []byte) []byte { return d }

// The person moves to another network: a program that asks from the same socket gets its answer through the VPN, and the
// resolver of the network that was left hears nothing more.
func TestUDPFlowLeavesTheResolverOfTheOldNetwork(t *testing.T) {
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Real{geo: store, getSettings: func() settings.Settings {
		s := settings.Defaults()
		s.RouteMode, s.RouteRegion = "smart", "ru"
		return s
	}}
	home := ownDNS()
	defer testOwnDNS.Store(home)
	if _, to := r.nameRoute("one.ru"); !to.own {
		t.Fatal("the resolver of the network is taken for one the panel has set")
	}
	rig := newDNSRig(t, r.nameRoute)
	first := dnsQuery(t, 0x0D03, "one.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, first)
	if _, to := recvPacket(t, rig.direct); to != netip.AddrPortFrom(home, 53) {
		t.Fatalf("asked %v, want the resolver of the network", to)
	}
	answer := replyFor(t, first, 0x0D03, [4]byte{93, 184, 215, 14})
	rig.direct.recv <- scriptPacket{answer, netip.AddrPortFrom(home, 53)}
	rig.heard(t)

	testOwnDNS.Store(netip.MustParseAddr("10.20.0.1"))
	second := dnsQuery(t, 0x0D04, "two.ru", dnsmessage.TypeA, dnsmessage.ClassINET)
	rig.ask(t, second)
	if got, _ := recvPacket(t, rig.vpn); string(got) != string(second) {
		t.Fatal("another question went through the VPN")
	}
	nothingSent(t, rig.direct)
	later := newDNSRig(t, r.nameRoute)
	later.ask(t, second)
	if _, to := recvPacket(t, later.direct); to != netip.MustParseAddrPort("10.20.0.1:53") {
		t.Fatalf("a new socket asked %v, want the resolver of the new network", to)
	}
}

func TestUDPFlowWithoutServerGivesBypassNamesNoHTTPSRecord(t *testing.T) {
	rig := newDNSRigWith(t, func(string) (bool, dnsTarget) { return false, dnsTarget{} }, nil,
		&bypassDNS{always: func(name string) bool { return name == "video.example" }})
	rig.ask(t, dnsQuery(t, 0x0D01, "video.example", dnsmessage.TypeHTTPS, dnsmessage.ClassINET))
	var parser dnsmessage.Parser
	header, err := parser.Start(rig.heard(t))
	if err != nil || header.ID != 0x0D01 || !header.Response || header.RCode != dnsmessage.RCodeSuccess {
		t.Fatalf("answer header = %+v, %v", header, err)
	}
	if err := parser.SkipAllQuestions(); err != nil {
		t.Fatal(err)
	}
	if all, err := parser.AllAnswers(); err != nil || len(all) != 0 {
		t.Fatalf("answers = %v, %v", all, err)
	}
	nothingSent(t, rig.vpn)
	// its A record, and another name's HTTPS record, are asked as usual
	rig.ask(t, dnsQuery(t, 0x0D02, "video.example", dnsmessage.TypeA, dnsmessage.ClassINET))
	recvPacket(t, rig.vpn)
	rig.ask(t, dnsQuery(t, 0x0D03, "other.example", dnsmessage.TypeHTTPS, dnsmessage.ClassINET))
	recvPacket(t, rig.vpn)
}
