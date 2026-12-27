package diag

import (
	"cmp"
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
	pmtuLost     = 4    // echoes of the smallest size lost in a row: nothing answers (any more)
	pmtuTimeout  = time.Second
	pmtuShortest = 500 * time.Millisecond // the least wait for an echo, see echoWait
	pmtuBudget   = 15 * time.Second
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

var (
	errNoReply  = errors.New("no reply")
	errLineLost = errors.New("the line went silent during the search")
)

// searchPayload finds the largest echo payload in [lo, hi] that passes. probe says for one size: passed (ok), got
// "fragmentation needed" (tooBig), or neither (silence). "Too big" is final. After silence the smallest size is asked:
// if that is answered, the silence was about the size (a black hole), else the line lost the echo and it is asked again.
// One lost echo can still pass for a size, so a limit found by silence is asked three times more at the end; when it
// passes after all, the search goes on above it. They go one after another: a server that answers so many echoes a second
// would else drop each of them and answer the small one that follows. The first such silence is looked at in the same way
// at once, and where it was not about the size, every size is asked twice from then on.
// Nothing answering even at lo is errNoReply; a limit below lo reports lo.
func searchPayload(ctx context.Context, probe func(size int) (ok, tooBig bool, err error), lo, hi int) (int, error) {
	echo := func(size int) (pass, big bool, err error) {
		if err := ctx.Err(); err != nil {
			return false, false, err
		}
		return probe(size)
	}
	floor := lo
	pass, tooBig, err := echo(hi)
	if err != nil {
		return 0, err
	}
	if pass {
		return hi, nil
	}
	for tries := 0; !pass; tries++ {
		if tries == pmtuLost {
			return 0, cmp.Or(ctx.Err(), errNoReply)
		}
		var big bool
		if pass, big, err = echo(floor); err != nil {
			return 0, err
		}
		if big {
			return lo, nil
		}
	}
	// ask sends a size so many times in a row. Neither pass nor big: the silence was about the size.
	ask := func(size, times int) (pass, big bool, err error) {
		for range pmtuLost {
			for range times {
				if pass, big, err = echo(size); pass || big || err != nil {
					return pass, big, err
				}
			}
			if small, below, err := echo(floor); small || below || err != nil {
				return false, false, err
			}
		}
		return false, false, cmp.Or(ctx.Err(), errLineLost)
	}
	times, judged := 1, false // judged: the first silence that seemed to be about a size has been looked at again
	for {
		limit, silent := hi, !tooBig
		for limit-lo > 1 {
			mid := (lo + limit) / 2
			pass, big, err := ask(mid, times)
			if err == nil && !pass && !big && !judged {
				judged = true
				if pass, big, err = ask(mid, 2); pass || big {
					times = 2
				}
			}
			switch {
			case err != nil:
				return 0, err
			case pass:
				lo = mid
			case big:
				limit, silent = mid, false
				hi, tooBig = mid, true // final: a new round begins below it
			default:
				limit, silent = mid, true
			}
		}
		if !silent {
			return lo, nil
		}
		pass, _, err := ask(limit, 3)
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

// echoWait is how long to wait for an echo: short once one has come back, for a black hole is searched by waiting, and
// long again after two silences in a row, for the line may have become slow.
type echoWait struct {
	known  time.Duration // 0: nothing has come back yet
	silent int
}

func (w *echoWait) now() time.Duration {
	if w.known == 0 || w.silent >= 2 {
		return pmtuTimeout
	}
	return w.known
}

func (w *echoWait) answered(rtt time.Duration) {
	w.known, w.silent = min(max(4*rtt, pmtuShortest), pmtuTimeout), 0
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
