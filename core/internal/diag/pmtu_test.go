package diag

import (
	"context"
	"errors"
	"testing"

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

func TestSearchPayloadTriesAndCancel(t *testing.T) {
	// a lost echo is asked again once, "too big" is final
	calls := map[int]int{}
	lossy := func(size int) (bool, bool, error) {
		calls[size]++
		return size <= 1400 && calls[size] == 2, false, nil // the first echo of each size is lost
	}
	if got, err := searchPayload(context.Background(), lossy, pmtuFloor, pmtuCeiling); err != nil || got != 1400 {
		t.Errorf("lossy: got %d, %v", got, err)
	}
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

func TestTunnelNeed(t *testing.T) {
	if got := tunnelNeed(profile.Profile{Protocol: "awg", AWG: &profile.AWG{MTU: 1280}}); got != 1340 {
		t.Errorf("awg: %d", got)
	}
	if got := tunnelNeed(profile.Profile{Protocol: "vless"}); got != 1280 {
		t.Errorf("vless: %d", got)
	}
}
