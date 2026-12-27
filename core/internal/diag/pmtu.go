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
	pmtuLost     = 4    // echoes of the smallest size lost in a row: nothing answers any more
	pmtuTimeout  = time.Second
	pmtuShortest = 500 * time.Millisecond // the wait once a round trip is known: a black hole is searched by waiting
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
// "fragmentation needed" (tooBig), or neither (silence). "Too big" is final. After silence the smallest size is asked:
// if that is answered, the silence was about the size (a black hole), else the line lost the echo and it is asked again.
// One lost echo can still pass for a size, so a limit found by silence is asked twice more at the end; when it passes
// after all, the search goes on above it.
// Nothing answering even at lo is errNoReply; a limit below lo reports lo.
func searchPayload(ctx context.Context, probe func(size int) (ok, tooBig bool, err error), lo, hi int) (int, error) {
	pass, tooBig, err := probe(hi)
	if err != nil {
		return 0, err
	}
	if pass {
		return hi, nil
	}
	// ask tries a size until it passes, is too big or has met so many silences that are its own
	ask := func(size, silences int) (pass, big bool, err error) {
		for lost := 0; silences > 0; {
			if err := ctx.Err(); err != nil {
				return false, false, err
			}
			if pass, big, err = probe(size); pass || big || err != nil {
				return pass, big, err
			}
			answered := false
			if size != lo {
				small, below, err := probe(lo)
				if err != nil {
					return false, false, err
				}
				answered = small || below
			}
			if answered {
				silences, lost = silences-1, 0
			} else if lost++; lost == pmtuLost {
				return false, false, errNoReply
			}
		}
		return false, false, nil
	}
	if _, big, err := ask(lo, 1); err != nil {
		return 0, err
	} else if big {
		return lo, nil
	}
	for {
		limit, silent := hi, !tooBig
		for limit-lo > 1 {
			mid := (lo + limit) / 2
			pass, big, err := ask(mid, 1)
			if err != nil {
				return 0, err
			}
			if pass {
				lo = mid
			} else {
				limit, silent = mid, !big
			}
		}
		if !silent {
			return lo, nil
		}
		pass, _, err := ask(limit, 2)
		if err != nil {
			return 0, err
		}
		if !pass {
			return lo, nil
		}
		if limit == hi {
			return hi, nil
		}
		lo = limit
	}
}

// pmtuWait is how long an echo is waited for once one has come back after rtt.
func pmtuWait(rtt time.Duration) time.Duration { return min(max(4*rtt, pmtuShortest), pmtuTimeout) }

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
