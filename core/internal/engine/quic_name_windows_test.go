//go:build windows

package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apernet/quic-go"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// firstFlight is a net.PacketConn that keeps what a QUIC client sends before any answer.
type firstFlight struct {
	sent   chan []byte
	closed chan struct{}
	once   sync.Once
}

func (f *firstFlight) WriteTo(p []byte, _ net.Addr) (int, error) {
	select {
	case f.sent <- bytes.Clone(p):
	default:
	}
	return len(p), nil
}
func (f *firstFlight) ReadFrom([]byte) (int, net.Addr, error) {
	<-f.closed
	return 0, nil, net.ErrClosed
}
func (f *firstFlight) Close() error { return nil }
func (f *firstFlight) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5000}
}
func (f *firstFlight) SetDeadline(time.Time) error { return nil }
func (f *firstFlight) SetReadDeadline(at time.Time) error { // how the client ends its reader
	if !at.IsZero() {
		f.once.Do(func() { close(f.closed) })
	}
	return nil
}
func (f *firstFlight) SetWriteDeadline(time.Time) error { return nil }

// quicFlight is the first flight of a real QUIC client that opens name: with the post-quantum key it is several datagrams.
func quicFlight(t *testing.T, name string, versions ...quic.Version) [][]byte {
	t.Helper()
	f := &firstFlight{sent: make(chan []byte, 16), closed: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		for len(f.sent) == 0 && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond) // for the rest of the flight; the first repeat comes later
		cancel()
	}()
	_, _ = quic.Dial(ctx, f, &net.UDPAddr{IP: net.IPv4(203, 0, 113, 7), Port: 443}, &tls.Config{ServerName: name, NextProtos: []string{"h3"}}, &quic.Config{Versions: versions})
	var flight [][]byte
	for len(f.sent) > 0 {
		if p := <-f.sent; len(p) >= 1200 { // an Initial is padded; the rest is the client giving up
			flight = append(flight, p)
		}
	}
	if len(flight) == 0 {
		t.Fatal("the client sent nothing")
	}
	return flight
}

// quicOut is a way out that keeps what it is given.
type quicOut struct {
	sent chan []byte
	fail *atomic.Bool // of the next flow
}

func (quicOut) DialTCP(context.Context, netip.AddrPort) (net.Conn, error) { return nil, net.ErrClosed }
func (o quicOut) ListenUDP(context.Context) (packetFlow, error) {
	if o.fail.CompareAndSwap(true, false) {
		return nil, net.ErrClosed
	}
	return &quicOutFlow{o, &silentFlow{ctx: context.Background(), done: make(chan struct{})}}, nil
}

type quicOutFlow struct {
	quicOut
	*silentFlow
}

func (f *quicOutFlow) WriteTo(p []byte, _ netip.AddrPort) error {
	f.sent <- bytes.Clone(p)
	return nil
}

type siteRig struct {
	t           *testing.T
	b           *gvisorBridge
	tun         *appTun
	store       *geo.Store
	vpn, direct quicOut
	mode        string
	app         appVerdict
	region      bool // the address is one of the region
	bypass      bool
}

