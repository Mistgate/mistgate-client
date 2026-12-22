//go:build windows

package engine

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
)

// loopServer accepts on loopback; answer: every connection gets a TLS-looking reply to its first bytes, else silence.
// got carries everything one connection received before it closed.
type loopServer struct {
	ln  net.Listener
	got chan []byte
}

func newLoopServer(t *testing.T, answer bool) *loopServer {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &loopServer{ln: ln, got: make(chan []byte, 16)}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var all []byte
				buf := make([]byte, 4096)
				answered := false
				for {
					_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
					n, err := conn.Read(buf)
					all = append(all, buf[:n]...)
					if n > 0 && answer && !answered {
						answered = true
						_, _ = conn.Write([]byte{0x16, 3, 3, 0, 1, 2})
					}
					if err != nil {
						s.got <- all
						return
					}
				}
			}()
		}
	}()
	return s
}

// loopOutbound dials its server whatever the target, and counts.
type loopOutbound struct {
	addr  string
	dials atomic.Int32
}

func (o *loopOutbound) DialTCP(ctx context.Context, _ netip.AddrPort) (net.Conn, error) {
	o.dials.Add(1)
	var d net.Dialer
	return d.DialContext(ctx, "tcp4", o.addr)
}

func (o *loopOutbound) ListenUDP(context.Context) (packetFlow, error) { return nil, ErrNoTunnel }

var bypassTarget = netip.MustParseAddrPort("93.184.215.14:443")

func bypassBridge(t *testing.T, direct, vpn *loopOutbound, toDirect bool) *gvisorBridge {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	b := &gvisorBridge{ctx: ctx, cancel: cancel, direct: direct, vpn: vpn, dns: &dnsMemory{entries: map[netip.Addr]dnsEntry{}},
		shouldDirect: func(netip.Addr, string, []string) bool { return toDirect }}
	t.Cleanup(func() {
		cancel()
		b.wg.Wait()
	})
	return b
}

func quickFlows() *flow.Flows {
	return flow.New(flow.Config{Timing: flow.Timing{TMin: 40 * time.Millisecond, TMax: 80 * time.Millisecond, Budget: 400 * time.Millisecond, MaxAttempts: 2}})
}

// openAndRead runs openTCP with the app on the other end of a pipe; it returns what openTCP said and the first bytes
// the app got (none when the flow was closed).
func openAndRead(t *testing.T, b *gvisorBridge, sniffed []byte) (bool, []byte) {
	t.Helper()
	app, local := net.Pipe()
	t.Cleanup(func() { _ = app.Close() })
	took := make(chan bool, 1)
	go func() { took <- b.openTCP(local, bypassTarget, "example.com", sniffed, appNone, false) }()
	_ = app.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 6) // the reply the test servers send; it may come in more than one piece
	n, _ := io.ReadFull(app, buf)
	select {
	case handled := <-took:
		return handled, buf[:n]
	case <-time.After(3 * time.Second):
		t.Fatal("openTCP did not return")
		return false, nil
	}
}

