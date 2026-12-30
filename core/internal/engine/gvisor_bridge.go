//go:build windows || darwin

package engine

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"github.com/mistgate/mistgate-client/core/internal/safe"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	ttclient "github.com/mistgate/mistgate-client/core/internal/trusttunnel"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

// How long a UDP flow may stay silent: two minutes, the least RFC 4787 (REQ-5) allows, since a program may count on it and
// send its keepalives no more often. The server at the other end has a time of its own. Windows sends every DNS question
// from a port of its own, so those flows are many and one question each: they go sooner.
var (
	udpIdleTimeout    = 2 * time.Minute // variables for the test
	dnsUDPIdleTimeout = 10 * time.Second
)

type gvisorBridge struct {
	tun          tun.Device
	vpn          outbound
	dialLimit    time.Duration // a test's; 0: tcpDialTimeout
	vpnRx        atomic.Uint64 // bytes that arrived from the VPN side: the link guard's sign of a live server
	vpnTx        atomic.Uint64 // bytes that went out to it: with vpnRx, the sign of a stall
	direct       outbound
	shouldDirect func(netip.Addr, string, []string) bool
	hasSiteRules func() bool
	apps         *appRouter   // nil: no program has a rule of its own
	track        *geo.Tracker // nil: flows are not watched for "doesn't open?"
	dns          *dnsMemory
	quic         *quicMemory
	quicReaders  atomic.Int32
	stack        *stack.Stack
	link         *channel.Endpoint
	ctx          context.Context
	cancel       context.CancelFunc

	// names says, for a host name, whether it is blocked and which resolver (zero: none) its DNS question is sent to
	// directly. nil: DNS questions and TLS names are left alone.
	names   func(name string) (block bool, resolver dnsTarget)
	dnsDown atomic.Int64 // unix nanoseconds until which regional resolvers are not tried, after one was silent
	// doh: the resolver for the questions that go through the VPN (the preset's DoH, or the DNS tunnel itself); nil leaves
	// them plain.
	doh dnsAsker
	// noVPN6: the VPN carries no IPv6 (an AmneziaWG server that hands out an address and routes nothing, a Hysteria2
	// server without IPv6). Asked once when the tunnel comes up. Names that go through the VPN then get no IPv6
	// addresses and IPv6 connections are refused at once, so every app uses IPv4 instead of waiting on a dead path.
	noVPN6 atomic.Bool
	// bypassDNS is set in a run with no server (nil in the VPN modes, which it leaves as they are); flows of port 53
	// read it when they start.
	bypassDNS atomic.Pointer[bypassDNS]
	// bypass is the ladder and the QUIC refusal of a run with the bypass on; nil leaves flows on their old path.
	bypass atomic.Pointer[bypassFlows]

	mu     sync.Mutex
	closed bool
	flows  map[*udpFlow]struct{}
	live   liveSet // the open TCP flows, for flows.now
	// openingUDP: flows let in and not in flows yet, and whether each is DNS (see admitUDP)
	openingUDP  map[net.Conn]bool
	udpFullTold time.Time // when the log was last told that a limit is reached
	wg          sync.WaitGroup
}

func newGvisorBridge(parent context.Context, tunDevice tun.Device, mtu int, vpn, direct outbound, shouldDirect func(netip.Addr, string, []string) bool, hasSiteRules func() bool, track *geo.Tracker, names func(string) (bool, dnsTarget), apps *appRouter, doh dnsAsker) (*gvisorBridge, error) {
	if vpn == nil {
		return nil, errors.New("VPN outbound is unavailable")
	}
	ctx, cancel := context.WithCancel(parent)
	link := channel.New(1024, uint32(mtu), "")
	st := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	fail := func() {
		cancel()
		link.Close()
		st.Close()
	}
	// RACK, gVisor's default way to find lost packets, takes most of what is on its way over this link for lost and sends it
	// again and again; when the adapter then pauses for a moment, a segment already sent 16 times ends a live connection.
	// Without RACK, SACK, also on by default, finds the losses; one at the end of an answer, or in a short one, waits for the
	// timer, 200 ms and more. See google/gvisor#16670 and tailscale/tailscale#21946.
	recovery := tcpip.TCPRecovery(0)
	if err := st.SetTransportProtocolOption(tcp.ProtocolNumber, &recovery); err != nil {
		fail()
		return nil, errors.New("turn off RACK in the gVisor stack")
	}
	if err := st.CreateNIC(1, link); err != nil {
		fail()
		return nil, errors.New("attach gVisor stack to Wintun")
	}
	if err := st.SetPromiscuousMode(1, true); err != nil {
		fail()
		return nil, errors.New("enable gVisor promiscuous mode")
	}
	if err := st.SetSpoofing(1, true); err != nil {
		fail()
		return nil, errors.New("enable gVisor address spoofing")
	}
	st.SetRouteTable([]tcpip.Route{
		{Destination: header.IPv4EmptySubnet, NIC: 1},
		{Destination: header.IPv6EmptySubnet, NIC: 1},
	})

	bridge := &gvisorBridge{
		tun:          tunDevice,
		vpn:          vpn,
		direct:       direct,
		shouldDirect: shouldDirect,
		hasSiteRules: hasSiteRules,
		apps:         apps,
		track:        track,
		names:        names,
		doh:          doh,
		dns:          &dnsMemory{entries: make(map[netip.Addr]dnsEntry)},
		quic:         pastQUIC,
		stack:        st,
		link:         link,
		ctx:          ctx,
		cancel:       cancel,
		flows:        make(map[*udpFlow]struct{}),
		openingUDP:   make(map[net.Conn]bool),
	}
	tcpForwarder := tcp.NewForwarder(st, 0, 1024, bridge.forwardTCP)
	udpForwarder := udp.NewForwarder(st, func(req *udp.ForwarderRequest) bool {
		// every UDP flow is ours but those forwardUDP refuses: an unhandled one gets an ICMP unreachable
		return bridge.forwardUDP(req)
	})
	st.SetTransportProtocolHandler(tcp.ProtocolNumber, tcpForwarder.HandlePacket)
	st.SetTransportProtocolHandler(udp.ProtocolNumber, udpForwarder.HandlePacket)

	bridge.wg.Add(2)
	go bridge.readTun()
	go bridge.writeTun()
	bridge.vpn = countedOutbound{vpn, &bridge.vpnRx, &bridge.vpnTx}
	go bridge.checkVPN6()
	return bridge, nil
}

