package session

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

func comebackManager(t *testing.T, killSwitch string) (*Manager, *Subscription, *engine.Fake, *settings.Store) {
	t.Helper()
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	store := testSettings(t, killSwitch)
	timing := defaultManagerTiming()
	timing.probeInterval, timing.probeRetryInterval = time.Hour, time.Hour
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{5 * time.Millisecond})
	t.Cleanup(manager.Close)
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	return manager, subscription, fake, store
}

// leftOn is what the IPC writes at the person's connect (true) and disconnect (false).
func leftOn(t *testing.T, store *settings.Store, on bool) {
	t.Helper()
	value, _ := json.Marshal(on)
	if _, err := store.Set(map[string]json.RawMessage{"last_on": value}); err != nil {
		t.Fatal(err)
	}
}

// staysPut says that the manager has taken a change and begun no attempt by it.
func staysPut(t *testing.T, manager *Manager, fake *engine.Fake, state string, starts uint64) {
	t.Helper()
	time.Sleep(30 * time.Millisecond)
	if status, _ := manager.Status(context.Background()); status.State != state || fake.StartCount() != starts {
		t.Fatalf("%#v, %d attempts; want %s and %d", status, fake.StartCount(), state, starts)
	}
}

// The subscription runs out and is renewed: the VPN comes back by itself for whoever left it on, to what they chose.
func TestComesBackAfterRenewal(t *testing.T) {
	for _, c := range []struct {
		name, killSwitch, server string
		on, back                 bool
	}{
		{"auto", "while", "auto", true, true},
		{"a chosen server", "off", "p2", true, true},
		{"the network closed without the VPN", "always", "auto", true, true},
		{"not left on", "while", "auto", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			manager, subscription, fake, store := comebackManager(t, c.killSwitch)
			leftOn(t, store, c.on)
			if _, err := manager.Connect(context.Background(), engine.Target{Server: c.server, Sub: "sub"}); err != nil {
				t.Fatal(err)
			}
			waitForStatus(t, subscription.C, connected)
			// it runs out: the servers are gone
			fake.SetProfiles()
			fake.SetFailStartCode("no_subscription")
			fake.SetStale(true)
			manager.SubscriptionsChanged()
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
			starts := fake.StartCount()
			manager.SubscriptionsChanged() // a sync that still brings nothing
			staysPut(t, manager, fake, "error", starts)
			// renewed
			fake.SetStale(false)
			fake.SetProfiles(autoProfiles("p1", "p2")...)
			fake.SetFailStartCode("")
			manager.SubscriptionsChanged()
			if !c.back {
				staysPut(t, manager, fake, "error", starts)
				return
			}
			if back := waitForStatus(t, subscription.C, connected); back.RenewedUnix == 0 {
				t.Fatalf("the status does not say that the VPN came back by itself: %#v", back)
			}
			targets := fake.Targets()
			if last := targets[len(targets)-1]; last.Server != c.server || last.Hold != (c.killSwitch == "always") {
				t.Fatalf("came back to %#v", last)
			}
		})
	}
}

// A refused key ends the session too. What a change of the subscription must bring for another attempt.
func TestComesBackAfterARefusedKey(t *testing.T) {
	month := SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1}
	ended := SubState{Paths: "key", Plan: "march", Synced: 1}
	later := time.Now().Add(time.Hour).Unix() // a refresh after the attempt
	for _, c := range []struct {
		name        string
		at          SubState   // as the refused attempt found it
		then        []SubState // the changes after it, one signal each
		retry       time.Duration
		wantAttempt bool
	}{
		{"another key", month, []SubState{{Paths: "new key", Plan: "march", Valid: true, Synced: 1}}, time.Hour, true},
		{"renewed with the same key", ended, []SubState{{Paths: "key", Plan: "april", Valid: true, Synced: 2}}, time.Hour, true},
		{"renewed before the first sync after the end", month, []SubState{{Paths: "key", Plan: "april", Valid: true, Synced: 2}}, time.Hour, true},
		{"the traffic counted anew", month, []SubState{ended, month}, time.Hour, true},
		{"the end moved, still in the past", ended, []SubState{{Paths: "key", Plan: "february", Synced: 2}}, time.Hour, false},
		{"nothing new, refreshed too soon", month, []SubState{{Paths: "key", Plan: "march", Valid: true, Synced: later}}, time.Hour, false},
		{"nothing new, refreshed after the pause", month, []SubState{{Paths: "key", Plan: "march", Valid: true, Synced: later}}, 10 * time.Millisecond, true},
		{"nothing new, no refresh after the pause", month, []SubState{month}, 10 * time.Millisecond, false},
		{"ended, refreshed after the pause", ended, []SubState{{Paths: "key", Plan: "march", Synced: later}}, 10 * time.Millisecond, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			manager, subscription, fake, store := comebackManager(t, "while")
			manager.timing.refusalRetry = c.retry
			var sub atomic.Pointer[SubState]
			sub.Store(&c.at)
			manager.SubState = func(engine.Target) SubState { return *sub.Load() }
			leftOn(t, store, true)
			fake.SetFailStartCode("auth_rejected")
			if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
				t.Fatal(err)
			}
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
			starts := fake.StartCount()
			fake.SetFailStartCode("")
			time.Sleep(50 * time.Millisecond) // longer than the short pause of the cases above
			for i := range c.then {
				sub.Store(&c.then[i])
				manager.SubscriptionsChanged()
				if i < len(c.then)-1 || !c.wantAttempt {
					staysPut(t, manager, fake, "error", starts)
				}
			}
			if c.wantAttempt {
				waitForStatus(t, subscription.C, connected)
			}
		})
	}
}

