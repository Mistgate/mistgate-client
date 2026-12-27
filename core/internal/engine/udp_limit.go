//go:build windows || darwin

package engine

import (
	"log/slog"
	"net"
	"time"
)

// How many UDP flows there may be at once. A flow takes about 95 KB in the bridge, and 64 KB more for the reader of a
// direct, AmneziaWG or VLESS one: 1024 of them are some 160 MB, and the DNS ones 80 MB more. Browsers and calls need
// tens; a program that talks to thousands of addresses (a torrent) comes to the limit. DNS has places of its own, so that
// no such program can stop it.
var (
	udpFlowLimit = 1024 // variables for the test
	dnsFlowLimit = 512
	// A flow silent for less than this counts as in use: it is not closed to make room.
	udpInUse = 5 * time.Second
)

const udpFullLogEvery = 10 * time.Minute

// admitUDP says whether there is a place for a new UDP flow. At the limit the flow that has been silent the
// longest gives its place; when all are in use the new one is refused, and its program is told (an ICMP
// unreachable). It runs on the packet pump: it only looks at memory, and a flow is closed on a goroutine of its own. The
// pump is one goroutine, so the place is still there when it calls openUDP.
func (b *gvisorBridge) admitUDP(dns bool) bool {
	limit := udpFlowLimit
	if dns {
		limit = dnsFlowLimit
	}
	b.mu.Lock()
	if len(b.openingUDP)+len(b.flows) < limit { // whatever kind they are
		b.mu.Unlock()
		return true
	}
	taken := 0
	for _, kind := range b.openingUDP {
		if kind == dns {
			taken++
		}
	}
	now := time.Now()
	var quietest *udpFlow
	var longest time.Duration
	for flow := range b.flows {
		if (flow.target.Port() == 53) != dns {
			continue
		}
		taken++
		silent := now.Sub(time.Unix(0, flow.lastActivity.Load()))
		// The clock was set back: nothing says it is in use. A little less than zero is a packet that came during this look.
		if silent < -udpInUse {
			silent = udpInUse
		}
		if silent >= udpInUse && silent > longest {
			quietest, longest = flow, silent
		}
	}
	full := taken >= limit
	admitted := !full || quietest != nil
	if full && quietest != nil {
		delete(b.flows, quietest) // its place is free now, whenever its closing ends
	}
	tell := full && now.Sub(b.udpFullTold) >= udpFullLogEvery
	if tell {
		b.udpFullTold = now
	}
	b.mu.Unlock()
	if full && quietest != nil {
		b.startForward(quietest.close) // not run when the bridge is closing: that ends every flow
	}
	if tell {
		b.startForward(func() { // the log may be slow, and the pump must not wait
			slog.Info("too many UDP flows at once: the longest silent ones are closed, or new ones refused", "limit", limit, "dns", dns)
		})
	}
	return admitted
}

// openUDP takes the place of a flow let in until it is in b.flows (serveUDP) or could not be opened (openedUDP).
func (b *gvisorBridge) openUDP(local net.Conn, dns bool) {
	b.mu.Lock()
	b.openingUDP[local] = dns
	b.mu.Unlock()
}

func (b *gvisorBridge) openedUDP(local net.Conn) {
	b.mu.Lock()
	delete(b.openingUDP, local)
	b.mu.Unlock()
}
