//go:build windows

package engine

// The bypass on the extra TLS ports and the QUIC that follows TCP, driven through forwardTCP and forwardUDP with
// packets from the TUN side: an application with a network stack of its own sits behind the adapter.

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
	"github.com/mistgate/mistgate-bypass/dpi"
	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

// appTun is the adapter with the application's own network stack behind it.
type appTun struct {
	link    *channel.Endpoint
	stack   *stack.Stack
	ctx     context.Context
	cancel  context.CancelFunc
	refused chan uint16 // source ports of the UDP datagrams that came back as ICMP unreachable
}

func newAppTun(t *testing.T) *appTun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	a := &appTun{link: channel.New(1024, 1500, ""), ctx: ctx, cancel: cancel, refused: make(chan uint16, 32),
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
		})}
	if err := a.stack.CreateNIC(1, a.link); err != nil {
		t.Fatal(err)
	}
	address := tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: tcpip.AddrFrom4([4]byte{198, 18, 0, 1}).WithPrefix()}
	if err := a.stack.AddProtocolAddress(1, address, stack.AddressProperties{}); err != nil {
		t.Fatal(err)
	}
	a.stack.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}})
	t.Cleanup(func() {
		cancel()
		a.stack.Close()
		a.link.Close()
	})
	return a
}

func (a *appTun) File() *os.File           { return nil }
func (a *appTun) MTU() (int, error)        { return 1500, nil }
func (a *appTun) Name() (string, error)    { return "app", nil }
func (a *appTun) Events() <-chan tun.Event { return nil }
func (a *appTun) Close() error             { a.cancel(); return nil }
func (a *appTun) BatchSize() int           { return 1 }

func (a *appTun) Read(bufs [][]byte, sizes []int, _ int) (int, error) {
	packet := a.link.ReadContext(a.ctx)
	if packet == nil {
		return 0, os.ErrClosed
	}
	defer packet.DecRef()
	view := packet.ToView()
	defer view.Release()
	sizes[0] = copy(bufs[0], view.AsSlice())
	return 1, nil
}

func (a *appTun) Write(bufs [][]byte, _ int) (int, error) {
	for _, data := range bufs {
		if ip := header.IPv4(data); ip.IsValid(len(data)) && ip.TransportProtocol() == header.ICMPv4ProtocolNumber {
			if icmp := header.ICMPv4(ip.Payload()); icmp.Type() == header.ICMPv4DstUnreachable {
				inner := header.IPv4(icmp.Payload())
				port := header.UDP(inner[inner.HeaderLength():]).SourcePort()
				select {
				case a.refused <- port:
				default:
				}
			}
		}
		packet := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(data)})
		a.link.InjectInbound(ipv4.ProtocolNumber, packet)
		packet.DecRef()
	}
	return len(bufs), nil
}

var portsReply = []byte{0x16, 3, 3, 0, 1, 2}

// portsServer is the far end on loopback: it keeps what each connection received, may speak first, and answers the
// first bytes of every connection but the first silent ones.
type portsServer struct {
	addr   string
	mu     sync.Mutex
	silent int // connections still to be left without an answer; negative: all of them
	got    [][]byte
}