// The path goes and comes back with the same key and plan: the panel takes the servers away while a subscription is over.
func TestComesBackWhenTheRefusedPathReturns(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "while")
	manager.SubState = func(engine.Target) SubState { return SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1} }
	leftOn(t, store, true)
	fake.SetFailStartCode("auth_rejected")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
	starts := fake.StartCount()
	fake.SetProfiles()
	fake.SetFailStartCode("")
	manager.SubscriptionsChanged()
	staysPut(t, manager, fake, "error", starts)
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	manager.SubscriptionsChanged()
	waitForStatus(t, subscription.C, connected)
}

// The key stays refused: ten signals with nothing new, a refresh among them, give one attempt at most.
func TestARefusedKeyIsNotHammered(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "while")
	var synced atomic.Int64
	manager.SubState = func(engine.Target) SubState {
		return SubState{Paths: "key", Plan: "april", Valid: true, Synced: synced.Load()}
	}
	leftOn(t, store, true)
	fake.SetFailStartCode("auth_rejected")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
	starts := fake.StartCount()
	synced.Store(time.Now().Add(time.Hour).Unix())
	for i := 0; i < 10; i++ {
		manager.SubscriptionsChanged()
		time.Sleep(5 * time.Millisecond)
	}
	staysPut(t, manager, fake, "error", starts)
}

// What the person switched off stays off, and so does a failure that is not the subscription's doing.
func TestDoesNotComeBack(t *testing.T) {
	t.Run("switched off", func(t *testing.T) {
		manager, subscription, fake, store := comebackManager(t, "while")
		leftOn(t, store, true) // even so: the state alone says it
		if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
			t.Fatal(err)
		}
		waitForStatus(t, subscription.C, connected)
		if _, err := manager.Disconnect(context.Background()); err != nil {
			t.Fatal(err)
		}
		manager.SubscriptionsChanged()
		staysPut(t, manager, fake, "off", 1)
	})
	t.Run("another failure", func(t *testing.T) {
		manager, subscription, fake, store := comebackManager(t, "off")
		leftOn(t, store, true)
		fake.SetFailStartCode("tunnel_failed")
		if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
			t.Fatal(err)
		}
		waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "tunnel_failed" })
		starts := fake.StartCount()
		fake.SetFailStartCode("")
		manager.SubscriptionsChanged()
		staysPut(t, manager, fake, "error", starts)
	})
}

// The kill switch "always" takes the place of the error in the status at the next change of a setting. The VPN comes back
// all the same, and a hold that is lifted before that leaves the error as it was, not "off".
func TestComesBackFromUnderTheKillSwitch(t *testing.T) {
	for _, lifted := range []bool{false, true} {
		manager, subscription, fake, store := comebackManager(t, "always")
		leftOn(t, store, true)
		if _, err := manager.Connect(context.Background(), engine.Target{Server: "auto", Sub: "sub"}); err != nil {
			t.Fatal(err)
		}
		waitForStatus(t, subscription.C, connected)
		fake.SetProfiles()
		fake.SetFailStartCode("no_subscription")
		fake.SetStale(true)
		manager.SubscriptionsChanged()
		waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
		manager.SettingsChanged()
		waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" })
		if lifted {
			if _, err := store.Set(map[string]json.RawMessage{"kill_switch": json.RawMessage(`"while"`)}); err != nil {
				t.Fatal(err)
			}
			manager.SettingsChanged()
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
		}
		fake.SetStale(false)
		fake.SetProfiles(autoProfiles("p1", "p2")...)
		fake.SetFailStartCode("")
		manager.SubscriptionsChanged()
		waitForStatus(t, subscription.C, connected)
	}
}

// Switched off under the same hold, it stays off; and a person's own connect is not called a return.
func TestDisconnectUnderTheKillSwitchForgetsTheSession(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "always")
	leftOn(t, store, true) // even so: the disconnect alone says it
	fake.SetFailStartCode("auth_rejected")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "auth_rejected" })
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	starts := fake.StartCount()
	fake.SetFailStartCode("")
	manager.SubscriptionsChanged()
	staysPut(t, manager, fake, "blocked", starts)
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	if status := waitForStatus(t, subscription.C, connected); status.RenewedUnix != 0 {
		t.Fatalf("a person's connect: %#v", status)
	}
}