// vpn6Probes are public IPv6 resolvers' HTTPS ports: one answer through the VPN means IPv6 works there.
var vpn6Probes = []netip.AddrPort{netip.MustParseAddrPort("[2606:4700:4700::1111]:443"), netip.MustParseAddrPort("[2001:4860:4860::8888]:443")}

func isVLESS(o outbound) bool {
	if counted, ok := o.(countedOutbound); ok {
		o = counted.outbound
	}
	_, ok := o.(vlessOutbound)
	return ok
}

func (b *gvisorBridge) checkVPN6() {
	ctx, cancel := context.WithTimeout(b.ctx, 3*time.Second)
	defer cancel()
	answers := make(chan bool, len(vpn6Probes))
	for _, target := range vpn6Probes {
		go func() { answers <- b.reaches(ctx, target) == nil }()
	}
	for range vpn6Probes {
		if <-answers {
			return
		}
	}
	if b.ctx.Err() == nil {
		b.noVPN6.Store(true)
	}
}

// reaches dials target through the VPN itself and says whether it answered. A connection made from the adapter's
// address would end in this bridge's own stack, which may accept it before anything is dialed (a flow is accepted first
// to read its name; a VLESS dial is only a request in flight), so it would say nothing about the server.
func (b *gvisorBridge) reaches(ctx context.Context, target netip.AddrPort) error {
	// The check is the service's own dial: TrustTunnel's stream cap must not hold it behind the applications.
	conn, err := b.vpn.DialTCP(ttclient.ServiceDial(ctx), target)
	if err != nil {
		return err
	}
	defer conn.Close()
	if isVLESS(b.vpn) { // a handshake that comes back proves the way
		return tls.Client(conn, &tls.Config{InsecureSkipVerify: true}).HandshakeContext(ctx)
	}
	return nil
}

// probeTargets are the tunnel check's addresses that can be dialed through the VPN: literal addresses only. A VLESS
// check is a TLS handshake, so it needs a TLS port: any other verify target is replaced by the default ones.
func (b *gvisorBridge) probeTargets(verify string) []netip.AddrPort {
	if verify != "" && isVLESS(b.vpn) {
		if target, err := netip.ParseAddrPort(verify); err != nil || target.Port() != 443 {
			verify = ""
		}
	}
	var targets []netip.AddrPort
	for _, text := range probeTargets(verify) {
		if target, err := netip.ParseAddrPort(text); err == nil {
			targets = append(targets, target)
		}
	}
	return targets
}

// probe is the tunnel check: the first of targets that answers through the VPN, each given timeout.
func (b *gvisorBridge) probe(ctx context.Context, targets []netip.AddrPort, timeout time.Duration) (time.Duration, error) {
	lastErr := errors.New("no tunnel verification target")
	for _, target := range targets {
		dialCtx, cancel := context.WithTimeout(ctx, timeout)
		started := time.Now()
		err := b.reaches(dialCtx, target)
		rtt := time.Since(started)
		cancel()
		if err == nil {
			return rtt, nil
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		lastErr = err
		// one address of the check may be out of the server's reach while the tunnel is fine: worth a line, not a failure
		slog.Info("tunnel check: an address did not answer: " + verifyReason(err))
	}
	return 0, lastErr
}

func (b *gvisorBridge) readTun() {
	defer b.wg.Done()
	const batch = 16
	buffers := make([][]byte, batch)
	sizes := make([]int, batch)
	for i := range buffers {
		buffers[i] = make([]byte, 65536)
	}
	for {
		n, err := b.tun.Read(buffers, sizes, 0)
		if err != nil {
			return
		}
		for i := 0; i < n; i++ {
			size := sizes[i]
			if size <= 0 || size > len(buffers[i]) {
				continue
			}
			data := buffers[i][:size] // MakeWithData copies it, so the read buffer is free for the next read
			packet := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(data)})
			switch data[0] >> 4 {
			case 4:
				b.link.InjectInbound(ipv4.ProtocolNumber, packet)
			case 6:
				b.link.InjectInbound(ipv6.ProtocolNumber, packet)
			}
			packet.DecRef()
		}
	}
}

func (b *gvisorBridge) writeTun() {
	defer b.wg.Done()
	for {
		packet := b.link.ReadContext(b.ctx)
		if packet == nil {
			return
		}
		view := packet.ToView()
		data := view.AsSlice()
		_, _ = b.tun.Write([][]byte{data}, 0)
		view.Release()
		packet.DecRef()
	}
}

func (b *gvisorBridge) startForward(fn func()) bool {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return false
	}
	b.wg.Add(1)
	b.mu.Unlock()
	go func() {
		defer b.wg.Done()
		defer safe.Recover("flow") // one flow, not the service
		fn()
	}()
	return true
}

