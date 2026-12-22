package session

import (
	"context"
	"encoding/json"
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
			waitForStatus(t, subscription.C, connected)
			targets := fake.Targets()
			if last := targets[len(targets)-1]; last.Server != c.server || last.Hold != (c.killSwitch == "always") {
				t.Fatalf("came back to %#v", last)
			}
		})
	}
}

// A refused key ends the session too; the next change of the subscription brings a new one.
func TestComesBackAfterARefusedKey(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "while")
	leftOn(t, store, true)
	fake.SetFailStartCode("auth_rejected")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
	fake.SetFailStartCode("")
	manager.SubscriptionsChanged()
	waitForStatus(t, subscription.C, connected)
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
