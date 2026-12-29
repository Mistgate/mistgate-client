//go:build windows

package engine

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

type countOutbound struct {
	tcp  atomic.Int32
	udp  atomic.Int32
	flow packetFlow
}

func (o *countOutbound) DialTCP(context.Context, netip.AddrPort) (net.Conn, error) {
	o.tcp.Add(1)
	return nil, nil
}

func (o *countOutbound) ListenUDP(context.Context) (packetFlow, error) {
	o.udp.Add(1)
	return o.flow, nil
}

type countPacketFlow struct{ writes atomic.Int32 }

func (f *countPacketFlow) WriteTo([]byte, netip.AddrPort) error {
	f.writes.Add(1)
	return nil
}

func (*countPacketFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	return nil, netip.AddrPort{}, net.ErrClosed
}

func (*countPacketFlow) Close() error { return nil }

func TestBridgeSelectsExitForNewTCPAndUDPFlows(t *testing.T) {
	vpnFlow, directFlow := &countPacketFlow{}, &countPacketFlow{}
	vpn := &countOutbound{flow: vpnFlow}
	direct := &countOutbound{flow: directFlow}
	bridge := &gvisorBridge{
		vpn:    vpn,
		direct: direct,
		shouldDirect: func(netip.Addr, string, []string) bool {
			return true
		},
	}
	target := netip.MustParseAddrPort("203.0.113.7:8443")
	if _, err := bridge.dialTCP(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	flow, err := bridge.listenUDP(context.Background(), target, appNone)
	if err != nil {
		t.Fatal(err)
	}
	if err := flow.WriteTo([]byte("packet"), target); err != nil {
		t.Fatal(err)
	}
	if direct.tcp.Load() != 1 || direct.udp.Load() != 1 || directFlow.writes.Load() != 1 || vpn.tcp.Load() != 0 || vpn.udp.Load() != 0 {
		t.Fatalf("direct counts tcp=%d udp=%d writes=%d; vpn tcp=%d udp=%d", direct.tcp.Load(), direct.udp.Load(), directFlow.writes.Load(), vpn.tcp.Load(), vpn.udp.Load())
	}
}

func TestPrivateAndDNSDestinationsNeverUseDirectExit(t *testing.T) {
	vpn := &countOutbound{}
	direct := &countOutbound{}
	bridge := &gvisorBridge{vpn: vpn, direct: direct, shouldDirect: func(netip.Addr, string, []string) bool { return true }}
	addresses := []string{"10.1.2.3:443", "127.0.0.1:443", "169.254.1.2:443", "224.0.0.1:443", "203.0.113.7:53", "[::1]:443", "[fd00::1]:443", "[fe80::1]:443", "[ff02::1]:443"}
	for _, address := range addresses {
		if _, err := bridge.dialTCP(context.Background(), netip.MustParseAddrPort(address)); err != nil {
			t.Fatal(err)
		}
		if _, err := bridge.listenUDP(context.Background(), netip.MustParseAddrPort(address), appNone); err != nil {
			t.Fatal(err)
		}
	}
	if direct.tcp.Load() != 0 || direct.udp.Load() != 0 || vpn.tcp.Load() != int32(len(addresses)) || vpn.udp.Load() != int32(len(addresses)) {
		t.Fatalf("direct tcp=%d udp=%d, VPN tcp=%d udp=%d", direct.tcp.Load(), direct.udp.Load(), vpn.tcp.Load(), vpn.udp.Load())
	}
}

func TestPublicIPv6CanUseDirectExit(t *testing.T) {
	// with IPv6 beside the tunnel; without it the same flows take the VPN
	real := directIPv6
	defer func() { directIPv6 = real }()
	for _, has := range []bool{false, true} {
		directIPv6 = func() bool { return has }
		out, _ := selectOutbound(netip.MustParseAddrPort("[2001:4860:4860::8888]:443"), "", nil, func(netip.Addr, string, []string) bool { return true }, appNone, hy2Outbound{}, directOutbound{})
		if _, direct := out.(directOutbound); direct != has {
			t.Fatalf("direct IPv6 available = %v, flow direct = %v", has, direct)
		}
	}
	vpn := &countOutbound{}
	direct := &countOutbound{}
	bridge := &gvisorBridge{vpn: vpn, direct: direct, shouldDirect: func(netip.Addr, string, []string) bool { return true }}
	target := netip.MustParseAddrPort("[2001:4860:4860::8888]:443")
	if _, err := bridge.dialTCP(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.listenUDP(context.Background(), target, appNone); err != nil {
		t.Fatal(err)
	}
	if direct.tcp.Load() != 1 || direct.udp.Load() != 1 || vpn.tcp.Load() != 0 || vpn.udp.Load() != 0 {
		t.Fatalf("public IPv6 exits: direct tcp=%d udp=%d; VPN tcp=%d udp=%d", direct.tcp.Load(), direct.udp.Load(), vpn.tcp.Load(), vpn.udp.Load())
	}
}

func TestDirectOutboundUsesLocalTCPAndUDPEchoListeners(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tcpListener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer tcpListener.Close()
	go func() {
		conn, err := tcpListener.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}()
	tcpTarget := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(tcpListener.Addr().(*net.TCPAddr).Port))
	conn, err := (directOutbound{}).DialTCP(ctx, tcpTarget)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	udpListener, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udpListener.Close()
	go func() {
		buf := make([]byte, 64)
		n, source, err := udpListener.ReadFrom(buf)
		if err == nil {
			_, _ = udpListener.WriteTo(buf[:n], source)
		}
	}()
	udpAddress := udpListener.LocalAddr().(*net.UDPAddr)
	udpTarget := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(udpAddress.Port))
	flow, err := (directOutbound{}).ListenUDP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()
	if err := flow.WriteTo([]byte("echo"), udpTarget); err != nil {
		t.Fatal(err)
	}
	payload, _, err := flow.ReadFrom()
	if err != nil || string(payload) != "echo" {
		t.Fatalf("UDP echo = %q, %v", payload, err)
	}
}

