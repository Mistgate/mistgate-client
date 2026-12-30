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

// linePath is a line with a clock of its own: an echo costs its round trip, or the wait when nothing comes back, and the
// search is over when the budget is.
type linePath struct {
	limit  int
	silent bool // nothing says "too big"
	loss   float64
	random *rand.Rand
	rtt    func(echo int) time.Duration // of the echo of that number
	rate   float64                      // answers a second that the server gives, 0: all
	stock  float64                      // answers it may give now

	spent time.Duration
	echos int
	wait  echoWait
}

func (p *linePath) probe(size int) (bool, bool, error) {
	if p.spent >= pmtuBudget {
		return false, false, context.DeadlineExceeded
	}
	p.echos++
	rtt := p.rtt(p.echos)
	answered := (size <= p.limit || !p.silent) && (p.loss == 0 || p.random.Float64() >= p.loss)
	if answered && size <= p.limit && p.rate != 0 {
		if answered = p.stock >= 1; answered {
			p.stock--
		}
	}
	took := min(rtt, p.wait.now())
	if !answered {
		took = p.wait.now()
	}
	p.spent += took
	p.stock = min(p.stock+took.Seconds()*p.rate, 1)
	if !answered || rtt > p.wait.now() {
		p.wait.silent++
		return false, false, nil
	}
	if size > p.limit {
		return false, true, nil
	}
	p.wait.answered(rtt)
	return true, false, nil
}

func steady(rtt time.Duration) func(int) time.Duration {
	return func(int) time.Duration { return rtt }
}

// A line that loses echoes must not read as one that carries less, and a black hole is found within the budget.
func TestSearchPayloadOnALossyLine(t *testing.T) {
	for _, c := range []struct {
		name            string
		silent          bool
		loss            float64
		rtt             time.Duration
		mayLow, mayFail int // of 1000 searches: a limit under the true one, no answer
	}{
		{"no loss", false, 0, 50, 0, 0},
		{"a black hole", true, 0, 50, 0, 0},
		{"a black hole, far away", true, 0, 150, 0, 0},
		{"5% lost", false, 0.05, 50, 5, 5},
		{"10% lost", false, 0.10, 50, 15, 10},
		{"20% lost", false, 0.20, 50, 40, 40},
		{"a black hole, 5% lost", true, 0.05, 50, 5, 100},
	} {
		random := rand.New(rand.NewPCG(1, 2))
		low, failed := 0, 0
		for range 1000 {
			limit := pmtuFloor + random.IntN(pmtuCeiling-pmtuFloor+1)
			path := &linePath{limit: limit, silent: c.silent, loss: c.loss, random: random, rtt: steady(c.rtt * time.Millisecond)}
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

// A server that answers only so many echoes a second gives the true size or none, also behind a black hole.
func TestSearchPayloadWithARateLimit(t *testing.T) {
	for _, silent := range []bool{false, true} {
		found, all := 0, 0
		for _, limit := range []int{1472, 1464, 1380, 1252} {
			for _, rate := range []float64{1, 1.5, 2, 3, 5, 10} {
				for _, rtt := range []time.Duration{30, 50, 100, 200} {
					path := &linePath{limit: limit, silent: silent, rtt: steady(rtt * time.Millisecond), rate: rate}
					got, err := searchPayload(context.Background(), path.probe, pmtuFloor, pmtuCeiling)
					all++
					if err == nil && got != limit {
						t.Errorf("limit %d, black hole %t, %v answers a second, round trip %v: got %d", limit, silent, rate, rtt*time.Millisecond, got)
					} else if err == nil {
						found++
					}
				}
			}
		}
		t.Logf("black hole %t: %d of %d found", silent, found, all)
		if least := map[bool]int{false: 90, true: 60}[silent]; found < least {
			t.Errorf("black hole %t: only %d of %d searches gave a size", silent, found, all)
		}
	}
}

// A line that becomes slow in the middle of the search is waited for.
func TestSearchPayloadOnALineThatBecomesSlow(t *testing.T) {
	path := &linePath{limit: 1464, rtt: func(echo int) time.Duration {
		if echo < 4 {
			return 50 * time.Millisecond
		}
		return 700 * time.Millisecond
	}}
	if got, err := searchPayload(context.Background(), path.probe, pmtuFloor, pmtuCeiling); err != nil || got != 1464 {
		t.Errorf("got %d, %v", got, err)
	}
}

func TestEchoWait(t *testing.T) {
	var w echoWait
	if w.now() != pmtuTimeout {
		t.Errorf("before any answer: %v", w.now())
	}
	for rtt, want := range map[time.Duration]time.Duration{20: 500, 125: 500, 200: 800, 400: 1000} {
		w.answered(rtt * time.Millisecond)
		if got := w.now(); got != want*time.Millisecond {
			t.Errorf("round trip %v: wait %v", rtt*time.Millisecond, got)
		}
	}
}

// A line that goes dead during the search gives no size, and soon; it is not a server that never answers.
func TestSearchPayloadStopsOnADeadLine(t *testing.T) {
	asked := 0
	dying := func(size int) (bool, bool, error) {
		asked++
		return size <= 1300 && asked < 6, false, nil
	}
	if got, err := searchPayload(context.Background(), dying, pmtuFloor, pmtuCeiling); !errors.Is(err, errLineLost) || asked > 20 {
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
	if _, err := searchPayload(ctx, fakePath(1472, false), pmtuFloor, pmtuCeiling); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err %v", err)
	}
}

// The end of the time during the last echo is the end of the time, not a server that does not answer.
func TestSearchPayloadCancelledInTheLastEcho(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	asked := 0
	silence := func(int) (bool, bool, error) {
		if asked++; asked == 1+pmtuLost {
			cancel()
		}
		return false, false, nil
	}
	if _, err := searchPayload(ctx, silence, pmtuFloor, pmtuCeiling); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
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
