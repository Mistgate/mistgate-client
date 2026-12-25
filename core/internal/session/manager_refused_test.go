package session

import (
	"encoding/json"
	"testing"
	"time"
)

// The firewall refuses to close an open network: that is said, and tried until it closes or nothing wants it closed any more.
func TestANetworkThatCannotBeClosed(t *testing.T) {
	for _, end := range []string{"the firewall works", "while", "bypass"} {
		t.Run(end, func(t *testing.T) {
			r := newLoginRig(t, "while", still)
			set := func(name, value string) {
				if _, err := r.settings.Set(map[string]json.RawMessage{name: json.RawMessage(value)}); err != nil {
					t.Fatal(err)
				}
				r.SettingsChanged()
			}
			r.fake.Hold()
			r.fake.Stop()
			r.fake.good.Store(1) // no more than that one
			set("kill_switch", `"always"`)
			waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "off" && s.CannotClose })
			want := Status{State: "off"}
			switch end {
			case "the firewall works":
				r.fake.good.Store(0)
				want = Status{State: "blocked", Error: "kill_switch"}
			case "while":
				set("kill_switch", `"while"`)
			case "bypass":
				set("mode", `"bypass"`)
			}
			var got Status
			for deadline := time.Now().Add(2 * closeEvery); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
				if got, _ = r.Status(t.Context()); got.State == want.State && !got.CannotClose {
					break
				}
			}
			if got.State != want.State || got.Error != want.Error || got.CannotClose || r.fake.closed.Load() != (want.State == "blocked") {
				t.Errorf("%+v, closed %v", got, r.fake.closed.Load())
			}
		})
	}
}