func (b *gvisorBridge) forwardTCP(req *tcp.ForwarderRequest) {
	id := req.ID()
	address, ok := netip.AddrFromSlice(id.LocalAddress.AsSlice())
	if !ok {
		req.Complete(true)
		return
	}
	target := netip.AddrPortFrom(address.Unmap(), id.LocalPort)
	// No IPv6 through the VPN and none beside it: refuse before accepting, so the app turns to IPv4 at once. (Accepted
	// first, to read the name, the connection would hang on a path that carries nothing.)
	if target.Addr().Is6() && b.noVPN6.Load() && !directIPv6() {
		req.Complete(true)
		return
	}
	// This goroutine is the flow's own, so waiting here for the owner of the socket stalls nothing else.
	srcAddr, _ := netip.AddrFromSlice(id.RemoteAddress.AsSlice())
	app := b.appWait(false, netip.AddrPortFrom(srcAddr.Unmap(), id.RemotePort), target)
	// IPv6 beside the VPN, but this flow is the VPN's (a program kept on it, an address no rule sends direct): refuse
	// as above.
	if b.deadEnd6(target, app) {
		req.Complete(true)
		return
	}
	needsName, watching := b.readsName(app, target.Port())
	extraBypass := app == appNone && target.Port() != 443 && bypassTLSPort(target.Port()) && b.bypass.Load() != nil && b.bypassDNSName(target.Addr())
	needsName = needsName || extraBypass
	var remote net.Conn
	var local *gonet.TCPConn
	var sniffed []byte
	var watch *flowWatch
	var route geo.Route
	if needsName {
		var queue waiter.Queue
		endpoint, endpointErr := req.CreateEndpoint(&queue)
		if endpointErr != nil {
			req.Complete(true)
			return
		}
		req.Complete(false)
		local = gonet.NewTCPConn(&queue, endpoint)
		name := ""
		if target.Port() == 80 || target.Port() == 443 || extraBypass {
			name, sniffed = sniffTCPName(local, target.Port())
		}
		if name != "" && (target.Port() == 80 || target.Port() == 443) && b.names != nil {
			if block, _ := b.names(name); block {
				_ = local.Close()
				return
			}
		}
		watching = watching && name != ""
		if b.openTCP(local, target, name, sniffed, app, watching) {
			return
		}
		if target.Port() != 80 && target.Port() != 443 {
			name = "" // preserve routing rules for other ports
		}
		var err error
		remote, route, err = b.dialTCPName(b.ctx, target, name, app)
		if err != nil {
			// A cancelled context is the app closing, not the site failing.
			if watching && b.ctx.Err() == nil {
				b.track.Fail(route, name, time.Now())
			}
			// We cannot send a RST after accepting the local endpoint, so close it.
			_ = local.Close()
			return
		}
		for len(sniffed) > 0 {
			n, writeErr := remote.Write(sniffed)
			if n > 0 {
				sniffed = sniffed[n:]
			}
			if writeErr != nil || n == 0 {
				if watching && b.ctx.Err() == nil {
					b.track.Fail(route, name, time.Now())
				}
				_ = local.Close()
				_ = remote.Close()
				return
			}
		}
		if watching {
			watch = &flowWatch{track: b.track, route: route, name: name}
		}
	} else {
		var err error
		remote, route, err = b.dialTCPName(b.ctx, target, "", app)
		if err != nil {
			req.Complete(true)
			return
		}
	}
	if local == nil {
		var queue waiter.Queue
		endpoint, endpointErr := req.CreateEndpoint(&queue)
		if endpointErr != nil {
			_ = remote.Close()
			req.Complete(true)
			return
		}
		req.Complete(false)
		local = gonet.NewTCPConn(&queue, endpoint)
	}
	b.forward(local, remote, target, b.liveRoute(route), watch)
}

// forward copies an application's TCP flow to its end, beside the caller; for that long flows.now counts it.
func (b *gvisorBridge) forward(local, remote net.Conn, target netip.AddrPort, way string, watch *flowWatch) {
	end := func() {}
	if target.Port() != 53 {
		var source netip.AddrPort
		if address, ok := local.RemoteAddr().(*net.TCPAddr); ok {
			source = netip.AddrPortFrom(address.AddrPort().Addr().Unmap(), address.AddrPort().Port())
		}
		end = b.live.add(liveFlow{source: source, route: way})
	}
	if !b.startForward(func() {
		defer end()
		proxyTCP(b.ctx, local, remote, watch)
	}) {
		end()
		_ = local.Close()
		_ = remote.Close()
	}
}

// liveRoute is the way flows.now names for a flow given route. With no server the VPN's side goes direct too.
func (b *gvisorBridge) liveRoute(route geo.Route) string {
	vpn := b.vpn
	if counted, ok := vpn.(countedOutbound); ok {
		vpn = counted.outbound
	}
	if _, noServer := vpn.(noTunnelOutbound); noServer || route == geo.ViaDirect {
		return liveDirect
	}
	return liveVPN
}

// liveFlows are the flows open now: a copy, so that no lock is held while their programs are looked for.
func (b *gvisorBridge) liveFlows() []liveFlow {
	flows := b.live.list()
	b.mu.Lock()
	defer b.mu.Unlock()
	for flow := range b.flows {
		// what Windows calls out to the whole network is no connection
		if to := flow.target.Addr(); flow.target.Port() != 53 && !to.IsMulticast() && to != netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
			flows = append(flows, flow.live)
		}
	}
	return flows
}

func (b *gvisorBridge) bypassDNSName(addr netip.Addr) bool {
	return slices.ContainsFunc(b.dns.lookupNames(addr), b.bypassHandles)
}

// bypassHandles says whether the bypass always takes the name: a chosen service's or the person's own site.
func (b *gvisorBridge) bypassHandles(name string) bool {
	d := b.bypassDNS.Load()
	return d != nil && d.always != nil && d.always(name)
}

// readsName says whether a TCP flow is accepted first and read for its name before it is dialed, and whether the
// tracker watches it. Watching a TLS flow needs its name, so port 443 is read even without site rules. A flow decided by
// its program is not the site's doing: it is not watched, and needs a name only to be blocked by it.
func (b *gvisorBridge) readsName(app appVerdict, port uint16) (needsName, watching bool) {
	if app != appNone {
		return (port == 443 || port == 80) && b.apps.blocks(), false
	}
	watching = b.track != nil && port == 443
	// with the bypass on, a TLS flow's name decides whether the ladder takes it
	return b.hasSiteRules != nil && b.hasSiteRules() || watching || port == 443 && b.bypass.Load() != nil, watching
}

var noAnswerAfter = 10 * time.Second // a variable for the test