func TestOpenTCPLeavesFlowsAloneWithoutTheBypass(t *testing.T) {
	server := newLoopServer(t, true)
	direct, vpn := &loopOutbound{addr: server.ln.Addr().String()}, &loopOutbound{addr: server.ln.Addr().String()}
	hello := captureClientHello(t, "example.com")

	b := bypassBridge(t, direct, vpn, true)
	local, other := net.Pipe()
	defer local.Close()
	defer other.Close()
	if b.openTCP(local, bypassTarget, "example.com", hello, appNone, false) {
		t.Fatal("no bypass, yet openTCP took the flow")
	}
	b.setBypass(&bypassFlows{flows: quickFlows(), never: func(name string) bool { return name == "example.com" }})
	if b.openTCP(local, bypassTarget, "example.com", hello, appNone, false) {
		t.Fatal("an exception went through the ladder")
	}
	b.setBypass(&bypassFlows{flows: quickFlows()})
	for _, c := range []struct {
		target netip.AddrPort
		app    appVerdict
		data   []byte
	}{
		{netip.MustParseAddrPort("93.184.215.14:8444"), appNone, hello}, // not a bypass port
		{bypassTarget, appDirect, hello},                                // a program's own rule
		{bypassTarget, appNone, []byte("GET / HTTP/1.1\r\n\r\n")},       // not TLS
	} {
		if b.openTCP(local, c.target, "example.com", c.data, c.app, false) {
			t.Errorf("openTCP took %v %v", c.target, c.app)
		}
	}
	if direct.dials.Load() != 0 || vpn.dials.Load() != 0 {
		t.Fatalf("dials: %d direct, %d vpn", direct.dials.Load(), vpn.dials.Load())
	}
	// a flow the rules send through the VPN
	if bypassBridge(t, direct, vpn, false).openTCP(local, bypassTarget, "example.com", hello, appNone, false) || direct.dials.Load() != 0 {
		t.Fatal("a VPN flow went through the ladder")
	}
}