func newSiteRig(t *testing.T, mode string, rules geo.Rules) *siteRig {
	t.Helper()
	dir := t.TempDir()
	if _, err := geo.Open(dir); err != nil { // makes the folder
		t.Fatal(err)
	}
	region := portsAddr.String() + "/32\n"
	for i := range 100 { // a shorter list is not believed
		region += fmt.Sprintf("192.0.2.%d/32\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "geo", "ru.list"), []byte(region), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := geo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := &siteRig{t: t, store: store, mode: mode, vpn: quicOut{make(chan []byte, 64), new(atomic.Bool)}, direct: quicOut{make(chan []byte, 64), new(atomic.Bool)}}
	r.rules(rules)
	r.connect(&quicMemory{})
	return r
}

func (r *siteRig) rules(rules geo.Rules) {
	r.t.Helper()
	if _, _, err := r.store.SetRules(rules); err != nil {
		r.t.Fatal(err)
	}
}

// connect makes the bridge, as the VPN does each time it connects.
func (r *siteRig) connect(past *quicMemory) {
	r.t.Helper()
	r.tun = newAppTun(r.t)
	b, err := newGvisorBridge(context.Background(), r.tun, 1500, r.vpn, r.direct, func(address netip.Addr, name string, remembered []string) bool {
		rules := r.store.ActiveSiteRules()
		var region *geo.Set
		if r.region {
			region, _ = r.store.Region("ru")
		}
		return directByRulesNames(address, name, remembered, r.mode, region, rules) ||
			r.mode == "smart" && name != "" && r.bypass && rules.ByName("smart", name) == geo.RuleBypass // routeDirectNames
	}, func() bool { return true }, nil, func(name string) (bool, dnsTarget) {
		return r.store.ActiveSiteRules().ByName(r.mode, name) == geo.RuleBlock, dnsTarget{}
	}, &appRouter{
		owners: &fakeOwners{cached: true},
		listed: func() bool { return r.app != appNone },
		rule:   func(string) appVerdict { return r.app },
		blocks: func() bool { return r.store.ActiveSiteRules().HasBlock },
	}, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	b.quic = past // of this test alone; no packet has come yet
	r.b = b
	r.t.Cleanup(b.Close)
}

const sitePort = 40000 // of the program's socket

func (r *siteRig) socket() *gonet.UDPConn {
	r.t.Helper()
	conn, err := gonet.DialUDP(r.tun.stack, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte{198, 18, 0, 1}), Port: sitePort},
		&tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4(portsAddr.As4()), Port: 443}, ipv4.ProtocolNumber)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// want sends the datagrams and waits until all of them have come out on one way, as they were and in their order.
func (r *siteRig) want(conn net.Conn, way string, datagrams ...[]byte) {
	r.t.Helper()
	for _, p := range datagrams {
		portsSend(r.t, conn, p)
	}
	timeout := time.After(5 * time.Second)
	for i, p := range datagrams {
		got, from := []byte(nil), ""
		select {
		case got = <-r.vpn.sent:
			from = "vpn"
		case got = <-r.direct.sent:
			from = "direct"
		case <-r.tun.refused:
			from = "refused"
		case <-timeout:
			from = "nowhere"
		}
		if from != way {
			r.t.Fatalf("datagram %d: %s, want %s", i, from, way)
		}
		if way == "refused" {
			return
		}
		if !bytes.Equal(got, p) {
			r.t.Fatalf("datagram %d is not the one that was sent", i)
		}
	}
}

// silence ends the flows as the idle timer does.
func (r *siteRig) silence() {
	r.t.Helper()
	r.b.mu.Lock()
	var flows []*udpFlow
	for flow := range r.b.flows {
		flows = append(flows, flow)
	}
	r.b.mu.Unlock()
	if len(flows) == 0 {
		r.t.Fatal("no flow to end")
	}
	for _, flow := range flows {
		flow.close()
	}
}

func sites(names ...string) geo.Selection { return geo.Selection{Sites: names} }

// laterPacket is a packet of a connection that is under way: it carries no name.
var laterPacket = append([]byte{0x45}, bytes.Repeat([]byte{7}, 60)...)

// A listed site goes its way also over QUIC, whether or not the bridge saw its DNS answer.
func TestQUICGoesByTheNameInIt(t *testing.T) {
	const everywhere = true
	selected, smart := geo.Rules{VPN: sites("listed.example")}, geo.Rules{Direct: sites("listed.example"), Bypass: sites("bypass.example")}
	for _, c := range []struct {
		name, mode string
		rules      geo.Rules
		site, dns  string
		region     bool
		app        appVerdict
		want       string
	}{
		{"selected, DNS seen", "selected", selected, "listed.example", "listed.example", false, appNone, "vpn"},
		{"selected, DNS encrypted", "selected", selected, "www.listed.example", "", false, appNone, "vpn"},
		{"selected, another site", "selected", selected, "other.example", "", false, appNone, "direct"},
		{"selected, a front in the packet and the site in DNS", "selected", selected, "front.example", "listed.example", false, appNone, "vpn"},
		{"selected, the site in the packet and a neighbour in DNS", "selected", selected, "listed.example", "other.example", false, appNone, "vpn"},
		{"selected, a program for the VPN", "selected", selected, "other.example", "", false, appVPN, "vpn"},
		{"smart, a direct site", "smart", smart, "listed.example", "", false, appNone, "direct"},
		{"smart, a direct site and a neighbour in DNS", "smart", smart, "listed.example", "other.example", false, appNone, "vpn"},
		{"smart, another site", "smart", smart, "other.example", "", false, appNone, "vpn"},
		{"smart, another site of the region", "smart", smart, "other.example", "", everywhere, appNone, "direct"},
		{"smart, a service kept in the VPN", "smart", smart, "www.youtube.com", "", everywhere, appNone, "vpn"},
		{"smart, a site of the bypass", "smart", smart, "bypass.example", "", false, appNone, "vpn"},
		{"smart, a direct program", "smart", smart, "other.example", "", false, appDirect, "direct"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newSiteRig(t, c.mode, c.rules)
			r.region, r.app, r.bypass = c.region, c.app, true
			if c.dns != "" {
				r.b.dns.rememberAddressAt(portsAddr, c.dns, time.Minute, time.Now())
			}
			r.want(r.socket(), c.want, quicFlight(t, c.site)...)
		})
	}
	t.Run("without the fixed bit", func(t *testing.T) {
		hello := captureClientHello(t, "listed.example")[5:]
		half := len(hello) / 2
		r := newSiteRig(t, "selected", selected)
		r.want(r.socket(), "vpn", sealInitialAs(0x83, quicV1, testDCID, 0, cryptoFrame(hello, 0, half), 1200),
			sealInitialAs(0x83, quicV1, testDCID, 1, cryptoFrame(hello, half, len(hello)), 1200))
	})
	t.Run("version 2", func(t *testing.T) {
		r := newSiteRig(t, "selected", selected)
		r.want(r.socket(), "vpn", quicFlight(t, "listed.example", quic.Version2)...)
	})
}

