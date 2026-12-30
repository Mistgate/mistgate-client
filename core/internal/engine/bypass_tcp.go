//go:build windows || darwin

package engine

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-client/core/internal/geo"
)

// bypassFlows is the bypass of a run: the ladder for direct TLS flows, and the QUIC it refuses. nil (the bridge's
// default) leaves every flow on the path it had before.
type bypassFlows struct {
	flows *flow.Flows
	// never: the name is an exception (the user's direct selection), and its flows are not touched.
	never func(name string) bool
	// quicOff: QUIC to the name is refused, so that the browser takes TCP, where the ladder works.
	quicOff func(name string) bool
	// state: what the run knows of TCP to a name whose QUIC is off; nil refuses that QUIC always.
	state *bypassRun
	// fallback: there is a VPN to send a flow to when the ladder finds no way; false in a run with no server.
	fallback bool
}

func (b *gvisorBridge) setBypass(l *bypassFlows) { b.bypass.Store(l) }

// openTCP takes a TLS flow the bridge has read the name of, when the bypass is on and the flow goes direct: it opens
// it through the ladder and starts the copy. false: not such a flow, and the caller dials it as before. hello is all
// that was read from the application; it holds the ClientHello first.
func (b *gvisorBridge) openTCP(local net.Conn, target netip.AddrPort, name string, sniffed []byte, app appVerdict, watching bool) bool {
	l := b.bypass.Load()
	if l == nil || app != appNone || !bypassTLSPort(target.Port()) || name == "" || l.never != nil && l.never(name) {
		return false
	}
	if target.Port() != 443 && !b.bypassHandles(name) { // an address can be shared with sites that are not ours
		return false
	}
	end := tlsHelloEnd(sniffed)
	if end == 0 {
		return false
	}
	routeName := name
	if target.Port() != 443 {
		routeName = ""
	}
	if _, route := selectOutbound(target, routeName, b.rememberedNames(target, app, routeName), b.shouldDirect, app, b.vpn, b.direct); route != geo.ViaDirect {
		return false
	}
	var gen uint64
	m, matched := bypassSet().Match(name)
	remember := matched && l.state != nil && l.quicOff != nil && target.Port() == 443 && l.quicOff(name) // only what refusesQUIC reads
	if remember {
		gen = l.state.tcpGeneration()
	}
	start := time.Now()
	result, err := l.flows.Open(b.ctx, name, sniffed[:end], func(ctx context.Context) (*net.TCPConn, error) {
		conn, err := b.direct.DialTCP(ctx, target)
		if err != nil {
			return nil, err
		}
		tcp, ok := conn.(*net.TCPConn)
		if !ok { // not a socket a strategy can be applied to
			_ = conn.Close()
			return nil, errors.ErrUnsupported
		}
		return tcp, nil
	})
	now := time.Now()
	if remember && b.ctx.Err() == nil {
		key := flow.Target{Service: m.Service.ID, Part: m.Part.ID}
		switch {
		case err == nil && result.Silent:
			l.state.tcpResult(gen, key, flow.OutExhausted, start, now)
		case err == nil:
			l.state.tcpResult(gen, key, flow.OutSelf, start, now)
		case !l.fallback && errors.Is(err, flow.ErrUnreachable):
			l.state.tcpResult(gen, key, flow.OutAddressClosed, start, now)
		case !l.fallback && errors.Is(err, flow.ErrNoWay):
			l.state.tcpResult(gen, key, flow.OutExhausted, start, now)
		}
	}
	var remote net.Conn
	var watch *flowWatch
	way := liveBypass // through the ladder, unless it gives the flow up below
	switch {
	case err == nil:
		remote = result.Conn
		if watching && result.Silent {
			watch = &flowWatch{track: b.track, route: geo.ViaDirect, name: name}
		} else if watching {
			b.track.OK(geo.ViaDirect, name, now)
		}
		if len(result.First) > 0 {
			if _, err := local.Write(result.First); err != nil {
				_ = local.Close()
				_ = remote.Close()
				return true
			}
		}
		sniffed = sniffed[end:] // the application's bytes after the ClientHello, which the ladder held back
	case l.fallback && (errors.Is(err, flow.ErrNoWay) || errors.Is(err, flow.ErrUnreachable)):
		if watching {
			b.track.Fail(geo.ViaDirect, name, now)
		}
		way = b.liveRoute(geo.ViaVPN)
		if remote, err = b.openVia(b.ctx, b.vpn, target); err != nil {
			if watching && b.ctx.Err() == nil {
				b.track.Fail(geo.ViaVPN, name, now)
			}
			_ = local.Close()
			return true
		}
		if watching {
			watch = &flowWatch{track: b.track, route: geo.ViaVPN, name: name}
		}
	default:
		if watching && b.ctx.Err() == nil {
			b.track.Fail(geo.ViaDirect, name, now)
		}
		_ = local.Close()
		return true
	}
	for len(sniffed) > 0 {
		n, err := remote.Write(sniffed)
		sniffed = sniffed[n:]
		if err != nil || n == 0 {
			_ = local.Close()
			_ = remote.Close()
			return true
		}
	}
	b.forward(local, remote, target, way, watch)
	return true
}

// refusesQUIC says whether a new UDP flow to port 443 is QUIC the bypass turns away: a name the resolver gave its
// address has its QUIC off and is no exception. It runs on the packet pump, before the program is known, so it only
// reads memory and asks neither the route nor the program: a refused flow costs no more than the browser's fallback
// to TCP, even when that TCP goes through the VPN or by a program's rule.
func (b *gvisorBridge) refusesQUIC(target netip.AddrPort) bool {
	l := b.bypass.Load()
	if l == nil || l.quicOff == nil || target.Port() != 443 {
		return false
	}
	for _, name := range b.dns.lookupNames(target.Addr()) {
		if l.quicOff(name) && (l.never == nil || !l.never(name)) {
			if l.state != nil && !l.fallback {
				if m, ok := bypassSet().Match(name); ok && l.state.tcpClosed(flow.Target{Service: m.Service.ID, Part: m.Part.ID}) {
					continue
				}
			}
			return true
		}
	}
	return false
}