// A machine with IPv6 of its own behind a VPN that carries none: only the flows that leave directly are let in, the
// rest are refused before they are accepted, so the program turns to IPv4 at once.
func TestIPv6IntoAVPNWithoutIPv6IsADeadEnd(t *testing.T) {
	real := directIPv6
	defer func() { directIPv6 = real }()
	directIPv6 = func() bool { return true }
	direct6 := netip.MustParseAddr("2001:db8::1")
	bridge := &gvisorBridge{vpn: &countOutbound{}, direct: &countOutbound{}, shouldDirect: func(address netip.Addr, _ string, _ []string) bool { return address == direct6 }}
	vpn6 := netip.MustParseAddrPort("[2001:4860:4860::8888]:443")
	if bridge.deadEnd6(vpn6, appNone) {
		t.Fatal("refused while the VPN may carry IPv6")
	}
	bridge.noVPN6.Store(true)
	for _, c := range []struct {
		target netip.AddrPort
		app    appVerdict
		want   bool
	}{
		{vpn6, appNone, true},
		{vpn6, appVPN, true},
		{vpn6, appDirect, false},
		{netip.AddrPortFrom(direct6, 443), appNone, false},
		{netip.AddrPortFrom(direct6, 443), appVPN, true},
		{netip.MustParseAddrPort("8.8.8.8:443"), appNone, false},
	} {
		if got := bridge.deadEnd6(c.target, c.app); got != c.want {
			t.Errorf("deadEnd6(%v, app %v) = %v, want %v", c.target, c.app, got, c.want)
		}
	}
}

