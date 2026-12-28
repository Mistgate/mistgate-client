//go:build windows

package engine

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/device"
	"golang.org/x/sys/windows"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// fakeWindows takes the place of what flows.now asks Windows.
type fakeWindows struct {
	rows        [2][]ownerRow // TCP, UDP
	connections []tcpConnection
	paths       map[uint32]string
	closed      bool
	reads       [2]atomic.Int32
}

func useFakeWindows(t *testing.T) *fakeWindows {
	t.Helper()
	f := &fakeWindows{paths: map[uint32]string{}}
	table, connections, path, name, closes := liveOwnerTable, liveConnections, livePathOf, liveName, firewallCloses
	t.Cleanup(func() {
		liveOwnerTable, liveConnections, livePathOf, liveName, firewallCloses = table, connections, path, name, closes
	})
	liveOwnerTable = func(udp bool) ([]ownerRow, error) {
		f.reads[tableIndex(udp)].Add(1)
		return f.rows[tableIndex(udp)], nil
	}
	liveConnections = func() ([]tcpConnection, error) { return f.connections, nil }
	livePathOf = func(pid uint32) string { return f.paths[pid] }
	liveName = func(path string) string { return "name of " + path }
	firewallCloses = func() (bool, bool) { return f.closed, true }
	return f
}

// own gives the program pid the socket of an app's connection.
func (f *fakeWindows) own(udp bool, local net.Addr, pid uint32) {
	address := netip.MustParseAddrPort(local.String())
	f.rows[tableIndex(udp)] = append(f.rows[tableIndex(udp)], ownerRow{addr: address.Addr(), port: address.Port(), pid: pid})
}

func liveRun(tunnel *realTunnel) *Real {
	return &Real{current: &realRun{tunnel: tunnel}}
}

