package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
)

// no test depends on the VPNs of the PC it runs on
func init() {
	detectOtherVPN = func(context.Context) (diag.OtherVPN, error) { return diag.OtherVPN{}, nil }
}

func TestStatusCarriesOtherVPNOnlyWhenFound(t *testing.T) {
	found := func(f diag.OtherVPN) {
		detectOtherVPN = func(context.Context) (diag.OtherVPN, error) { return f, nil }
	}
	t.Cleanup(func() {
		detectOtherVPN = func(context.Context) (diag.OtherVPN, error) { return diag.OtherVPN{}, nil }
	})
	for _, c := range []struct {
		name string
		find diag.OtherVPN
		want *OtherVPN
	}{
		{"none", diag.OtherVPN{}, nil},
		{"present", diag.OtherVPN{Adapters: []string{"amnezia"}}, &OtherVPN{Engine: "amnezia", State: "present"}},
		{"default route, named engine first", diag.OtherVPN{Adapters: []string{"wintun", "amnezia"}, DefaultRoute: true}, &OtherVPN{Engine: "amnezia", State: "default_route"}},
		{"only an unnamed adapter (Tailscale, say)", diag.OtherVPN{Adapters: []string{"other"}}, nil},
		{"an unnamed adapter that takes all traffic", diag.OtherVPN{Adapters: []string{"tap"}, DefaultRoute: true}, &OtherVPN{Engine: "tap", State: "default_route"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			found(c.find)
			fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
			manager, subscription := resumeManager(t, "off", fake)
			status, err := manager.Connect(context.Background(), engine.Target{Server: "server-a"})
			if err != nil {
				t.Fatal(err)
			}
			if (status.OtherVPN == nil) != (c.want == nil) || status.OtherVPN != nil && *status.OtherVPN != *c.want {
				t.Fatalf("Connect() other_vpn = %+v, want %+v", status.OtherVPN, c.want)
			}
			// the session goes on and the finding stays with it
			connected := waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "connected" })
			if (connected.OtherVPN == nil) != (c.want == nil) {
				t.Fatalf("connected other_vpn = %+v, want %+v", connected.OtherVPN, c.want)
			}
			raw, _ := json.Marshal(connected)
			if has := strings.Contains(string(raw), "other_vpn"); has != (c.want != nil) {
				t.Fatalf("status JSON %s: other_vpn present = %v", raw, has)
			}
		})
	}
}
