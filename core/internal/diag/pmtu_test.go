package diag

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// fakePath fakes a network: sizes up to limit pass; above it a router says "too big" or, with silent, nothing.
func fakePath(limit int, silent bool) func(int) (bool, bool, error) {
	return func(size int) (bool, bool, error) {
		if size <= limit {
			return true, false, nil
		}
		return false, !silent, nil
	}
}

func TestSearchPayload(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name  string
		probe func(int) (bool, bool, error)
		want  int
		err   error
	}{
		{"full size", fakePath(1472, false), 1472, nil},
		{"pppoe", fakePath(1464, false), 1464, nil},
		{"tunnel in tunnel, router answers", fakePath(1380, false), 1380, nil},
		{"black hole above the limit", fakePath(1301, true), 1301, nil},
		{"limit at the floor", fakePath(pmtuFloor, false), pmtuFloor, nil},
		{"limit one under the ceiling", fakePath(1471, false), 1471, nil},
		{"below the floor: too big everywhere", fakePath(0, false), pmtuFloor, nil},
		{"no answer at all", fakePath(0, true), 0, errNoReply},
		{"probe fails", func(int) (bool, bool, error) { return false, false, boom }, 0, boom},
	}
	for _, tt := range tests {
		got, err := searchPayload(context.Background(), tt.probe, pmtuFloor, pmtuCeiling)
		if got != tt.want || !errors.Is(err, tt.err) {
			t.Errorf("%s: got %d, %v; want %d, %v", tt.name, got, err, tt.want, tt.err)
		}
	}
}

// lossyPath is a path that loses a part of the echoes and answers after rtt. An echo that is not answered costs the wait
// for it, by a clock of its own, and the search is over when the budget is.
type lossyPath struct {
	limit  int
	silent bool // nothing says "too big"
	loss   float64
	random *rand.Rand
	spent  time.Duration
	wait   time.Duration
}

func (p *lossyPath) probe(size int) (bool, bool, error) {
	if p.spent >= pmtuBudget {
		return false, false, context.DeadlineExceeded
	}
	const rtt = 50 * time.Millisecond
	answered := p.random.Float64() >= p.loss && (size <= p.limit || !p.silent)
	if !answered {
		p.spent += p.wait
		return false, false, nil
	}
	p.spent += rtt
	if size > p.limit {
		return false, true, nil
	}
	p.wait = pmtuWait(rtt)
	return true, false, nil
}

// A line that loses echoes must not read as one that carries less, and a black hole is found within the budget.
func TestSearchPayloadOnALossyLine(t *testing.T) {
	for _, c := range []struct {
		name            string
		silent          bool
		loss            float64
		mayLow, mayFail int // of 1000 searches: a limit under the true one, no answer
	}{
		{"no loss", false, 0, 0, 0},
		{"a black hole", true, 0, 0, 0},
		{"5% lost", false, 0.05, 5, 5},
		{"10% lost", false, 0.10, 15, 10},
		{"20% lost", false, 0.20, 40, 30},
		{"a black hole, 5% lost", true, 0.05, 5, 100},
	} {
		random := rand.New(rand.NewPCG(1, 2))
		low, failed := 0, 0
		for range 1000 {
			limit := pmtuFloor + random.IntN(pmtuCeiling-pmtuFloor+1)
			path := &lossyPath{limit: limit, silent: c.silent, loss: c.loss, random: random, wait: pmtuTimeout}
			switch got, err := searchPayload(context.Background(), path.probe, pmtuFloor, pmtuCeiling); {
			case err != nil:
				failed++
			case got < limit:
				low++
			case got > limit:
				t.Fatalf("%s: %d is over the limit %d", c.name, got, limit)
			}
		}
		t.Logf("%s: %d low, %d without an answer", c.name, low, failed)
		if low > c.mayLow || failed > c.mayFail {
			t.Errorf("%s: %d low (at most %d), %d without an answer (at most %d)", c.name, low, c.mayLow, failed, c.mayFail)
		}
	}
}

// A line that goes dead during the search gives no size, and soon.
func TestSearchPayloadStopsOnADeadLine(t *testing.T) {
	asked := 0
	dying := func(size int) (bool, bool, error) {
		asked++
		return size <= 1300 && asked < 6, false, nil
	}
	if got, err := searchPayload(context.Background(), dying, pmtuFloor, pmtuCeiling); !errors.Is(err, errNoReply) || asked > 20 {
		t.Errorf("got %d, %v after %d echoes", got, err, asked)
	}
}

func TestSearchPayloadTriesAndCancel(t *testing.T) {
	asked := 0
	big := func(int) (bool, bool, error) { asked++; return false, true, nil }
	searchPayload(context.Background(), big, pmtuFloor, pmtuCeiling)
	if asked != 2 { // the ceiling and the floor, once each
		t.Errorf("too big asked %d times, want 2", asked)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := searchPayload(ctx, fakePath(1400, false), pmtuFloor, pmtuCeiling); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err %v", err)
	}
}

func TestTunnelNeed(t *testing.T) {
	if got := tunnelNeed(profile.Profile{Protocol: "awg", AWG: &profile.AWG{MTU: 1280}}); got != 1340 {
		t.Errorf("awg: %d", got)
	}
	if got := tunnelNeed(profile.Profile{Protocol: "vless"}); got != 1280 {
		t.Errorf("vless: %d", got)
	}
}