// flowWatch reads the answers of one TLS flow for the tracker: the first byte is a success; a close, a reset or
// 10 s of silence before it is a failure. Read runs on the one goroutine that copies remote -> local.
type flowWatch struct {
	track  *geo.Tracker
	route  geo.Route
	name   string
	remote net.Conn
	ctx    context.Context // the bridge's: once it has ended, the path is being closed and an error says nothing of the site
	// closing: the app has ended its side, or proxyTCP ends the flow, so silence or a close is not the site's failure. (A TLS
	// app has more to say until the first answer: one that ends its side before that has given up.)
	closing atomic.Bool
	started bool
	got     bool
	silent  bool // the 10 s ran out and the failure is counted
}

func (w *flowWatch) Read(p []byte) (int, error) {
	if !w.started {
		w.started = true
		_ = w.remote.SetReadDeadline(time.Now().Add(noAnswerAfter))
	}
	for {
		n, err := w.remote.Read(p)
		if w.got || err == nil && n == 0 {
			return n, err
		}
		if n > 0 {
			w.got = true
			if !w.silent {
				_ = w.remote.SetReadDeadline(time.Time{})
			}
			w.track.OK(w.route, w.name, time.Now())
			return n, err
		}
		if w.ctx.Err() != nil {
			return n, err
		}
		var timeout net.Error
		if !w.silent && errors.As(err, &timeout) && timeout.Timeout() {
			w.silent = true
			if !w.closing.Load() {
				w.track.Fail(w.route, w.name, time.Now())
			}
			_ = w.remote.SetReadDeadline(time.Time{})
			continue
		}
		// ponytail: a reset first noticed by a write (A side) is not counted, TLS clients do not write before the reply.
		if !w.silent && !w.closing.Load() {
			w.track.Fail(w.route, w.name, time.Now())
		}
		return n, err
	}
}

// How long a flow of which one direction has ended may stay quiet; variables for the test. afterApp: the server has been
// told that the app has said all, and may take a while to answer. afterEnd: everything else, where nothing much is to be
// expected. The server has closed (an app that keeps such a connection in its pool must not hold a stream of a tunnel that
// has 64 of them), or it cannot be told of the app's end (Hysteria2 and VLESS close only both ways).
var (
	quietAfterApp = time.Minute
	quietAfterEnd = 15 * time.Second
	slowWrite     = 5 * time.Minute // on top while a write waits: whoever takes the bytes is slow, or takes none at all
)

// proxyTCP copies both ways until both have ended and closes both sides. The end of one direction is passed on as a
// half-close and the other goes on: an app may close its side and then read the answer.
func proxyTCP(ctx context.Context, local, remote net.Conn, watch *flowWatch) {
	var answers io.Reader = remote
	if watch != nil {
		watch.remote, watch.ctx = remote, ctx
		answers = watch
	}
	moved := movement{start: time.Now()}
	ended := make(chan time.Duration, 2) // how long the other direction may stay quiet, 0: the flow is over
	leaving := func() {
		if watch != nil {
			watch.closing.Store(true)
		}
	}
	go func() { ended <- pumpTCP(remote, local, &moved, quietAfterApp, leaving) }()
	go func() { ended <- pumpTCP(local, answers, &moved, quietAfterEnd, func() {}) }()

	running := 2
	var quiet time.Duration
	var limit <-chan time.Time // none while both directions run
	for running > 0 {
		select {
		case quiet = <-ended:
			running--
			if quiet > 0 && running > 0 {
				limit = time.After(quiet)
				continue
			}
		case <-limit:
			if rest := quiet - moved.quiet(); rest > 0 {
				limit = time.After(min(rest, quiet))
				continue
			}
		case <-ctx.Done(): // a direction that waits for the outbound does not see that the bridge closes
		}
		break
	}
	leaving()
	_ = local.Close()
	_ = remote.Close()
	for ; running > 0; running-- {
		<-ended
	}
}

// pumpTCP copies one direction to its end, calls atEnd and passes the end on. It returns how long the other direction may
// stay quiet from now on: told when dst has taken the end, 0 after an error, when the flow is over.
func pumpTCP(dst net.Conn, src io.Reader, moved *movement, told time.Duration, atEnd func()) time.Duration {
	_, err := io.Copy(movedWriter{dst, moved}, src)
	atEnd() // first: a site may answer the end with its own at once
	if err != nil {
		return 0
	}
	// no reason to end the flow: the answer may be here already, and a dead connection shows in the read
	if half, ok := dst.(interface{ CloseWrite() error }); !ok || half.CloseWrite() != nil {
		return quietAfterEnd
	}
	return told
}

// movement is when bytes last went through a flow, either way, by the clock that nobody sets.
type movement struct {
	start   time.Time
	last    atomic.Int64
	writing atomic.Int32
}

// quiet is how long nothing has moved; the first slowWrite of a write that waits does not count.
// ponytail: a write tells nothing of its progress, and gVisor wakes it only when half its buffer is free. A reader of a few
// KB a second may still lose the end; a write in parts would not help, only an endpoint that says how much it has sent.
func (m *movement) quiet() time.Duration {
	waits := m.writing.Load() > 0 // first: a write that ends between the two has set last already
	quiet := time.Since(m.start) - time.Duration(m.last.Load())
	if waits {
		quiet -= slowWrite
	}
	return quiet
}

func (m *movement) note() { m.last.Store(int64(time.Since(m.start))) }

type movedWriter struct {
	io.Writer
	moved *movement
}

func (w movedWriter) Write(p []byte) (int, error) {
	w.moved.note() // its five minutes begin here, however long the flow was idle
	w.moved.writing.Add(1)
	n, err := w.Writer.Write(p)
	w.moved.note()
	w.moved.writing.Add(-1)
	return n, err
}