// After a silence that ended the flow the program goes on in the same connection.
func TestQUICGoesOnTheSameWayAfterASilence(t *testing.T) {
	listed, none := geo.Rules{VPN: sites("listed.example")}, geo.Rules{VPN: sites("third.example")}
	r := newSiteRig(t, "selected", listed)
	conn := r.socket()
	flight := quicFlight(t, "listed.example")
	r.want(conn, "vpn", flight...)
	r.silence()
	r.want(conn, "vpn", laterPacket)
	r.silence()
	r.want(conn, "vpn", flight[0]) // sent again: known by its id, and not waited for
	r.silence()
	r.want(conn, "vpn", append([]byte{0x05}, laterPacket[1:]...)) // without the fixed bit
	r.silence()
	r.b.quicReaders.Store(quicReadersMax)
	r.want(conn, "vpn", laterPacket)
	r.silence()
	// a new connection, which cannot be read now, does not take the name of the last one
	r.want(conn, "direct", quicFlight(t, "listed.example")[0])
	r.b.quicReaders.Store(0)
	r.silence()
	r.want(conn, "vpn", flight...)
	r.silence()
	other := bytes.Clone(flight[0])
	other[4] = 9 // a connection of a version that is not known
	r.want(conn, "direct", other)
	r.silence()
	r.want(conn, "direct", laterPacket)
	r.silence()
	r.want(conn, "vpn", flight...)
	r.silence()

	// the VPN connects again
	past := r.b.quic
	r.b.Close()
	r.connect(past)
	conn = r.socket()
	r.want(conn, "vpn", laterPacket)
	r.b.Close() // with the flow open
	r.connect(past)
	conn = r.socket()
	r.want(conn, "vpn", laterPacket)
	r.silence()

	// other rules
	r.rules(none)
	r.want(conn, "direct", laterPacket)
	r.silence()
	r.rules(listed)
	r.want(conn, "vpn", laterPacket)
	r.silence()

	// another connection of the same socket
	r.want(conn, "direct", quicFlight(t, "other.example")...)
	r.silence()
	r.want(conn, "direct", laterPacket)
	r.silence()

	// and one whose hello did not come whole: the name of the last connection is not its name
	r.want(conn, "vpn", quicFlight(t, "listed.example")...)
	r.silence()
	r.want(conn, "direct", quicFlight(t, "listed.example")[0])
	r.silence()
	r.want(conn, "direct", laterPacket)
}

