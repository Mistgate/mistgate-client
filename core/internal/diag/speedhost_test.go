package diag

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"strconv"
	"testing"
	"time"
)

// The real host, on a CI machine only. Three runs in a row with the first two on the full volume.
func TestTheRealSpeedHost(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("takes 260 MB of traffic")
	}
	for i := range 3 {
		var moves int
		done := make(chan SpeedTestState, 1)
		s := NewSpeedTest(SpeedTestConfig{
			Connected: func() string { return "x" }, NetworkKey: func() string { return "n" }, Session: func() string { return "s" },
			DialVPN: func(ctx context.Context, host string, port uint16) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort(host, strconv.Itoa(int(port))))
			},
		}, func(st SpeedTestState) {
			moves++
			if st.State != "running" {
				done <- st
			}
		})
		begin := time.Now()
		if _, err := s.Start(false); err != nil {
			t.Fatal(err)
		}
		st := <-done
		text, _ := json.Marshal(st)
		t.Logf("run %d: %v, %d events, %s", i+1, time.Since(begin).Round(time.Millisecond), moves, text)
		time.Sleep(3 * time.Second)
	}
}
