package diag

import (
	"context"
	"net"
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
		done := make(chan SpeedTestState, 1)
		s := NewSpeedTest(SpeedTestConfig{
			Connected: func() string { return "x" }, NetworkKey: func() string { return "n" }, Session: func() string { return "s" },
			DialVPN: func(ctx context.Context, host string, port uint16) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort(host, strconv.Itoa(int(port))))
			},
		}, func(st SpeedTestState) {
			if st.State != "running" {
				done <- st
			}
		})
		begin := time.Now()
		if _, err := s.Start(false); err != nil {
			t.Fatal(err)
		}
		st := <-done
		t.Logf("run %d: %v %s %s %+v", i+1, time.Since(begin).Round(time.Millisecond), st.State, st.Error, st.Via)
		time.Sleep(time.Duration(gap) * time.Second)
	}
}