// The VPN is between two sessions when the connection begins.
func TestQUICKeepsTheNameWhenTheWayFails(t *testing.T) {
	r := newSiteRig(t, "selected", geo.Rules{VPN: sites("listed.example")})
	r.vpn.fail.Store(true)
	conn := r.socket()
	for _, p := range quicFlight(t, "listed.example") {
		portsSend(t, conn, p)
	}
	key := quicKey{sitePort, netip.AddrPortFrom(portsAddr, 443)}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, ok := r.b.quic.get(key); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the name is not kept")
		}
	}
	for deadline := time.After(5 * time.Second); len(r.vpn.sent) == 0; time.Sleep(10 * time.Millisecond) {
		_, _ = conn.Write(laterPacket) // the first ones may meet the flow that is closing
		select {
		case <-r.direct.sent:
			t.Fatal("it went past the VPN")
		case <-deadline:
			t.Fatal("it went nowhere")
		default:
		}
	}
}

// The names DNS gave when the connection began count for it after they have run out.
func TestQUICRemembersTheNamesOfDNS(t *testing.T) {
	r := newSiteRig(t, "selected", geo.Rules{VPN: sites("listed.example")})
	conn := r.socket()
	r.b.dns.rememberAddressAt(portsAddr, "listed.example", time.Minute, time.Now())
	r.want(conn, "vpn", quicFlight(t, "front.example")...)
	r.silence()
	r.b.dns.mu.Lock()
	clear(r.b.dns.entries)
	r.b.dns.mu.Unlock()
	r.want(conn, "vpn", laterPacket)
}

// What is no start of a QUIC connection goes on at once, and what cannot be read in time is lost to nobody.
func TestQUICWithoutANameLosesNothing(t *testing.T) {
	rules := geo.Rules{VPN: sites("listed.example")}
	t.Run("not QUIC", func(t *testing.T) {
		for name, packet := range map[string][]byte{
			"WireGuard": append([]byte{1, 0, 0, 0}, make([]byte, 144)...),
			"DTLS":      append([]byte{22, 254, 253}, make([]byte, 200)...),
			"empty":     {0},
			"another version": func() []byte {
				p := bytes.Clone(quicFlight(t, "listed.example")[0])
				p[4] = 9
				return p
			}(),
			"later":                               laterPacket,
			"noise in the form of a first packet": append([]byte{0xc0, 0, 0, 0, 1, 8}, bytes.Repeat([]byte{9}, 1300)...),
		} {
			took := time.Hour
			for try := 0; try < 4 && took > quicReadWait*2/3; try++ { // a busy PC may be late once, a wait is there each time
				r := newSiteRig(t, "selected", rules)
				began := time.Now()
				r.want(r.socket(), "direct", packet)
				took = min(took, time.Since(began))
			}
			if took > quicReadWait*2/3 {
				t.Errorf("%s: held for %s", name, took)
			}
		}
	})
	early := func(i int) []byte {
		return append([]byte{0xd0, 0, 0, 0, 1, byte(i)}, bytes.Repeat([]byte{byte(i)}, 900)...)
	}
	flight := quicFlight(t, "listed.example")
	t.Run("half a hello", func(t *testing.T) {
		r := newSiteRig(t, "selected", rules)
		r.want(r.socket(), "direct", flight[0], early(1))
	})
	t.Run("early data before the hello", func(t *testing.T) {
		r := newSiteRig(t, "selected", rules)
		r.want(r.socket(), "vpn", append([][]byte{early(1), early(2)}, flight...)...)
	})
	t.Run("more than is held", func(t *testing.T) {
		r := newSiteRig(t, "selected", rules)
		var many [][]byte
		for i := range 20 {
			many = append(many, early(i))
		}
		r.want(r.socket(), "direct", append(many, flight...)...)
	})
	t.Run("too many at once", func(t *testing.T) {
		r := newSiteRig(t, "selected", rules)
		r.b.quicReaders.Store(quicReadersMax)
		r.want(r.socket(), "direct", flight...)
		if n := r.b.quicReaders.Load(); n != quicReadersMax {
			t.Fatalf("%d flows are counted", n)
		}
	})
}