func waitLive(t *testing.T, b *gvisorBridge, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(b.liveFlows()) != n {
		if time.Now().After(deadline) {
			t.Fatalf("%d flows open, want %d: %+v", len(b.liveFlows()), n, b.liveFlows())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func liveUDP(t *testing.T, r *portsRig, target netip.AddrPort) *gonet.UDPConn {
	t.Helper()
	conn, err := gonet.DialUDP(r.tun.stack, nil, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4(target.Addr().As4()), Port: target.Port()}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	portsSend(t, conn, []byte("x"))
	return conn
}

// onlyDirect: portsAddr goes direct, every other address through the VPN.
var onlyDirect = portsRules{shouldDirect: func(address netip.Addr, _ string, _ []string) bool { return address == portsAddr }}

// The flows of the bridge are counted by program and way; the tables are read once per question and never for a flow.
func TestLiveFlowsCountByProgramAndWay(t *testing.T) {
	system := useFakeWindows(t)
	server := newPortsServer(t, 0, "")
	rig := newPortsRig(t, portsTo(server.addr), portsTo(server.addr), onlyDirect)
	direct := rig.mustConnect(t, netip.AddrPortFrom(portsAddr, 8443))
	first := rig.mustConnect(t, netip.AddrPortFrom(portsAddr2, 8443))
	second := rig.mustConnect(t, netip.AddrPortFrom(portsAddr2, 8444))
	rig.mustConnect(t, netip.AddrPortFrom(portsAddr3, 8443)) // nobody's in the table
	udp := liveUDP(t, rig, netip.AddrPortFrom(portsAddr2, 5000))
	waitLive(t, rig.b, 5)
	if tcp, udp := system.reads[0].Load(), system.reads[1].Load(); tcp != 0 || udp != 0 {
		t.Fatalf("tables read %d and %d times before anybody asked", tcp, udp)
	}
	for _, conn := range []*gonet.TCPConn{direct, first, second} {
		system.own(false, conn.LocalAddr(), 10)
	}
	system.own(true, udp.LocalAddr(), 20)
	system.paths = map[uint32]string{10: `c:\a.exe`, 20: `c:\b.exe`}

	result := liveRun(&realTunnel{bridge: rig.b}).LiveFlows("connected")
	want := []LiveApp{
		{Path: `c:\a.exe`, Name: `name of c:\a.exe`, VPN: 2, Direct: 1},
		{Path: `c:\b.exe`, Name: `name of c:\b.exe`, VPN: 1},
		{VPN: 1},
	}
	if result.Source != "tunnel" || len(result.Apps) != len(want) {
		t.Fatalf("result = %+v", result)
	}
	for i, app := range result.Apps {
		if app != want[i] {
			t.Errorf("app %d = %+v, want %+v", i, app, want[i])
		}
	}
	if tcp, udp := system.reads[0].Load(), system.reads[1].Load(); tcp != 1 || udp != 1 {
		t.Errorf("one question read the tables %d and %d times", tcp, udp)
	}
}

// A UDP flow outlives its program's socket in the bridge by the idle time: it is not shown as somebody unknown's. With the
// table unreadable nobody can say, and it stays.
func TestLiveFlowsLeaveClosedUDPSocketsOut(t *testing.T) {
	system := useFakeWindows(t)
	flow := liveFlow{source: netip.MustParseAddrPort("10.8.0.2:50000"), udp: true, route: liveVPN}
	count := func() liveCount { c := liveCount{}; countFlows(c, []liveFlow{flow}); return c }
	system.rows[1] = []ownerRow{{addr: netip.IPv4Unspecified(), port: 50000, pid: 10}}
	system.paths = map[uint32]string{10: `c:\a.exe`}
	if c := count(); len(c) != 1 || c[`c:\a.exe`] == nil {
		t.Fatalf("open: %v", c)
	}
	system.rows[1] = nil
	if c := count(); len(c) != 0 {
		t.Fatalf("closed: %v", c)
	}
	liveOwnerTable = func(bool) ([]ownerRow, error) { return nil, windows.ERROR_ACCESS_DENIED }
	if c := count(); len(c) != 1 || c[""] == nil {
		t.Fatalf("the table is unreadable: %v", c)
	}
}

// Every way a flow ends takes its mark away.
func TestLiveFlowsEndWithTheFlow(t *testing.T) {
	target := netip.AddrPortFrom(portsAddr2, 8443)
	rig := func(t *testing.T) *portsRig {
		server := newPortsServer(t, 0, "")
		return newPortsRig(t, portsTo(server.addr), portsTo(server.addr), portsRules{shouldDirect: onlyDirect.shouldDirect})
	}
	t.Run("the application closes", func(t *testing.T) {
		r := rig(t)
		conn := r.mustConnect(t, target)
		waitLive(t, r.b, 1)
		_ = conn.Close()
		waitLive(t, r.b, 0)
	})
	t.Run("the bridge closes", func(t *testing.T) {
		r := rig(t)
		r.mustConnect(t, target)
		liveUDP(t, r, netip.AddrPortFrom(portsAddr2, 5000))
		waitLive(t, r.b, 2)
		r.b.Close()
		if flows := r.b.liveFlows(); len(flows) != 0 {
			t.Fatalf("after Close: %+v", flows)
		}
	})
	t.Run("the copy cannot start", func(t *testing.T) {
		r := rig(t)
		r.b.Close()
		local, remote := net.Pipe()
		r.b.forward(local, remote, target, liveVPN, nil)
		if flows := r.b.liveFlows(); len(flows) != 0 {
			t.Fatalf("refused: %+v", flows)
		}
	})
	t.Run("a silent UDP flow", func(t *testing.T) {
		old := udpIdleTimeout
		t.Cleanup(func() { udpIdleTimeout = old }) // after the bridge's own cleanup, which runs first
		udpIdleTimeout = 300 * time.Millisecond
		r := rig(t)
		liveUDP(t, r, netip.AddrPortFrom(portsAddr2, 5000))
		waitLive(t, r.b, 1)
		waitLive(t, r.b, 0)
	})
}

// DNS is nobody's connection to show.
func TestLiveFlowsLeaveDNSOut(t *testing.T) {
	server := newPortsServer(t, 0, "")
	rig := newPortsRig(t, portsTo(server.addr), portsTo(server.addr), onlyDirect)
	rig.mustConnect(t, netip.AddrPortFrom(portsAddr2, 53))
	liveUDP(t, rig, netip.AddrPortFrom(portsAddr2, 53))
	waitDials(t, rig.vpn, 1)
	deadline := time.Now().Add(5 * time.Second)
	for open := 0; open == 0; time.Sleep(2 * time.Millisecond) {
		rig.b.mu.Lock()
		open = len(rig.b.flows)
		rig.b.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("the DNS flow did not open")
		}
	}
	rig.mustConnect(t, netip.AddrPortFrom(portsAddr2, 8443)) // the mark that the flows before it have had their time
	waitLive(t, rig.b, 1)
	time.Sleep(100 * time.Millisecond)
	if flows := rig.b.liveFlows(); len(flows) != 1 || flows[0].udp {
		t.Fatalf("flows = %+v", flows)
	}
}

// What a program calls out to the whole network is not counted.
func TestLiveFlowsLeaveBroadcastsOut(t *testing.T) {
	b := &gvisorBridge{flows: map[*udpFlow]struct{}{}}
	for _, target := range []string{"224.0.0.251:5353", "239.255.255.250:1900", "[ff02::fb]:5353", "255.255.255.255:67", "1.1.1.1:443"} {
		b.flows[&udpFlow{target: netip.MustParseAddrPort(target), live: liveFlow{udp: true, route: target}}] = struct{}{}
	}
	if flows := b.liveFlows(); len(flows) != 1 || flows[0].route != "1.1.1.1:443" {
		t.Fatalf("flows = %+v", flows)
	}
}

// The ladder's flows are "bypass", its fallback "vpn", and with no server the VPN's side is "direct".
func TestLiveFlowsNameTheWay(t *testing.T) {
	way := func(t *testing.T, b *gvisorBridge) string {
		t.Helper()
		waitLive(t, b, 1)
		return b.liveFlows()[0].route
	}
	// hold opens a TLS flow through openTCP and keeps the application's side open.
	hold := func(t *testing.T, b *gvisorBridge) net.Conn {
		t.Helper()
		app, local := net.Pipe()
		t.Cleanup(func() { _ = app.Close() })
		go b.openTCP(local, bypassTarget, "example.com", captureClientHello(t, "example.com"), appNone, false)
		_ = app.SetReadDeadline(time.Now().Add(3 * time.Second))
		if _, err := app.Read(make([]byte, 6)); err != nil {
			t.Fatal(err)
		}
		return app
	}
	t.Run("the ladder", func(t *testing.T) {
		server := newLoopServer(t, true)
		b := bypassBridge(t, &loopOutbound{addr: server.ln.Addr().String()}, &loopOutbound{}, true)
		b.setBypass(&bypassFlows{flows: quickFlows()})
		app := hold(t, b)
		if got := way(t, b); got != "bypass" {
			t.Errorf("way = %q", got)
		}
		_ = app.Close()
		waitLive(t, b, 0)
	})
	t.Run("the fallback to the VPN", func(t *testing.T) {
		server := newLoopServer(t, true)
		b := bypassBridge(t, &loopOutbound{addr: "127.0.0.1:1"}, &loopOutbound{addr: server.ln.Addr().String()}, true)
		b.setBypass(&bypassFlows{flows: quickFlows(), fallback: true})
		app, local := net.Pipe()
		t.Cleanup(func() { _ = app.Close() })
		go b.openTCP(local, bypassTarget, "example.com", captureClientHello(t, "example.com"), appNone, false)
		if got := way(t, b); got != "vpn" {
			t.Errorf("way = %q", got)
		}
	})
	t.Run("no server", func(t *testing.T) {
		server := newPortsServer(t, 0, "")
		direct, tun := portsTo(server.addr), newAppTun(t)
		b, err := newGvisorBridge(context.Background(), tun, 1500, noTunnelOutbound{direct: direct}, direct, onlyDirect.shouldDirect, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(b.Close)
		(&portsRig{b: b, tun: tun}).mustConnect(t, netip.AddrPortFrom(portsAddr2, 8443))
		if got := way(t, b); got != "direct" {
			t.Errorf("way = %q", got)
		}
	})
}

func established(local, remote string, pid uint32) tcpConnection {
	return tcpConnection{local: netip.MustParseAddr(local), remote: netip.MustParseAddrPort(remote), pid: pid}
}

func liveConnectionsFor(f *fakeWindows) {
	self := windows.GetCurrentProcessId()
	f.paths = map[uint32]string{10: `c:\a.exe`, 20: `c:\b.exe`, self: `c:\service.exe`}
	f.connections = []tcpConnection{
		established("192.168.1.5", "93.184.215.14:443", 10),
		established("10.8.0.2", "93.184.215.14:443", 20),
		established("10.8.0.2", "[2606:4700::1]:443", 20),
		established("10.8.0.2", "192.168.1.1:443", 10),     // the local network
		established("127.0.0.1", "127.0.0.1:8080", 10),     // loopback
		established("10.8.0.2", "93.184.215.14:53", 10),    // DNS
		established("10.8.0.2", "93.184.215.14:443", self), // our own
	}
}

// Without a tunnel the connections are Windows' own, and all direct.
func TestLiveFlowsWithoutATunnel(t *testing.T) {
	system := useFakeWindows(t)
	liveConnectionsFor(system)
	r := &Real{}
	for _, state := range []string{"off", "paused", "sign_in", "error"} {
		result := r.LiveFlows(state)
		want := []LiveApp{{Path: `c:\b.exe`, Name: `name of c:\b.exe`, Direct: 2}, {Path: `c:\a.exe`, Name: `name of c:\a.exe`, Direct: 1}}
		if result.Source != "system" || len(result.Apps) != 2 || result.Apps[0] != want[0] || result.Apps[1] != want[1] {
			t.Fatalf("%s: %+v", state, result)
		}
	}
}

// Closed by the protection, also while it connects, or a tunnel that is not verified: nothing is listed.
func TestLiveFlowsNone(t *testing.T) {
	system := useFakeWindows(t)
	liveConnectionsFor(system)
	none := func(r *Real, state string) {
		t.Helper()
		if result := r.LiveFlows(state); result.Source != "none" || result.Apps == nil || len(result.Apps) != 0 {
			t.Errorf("%s: %+v", state, result)
		}
	}
	attempt := &Real{current: &realRun{tunnel: &realTunnel{}}} // no dial yet: the tunnel is not verified
	none(attempt, "connected")
	system.closed = true
	none(attempt, "connecting")
	none(attempt, "reconnecting")
	none(&Real{}, "blocked")
	none(&Real{}, "off") // whatever the state says, the rules that close are there
}

// AmneziaWG on the adapter itself: Windows' connections from the adapter's address, in "vpn".
func TestLiveFlowsNativeAmneziaWG(t *testing.T) {
	system := useFakeWindows(t)
	liveConnectionsFor(system)
	tunnel := &realTunnel{awg: new(device.Device)}
	r := liveRun(tunnel)
	// the handshake goes on, the adapter takes nothing yet
	if result := r.LiveFlows("connecting"); result.Source != "system" || len(result.Apps) != 2 {
		t.Fatalf("handshake: %+v", result)
	}
	system.closed = true
	if result := r.LiveFlows("connecting"); result.Source != "none" {
		t.Fatalf("handshake, the internet is closed: %+v", result)
	}
	tunnel.setNative([]netip.Prefix{netip.MustParsePrefix("10.8.0.2/32")})
	result := r.LiveFlows("connecting") // it is being checked: no profile in the run yet
	want := LiveApp{Path: `c:\b.exe`, Name: `name of c:\b.exe`, VPN: 2}
	if result.Source != "tunnel" || len(result.Apps) != 1 || result.Apps[0] != want {
		t.Fatalf("result = %+v", result)
	}
	if system.reads[0].Load() != 0 || system.reads[1].Load() != 0 {
		t.Error("the owner tables were read")
	}
}

func TestParseConnections(t *testing.T) {
	le := func(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
	port := func(p uint16) []byte { return []byte{byte(p >> 8), byte(p), 0, 0} }
	cat := func(parts ...[]byte) []byte {
		var out []byte
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	// IPv4: state, local address, local port, remote address, remote port, pid
	v4 := func(state uint32) []byte {
		return cat(le(state), []byte{10, 8, 0, 2}, port(50000), []byte{1, 2, 3, 4}, port(443), le(77))
	}
	got := parseConnections(nil, cat(le(3), v4(3), v4(5), v4(8)), false) // SYN_SENT, ESTABLISHED, CLOSE_WAIT
	if want := established("10.8.0.2", "1.2.3.4:443", 77); len(got) != 1 || got[0] != want {
		t.Fatalf("IPv4 = %+v", got)
	}
	// IPv6: local address, scope, port, remote address, scope, port, state, pid; here an IPv4 connection of a dual socket
	mapped := func(last byte) []byte {
		return []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 1, 2, 3, last}
	}
	row := cat(mapped(9), le(0), port(50001), mapped(4), le(0), port(8443), le(5), le(78))
	got = parseConnections(nil, cat(le(1000), row), true) // a count larger than the data is cut to it
	if want := established("1.2.3.9", "1.2.3.4:8443", 78); len(got) != 1 || got[0] != want {
		t.Fatalf("IPv6 = %+v", got)
	}
	if got := parseConnections(nil, []byte{1}, false); len(got) != 0 {
		t.Fatalf("junk = %+v", got)
	}
}

// The real tables are readable and our own loopback connection, not public, is told apart.
func TestReadConnections(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	conn, err := net.Dial("tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	connections, err := readConnections()
	if err != nil {
		t.Fatal(err)
	}
	want := tcpConnection{
		local:  netip.MustParseAddr("127.0.0.1"),
		remote: netip.MustParseAddrPort(ln.Addr().String()),
		pid:    windows.GetCurrentProcessId(),
	}
	for _, c := range connections {
		if c == want {
			return
		}
	}
	t.Fatalf("%+v is not among %d connections", want, len(connections))
}
