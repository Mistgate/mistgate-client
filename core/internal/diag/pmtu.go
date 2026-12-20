package diag

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// Path MTU: the largest packet that reaches the server from this machine, as the provider's network carries it (the
// probes leave through the physical interface, never the tunnel). Found by a binary search over ICMP echoes that may
// not be fragmented (DF); a router that cannot pass one answers "fragmentation needed", a black hole says nothing.
// "Connects but sites hang" is often a path that carries less than the tunnel needs.
const (
	pmtuFloor    = 548  // payload of the smallest MTU an IPv4 host must take (576)
	pmtuCeiling  = 1472 // payload of a full 1500-byte packet
	pmtuTries    = 2    // per size: a lost echo reads as a size that does not pass
	pmtuTimeout  = time.Second
	pmtuBudget   = 10 * time.Second
	ipv4Overhead = 28 // IPv4 header 20 + ICMP echo header 8
)

// PathMTU is the "path_mtu" part of a result. Verdict: ok, warn (the path carries less than the tunnel needs),
// unknown (Reason: no_server, ipv6, no_reply, timeout, error, unsupported), skipped (not run yet).
type PathMTU struct {
	Verdict string `json:"verdict"`
	MTU     int    `json:"mtu"`
	Need    int    `json:"need"`
	Reason  string `json:"reason"`
}

var errNoReply = errors.New("no reply")

// searchPayload finds the largest echo payload in [lo, hi] that passes. probe says for one size: passed (ok), got
// "fragmentation needed" (tooBig), or neither (silence). Silence is tried again, "too big" is final. A size that
// fails is taken as too big however it failed, so a black hole above some size reads as that size's limit.
// Nothing answering even at lo is errNoReply; a limit below lo reports lo.
func searchPayload(ctx context.Context, probe func(size int) (ok, tooBig bool, err error), lo, hi int) (int, error) {
	passes := func(size int) (pass, big bool, err error) {
		for try := 0; try < pmtuTries; try++ {
			if err := ctx.Err(); err != nil {
				return false, false, err
			}
			ok, tooBig, err := probe(size)
			if err != nil || ok {
				return ok, false, err
			}
			if tooBig {
				return false, true, nil
			}
		}
		return false, false, nil
	}
	if pass, _, err := passes(hi); pass || err != nil {
		if pass {
			return hi, nil
		}
		return 0, err
	}
	pass, big, err := passes(lo)
	switch {
	case err != nil:
		return 0, err
	case big:
		return lo, nil
	case !pass:
		return 0, errNoReply
	}
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		pass, _, err := passes(mid)
		if err != nil {
			return 0, err
		}
		if pass {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo, nil
}

// tunnelNeed is the path MTU the tunnel to this profile wants.
// ponytail: rough constants. AmneziaWG: the profile's MTU plus WireGuard over IPv4 (20 IP + 8 UDP + 32 header; junk
// packets and a lower MTU from the settings are not counted). Everything else: 1280, the QUIC packet of Hysteria2
// (1252 + 28) and the floor for the stream protocols, which size their own segments (the adapter's 1500 is the
// inner side of the bridge and never meets the wire). Upgrade = per-protocol overhead, the settings' MTU.
func tunnelNeed(p profile.Profile) int {
	if p.Protocol == "awg" && p.AWG != nil {
		return p.AWG.MTU + 60
	}
	return 1280
}

// checkPathMTU measures the path to the first server that answered. servers[i] belongs to profiles[i].
func checkPathMTU(ctx context.Context, servers []Server, profiles []profile.Profile) PathMTU {
	result := PathMTU{Verdict: "unknown", Reason: "no_server"}
	for i, s := range servers {
		if s.Verdict != "ok" || !s.Addr.IsValid() || i >= len(profiles) {
			continue
		}
		if !s.Addr.Is4() { // no router splits an IPv6 packet, so there is no DF to send; a different probe would be needed
			result.Reason = "ipv6"
			continue
		}
		result.Need = tunnelNeed(profiles[i])
		probe, closeProbe, err := newPMTUProbe(s.Addr, s.Iface)
		if err != nil {
			result.Reason = "unsupported"
			return result
		}
		defer closeProbe()
		budget, cancel := context.WithTimeout(ctx, pmtuBudget)
		defer cancel()
		payload, err := searchPayload(budget, probe, pmtuFloor, pmtuCeiling)
		switch {
		case errors.Is(err, errNoReply):
			result.Reason = "no_reply"
		case err != nil && ctx.Err() == nil && budget.Err() != nil:
			result.Reason = "timeout"
		case err != nil:
			result.Reason = "error"
		default:
			result.MTU = payload + ipv4Overhead
			result.Verdict, result.Reason = "ok", ""
			if result.MTU < result.Need {
				result.Verdict = "warn"
			}
		}
		return result
	}
	return result
}

func (p PathMTU) String() string {
	return fmt.Sprintf("verdict=%s mtu=%d need=%d reason=%s", p.Verdict, p.MTU, p.Need, p.Reason)
}
