package diag

import (
	"context"
	"net"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"
)

// The real host, on a CI machine only: what comes in each half second, run after run.
func TestTheRealSpeedHost(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("takes much traffic")
	}
	gap, _ := strconv.Atoi(os.Getenv("GAP"))
	runs, _ := strconv.Atoi(os.Getenv("RUNS"))
	for i := range runs {
		s := NewSpeedTest(SpeedTestConfig{}, nil)
		ctx, cancel := context.WithCancel(context.Background())
		run := &speedRun{ctx: ctx, cancel: cancel}
		protocols := new(http.Protocols)
		protocols.SetHTTP1(true)
		transport := &http.Transport{MaxIdleConnsPerHost: 4, Protocols: protocols, DisableCompression: true, DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp4", address)
		}}
		m, elapsed, why := s.stage(run, &http.Client{Transport: transport}, "down", func() string { return "" })
		halves := make([]int, len(m.buckets))
		for i, b := range m.buckets {
			halves[i] = b / 62500 // Mbit/s
		}
		t.Logf("run %d: %v total=%dMB left=%d why=%q broke=%v cut=%v Mbit/s by halves: %v", i+1, elapsed.Round(time.Millisecond), m.total/1000000, m.left, why, m.broke, m.cut != nil, halves)
		transport.CloseIdleConnections()
		cancel()
		time.Sleep(time.Duration(gap) * time.Second)
	}
}
