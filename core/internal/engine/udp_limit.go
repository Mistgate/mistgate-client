//go:build windows || darwin

package engine

import (
	"log/slog"
	"time"
)

// How many UDP flows there may be at once. A flow takes about 95 KB in the bridge, and 64 KB more for the reader of a
// direct, AmneziaWG or VLESS one: 1024 of them are some 160 MB. Browsers and calls need tens; a program that talks to
// thousands of addresses (a torrent) comes to the limit. DNS has places of its own, so that no such program can stop it.
var (
	udpFlowLimit = 1024 // variables for the test
	dnsFlowLimit = 512
	// A flow silent for less than this is in use, or waits for an answer: it is not closed to make room.
	udpInUse = 5 * time.Second
)

const udpFullLogEvery = 10 * time.Minute

// admitUDP takes a place for a new UDP flow and says whether there is one. At the limit the flow that has been silent the
// longest gives its place; when all are in use the new one is refused, and its program is told at once (an ICMP
// unreachable). It runs on the packet pump: it only looks at memory, and a flow is closed on a goroutine of its own.
// udpOpened gives the place back once the flow is in b.flows, or could not be opened.
func (b *gvisorBridge) admitUDP(dns bool) bool {
	limit := udpFlowLimit
	if dns {
		limit = dnsFlowLimit
	}
	b.mu.Lock()
	taken := b.openingUDP[dns]
	if taken+len(b.flows) < limit { // whatever kind they are
		b.openingUDP[dns]++
		b.mu.Unlock()
		return true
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
		if silent < 0 { // the clock was set back: nothing says it is in use
			silent = udpInUse
		}
		if silent >= udpInUse && silent > longest {
			quietest, longest = flow, silent
		}
	}
	full := taken >= limit
	admitted := !full || quietest != nil
	if admitted {
		b.openingUDP[dns]++
	}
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
		slog.Info("too many UDP flows at once: the longest silent ones are closed", "limit", limit, "dns", dns)
	}
	return admitted
}

func (b *gvisorBridge) udpOpened(dns bool) {
	b.mu.Lock()
	b.openingUDP[dns]--
	b.mu.Unlock()
}