// UDP into a VPN without IPv6 (QUIC, Discord's voice) is refused on the pump too, so it fails at once instead of
// waiting on a path that drops it; DNS, IPv4 and a VPN that carries IPv6 are left alone.
func TestUDPIntoAVPNWithoutIPv6IsRefused(t *testing.T) {
	real := directIPv6
	defer func() { directIPv6 = real }()
	direct6 := netip.MustParseAddr("2001:db8::1")
	bridge := &gvisorBridge{vpn: &countOutbound{}, direct: &countOutbound{}, shouldDirect: func(address netip.Addr, _ string, _ []string) bool { return address == direct6 }}
	quic6 := netip.MustParseAddrPort("[2606:4700::6810:84e5]:443")
	directIPv6 = func() bool { return false }
	if bridge.udpDeadEnd6(quic6, appNone, true) {
		t.Fatal("refused while the VPN may carry IPv6")
	}
	bridge.noVPN6.Store(true)
	for _, c := range []struct {
		has    bool
		target netip.AddrPort
		app    appVerdict
		ready  bool
		want   bool
	}{
		{false, quic6, appNone, true, true},
		{false, quic6, appNone, false, true},
		{false, netip.MustParseAddrPort("[2606:4700::6810:84e5]:50001"), appNone, true, true},
		{false, netip.MustParseAddrPort("[2606:4700:4700::1111]:53"), appNone, true, false},
		{false, netip.MustParseAddrPort("162.159.135.232:443"), appNone, true, false},
		{true, quic6, appNone, true, true},
		{true, quic6, appNone, false, false},
		{true, quic6, appDirect, true, false},
		{true, netip.AddrPortFrom(direct6, 443), appNone, true, false},
	} {
		directIPv6 = func() bool { return c.has }
		if got := bridge.udpDeadEnd6(c.target, c.app, c.ready); got != c.want {
			t.Errorf("udpDeadEnd6(%v, app %v, ready %v) with direct IPv6 %v = %v, want %v", c.target, c.app, c.ready, c.has, got, c.want)
		}
	}
}

// The tunnel's line in the log names the adapter, the DNS source, the MTU and IPv6 in words, never an address.
func TestAWGTunnelLine(t *testing.T) {
	dns := []netip.Addr{netip.MustParseAddr("198.51.100.53")}
	v6 := profile.Profile{AWG: &profile.AWG{Addresses: []netip.Prefix{netip.MustParsePrefix("fd66:66::2/128")}, DNS: dns}, NoIPv6: true}
	if got, want := awgTunnelLine(true, nil, v6, 1280), "awg: tunnel adapter=stack dns=profile mtu=1280 ipv6=true no_ipv6=true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	v4 := profile.Profile{AWG: &profile.AWG{Addresses: []netip.Prefix{netip.MustParsePrefix("10.8.0.2/32")}}, PanelDNS: dns}
	if got, want := awgTunnelLine(false, dns, v4, 1420), "awg: tunnel adapter=plain dns=user mtu=1420 ipv6=false no_ipv6=false"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, want := awgTunnelLine(false, nil, v4, 1420), "awg: tunnel adapter=plain dns=panel mtu=1420 ipv6=false no_ipv6=false"; got != want {
		t.Fatalf("panel DNS: %q", got)
	}
}

// An AmneziaWG path whose panel says no IPv6 leaves runs behind the forwarder, which turns IPv6 away; otherwise only
// the other reasons put it there.
func TestAWGStackForAPathWithoutIPv6(t *testing.T) {
	v4 := &profile.AWG{Addresses: []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")}}
	v6 := &profile.AWG{Addresses: []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32"), netip.MustParsePrefix("2001:db8::2/128")}}
	for _, c := range []struct {
		name      string
		forwarder bool
		p         profile.Profile
		want      bool
	}{
		{"IPv4 only, IPv6 allowed", false, profile.Profile{AWG: v4}, false},
		{"IPv4 only, no IPv6 egress", false, profile.Profile{AWG: v4, NoIPv6: true}, true},
		{"IPv6 address", false, profile.Profile{AWG: v6}, true},
		{"ad block", false, profile.Profile{AWG: v4, PanelBlockAds: true}, true},
		{"Max block", false, profile.Profile{AWG: v4, PanelBlockMax: true}, true},
		{"smart routing", true, profile.Profile{AWG: v4}, true},
	} {
		if got := awgNeedsStack(c.forwarder, c.p); got != c.want {
			t.Errorf("%s: awgNeedsStack = %v, want %v", c.name, got, c.want)
		}
	}
}