// A blocked site gets a refusal for its own packets only, by the rules of that moment.
func TestQUICToABlockedSiteIsClosed(t *testing.T) {
	block := geo.Rules{VPN: sites("listed.example"), Block: sites("blocked.example")}
	for _, app := range []appVerdict{appNone, appVPN} { // a program's rule does not lift a block
		r := newSiteRig(t, "selected", block)
		r.app = app
		conn := r.socket()
		refused := func(packets ...[]byte) {
			t.Helper()
			for _, p := range packets {
				// A write that fails tells of an earlier refusal and sends nothing. The refusals reach the socket a little
				// later than r.tun.refused, so there may be more than one to hear of first.
				for _, err := conn.Write(p); err != nil; _, err = conn.Write(p) {
				}
			}
			select {
			case <-r.tun.refused:
			case <-time.After(5 * time.Second):
				t.Fatal("no refusal")
			}
		}
		flight := quicFlight(t, "blocked.example")
		refused(flight...)
		refused(flight[0]) // by its id, not read again: half a hello tells no name
		refused(laterPacket)
		if len(r.vpn.sent)+len(r.direct.sent) != 0 {
			t.Fatal("a datagram to a blocked site went out")
		}
		r.idle()

		// another program gets the port at once
		_ = conn.Close()
		conn = r.socket()
		way := map[appVerdict]string{appNone: "direct", appVPN: "vpn"}[app]
		r.want(conn, way, quicFlight(t, "other.example")...)
		r.silence()
		refused(flight...)
		r.idle()

		// the block is lifted
		r.rules(geo.Rules{VPN: sites("listed.example"), Block: sites("third.example")})
		_ = conn.Close()
		r.want(r.socket(), way, laterPacket)
	}
}

// idle waits until no flow is open, and forgets the refusals.
func (r *siteRig) idle() {
	r.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		r.b.mu.Lock()
		open := len(r.b.flows) + len(r.b.openingUDP)
		r.b.mu.Unlock()
		if open == 0 {
			time.Sleep(50 * time.Millisecond) // the last refusals are on their way to the program
			for len(r.tun.refused) > 0 {
				<-r.tun.refused
			}
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatal("a flow is still open")
		}
	}
}

