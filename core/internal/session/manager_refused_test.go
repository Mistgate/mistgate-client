package session

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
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

// Where the network could not be closed, the card of its sign-in page does not say that it is; an attempt that closes it
// ends the word at once, not when it is through.
func TestAnOpenNetworkIsNotCalledHeld(t *testing.T) {
	r := newLoginRig(t, "off", still)
	r.fake.Hold()
	r.fake.Stop()
	r.fake.good.Store(1) // no more than that one
	r.lose()
	r.until("reconnecting", "found")
	if _, err := r.settings.Set(map[string]json.RawMessage{"kill_switch": json.RawMessage(`"always"`)}); err != nil {
		t.Fatal(err)
	}
	r.SettingsChanged()
	if s := waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.CannotClose && portalOf(s) == "found" }); s.Portal.Held {
		t.Errorf("held: %+v", s)
	}
	r.fake.slow = r.fake.StartCount() + 1
	defer close(r.fake.let)
	r.NetworkChanged("resume", time.Hour)
	// the attempt stays at its first step until the end of the test
	waitForManagerStatus(t, r.Manager, func(s Status) bool {
		return s.State == "reconnecting" && s.Step == string(engine.StepResolve) && !s.CannotClose
	})
	if !r.fake.closed.Load() {
		t.Error("still open")
	}
}

// A console run has no firewall: nothing was promised, so nothing is said and nothing tried.
func TestWithoutAFirewallNothingIsSaid(t *testing.T) {
	r := newLoginRig(t, "always", still)
	r.fake.SetHoldResult(false)
	r.SettingsChanged()
	time.Sleep(50 * time.Millisecond)
	if s, err := r.Status(t.Context()); err != nil || s.CannotClose {
		t.Errorf("%+v, %v", s, err)
	}
}

// Another DNS holds the network with the kill switch off too, for the attempt that takes it: a change of some other
// setting meanwhile, which every connect makes, does not end that.
func TestAHoldForAnotherDNSOutlivesOtherSettings(t *testing.T) {
	r := newLoginRig(t, "off", still)
	connectTo(t, r.Manager, "p1")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
	r.fake.slow = r.fake.StartCount() + 1
	if _, err := r.settings.Set(map[string]json.RawMessage{"dns": json.RawMessage(`"9.9.9.9"`)}); err != nil {
		t.Fatal(err)
	}
	r.SettingsChanged()
	r.SettingsChanged()
	if s, err := r.Status(t.Context()); err != nil || s.State != "reconnecting" || !r.fake.closed.Load() {
		t.Errorf("closed %v: %+v, %v", r.fake.closed.Load(), s, err)
	}
	r.fake.finish(t, r.Manager)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
}

// The subscription has no path any more, "always" is on, and the closing after the attempt is refused: the rules of the attempt
// may still close the network, and nobody has asked to open it.
func TestTheEndOfASubscriptionTakesNoRulesAway(t *testing.T) {
	fake := &loginEngine{doorFake: &doorFake{slowFake: newSlowFake(0, "no_subscription")}}
	fake.good.Store(1) // the one of the service's start
	m := newManagerWithTimings(fake, testSettings(t, "always").Get, defaultManagerTiming(), []time.Duration{time.Hour})
	t.Cleanup(m.Close)
	connectTo(t, m, "p1")
	waitForManagerStatus(t, m, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" && s.CannotClose })
	if !fake.closed.Load() {
		t.Error("opened")
	}
}

// The kill switch is off, and the network is held for another DNS: only for the attempt that takes it. When the server does not
// answer that one, the network opens and the attempts go on.
func TestWithOffAHoldEndsWithItsAttempt(t *testing.T) {
	r := newLoginRig(t, "off", still)
	connectTo(t, r.Manager, "p1")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
	r.fake.SetFailing("p1", "p2")
	if _, err := r.settings.Set(map[string]json.RawMessage{"dns": json.RawMessage(`"9.9.9.9"`)}); err != nil {
		t.Fatal(err)
	}
	r.SettingsChanged()
	failed := func(s Status) bool { return s.State == "reconnecting" && s.Error != "" && s.Step == "" }
	waitForManagerStatus(t, r.Manager, failed)
	if r.fake.closed.Load() {
		t.Error("closed after the attempt")
	}
	starts := r.fake.StartCount()
	r.NetworkChanged("network", 0)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return failed(s) && r.fake.StartCount() > starts })
	if r.fake.closed.Load() {
		t.Error("closed after the next attempt")
	}
}