func newPortsServer(t *testing.T, silent int, greeting string) *portsServer {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &portsServer{addr: ln.Addr().String(), silent: silent}
	var conns []net.Conn
	t.Cleanup(func() {
		_ = ln.Close()
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			i := len(s.got)
			s.got = append(s.got, nil)
			conns = append(conns, conn)
			answer := s.silent == 0
			if s.silent > 0 {
				s.silent--
			}
			s.mu.Unlock()
			go func() {
				defer conn.Close()
				if greeting != "" {
					_, _ = conn.Write([]byte(greeting))
				}
				buf := make([]byte, 4096)
				for {
					n, err := conn.Read(buf)
					s.mu.Lock()
					s.got[i] = append(s.got[i], buf[:n]...)
					s.mu.Unlock()
					if n > 0 && answer && greeting == "" {
						answer = false
						_, _ = conn.Write(portsReply)
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	return s
}

// wait returns what the first connection that satisfies ok received.
func (s *portsServer) wait(t *testing.T, ok func([]byte) bool) []byte {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		for _, data := range s.got {
			if ok(data) {
				data = bytes.Clone(data)
				s.mu.Unlock()
				return data
			}
		}
		s.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("the server did not receive what was expected")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// portsOutbound dials the server its pick names for the target, and records the IPv4 dials (the bridge's own IPv6
// check of the VPN is not a flow) and the datagrams.
type portsOutbound struct {
	pick  func(netip.AddrPort) string
	dials atomic.Int32
	udp   chan netip.AddrPort
}

func portsTo(addr string) *portsOutbound {
	return &portsOutbound{pick: func(netip.AddrPort) string { return addr }, udp: make(chan netip.AddrPort, 32)}
}

func (o *portsOutbound) DialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	if !target.Addr().Is4() {
		return nil, ErrNoTunnel
	}
	o.dials.Add(1)
	var d net.Dialer
	return d.DialContext(ctx, "tcp4", o.pick(target))
}

func (o *portsOutbound) ListenUDP(context.Context) (packetFlow, error) {
	return &portsFlow{sent: o.udp, closed: make(chan struct{})}, nil
}

type portsFlow struct {
	sent   chan netip.AddrPort
	closed chan struct{}
	once   sync.Once
}

func (f *portsFlow) WriteTo(_ []byte, target netip.AddrPort) error {
	f.sent <- target
	return nil
}

func (f *portsFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	<-f.closed
	return nil, netip.AddrPort{}, net.ErrClosed
}

func (f *portsFlow) Close() error { f.once.Do(func() { close(f.closed) }); return nil }

type portsRig struct {
	b           *gvisorBridge
	tun         *appTun
	direct, vpn *portsOutbound
}

type portsRules struct {
	shouldDirect func(netip.Addr, string, []string) bool
	hasSiteRules func() bool
	names        func(string) (bool, netip.AddrPort)
	apps         *appRouter
}

func newPortsRig(t *testing.T, direct, vpn *portsOutbound, rules portsRules) *portsRig {
	t.Helper()
	if rules.shouldDirect == nil {
		rules.shouldDirect = func(netip.Addr, string, []string) bool { return true }
	}
	device := newAppTun(t)
	b, err := newGvisorBridge(context.Background(), device, 1500, vpn, direct, rules.shouldDirect, rules.hasSiteRules, nil, rules.names, rules.apps, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return &portsRig{b: b, tun: device, direct: direct, vpn: vpn}
}

func (r *portsRig) remember(address netip.Addr, name string) {
	r.b.dns.rememberAddressAt(address, name, time.Minute, time.Now())
}

// bypassOn turns the bypass on the way startBypass does: a name is handled when the set knows it and it is no exception.
func (r *portsRig) bypassOn(l *bypassFlows) {
	never := l.never
	r.b.bypassDNS.Store(&bypassDNS{always: func(name string) bool {
		_, known := bypassSet().Match(name)
		return known && (never == nil || !never(name))
	}})
	r.b.setBypass(l)
}

func (r *portsRig) connect(t *testing.T, target netip.AddrPort) (*gonet.TCPConn, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := gonet.DialContextTCP(ctx, r.tun.stack, tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4(target.Addr().As4()), Port: target.Port()}, ipv4.ProtocolNumber)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return conn, nil
}

func (r *portsRig) mustConnect(t *testing.T, target netip.AddrPort) *gonet.TCPConn {
	t.Helper()
	conn, err := r.connect(t, target)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func portsSend(t *testing.T, conn net.Conn, data []byte) {
	t.Helper()
	if _, err := conn.Write(data); err != nil {
		t.Fatal(err)
	}
}

func portsExpect(t *testing.T, conn net.Conn, want []byte) {
	t.Helper()
	got := make([]byte, len(want))
	if _, err := io.ReadFull(conn, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the application read %q (%v), want %q", got, err, want)
	}
}

// waitDials waits until the outbound has been dialed n times.
func waitDials(t *testing.T, o *portsOutbound, n int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for o.dials.Load() < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d dials, want %d", o.dials.Load(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

type sentLog struct {
	mu   sync.Mutex
	nums []int
}

func (s *sentLog) take() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.nums
	s.nums = nil
	return out
}

// portsFlows is the ladder with the real NoFallback setting (unless fallback), a memory that has a network, quick times.
func portsFlows(fallback bool, sent *sentLog) *flow.Flows {
	mem := flow.OpenMemory("", nil)
	mem.SetNetwork("test")
	return flow.New(flow.Config{
		Memory:     mem,
		NoFallback: func() bool { return !fallback },
		Timing:     flow.Timing{TMin: 150 * time.Millisecond, TMax: 150 * time.Millisecond, Budget: 900 * time.Millisecond, MaxAttempts: 2},
		OnSend: func(_ *net.TCPConn, num int, _ dpi.Plan) {
			if sent != nil {
				sent.mu.Lock()
				defer sent.mu.Unlock()
				sent.nums = append(sent.nums, num)
			}
		},
	})
}

var (
	portsAddr  = netip.MustParseAddr("93.184.215.14")
	portsAddr2 = netip.MustParseAddr("93.184.215.15")
	portsAddr3 = netip.MustParseAddr("93.184.215.16")
)

const discordName = "voice.discord.media"

func TestExtraPortWithBypassDNSName(t *testing.T) {
	target := netip.AddrPortFrom(portsAddr, 8443)
	rig := func(t *testing.T, server *portsServer) (*portsRig, *sentLog) {
		r := newPortsRig(t, portsTo(server.addr), portsTo(server.addr), portsRules{})
		r.remember(portsAddr, discordName)
		sent := &sentLog{}
		r.bypassOn(&bypassFlows{flows: portsFlows(false, sent)})
		return r, sent
	}

	t.Run("TLS goes through the ladder and opens", func(t *testing.T) {
		server := newPortsServer(t, 1, "")
		r, sent := rig(t, server)
		app := r.mustConnect(t, target)
		hello := captureClientHello(t, discordName)
		portsSend(t, app, hello)
		portsExpect(t, app, portsReply)
		if nums := sent.take(); len(nums) != 2 || nums[0] != 1 || nums[1] == 1 {
			t.Fatalf("strategies sent = %v, want the plain one and then another", nums)
		}
		portsSend(t, app, []byte("after"))
		server.wait(t, func(got []byte) bool { return bytes.HasSuffix(got, []byte("after")) })
	})

	t.Run("the server speaks first", func(t *testing.T) {
		server := newPortsServer(t, 0, "220 ready\r\n")
		r, sent := rig(t, server)
		started := time.Now()
		app := r.mustConnect(t, target)
		portsExpect(t, app, []byte("220 ready\r\n"))
		took := time.Since(started)
		t.Logf("greeting after %s", took)
		if took > 300*time.Millisecond+300*time.Millisecond { // the wait, and room for a busy machine
			t.Fatalf("the greeting took %s", took)
		}
		portsSend(t, app, []byte("EHLO"))
		if got := server.wait(t, func(got []byte) bool { return len(got) >= 4 }); string(got) != "EHLO" {
			t.Fatalf("the server got %q", got)
		}
		if nums := sent.take(); len(nums) != 0 {
			t.Fatalf("a non-TLS flow went through the ladder: %v", nums)
		}
	})

	// The application speaks first and not TLS: dialled as soon as 5 bytes are there, and not one byte lost.
	for name, pieces := range map[string][]string{
		"five bytes at once":   {"SSH-2"},
		"five bytes in pieces": {"SSH", "-2"},
		"a long start":         {"SSH-2.0-" + strings.Repeat("0123456789", 900)},
	} {
		t.Run("not TLS, "+name, func(t *testing.T) {
			server := newPortsServer(t, -1, "")
			r, sent := rig(t, server)
			app := r.mustConnect(t, target)
			var want string
			for i, piece := range pieces {
				if i > 0 {
					time.Sleep(50 * time.Millisecond)
					if r.direct.dials.Load() != 0 {
						t.Fatal("dialled before 5 bytes were there")
					}
				}
				portsSend(t, app, []byte(piece))
				want += piece
			}
			written := time.Now()
			waitDials(t, r.direct, 1)
			if took := time.Since(written); took > 250*time.Millisecond { // the wait it must not have is 300 ms
				t.Fatalf("dialled %s after the bytes were there", took)
			}
			portsSend(t, app, []byte("tail"))
			want += "tail"
			if got := server.wait(t, func(got []byte) bool { return len(got) >= len(want) }); string(got) != want {
				t.Fatalf("the server got %d bytes, want %d; start %q", len(got), len(want), got[:min(len(got), 20)])
			}
			if nums := sent.take(); len(nums) != 0 {
				t.Fatalf("a non-TLS flow went through the ladder: %v", nums)
			}
		})
	}
}

func TestExtraPortWithoutBypassDNSNameIsUntouched(t *testing.T) {
	hello := captureClientHello(t, discordName)
	for _, c := range []struct {
		name, dns string
		port      uint16
	}{
		{"no DNS name", "", 8443},
		{"a name the bypass does not handle", "example.org", 8443},
		{"a port that is not one of TLS", discordName, 8444},
	} {
		t.Run(c.name, func(t *testing.T) {
			rig := func(t *testing.T, addr string) (*portsRig, *sentLog) {
				r := newPortsRig(t, portsTo(addr), portsTo(addr), portsRules{})
				if c.dns != "" {
					r.remember(portsAddr, c.dns)
				}
				sent := &sentLog{}
				r.bypassOn(&bypassFlows{flows: portsFlows(false, sent)})
				return r, sent
			}
			target := netip.AddrPortFrom(portsAddr, c.port)

			t.Run("refused", func(t *testing.T) {
				r, _ := rig(t, "127.0.0.1:1")
				if _, err := r.connect(t, target); err == nil || !strings.Contains(err.Error(), "refused") {
					t.Fatalf("connect = %v, want a refusal", err)
				}
			})

			t.Run("dialled first, and a failure does not stop 443", func(t *testing.T) {
				silent, later := newPortsServer(t, -1, ""), newPortsServer(t, 1, "")
				r, sent := rig(t, silent.addr)
				r.direct.pick = func(to netip.AddrPort) string {
					if to.Port() == 443 {
						return later.addr
					}
					return silent.addr
				}
				app := r.mustConnect(t, target)
				if n := r.direct.dials.Load(); n != 1 {
					t.Fatalf("%d dials at the moment the application connected, want 1", n)
				}
				portsSend(t, app, hello)
				silent.wait(t, func(got []byte) bool { return bytes.Equal(got, hello) })
				time.Sleep(1100 * time.Millisecond) // past the ladder's budget, had there been a ladder
				if nums := sent.take(); len(nums) != 0 || r.direct.dials.Load() != 1 {
					t.Fatalf("strategies %v, %d dials: the flow went through the ladder", nums, r.direct.dials.Load())
				}
				other := r.mustConnect(t, netip.AddrPortFrom(portsAddr, 443))
				portsSend(t, other, hello)
				portsExpect(t, other, portsReply)
				if nums := sent.take(); len(nums) != 2 {
					t.Fatalf("on 443 the strategies sent were %v, want a whole ladder", nums)
				}
			})
		})
	}
}

// An address can carry our name and somebody else's: only a flow to ours goes to the ladder.
func TestOpenTCPLeavesOtherNamesOfASharedAddress(t *testing.T) {
	direct := &loopOutbound{addr: "127.0.0.1:1"}
	b := bypassBridge(t, direct, &loopOutbound{}, true)
	b.setBypass(&bypassFlows{flows: quickFlows()})
	b.bypassDNS.Store(&bypassDNS{always: func(name string) bool { return name == discordName }})
	b.dns.rememberAddressAt(portsAddr, discordName, time.Minute, time.Now())
	local, other := net.Pipe()
	defer local.Close()
	defer other.Close()
	if b.openTCP(local, netip.AddrPortFrom(portsAddr, 8443), "shop.example", captureClientHello(t, "shop.example"), appNone, false) || direct.dials.Load() != 0 {
		t.Fatal("the ladder took another site of the address")
	}
}

func TestExtraPortsKeepTheirRoute(t *testing.T) {
	const sni = "cdn.discordapp.com" // handled by the bypass, as discordName is
	only := func(names ...string) func(string) bool {
		return func(name string) bool { return slices.Contains(names, name) }
	}
	for _, c := range []struct {
		name       string
		vpn, block []string
		never      func(string) bool
		app        appVerdict
		data       string // TLS server name; "" sends bytes that are not TLS
		want       string
		early      bool // dialled before the application sends
	}{
		{name: "no rules", data: sni, want: "direct"},
		{name: "site rule on the DNS name, another SNI", vpn: []string{discordName}, data: sni, want: "vpn"},
		{name: "site rule on the DNS name, the same SNI", vpn: []string{discordName}, data: discordName, want: "vpn"},
		{name: "site rule on the DNS name, not TLS", vpn: []string{discordName}, want: "vpn"},
		{name: "site rule on the SNI alone", vpn: []string{sni}, data: sni, want: "direct"},
		{name: "exception by SNI", never: only(sni), data: sni, want: "direct"},
		{name: "exception by SNI, rule on the DNS name", vpn: []string{discordName}, never: only(sni), data: sni, want: "vpn"},
		{name: "exception by DNS name", never: only(discordName), data: sni, want: "direct", early: true},
		{name: "a direct program over a site rule", vpn: []string{discordName}, app: appDirect, data: sni, want: "direct", early: true},
		{name: "a program kept on the VPN", app: appVPN, data: sni, want: "vpn", early: true},
		{name: "blocked SNI", block: []string{sni}, data: sni, want: "direct"},
		{name: "blocked DNS name", block: []string{discordName}, data: sni, want: "direct"},
	} {
		for _, port := range []uint16{2053, 8443} {
			for _, on := range []bool{false, true} {
				t.Run(c.name+"/"+map[bool]string{false: "off", true: "on"}[on]+"/"+netip.AddrPortFrom(portsAddr, port).String(), func(t *testing.T) {
					store, err := geo.Open(t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					if _, _, err := store.SetRules(geo.Rules{VPN: geo.Selection{Sites: c.vpn}, Block: geo.Selection{Sites: c.block}}); err != nil {
						t.Fatal(err)
					}
					direct, vpn := newPortsServer(t, 0, ""), newPortsServer(t, 0, "")
					rules := portsRules{
						shouldDirect: func(address netip.Addr, name string, remembered []string) bool {
							return directByRulesNames(address, name, remembered, "selected", nil, store.ActiveSiteRules())
						},
						hasSiteRules: func() bool { return len(c.vpn)+len(c.block) > 0 },
						names: func(name string) (bool, netip.AddrPort) {
							return store.ActiveSiteRules().ByName("selected", name) == geo.RuleBlock, netip.AddrPort{}
						},
					}
					if c.app != appNone {
						rules.apps = &appRouter{
							owners: &fakeOwners{cached: true},
							listed: func() bool { return true },
							rule:   func(string) appVerdict { return c.app },
							blocks: func() bool { return len(c.block) > 0 },
						}
					}
					r := newPortsRig(t, portsTo(direct.addr), portsTo(vpn.addr), rules)
					r.remember(portsAddr, discordName)
					if on {
						r.bypassOn(&bypassFlows{flows: portsFlows(false, nil), never: c.never})
					} else { // the DNS side alone: the ladder's absence must be what decides
						r.b.bypassDNS.Store(&bypassDNS{always: func(name string) bool { return c.never == nil || !c.never(name) }})
					}
					app := r.mustConnect(t, netip.AddrPortFrom(portsAddr, port))
					// with the bypass off and no site rules nothing is read; nor is it for a program's flow or an exception
					if c.early || !on && len(c.vpn)+len(c.block) == 0 {
						if n := r.direct.dials.Load() + r.vpn.dials.Load(); n != 1 {
							t.Fatalf("%d dials when the application connected, want 1", n)
						}
					}
					data := []byte("SSH-2.0-test\r\n")
					if c.data != "" {
						data = captureClientHello(t, c.data)
					}
					portsSend(t, app, data)
					portsExpect(t, app, portsReply)
					route := map[[2]int32]string{{1, 0}: "direct", {0, 1}: "vpn"}[[2]int32{r.direct.dials.Load(), r.vpn.dials.Load()}]
					if route != c.want {
						t.Fatalf("route = %q (%d direct, %d vpn), want %q", route, r.direct.dials.Load(), r.vpn.dials.Load(), c.want)
					}
				})
			}
		}
	}
}

func TestWayLearnedOn443IsUsedOnExtraPort(t *testing.T) {
	server := newPortsServer(t, 1, "")
	r := newPortsRig(t, portsTo(server.addr), portsTo(server.addr), portsRules{})
	r.remember(portsAddr, discordName)
	sent := &sentLog{}
	r.bypassOn(&bypassFlows{flows: portsFlows(false, sent)})
	hello := captureClientHello(t, discordName)
	open := func(port uint16) []int {
		app := r.mustConnect(t, netip.AddrPortFrom(portsAddr, port))
		portsSend(t, app, hello)
		portsExpect(t, app, portsReply)
		return sent.take()
	}
	first := open(443)
	if len(first) != 2 || first[1] == 1 {
		t.Fatalf("on 443 the strategies sent were %v", first)
	}
	if second := open(8443); !slices.Equal(second, first[1:]) {
		t.Fatalf("on 8443 the strategies sent were %v, want %v at once", second, first[1:])
	}
}

// newCuttingServer reads the first bytes of a connection and closes it.
func newCuttingServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = conn.Read(make([]byte, 4096))
				_ = conn.Close()
			}()
		}
	}()
	return ln.Addr().String()
}

// quicRig is a run of the bypass with its state, and the QUIC refusal of the set in Russia.
type quicRig struct {
	*portsRig
	state *bypassRun
	l     *bypassFlows
}

func newQUICRig(t *testing.T, fallback bool, direct, vpn string) *quicRig {
	t.Helper()
	r := &quicRig{portsRig: newPortsRig(t, portsTo(direct), portsTo(vpn), portsRules{}), state: &bypassRun{}}
	r.state.setNetwork("mobile", false, time.Now())
	r.remember(portsAddr, "r1.googlevideo.com")
	r.remember(portsAddr2, "r2.googlevideo.com")
	r.remember(portsAddr3, "www.youtube.com")
	r.l = &bypassFlows{flows: portsFlows(fallback, nil), state: r.state, fallback: fallback,
		quicOff: func(name string) bool { return bypassSet().BlocksQUIC("ru", name) }}
	r.bypassOn(r.l)
	return r
}

// quic sends one QUIC datagram from a new socket and says whether it went out (false: ICMP unreachable came back).
func (r *quicRig) quic(t *testing.T, address netip.Addr) bool {
	t.Helper()
	conn, err := gonet.DialUDP(r.tun.stack, nil, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4(address.As4()), Port: 443}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	port := uint16(conn.LocalAddr().(*net.UDPAddr).Port)
	portsSend(t, conn, []byte("initial"))
	timeout := time.After(3 * time.Second)
	for {
		select {
		case refused := <-r.tun.refused:
			if refused == port {
				return false
			}
		case <-r.direct.udp:
			return true
		case <-timeout:
			t.Fatal("the datagram was neither refused nor sent")
		}
	}
}

func (r *quicRig) wantQUIC(t *testing.T, address netip.Addr, through bool, why string) {
	t.Helper()
	if got := r.quic(t, address); got != through {
		t.Fatalf("%s: QUIC let through = %t, want %t", why, got, through)
	}
}

// silentTCP starts a TLS flow that nobody answers; finished waits until the ladder has handed it over, by which time
// its result is recorded (the early data is held back until then).
func (r *quicRig) silentTCP(t *testing.T, address netip.Addr, port uint16, name string, server *portsServer) (finished func()) {
	t.Helper()
	app := r.mustConnect(t, netip.AddrPortFrom(address, port))
	before := r.direct.dials.Load()
	mark := []byte("EARLY " + name)
	portsSend(t, app, append(captureClientHello(t, name), mark...))
	waitDials(t, r.direct, before+1)
	return func() {
		server.wait(t, func(got []byte) bool { return bytes.HasSuffix(got, mark) })
	}
}

func (r *quicRig) openTCPFlow(t *testing.T, address netip.Addr, name string) {
	t.Helper()
	app := r.mustConnect(t, netip.AddrPortFrom(address, 443))
	portsSend(t, app, captureClientHello(t, name))
	portsExpect(t, app, portsReply)
}

func TestQUICThroughTheBridgeFollowsTCP(t *testing.T) {
	video := flow.Target{Service: "yt", Part: "video"}

	t.Run("exhausted, then opened again", func(t *testing.T) {
		silent, answering := newPortsServer(t, -1, ""), newPortsServer(t, 0, "")
		r := newQUICRig(t, false, silent.addr, silent.addr)
		r.wantQUIC(t, portsAddr, false, "nothing known")
		r.silentTCP(t, portsAddr, 443, "r1.googlevideo.com", silent)()
		r.wantQUIC(t, portsAddr, true, "TCP exhausted")
		r.wantQUIC(t, portsAddr3, false, "another part of the service")
		r.direct.pick = func(netip.AddrPort) string { return answering.addr }
		r.openTCPFlow(t, portsAddr, "r1.googlevideo.com")
		r.wantQUIC(t, portsAddr, false, "TCP opened after")
	})

	t.Run("a failure that started before a success", func(t *testing.T) {
		silent, answering := newPortsServer(t, -1, ""), newPortsServer(t, 0, "")
		r := newQUICRig(t, false, silent.addr, silent.addr)
		r.direct.pick = func(to netip.AddrPort) string {
			if to.Addr() == portsAddr2 {
				return answering.addr
			}
			return silent.addr
		}
		finished := r.silentTCP(t, portsAddr, 443, "r1.googlevideo.com", silent)
		r.openTCPFlow(t, portsAddr2, "r2.googlevideo.com")
		finished()
		r.state.mu.Lock()
		e := r.state.tcp[video]
		r.state.mu.Unlock()
		if e.failure.IsZero() || e.success.IsZero() || !e.failure.Before(e.success) {
			t.Fatalf("the flows did not overlap as meant: %+v", e)
		}
		r.wantQUIC(t, portsAddr, false, "failed first, ended last")
	})

	t.Run("a network change", func(t *testing.T) {
		silent := newPortsServer(t, -1, "")
		r := newQUICRig(t, false, silent.addr, silent.addr)
		r.silentTCP(t, portsAddr, 443, "r1.googlevideo.com", silent)()
		r.wantQUIC(t, portsAddr, true, "TCP exhausted")
		r.state.setNetwork("wifi", false, time.Now())
		r.wantQUIC(t, portsAddr, false, "another network")
		// a flow of the old network that ends on the new one says nothing about it
		finished := r.silentTCP(t, portsAddr2, 443, "r2.googlevideo.com", silent)
		r.state.setNetwork("mobile", false, time.Now())
		finished()
		r.wantQUIC(t, portsAddr2, false, "a flow of the last network")
	})

	t.Run("an address that is closed", func(t *testing.T) {
		r := newQUICRig(t, false, "127.0.0.1:1", "127.0.0.1:1")
		app := r.mustConnect(t, netip.AddrPortFrom(portsAddr, 443))
		portsSend(t, app, captureClientHello(t, "r1.googlevideo.com"))
		_, _ = app.Read(make([]byte, 1)) // closed by the bridge
		r.wantQUIC(t, portsAddr, true, "TCP refused")
	})

	// A filter that cuts the connection on the ClientHello leaves no silent connection to hand over: the ladder says
	// there is no way.
	t.Run("every attempt is cut", func(t *testing.T) {
		cut := newCuttingServer(t)
		r := newQUICRig(t, false, cut, cut)
		app := r.mustConnect(t, netip.AddrPortFrom(portsAddr, 443))
		portsSend(t, app, captureClientHello(t, "r1.googlevideo.com"))
		_, _ = app.Read(make([]byte, 1)) // closed by the bridge
		r.wantQUIC(t, portsAddr, true, "TCP cut")
	})

	t.Run("a run with a VPN to fall back to", func(t *testing.T) {
		silent, answering := newPortsServer(t, -1, ""), newPortsServer(t, 0, "")
		for name, direct := range map[string]string{"silent": silent.addr, "refused": "127.0.0.1:1"} {
			r := newQUICRig(t, true, direct, answering.addr)
			r.openTCPFlow(t, portsAddr, "r1.googlevideo.com") // through the VPN
			if r.vpn.dials.Load() != 1 || r.state.tcpClosed(video) {
				t.Fatalf("%s: %d vpn dials, part closed = %t", name, r.vpn.dials.Load(), r.state.tcpClosed(video))
			}
			// even with the part known closed
			r.state.tcpResult(r.state.tcpGeneration(), video, flow.OutExhausted, time.Now(), time.Now())
			r.wantQUIC(t, portsAddr, false, name+": there is a VPN")
		}
	})

	// Only the flows on 443 to a name whose QUIC is off speak for its part.
	t.Run("an extra port does not speak", func(t *testing.T) {
		silent := newPortsServer(t, -1, "")
		r := newQUICRig(t, false, silent.addr, silent.addr)
		r.silentTCP(t, portsAddr, 8443, "r1.googlevideo.com", silent)()
		r.wantQUIC(t, portsAddr, false, "only 8443 failed")
	})

	t.Run("a name whose QUIC is on does not speak", func(t *testing.T) {
		silent := newPortsServer(t, -1, "")
		r := newQUICRig(t, false, silent.addr, silent.addr)
		if bypassSet().BlocksQUIC("ru", "youtu.be") {
			t.Fatal("the test needs a name of yt whose QUIC is on")
		}
		r.silentTCP(t, portsAddr3, 443, "youtu.be", silent)()
		r.wantQUIC(t, portsAddr3, false, "only youtu.be failed")
	})
}