// forwardUDP says false only for a flow it refuses, which then gets an ICMP unreachable (QUIC the bypass turns away, IPv6
// with no way out, a flow over the limit).
func (b *gvisorBridge) forwardUDP(req *udp.ForwarderRequest) bool {
	id := req.ID()
	address, ok := netip.AddrFromSlice(id.LocalAddress.AsSlice())
	if !ok {
		return true
	}
	target := netip.AddrPortFrom(address.Unmap(), id.LocalPort)
	srcAddr, _ := netip.AddrFromSlice(id.RemoteAddress.AsSlice())
	src := netip.AddrPortFrom(srcAddr.Unmap(), id.RemotePort)
	// This runs on the packet pump (readTun), which must never wait: finding the owner of the socket may wait for a
	// table snapshot, and the outbound's ListenUDP may redial a dead QUIC session for seconds. So the endpoint is made
	// first (the flow's next packets queue on it instead of starting new requests) and the rest runs on the flow's goroutine.
	if b.refusesQUIC(target) {
		return false
	}
	app, ready := b.appQuick(true, src, target)
	if b.udpDeadEnd6(target, app, ready) {
		return false
	}
	dns := target.Port() == 53
	if !b.admitUDP(dns) {
		return false
	}
	var queue waiter.Queue
	endpoint, err := req.CreateEndpoint(&queue)
	if err != nil {
		return true
	}
	local := gonet.NewUDPConn(&queue, endpoint)
	b.openUDP(local, dns)
	if !b.startForward(func() {
		defer b.openedUDP(local)
		if !ready {
			app = b.appResolve(true, src)
		}
		b.runUDP(local, src, target, app)
	}) {
		b.openedUDP(local)
		_ = local.Close()
	}
	return true
}

// runUDP gives an accepted flow its outbound once the program is known.
func (b *gvisorBridge) runUDP(local net.Conn, src, target netip.AddrPort, app appVerdict) {
	var start quicStart
	if b.readsQUICName(target, app) {
		start = b.startQUIC(local, quicKey{src.Port(), target})
		if b.closesQUIC(target, app, start.quicPast) {
			b.quic.put(start.key, start.quicPast)
			_ = local.Close() // before the answer: what the program sends after it opens a new flow
			b.refuseUDP(src, target, len(start.first[len(start.first)-1]))
			return
		}
	}
	flowCtx, cancel := context.WithCancel(b.ctx)
	remote, route, err := b.listenUDPName(flowCtx, target, app, start.quicPast)
	if errors.Is(err, errDNSTNoUDP) && target.Port() == 53 && b.doh != nil {
		// The path carries no UDP, but a DNS flow needs none: its questions are answered by b.doh (see dnsPacket).
		remote, err = noUDPFlow{flowCtx}, nil
	}
	if err != nil {
		cancel()
		if start.name != "" {
			b.quic.put(start.key, start.quicPast)
		}
		_ = local.Close()
		return
	}
	b.serveUDP(local, remote, target, flowCtx, cancel, start, liveFlow{source: src, udp: true, route: b.liveRoute(route)})
}

func (b *gvisorBridge) serveUDP(local net.Conn, remote packetFlow, target netip.AddrPort, flowCtx context.Context, cancel context.CancelFunc, start quicStart, live liveFlow) {
	flow := &udpFlow{
		live:   live,
		start:  start,
		quic:   b.quic,
		local:  local,
		remote: remote,
		target: target,
		ctx:    flowCtx,
		cancel: cancel,
		dns:    b.dns,
	}
	if target.Port() == 53 {
		flow.names, flow.direct, flow.down, flow.noVPN6, flow.doh = b.names, b.direct, &b.dnsDown, b.noVPN6.Load, b.doh
		flow.bypass = b.bypassDNS.Load
	}
	flow.lastActivity.Store(time.Now().UnixNano())
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		flow.close()
		return
	}
	delete(b.openingUDP, local) // under one lock: never counted twice
	b.flows[flow] = struct{}{}
	b.mu.Unlock()
	if !b.startForward(func() {
		defer b.removeFlow(flow)
		flow.run()
	}) {
		b.removeFlow(flow)
		flow.close()
	}
}

func (b *gvisorBridge) removeFlow(flow *udpFlow) {
	b.mu.Lock()
	delete(b.flows, flow)
	b.mu.Unlock()
}

// dnsAsker answers DNS questions in place of a plain UDP packet through the VPN. ready: a question may be sent now;
// ask returns the answer or nil; rest is called after a nil (the asker may pause itself); close ends it with the bridge.
type dnsAsker interface {
	ready() bool
	ask(ctx context.Context, query []byte) []byte
	rest()
	close()
}

type udpFlow struct {
	local        net.Conn // the app's side; a *gonet.UDPConn
	remote       packetFlow
	target       netip.AddrPort
	ctx          context.Context
	cancel       context.CancelFunc
	lastActivity atomic.Int64
	dns          *dnsMemory
	once         sync.Once
	start        quicStart // the datagrams read for the site's name; empty for most flows
	quic         *quicMemory
	live         liveFlow // what flows.now counts it by

	// Set for port 53 only; names == nil leaves every packet alone.
	names  func(string) (bool, dnsTarget)
	direct outbound
	down   *atomic.Int64
	noVPN6 func() bool       // port 53 only: the VPN carries no IPv6
	doh    dnsAsker          // port 53 only; nil: questions for the VPN stay plain
	bypass func() *bypassDNS // port 53 only; read at each question: the bridge may get it after its first flows

	sendMu  sync.Mutex // the VPN flow takes one writer at a time (Hysteria2 reuses one send buffer)
	mu      sync.Mutex // guards the fields below; never held across a send
	dflow   packetFlow // the flow to the regional resolver, made at the first direct question
	dtarget netip.AddrPort
	pending map[uint16]*dnsAsk
	closed  bool
}

// dnsAsk is a question sent to a regional resolver and not yet answered.
type dnsAsk struct {
	payload []byte
	end     int // where its question section ends
	timer   *time.Timer
	own     bool // dnsTarget.own
}

var (
	dnsDirectWait  = 2 * time.Second  // silence after which the question goes through the VPN as before
	dnsDirectPause = 30 * time.Second // after one such silence, regional resolvers rest this long (a blocked one would cost every question 2 s)
)