func TestPortUnreachable(t *testing.T) {
	src, target := netip.MustParseAddrPort("198.18.0.1:40000"), netip.MustParseAddrPort("203.0.113.7:443")
	p := portUnreachable(src, target, 1200)
	ip := header.IPv4(p)
	icmp := header.ICMPv4(ip.Payload())
	inner := header.IPv4(icmp.Payload())
	if !ip.IsValid(len(p)) || !ip.IsChecksumValid() || ip.SourceAddress().String() != "203.0.113.7" || ip.DestinationAddress().String() != "198.18.0.1" ||
		icmp.Type() != header.ICMPv4DstUnreachable || icmp.Code() != header.ICMPv4PortUnreachable || header.ICMPv4Checksum(icmp, 0) != icmp.Checksum() ||
		inner.SourceAddress().String() != "198.18.0.1" || inner.TotalLength() != 1228 || !inner.IsChecksumValid() {
		t.Errorf("IPv4: %x", p)
	}
	if datagram := header.UDP(p[48:]); datagram.SourcePort() != 40000 || datagram.DestinationPort() != 443 || datagram.Length() != 1208 {
		t.Errorf("IPv4: %x", p)
	}
	src, target = netip.MustParseAddrPort("[fd00::1]:40000"), netip.MustParseAddrPort("[2001:db8::7]:443")
	p = portUnreachable(src, target, 1200)
	ip6 := header.IPv6(p)
	icmp6 := header.ICMPv6(ip6.Payload())
	inner6 := header.IPv6(p[48:])
	sum := header.ICMPv6Checksum(header.ICMPv6ChecksumParams{Header: icmp6, Src: ip6.SourceAddress(), Dst: ip6.DestinationAddress()})
	if !ip6.IsValid(len(p)) || ip6.SourceAddress().String() != "2001:db8::7" || ip6.DestinationAddress().String() != "fd00::1" ||
		icmp6.Type() != header.ICMPv6DstUnreachable || icmp6.Code() != header.ICMPv6PortUnreachable || sum != icmp6.Checksum() ||
		inner6.SourceAddress().String() != "fd00::1" || inner6.PayloadLength() != 1208 {
		t.Errorf("IPv6: %x", p)
	}
	if datagram := header.UDP(p[88:]); datagram.SourcePort() != 40000 || datagram.DestinationPort() != 443 || datagram.Length() != 1208 {
		t.Errorf("IPv6: %x", p)
	}
}

// A site for the VPN is closed over IPv6 when the VPN has none; a direct one goes on.
func TestQUICNameAndAVPNWithoutIPv6(t *testing.T) {
	real6 := directIPv6
	directIPv6 = func() bool { return true }
	defer func() { directIPv6 = real6 }()
	r := newSiteRig(t, "selected", geo.Rules{VPN: sites("listed.example")})
	r.b.Close() // its check of IPv6 must not speak in between
	r.b.noVPN6.Store(true)
	target := netip.MustParseAddrPort("[2606:4700::7]:443")
	for site, want := range map[string]bool{"listed.example": true, "other.example": false, "": false} {
		if got := r.b.closesQUIC(target, appNone, quicPast{name: site}); got != want {
			t.Errorf("%q: closed = %t, want %t", site, got, want)
		}
	}
	r.b.noVPN6.Store(false)
	if r.b.closesQUIC(target, appNone, quicPast{name: "listed.example"}) {
		t.Error("closed although the VPN carries IPv6")
	}
}

func TestQUICMemoryHasALimit(t *testing.T) {
	m := &quicMemory{}
	key := func(i int) quicKey { return quicKey{uint16(i), netip.MustParseAddrPort("203.0.113.7:443")} }
	for i := range quicPastMax + 10 {
		m.put(key(i), quicPast{name: "a.example"})
		if i == 0 { // the clock may stand still for all of them
			entry := m.past[key(0)]
			entry.until = entry.until.Add(-time.Second)
			m.past[key(0)] = entry
		}
	}
	if len(m.past) != quicPastMax {
		t.Fatalf("%d connections are kept", len(m.past))
	}
	if _, ok := m.get(key(quicPastMax + 9)); !ok {
		t.Fatal("the newest is not kept")
	}
	if _, ok := m.get(key(0)); ok {
		t.Fatal("the oldest is kept")
	}
	last := key(quicPastMax + 9)
	entry := m.past[last]
	entry.until = time.Now().Add(-time.Second)
	m.past[last] = entry
	if _, ok := m.get(last); ok || len(m.past) != quicPastMax-1 {
		t.Fatal("a connection is kept for ever")
	}
	for k, entry := range m.past {
		entry.until = time.Now().Add(-time.Second)
		m.past[k] = entry
	}
	m.put(last, quicPast{})
	if len(m.past) != 1 {
		t.Fatalf("%d connections are kept", len(m.past))
	}
}