func TestOpenTCPAnsweredDirect(t *testing.T) {
	server := newLoopServer(t, true)
	direct, vpn := &loopOutbound{addr: server.ln.Addr().String()}, &loopOutbound{addr: server.ln.Addr().String()}
	b := bypassBridge(t, direct, vpn, true)
	b.setBypass(&bypassFlows{flows: quickFlows(), fallback: true})
	hello := captureClientHello(t, "example.com")
	handled, first := openAndRead(t, b, append(append([]byte(nil), hello...), "EARLY"...))
	if !handled || !bytes.Equal(first, []byte{0x16, 3, 3, 0, 1, 2}) {
		t.Fatalf("openTCP = %t, app got %v", handled, first)
	}
	b.cancel()
	_ = server.ln.Close()
	select {
	case got := <-server.got:
		if !bytes.HasPrefix(got, hello) || !bytes.HasSuffix(got, []byte("EARLY")) || len(got) != len(hello)+5 {
			t.Fatalf("the server got %d bytes", len(got))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server saw nothing")
	}
	if vpn.dials.Load() != 0 {
		t.Fatal("an answered flow went to the VPN")
	}
}

func TestOpenTCPFallsBackToTheVPN(t *testing.T) {
	silent, answering := newLoopServer(t, false), newLoopServer(t, true)
	direct, vpn := &loopOutbound{addr: silent.ln.Addr().String()}, &loopOutbound{addr: answering.ln.Addr().String()}
	b := bypassBridge(t, direct, vpn, true)
	b.setBypass(&bypassFlows{flows: quickFlows(), fallback: true})
	hello := captureClientHello(t, "example.com")
	sniffed := append(append([]byte(nil), hello...), "EARLY"...)
	handled, first := openAndRead(t, b, sniffed)
	if !handled || !bytes.Equal(first, []byte{0x16, 3, 3, 0, 1, 2}) || vpn.dials.Load() != 1 || direct.dials.Load() == 0 {
		t.Fatalf("openTCP = %t, app got %v, dials %d direct %d vpn", handled, first, direct.dials.Load(), vpn.dials.Load())
	}
	b.cancel()
	_ = answering.ln.Close()
	if got := <-answering.got; !bytes.Equal(got, sniffed) {
		t.Fatalf("the VPN side got %d bytes, want the %d read from the app", len(got), len(sniffed))
	}
}

func TestOpenTCPWithoutFallbackClosesTheFlow(t *testing.T) {
	server := newLoopServer(t, true)
	direct := &loopOutbound{addr: "127.0.0.1:1"} // refused: unreachable
	vpn := &loopOutbound{addr: server.ln.Addr().String()}
	b := bypassBridge(t, direct, vpn, true)
	b.setBypass(&bypassFlows{flows: quickFlows()})
	handled, first := openAndRead(t, b, captureClientHello(t, "example.com"))
	if !handled || len(first) != 0 || vpn.dials.Load() != 0 {
		t.Fatalf("openTCP = %t, app got %v, vpn dials %d", handled, first, vpn.dials.Load())
	}
}

func TestRefusesQUIC(t *testing.T) {
	b := bypassBridge(t, &loopOutbound{}, &loopOutbound{}, true)
	address := bypassTarget.Addr()
	b.dns.rememberAddressAt(address, "video.example", time.Minute, time.Now())
	quic := netip.AddrPortFrom(address, 443)
	if b.refusesQUIC(quic) {
		t.Fatal("refused without the bypass")
	}
	b.setBypass(&bypassFlows{flows: quickFlows(), quicOff: func(name string) bool { return name == "video.example" }})
	if !b.refusesQUIC(quic) {
		t.Fatal("QUIC to a name with QUIC off was let through")
	}
	if b.refusesQUIC(netip.AddrPortFrom(address, 8443)) || b.refusesQUIC(netip.MustParseAddrPort("93.184.215.15:443")) {
		t.Fatal("refused another flow")
	}
	b.setBypass(&bypassFlows{flows: quickFlows(), quicOff: func(string) bool { return true }, never: func(string) bool { return true }})
	if b.refusesQUIC(quic) {
		t.Fatal("refused QUIC to an exception")
	}
}

func TestTLSHelloEnd(t *testing.T) {
	hello := captureClientHello(t, "example.com")
	if got := tlsHelloEnd(append(append([]byte(nil), hello...), "EARLY"...)); got != len(hello) {
		t.Fatalf("tlsHelloEnd = %d, want %d", got, len(hello))
	}
	recordLength := int(hello[3])<<8 | int(hello[4])
	payload := hello[5 : 5+recordLength]
	two := appendTLSRecord(appendTLSRecord(nil, hello[1:3], payload[:10]), hello[1:3], payload[10:])
	if got := tlsHelloEnd(two); got != len(two) {
		t.Fatalf("two records: %d, want %d", got, len(two))
	}
	if tlsHelloEnd(hello[:len(hello)-1]) != 0 || tlsHelloEnd([]byte("GET /")) != 0 {
		t.Fatal("an incomplete or foreign start has an end")
	}
}

func TestQUICFollowsTCPResults(t *testing.T) {
	b := bypassBridge(t, &loopOutbound{}, &loopOutbound{}, true)
	address := bypassTarget.Addr()
	b.dns.rememberAddressAt(address, "r.googlevideo.com", time.Minute, time.Now())
	state := &bypassRun{}
	state.setNetwork("mobile", false, time.Now())
	l := &bypassFlows{state: state, quicOff: func(string) bool { return true }}
	b.setBypass(l)
	key := flow.Target{Service: "yt", Part: "video"}
	if !b.refusesQUIC(bypassTarget) {
		t.Fatal("unknown must refuse")
	}
	gen, _ := state.begin(false, []flow.Target{key})
	state.record(gen, flow.Found{Target: key, Outcome: flow.OutAddressClosed, At: time.Now()})
	if b.refusesQUIC(bypassTarget) {
		t.Fatal("closed TCP must allow QUIC")
	}
	old := state.tcpGeneration()
	state.tcpResult(old, key, flow.OutSelf, time.Now(), time.Now().Add(time.Second))
	if !b.refusesQUIC(bypassTarget) {
		t.Fatal("opened TCP must refuse")
	}
	state.tcpResult(old, key, flow.OutExhausted, time.Now().Add(2*time.Second), time.Now().Add(3*time.Second))
	if !b.refusesQUIC(bypassTarget) {
		t.Fatal("one silent host right after another opened must not allow")
	}
	state.tcpResult(old, key, flow.OutExhausted, time.Now().Add(tcpOpenHolds+2*time.Second), time.Now().Add(tcpOpenHolds+3*time.Second))
	if b.refusesQUIC(bypassTarget) {
		t.Fatal("TCP exhausted long after the last success must allow")
	}
	l.fallback = true
	if !b.refusesQUIC(bypassTarget) {
		t.Fatal("VPN fallback must refuse")
	}
	l.fallback = false
	state.setNetwork("wifi", false, time.Now())
	state.tcpResult(old, key, flow.OutExhausted, time.Now().Add(3*time.Second), time.Now().Add(4*time.Second))
	if !b.refusesQUIC(bypassTarget) {
		t.Fatal("old network must not count")
	}
}

func TestOpenTCPAdditionalPorts(t *testing.T) {
	server := newLoopServer(t, true)
	direct := &loopOutbound{addr: server.ln.Addr().String()}
	b := bypassBridge(t, direct, &loopOutbound{}, true)
	b.setBypass(&bypassFlows{flows: quickFlows()})
	b.bypassDNS.Store(&bypassDNS{always: func(string) bool { return true }})
	b.dns.rememberAddressAt(bypassTarget.Addr(), "voice.discord.media", time.Minute, time.Now())
	hello := captureClientHello(t, "voice.discord.media")
	for _, port := range []uint16{443, 2053, 2083, 2087, 2096, 8443} {
		app, local := net.Pipe()
		done := make(chan bool, 1)
		go func() {
			done <- b.openTCP(local, netip.AddrPortFrom(bypassTarget.Addr(), port), "voice.discord.media", hello, appNone, false)
		}()
		_ = app.SetReadDeadline(time.Now().Add(3 * time.Second))
		var first [6]byte
		_, err := io.ReadFull(app, first[:])
		if err != nil || !<-done {
			t.Errorf("port %d: response %v", port, err)
		}
		app.Close()
	}
}

func TestSilentOpenTCPIsExhausted(t *testing.T) {
	server := newLoopServer(t, false)
	b := bypassBridge(t, &loopOutbound{addr: server.ln.Addr().String()}, &loopOutbound{}, true)
	state := &bypassRun{}
	state.setNetwork("mobile", false, time.Now())
	b.dns.rememberAddressAt(bypassTarget.Addr(), "r.googlevideo.com", time.Minute, time.Now())
	flows := flow.New(flow.Config{NoFallback: func() bool { return true }, Timing: flow.Timing{TMin: 40 * time.Millisecond, TMax: 80 * time.Millisecond, Budget: 400 * time.Millisecond, MaxAttempts: 2}})
	b.setBypass(&bypassFlows{flows: flows, state: state, quicOff: func(string) bool { return true }})
	app, local := net.Pipe()
	defer app.Close()
	if !b.openTCP(local, bypassTarget, "r.googlevideo.com", captureClientHello(t, "r.googlevideo.com"), appNone, false) {
		t.Fatal("flow not handled")
	}
	if b.refusesQUIC(bypassTarget) {
		t.Fatal("silent connection must allow QUIC")
	}
}

func TestTCPPartEvidenceOrdering(t *testing.T) {
	r := &bypassRun{}
	r.setNetwork("mobile", false, time.Now())
	key := flow.Target{Service: "yt", Part: "video"}
	gen := r.tcpGeneration()
	start := time.Now()
	r.tcpResult(gen, key, flow.OutSelf, start, start.Add(2*time.Second))
	r.tcpResult(gen, key, flow.OutExhausted, start.Add(time.Second), start.Add(3*time.Second))
	if r.tcpClosed(key) {
		t.Fatal("failure started before success ended")
	}
	r.tcpResult(gen, key, flow.OutExhausted, start.Add(tcpOpenHolds+3*time.Second), start.Add(tcpOpenHolds+4*time.Second))
	if !r.tcpClosed(key) {
		t.Fatal("a failure long after the success must close the part")
	}
	r.confirm(flow.Event{Kind: flow.EventOpened, Service: key.Service, Part: key.Part, At: start.Add(tcpOpenHolds + 5*time.Second)})
	if r.tcpClosed(key) {
		t.Fatal("ladder opened part")
	}
}