// dnsPacket handles a DNS question on its way out and says whether it did: a blocked name is answered here, and a
// name that goes direct is sent to the regional resolver. Everything else, and every failure, returns false and the
// packet goes through the VPN.
func (f *udpFlow) dnsPacket(payload []byte) bool {
	name, end, ok := dnsQuestion(payload)
	if !ok {
		// Another kind of question (TXT, a name with "_"...) is not ours to judge, but it belongs in the DoH too.
		return len(payload) > 12 && payload[2]&0xF8 == 0 && f.askDoH(payload)
	}
	block, resolver := false, dnsTarget{}
	if f.names != nil {
		block, resolver = f.names(name)
	}
	if block {
		_, _ = f.local.Write(blockedAnswer(payload, end))
		return true
	}
	// A name the bypass works on gets no HTTPS record: without ECH and the h3 hint the browser sends the real name over
	// TCP, which is what the strategies and their memory go by.
	if bypass := f.bypassNow(); bypass != nil && payload[end-4] == 0 && payload[end-3] == dnsTypeHTTPS && bypass.always != nil && bypass.always(name) {
		_, _ = f.local.Write(noData(payload, end))
		return true
	}
	// A name that goes through a VPN without IPv6 gets no IPv6 addresses (see noVPN6).
	if !resolver.IsValid() && payload[end-4] == 0 && payload[end-3] == dnsTypeAAAA && f.noVPN6 != nil && f.noVPN6() {
		_, _ = f.local.Write(noData(payload, end))
		return true
	}
	if !resolver.IsValid() || f.direct == nil || time.Now().UnixNano() < f.down.Load() {
		return f.askDoH(payload)
	}
	// A name that goes direct on a machine without IPv6 beside the tunnel must not get IPv6 addresses: the app would
	// connect to one, the flow could not leave, and the app would not fall back to IPv4.
	if payload[end-4] == 0 && payload[end-3] == dnsTypeAAAA && !directIPv6() {
		_, _ = f.local.Write(noData(payload, end))
		return true
	}
	return f.askDirect(payload, end, resolver) || f.askDoH(payload)
}

// askDoH sends a question that goes through the VPN to the DoH resolver, when there is one and it is not resting. The
// round runs on its own goroutine (the read loop must not wait); a failure sends the same question through the VPN.
func (f *udpFlow) askDoH(payload []byte) bool {
	if f.doh == nil || !f.doh.ready() {
		return false
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				safe.Report("doh round", r)
			}
		}()
		answer := f.doh.ask(f.ctx, payload)
		if f.ctx.Err() != nil {
			return
		}
		if answer == nil {
			f.doh.rest()
			_ = f.send(payload)
			return
		}
		if f.dns != nil {
			f.dns.remember(answer)
		}
		f.lastActivity.Store(time.Now().UnixNano())
		if _, err := f.local.Write(answer); err != nil {
			f.close()
		}
	}()
	return true
}

func (f *udpFlow) askDirect(payload []byte, end int, resolver dnsTarget) bool {
	f.mu.Lock()
	flow, target, closed := f.dflow, f.dtarget, f.closed
	f.mu.Unlock()
	if closed || flow != nil && target != resolver.AddrPort {
		return false
	}
	if flow == nil {
		var err error
		if flow, err = f.direct.ListenUDP(f.ctx); err != nil {
			return false
		}
		f.mu.Lock()
		if f.closed {
			f.mu.Unlock()
			_ = flow.Close()
			return false
		}
		f.dflow, f.dtarget = flow, resolver.AddrPort
		f.mu.Unlock()
		go f.readDirect(flow, resolver.AddrPort)
	}
	id := uint16(payload[0])<<8 | uint16(payload[1])
	ask := &dnsAsk{payload: payload, end: end, own: resolver.own}
	f.mu.Lock()
	if f.pending == nil {
		f.pending = make(map[uint16]*dnsAsk)
	}
	old := f.pending[id]
	var oldTimer *time.Timer
	if old != nil {
		oldTimer = old.timer
	}
	f.pending[id] = ask
	f.mu.Unlock()
	if old != nil {
		if oldTimer != nil {
			oldTimer.Stop()
		}
		// The same id again before an answer: a repeat of the same question simply takes its place; another
		// question would leave the first with no answer from either side, so that one goes through the VPN.
		if !bytes.Equal(old.payload[2:old.end], payload[2:end]) {
			_ = f.send(old.payload)
		}
	}
	if err := flow.WriteTo(payload, resolver.AddrPort); err != nil {
		f.settle(id, ask)
		f.down.Store(time.Now().Add(dnsDirectPause).UnixNano())
		return false
	}
	timer := time.AfterFunc(dnsDirectWait, func() { f.fallback(id, ask) })
	f.mu.Lock()
	if f.pending[id] == ask {
		ask.timer = timer
		timer = nil
	}
	f.mu.Unlock()
	if timer != nil { // answered, or the flow closed, before the timer existed
		timer.Stop()
	}
	return true
}

// settle takes a question off the pending list, if it is still the one for id.
func (f *udpFlow) settle(id uint16, ask *dnsAsk) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pending[id] != ask {
		return false
	}
	delete(f.pending, id)
	if ask.timer != nil {
		ask.timer.Stop()
	}
	return true
}

// fallback asks through the VPN a question the regional resolver left unanswered.
func (f *udpFlow) fallback(id uint16, ask *dnsAsk) {
	if !f.settle(id, ask) {
		return
	}
	f.down.Store(time.Now().Add(dnsDirectPause).UnixNano())
	_ = f.send(ask.payload)
}

func (f *udpFlow) send(payload []byte) error {
	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	return f.remote.WriteTo(payload, f.target)
}

// readDirect hands the app the answers of the regional resolver. An answer counts only for a pending question: same
// id and same question section.
func (f *udpFlow) readDirect(flow packetFlow, resolver netip.AddrPort) {
	for {
		payload, source, err := flow.ReadFrom()
		if err != nil {
			return
		}
		if source != resolver || len(payload) < 2 {
			continue
		}
		id := uint16(payload[0])<<8 | uint16(payload[1])
		f.mu.Lock()
		ask := f.pending[id]
		f.mu.Unlock()
		if ask == nil || len(payload) < ask.end || !bytes.Equal(payload[12:ask.end], ask.payload[12:ask.end]) || !f.settle(id, ask) {
			continue
		}
		// The network's own resolver may block a name or not know it: the VPN is asked at once.
		if ask.own && gradeAnswer(payload) != dnsGood {
			if !f.askDoH(ask.payload) {
				_ = f.send(ask.payload)
			}
			continue
		}
		// With no server the provider's resolver is the one that blocks: a stub address is no answer, and the question
		// goes to the chain at once (no wait, and the resolver does not rest: the next name may be fine).
		if f.bypassNow() != nil && stubAnswer(payload) {
			_ = f.send(ask.payload)
			continue
		}
		if f.dns != nil {
			f.dns.remember(payload)
		}
		f.lastActivity.Store(time.Now().UnixNano())
		if _, err := f.local.Write(payload); err != nil {
			f.close()
			return
		}
	}
}

func (f *udpFlow) run() {
	defer f.close()
	done := make(chan struct{}, 2)
	// a panic in either half (the DNS reader takes what any program sent) ends this flow only
	failed := func(r any) {
		if r != nil {
			safe.Report("udp flow", r)
			done <- struct{}{}
		}
	}
	go func() {
		defer func() { failed(recover()) }()
		for _, payload := range f.start.first { // as they came, before all that follows
			if err := f.send(payload); err != nil {
				done <- struct{}{}
				return
			}
		}
		f.start.first = nil
		buf := f.start.buf
		if buf == nil {
			buf = make([]byte, 65535)
		}
		for {
			// No deadline: closing local (the idle timer, the context, the other side) wakes this read with an error.
			n, err := f.local.Read(buf)
			if err != nil {
				done <- struct{}{}
				return
			}
			f.lastActivity.Store(time.Now().UnixNano())
			payload := append([]byte(nil), buf[:n]...)
			if (f.names != nil || f.noVPN6 != nil || f.doh != nil) && f.dnsPacket(payload) {
				continue
			}
			if err := f.send(payload); err != nil {
				done <- struct{}{}
				return
			}
		}
	}()
	go func() {
		defer func() { failed(recover()) }()
		for {
			payload, source, err := f.remote.ReadFrom()
			if err != nil {
				done <- struct{}{}
				return
			}
			if source != f.target {
				continue
			}
			if f.target.Port() == 53 && f.dns != nil {
				f.dns.remember(payload)
			}
			f.lastActivity.Store(time.Now().UnixNano())
			if _, err := f.local.Write(payload); err != nil {
				done <- struct{}{}
				return
			}
		}
	}()

	// One timer, moved to what is left of the idle time each time it fires: a flow that is silent wakes no one twice.
	idleTimeout := udpIdleTimeout
	if f.target.Port() == 53 {
		idleTimeout = dnsUDPIdleTimeout
	}
	idle := time.NewTimer(idleTimeout)
	defer idle.Stop()
	idleC := idle.C
	ctxDone := f.ctx.Done()
	completed := 0
	for completed < 2 {
		select {
		case <-done:
			completed++
			f.close()
			ctxDone, idleC = nil, nil
		case <-ctxDone:
			f.close()
			ctxDone, idleC = nil, nil
		case <-idleC:
			if rest := idleTimeout - time.Since(time.Unix(0, f.lastActivity.Load())); rest > 0 {
				idle.Reset(rest)
			} else {
				f.close()
				ctxDone, idleC = nil, nil
			}
		}
	}
}

func (f *udpFlow) close() {
	f.once.Do(func() {
		if f.start.name != "" { // before the endpoint goes: the next packet opens a new flow
			f.quic.put(f.start.key, f.start.quicPast)
		}
		f.cancel()
		f.mu.Lock()
		f.closed = true
		dflow := f.dflow
		for _, ask := range f.pending {
			if ask.timer != nil {
				ask.timer.Stop()
			}
		}
		clear(f.pending)
		f.mu.Unlock()
		_ = f.remote.Close()
		if dflow != nil {
			_ = dflow.Close()
		}
		_ = f.local.Close()
	})
}

func (b *gvisorBridge) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	flows := make([]*udpFlow, 0, len(b.flows))
	for flow := range b.flows {
		flows = append(flows, flow)
	}
	b.mu.Unlock()

	b.cancel()
	if b.doh != nil {
		b.doh.close()
	}
	for _, flow := range flows {
		flow.close()
	}
	b.link.Close()
	b.stack.Close()
	_ = b.tun.Close()
	b.wg.Wait()
}

// deadEnd6 says whether an IPv6 flow would go into a VPN that carries no IPv6, judged before the flow is accepted: by
// its program, its address and the names remembered for it.
// ponytail: a site rule known only by the name inside the flow is not seen here, so such a site loses its direct IPv6
// and goes direct over IPv4; read the name first if that ever matters. UDP asks udpDeadEnd6.
func (b *gvisorBridge) deadEnd6(target netip.AddrPort, app appVerdict) bool {
	if !target.Addr().Is6() || !b.noVPN6.Load() {
		return false
	}
	_, route := selectOutbound(target, "", b.rememberedNames(target, app, ""), b.shouldDirect, app, b.vpn, b.direct)
	return route == geo.ViaVPN
}

// udpDeadEnd6 is deadEnd6 for a UDP flow, asked on the packet pump: refused there, the flow gets an ICMPv6 unreachable,
// so QUIC and voice turn to IPv4 at once instead of sending into a VPN that carries no IPv6 until they time out. With
// no IPv6 beside the VPN every such flow is refused; with it, only one whose program is already known (a flow still
// waiting for its owner may be a program the rules send direct). DNS is the bridge's own and is left alone.
func (b *gvisorBridge) udpDeadEnd6(target netip.AddrPort, app appVerdict, ready bool) bool {
	if target.Port() == 53 || !target.Addr().Is6() || !b.noVPN6.Load() {
		return false
	}
	return !directIPv6() || ready && b.deadEnd6(target, app)
}

// rememberedNames are the names the resolver gave this address: what the rules have when a flow shows no name.
func (b *gvisorBridge) rememberedNames(target netip.AddrPort, app appVerdict, name string) []string {
	if app == appNone && name == "" && b.hasSiteRules != nil && b.hasSiteRules() && b.dns != nil {
		return b.dns.lookupNames(target.Addr())
	}
	return nil
}

func (b *gvisorBridge) dialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	conn, _, err := b.dialTCPName(ctx, target, "", appNone)
	return conn, err
}

// tcpDialTimeout bounds the opening of a program's connection. Windows gives up on its own after 21 seconds, while a tunnel
// may go on for two minutes (AmneziaWG) or as long as its session lives. Where no name is read, a connection that waits
// holds one of the stack's 1024 places for new ones: a program that tries many dead addresses would stop everybody's.
const tcpDialTimeout = 30 * time.Second

func (b *gvisorBridge) openVia(ctx context.Context, out outbound, target netip.AddrPort) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(b.dialLimit, tcpDialTimeout))
	defer cancel()
	return out.DialTCP(ctx, target)
}

// dialTCPName also says which route the flow was given, even when the dial fails.
func (b *gvisorBridge) dialTCPName(ctx context.Context, target netip.AddrPort, name string, app appVerdict) (net.Conn, geo.Route, error) {
	out, route := selectOutbound(target, name, b.rememberedNames(target, app, name), b.shouldDirect, app, b.vpn, b.direct)
	conn, err := b.openVia(ctx, out, target)
	return conn, route, err
}

func (b *gvisorBridge) listenUDP(ctx context.Context, target netip.AddrPort, app appVerdict) (packetFlow, error) {
	flow, _, err := b.listenUDPName(ctx, target, app, quicPast{})
	return flow, err
}

// listenUDPName is listenUDP with what the flow's first packets told; it also says which route the flow was given.
func (b *gvisorBridge) listenUDPName(ctx context.Context, target netip.AddrPort, app appVerdict, known quicPast) (packetFlow, geo.Route, error) {
	out, route := b.routeUDP(target, app, known)
	flow, err := out.ListenUDP(ctx)
	return flow, route, err
}

func (b *gvisorBridge) routeUDP(target netip.AddrPort, app appVerdict, known quicPast) (outbound, geo.Route) {
	var remembered []string
	if app == appNone && target.Port() != 53 && b.hasSiteRules != nil && b.hasSiteRules() && b.dns != nil {
		remembered = append(b.dns.lookupNames(target.Addr()), known.remembered...)
	}
	shouldDirect := b.shouldDirect
	if known.name != "" && shouldDirect != nil {
		shouldDirect = b.directQUIC
	}
	return selectOutbound(target, known.name, remembered, shouldDirect, app, b.vpn, b.direct)
}

// selectOutbound: the program's verdict replaces the site and address rules in its own direction. The DNS port, the
// addresses that cannot go direct and IPv6 without a direct path stay as they are (block works before this, by name).
func selectOutbound(target netip.AddrPort, name string, remembered []string, shouldDirect func(netip.Addr, string, []string) bool, app appVerdict, vpn, direct outbound) (outbound, geo.Route) {
	address := target.Addr()
	if app == appVPN {
		return vpn, geo.ViaVPN
	}
	// Keep the adapter's configured DNS resolver on the VPN.
	if direct != nil && target.Port() != 53 && directAddressAllowed(address) && (app == appDirect || shouldDirect != nil && shouldDirect(address, name, remembered)) && (address.Is4() || directIPv6()) {
		return direct, geo.ViaDirect
	}
	return vpn, geo.ViaVPN
}

// countedOutbound counts what arrives through the VPN (and, in tx, what goes out; nil: not counted). The adapter's own
// counter will not do here: in the forwarder modes it also counts the answers of direct flows, and a busy machine would
// hide a dead server for ever.
type countedOutbound struct {
	outbound
	rx, tx *atomic.Uint64
}

func (o countedOutbound) DialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	conn, err := o.outbound.DialTCP(ctx, target)
	if err != nil {
		return nil, err
	}
	return countedConn{conn, o.rx, o.tx}, nil
}

func (o countedOutbound) ListenUDP(ctx context.Context) (packetFlow, error) {
	flow, err := o.outbound.ListenUDP(ctx)
	if err != nil {
		return nil, err
	}
	return countedFlow{flow, o.rx, o.tx}, nil
}

type countedConn struct {
	net.Conn
	rx, tx *atomic.Uint64
}

func (c countedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if c.tx != nil {
		c.tx.Add(uint64(n))
	}
	return n, err
}

func (c countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.rx.Add(uint64(n))
	return n, err
}

// CloseWrite is the half-close of a connection that has one.
func (c countedConn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return errors.ErrUnsupported
}

type countedFlow struct {
	packetFlow
	rx, tx *atomic.Uint64
}

func (f countedFlow) WriteTo(payload []byte, to netip.AddrPort) error {
	err := f.packetFlow.WriteTo(payload, to)
	if err == nil && f.tx != nil {
		f.tx.Add(uint64(len(payload)))
	}
	return err
}

func (f countedFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	payload, source, err := f.packetFlow.ReadFrom()
	f.rx.Add(uint64(len(payload)))
	return payload, source, err
}

// hasGlobalIPv6 says whether the interface has an address that IPv6 on the Internet can use.
func hasGlobalIPv6(index uint32) bool {
	iface, err := net.InterfaceByIndex(int(index))
	if err != nil {
		return false
	}
	addrs, _ := iface.Addrs()
	return slices.ContainsFunc(addrs, func(a net.Addr) bool {
		prefix, err := netip.ParsePrefix(a.String())
		return err == nil && globalIPv6(prefix.Addr())
	})
}

var tunnelingIPv6 = []netip.Prefix{netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16")} // Teredo, 6to4

func globalIPv6(a netip.Addr) bool {
	return a.Is6() && !a.Is4In6() && a.IsGlobalUnicast() && !a.IsPrivate() && !slices.ContainsFunc(tunnelingIPv6, func(p netip.Prefix) bool { return p.Contains(a) })
}

// HasIPv6 says whether this machine reaches IPv6 outside any tunnel.
func HasIPv6() bool { return directIPv6() }

func (f *udpFlow) bypassNow() *bypassDNS {
	if f.bypass == nil {
		return nil
	}
	return f.bypass()
}
