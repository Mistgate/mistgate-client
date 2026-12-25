package session

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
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

// slowFake is an engine whose attempt number slow has begun and waits, until finish or its end by the manager: what a test
// changes during that attempt is in time however busy the machine is.
type slowFake struct {
	*engine.Fake
	slow uint64
	let  chan struct{}
}

// doorFake is a slowFake that knows whether the network is closed, by the rules of the real engine: an attempt closes it or
// opens it when it begins and leaves it so when it fails, Hold closes it, Stop opens it. A console run closes nothing.
type doorFake struct {
	*slowFake
	console bool
	door    sync.Mutex
	closed  atomic.Bool
}

func newDoorFake(slow uint64, console bool) *doorFake {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetProfiles(autoProfiles("p1", "p2", "p3")...)
	fake.SetHoldResult(!console)
	return &doorFake{slowFake: &slowFake{fake, slow, make(chan struct{})}, console: console}
}

func (f *doorFake) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	f.door.Lock()
	if ctx.Err() == nil { // called off before it began: whoever did that has the last word
		f.closed.Store(target.Hold && !f.console)
	}
	f.door.Unlock()
	return f.slowFake.Start(ctx, target, report)
}

func (f *doorFake) Hold() bool { f.set(!f.console); return f.slowFake.Hold() }
func (f *doorFake) Stop()      { f.set(false); f.slowFake.Stop() }

func (f *doorFake) set(closed bool) {
	f.door.Lock()
	defer f.door.Unlock()
	f.closed.Store(closed)
}

// newSlowFake refuses every attempt at its last step with code.
func newSlowFake(slow uint64, code string) *slowFake {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailAt: engine.StepVerify, FailCode: code})
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	return &slowFake{fake, slow, make(chan struct{})}
}

func (f *slowFake) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	return f.Fake.Start(ctx, target, func(step engine.Step) {
		report(step)
		if step == engine.StepResolve && f.StartCount() == f.slow {
			select {
			case <-f.let:
			case <-ctx.Done():
			}
		}
	})
}

// finish lets the slow attempt go on, once the manager has taken what it was told before.
func (f *slowFake) finish(t *testing.T, manager *Manager) {
	t.Helper()
	if _, err := manager.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(f.let)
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
			gone := "error"
			if c.killSwitch == "always" {
				gone = "blocked"
			}
			stops := fake.StopCount()
			// it runs out: the servers are gone
			fake.SetProfiles()
			fake.SetFailStartCode("no_subscription")
			fake.SetStale(true)
			manager.SubscriptionsChanged()
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == gone && s.Error == "no_subscription" })
			starts := fake.StartCount()
			manager.SubscriptionsChanged() // a sync that still brings nothing
			staysPut(t, manager, fake, gone, starts)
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
			if gone == "blocked" && fake.StopCount() != stops {
				t.Fatal("the network was opened on the way")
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

// The kill switch turned to "always" after the session takes the place of the error in the status. The VPN comes back all
// the same, and a hold that is lifted before that leaves the error as it was, not "off".
func TestComesBackFromUnderTheKillSwitch(t *testing.T) {
	for _, lifted := range []bool{false, true} {
		manager, subscription, fake, store := comebackManager(t, "while")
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
		turnKillSwitch(t, manager, store, "always")
		waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" })
		if lifted {
			turnKillSwitch(t, manager, store, "while")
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

// refusedWhileUp is a session that was up and whose key is then refused for longer than the patience: blocked, with the
// network held by the kill switch, or an error with it off.
func refusedWhileUp(t *testing.T, killSwitch string, sub *atomic.Pointer[SubState]) (*Manager, *Subscription, *engine.Fake, *settings.Store) {
	t.Helper()
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	store := testSettings(t, killSwitch)
	timing := defaultManagerTiming()
	timing.probeInterval, timing.probeRetryInterval, timing.probeFailureWindow = 10*time.Millisecond, 5*time.Millisecond, 10*time.Millisecond
	timing.refusalPatience = 20 * time.Millisecond
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{5 * time.Millisecond})
	manager.SubState = func(engine.Target) SubState { return *sub.Load() }
	t.Cleanup(manager.Close)
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	leftOn(t, store, true)
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, connected)
	fake.SetFailStartCode("auth_rejected")
	fake.SetProbeErr(errors.New("dead"))
	ended := "blocked"
	if killSwitch == "off" {
		ended = "error"
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == ended && s.Error == "auth_rejected" })
	fake.SetProbeErr(nil)
	return manager, subscription, fake, store
}

// A session that was up and is given up for good says "blocked" where the network is closed and "error" where it is open,
// whatever became of the settings while its last attempt ran: a person told "blocked" believes that nothing leaves the PC,
// and one told "error" with the network closed has no button to open it.
func TestAGivenUpSessionSaysWhetherTheNetworkIsClosed(t *testing.T) {
	set := func(key, value string) map[string]json.RawMessage {
		return map[string]json.RawMessage{key: json.RawMessage(value)}
	}
	for _, c := range []struct {
		name, killSwitch string
		meanwhile        map[string]json.RawMessage // set during the attempt that is refused
		want             string
	}{
		{"off", "off", nil, "error"},
		{"while", "while", nil, "blocked"},
		{"always", "always", nil, "blocked"},
		{"off, another DNS", "off", set("dns", `"9.9.9.9"`), "error"}, // a new adapter: the network is held for it, for that attempt alone
		{"off, another MTU", "off", set("mtu", `1300`), "error"},
		{"off to while", "off", set("kill_switch", `"while"`), "error"},
		{"while to off", "while", set("kill_switch", `"off"`), "error"},
		{"while, a console run", "while", nil, "error"},
	} {
		for _, code := range []string{"auth_rejected", "unsupported_os"} {
			t.Run(c.name+"/"+code, func(t *testing.T) {
				fake := newDoorFake(2, c.name == "while, a console run")
				plain := fake.Fake
				store := testSettings(t, c.killSwitch)
				timing := defaultManagerTiming()
				timing.probeInterval, timing.probeRetryInterval, timing.probeFailureWindow = 10*time.Millisecond, 5*time.Millisecond, 10*time.Millisecond
				manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{5 * time.Millisecond})
				manager.refusalPatience = 0 // the first refusal ends it (in the timings 0 is the default)
				defer manager.Close()
				subscription, err := manager.Events().Subscribe([]string{"status"})
				if err != nil {
					t.Fatal(err)
				}
				defer subscription.Close()
				if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
					t.Fatal(err)
				}
				waitForStatus(t, subscription.C, connected)
				plain.SetFailStartCode(code)
				plain.SetProbeErr(errors.New("dead"))
				waitForStarts(t, plain, 2)
				if c.meanwhile != nil {
					if _, err := store.Set(c.meanwhile); err != nil {
						t.Fatal(err)
					}
					manager.SettingsChanged()
				}
				fake.finish(t, manager)
				ended := waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" || s.State == "blocked" })
				if closed := fake.closed.Load(); ended.State != c.want || ended.Error != code || closed != (c.want == "blocked") {
					t.Fatalf("%s %s with the network closed = %v; want %s %s", ended.State, ended.Error, closed, c.want, code)
				}
				if _, err := manager.Disconnect(context.Background()); err != nil { // "Unblock"
					t.Fatal(err)
				}
				if fake.closed.Load() != (c.killSwitch == "always") {
					t.Fatalf("after a disconnect the network is closed = %v", fake.closed.Load())
				}
			})
		}
	}
}

// With the kill switch off a refused key leaves the network open, and a renewal brings the VPN back from there too. The same
// when it was turned off after the refusal, which had left the network closed.
func TestComesBackFromARefusalWithTheNetworkOpen(t *testing.T) {
	for _, killSwitch := range []string{"off", "while"} {
		t.Run(killSwitch, func(t *testing.T) {
			var sub atomic.Pointer[SubState]
			sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
			manager, subscription, fake, store := refusedWhileUp(t, killSwitch, &sub)
			if killSwitch != "off" {
				setKillSwitch(t, store, "off")
				manager.SettingsChanged()
				waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
			}
			fake.SetFailStartCode("")
			starts := fake.StartCount()
			manager.SubscriptionsChanged() // nothing new
			staysPut(t, manager, fake, "error", starts)
			sub.Store(&SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2})
			manager.SubscriptionsChanged()
			if status := waitForStatus(t, subscription.C, connected); status.RenewedUnix == 0 || status.ServerID != "p1" {
				t.Fatalf("came back as %#v", status)
			}
			for _, target := range fake.Targets()[starts:] {
				if target.Hold {
					t.Fatal("the return held the network with the kill switch off")
				}
			}
		})
	}
}

// The network is held when the renewal comes (the session was up): it stays held through every attempt to come back,
// whatever they fail with, and a key that is refused again leaves it as it was, with the button that opens it.
func TestComesBackWithTheNetworkHeld(t *testing.T) {
	for _, killSwitch := range []string{"while", "always"} {
		for _, code := range []string{"no_server_answers", "offline", "server_not_found", "verify_failed", "tunnel_failed", "auth_rejected"} {
			t.Run(killSwitch+"/"+code, func(t *testing.T) {
				var sub atomic.Pointer[SubState]
				sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
				manager, subscription, fake, _ := refusedWhileUp(t, killSwitch, &sub)
				before, stops := len(fake.Targets()), fake.StopCount()
				fake.SetFailStartCode(code)
				sub.Store(&SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2})
				manager.SubscriptionsChanged()
				if code == "auth_rejected" {
					waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "reconnecting" })
					waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == code })
				} else {
					for deadline := time.Now().Add(2 * time.Second); len(fake.Targets()) < before+4; time.Sleep(5 * time.Millisecond) {
						if time.Now().After(deadline) {
							status, _ := manager.Status(context.Background())
							t.Fatalf("%d attempts, then %#v", len(fake.Targets())-before, status)
						}
					}
				}
				for i, target := range fake.Targets()[before:] {
					if !target.Hold {
						t.Fatalf("attempt %d opened the network", i+1)
					}
				}
				if fake.StopCount() != stops {
					t.Fatal("the engine was stopped, which opens the network")
				}
				if code != "auth_rejected" {
					fake.SetFailStartCode("")
					if back := waitForStatus(t, subscription.C, connected); back.RenewedUnix == 0 {
						t.Fatalf("came back and does not say so: %#v", back)
					}
				}
			})
		}
	}
}

// A return that failed for another reason has not used up the renewal: the next change tries again.
func TestComesBackAfterAFailedReturn(t *testing.T) {
	for code, hidden := range map[string]bool{"verify_failed": false, "tunnel_failed": true} {
		t.Run(code, func(t *testing.T) {
			var sub atomic.Pointer[SubState]
			sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
			manager, subscription, fake, store := comebackManager(t, "off")
			manager.SubState = func(engine.Target) SubState { return *sub.Load() }
			leftOn(t, store, true)
			fake.SetFailStartCode("auth_rejected")
			if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
				t.Fatal(err)
			}
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
			fake.SetFailStartCode(code)
			sub.Store(&SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2})
			manager.SubscriptionsChanged()
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == code })
			starts := fake.StartCount()
			manager.SubscriptionsChanged() // nothing new
			staysPut(t, manager, fake, "error", starts)
			if hidden { // by the kill switch, turned to "always" meanwhile
				turnKillSwitch(t, manager, store, "always")
				waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" })
			}
			fake.SetFailStartCode("")
			sub.Store(&SubState{Paths: "other key", Plan: "april", Valid: true, Synced: 3})
			manager.SubscriptionsChanged()
			waitForStatus(t, subscription.C, connected)
		})
	}
}

// The kill switch turned to "always" after the refusal hides it in the status; the rule for a refused key goes on.
func TestARefusalUnderTheKillSwitchKeepsItsRule(t *testing.T) {
	var sub atomic.Pointer[SubState]
	sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
	manager, subscription, fake, store := comebackManager(t, "while")
	manager.SubState = func(engine.Target) SubState { return *sub.Load() }
	leftOn(t, store, true)
	fake.SetFailStartCode("auth_rejected")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
	turnKillSwitch(t, manager, store, "always")
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" })
	starts := fake.StartCount()
	fake.SetFailStartCode("")
	manager.SubscriptionsChanged() // nothing new
	staysPut(t, manager, fake, "blocked", starts)
	sub.Store(&SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2})
	manager.SubscriptionsChanged()
	waitForStatus(t, subscription.C, connected)
}

func turnKillSwitch(t *testing.T, manager *Manager, store *settings.Store, value string) {
	t.Helper()
	setKillSwitch(t, store, value)
	manager.SettingsChanged()
}

// A disconnect ends what was owed, also where the kill switch keeps the network closed after it: the ended session it had
// covered, and a return that had failed.
func TestDisconnectEndsWhatWasOwed(t *testing.T) {
	for _, failed := range []bool{false, true} {
		manager, subscription, fake, store := comebackManager(t, "always")
		leftOn(t, store, true) // even so: the disconnect alone says it
		if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
			t.Fatal(err)
		}
		waitForStatus(t, subscription.C, connected)
		fake.SetProfiles()
		fake.SetFailStartCode("no_subscription")
		fake.SetStale(true)
		manager.SubscriptionsChanged()
		waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "no_subscription" })
		fake.SetStale(false)
		if failed {
			fake.SetProfiles(autoProfiles("p1", "p2")...)
			fake.SetFailStartCode("unsupported_os")
			manager.SubscriptionsChanged()
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "unsupported_os" })
		} else {
			turnKillSwitch(t, manager, store, "while")
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
			turnKillSwitch(t, manager, store, "always") // the hold covers the ended session now
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" })
		}
		if _, err := manager.Disconnect(context.Background()); err != nil {
			t.Fatal(err)
		}
		starts := fake.StartCount()
		fake.SetProfiles(autoProfiles("p1", "p2")...)
		fake.SetFailStartCode("")
		manager.SubscriptionsChanged()
		staysPut(t, manager, fake, "blocked", starts)
		turnKillSwitch(t, manager, store, "while") // the hold lifted: off, as after any disconnect
		waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "off" })
		manager.SubscriptionsChanged()
		staysPut(t, manager, fake, "off", starts)
	}
}

// The session had moved to another server on its own when it ended: it comes back to the one the person chose.
func TestComesBackToTheChosenServer(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	store := testSettings(t, "off")
	if _, err := store.Set(map[string]json.RawMessage{"on_server_down": json.RawMessage(`"next"`)}); err != nil {
		t.Fatal(err)
	}
	leftOn(t, store, true)
	timing := defaultManagerTiming()
	timing.probeInterval, timing.probeRetryInterval, timing.probeFailureWindow = 5*time.Millisecond, 2*time.Millisecond, time.Millisecond
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{2 * time.Millisecond})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, connected)
	fake.SetFailing("p1")
	fake.SetProbeErr(errors.New("dead"))
	for last := ""; last != "p2"; time.Sleep(time.Millisecond) {
		targets := fake.Targets()
		last = targets[len(targets)-1].Server
	}
	fake.SetFailStartCode("no_subscription")
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
	before := len(fake.Targets())
	fake.SetProbeErr(nil)
	fake.SetFailing()
	fake.SetFailStartCode("")
	manager.SubscriptionsChanged()
	waitForStatus(t, subscription.C, connected)
	if got := fake.Targets()[before].Server; got != "p1" {
		t.Fatalf("came back to %q, want the chosen p1", got)
	}
}

// The subscription changes while the attempt runs: its signal finds a session that has not ended. The refusal that comes
// after it is looked at again, once.
func TestAChangeDuringTheAttemptIsNotLost(t *testing.T) {
	fake := newSlowFake(1, "auth_rejected")
	store := testSettings(t, "while")
	manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	var sub atomic.Pointer[SubState]
	sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
	manager.SubState = func(engine.Target) SubState { return *sub.Load() }
	leftOn(t, store, true)
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStarts(t, fake.Fake, 1)
	sub.Store(&SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2})
	manager.SubscriptionsChanged()
	fake.finish(t, manager)
	waitForStarts(t, fake.Fake, 2)
	time.Sleep(600 * time.Millisecond) // refused again, with nothing new: the end of it
	staysPut(t, manager, fake.Fake, "error", 2)
}

// In the bypass there is no VPN to come back to.
func TestDoesNotComeBackInTheBypass(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "off")
	leftOn(t, store, true)
	fake.SetProfiles()
	fake.SetFailStartCode("no_subscription")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
	if _, err := store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"bypass"`)}); err != nil {
		t.Fatal(err)
	}
	starts := fake.StartCount()
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	fake.SetFailStartCode("")
	manager.SubscriptionsChanged()
	staysPut(t, manager, fake, "error", starts)
}

// After no_subscription the path alone is enough, whatever else the subscription says.
func TestComesBackAsSoonAsThePathIsThere(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "off")
	manager.SubState = func(engine.Target) SubState { return SubState{Paths: "others", Plan: "march", Synced: 1} }
	leftOn(t, store, true)
	fake.SetProfiles(autoProfiles("p2")...)
	fake.SetFailStartCode("no_subscription")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	fake.SetFailStartCode("")
	manager.SubscriptionsChanged()
	waitForStatus(t, subscription.C, connected)
}

// A setting that needs a new attempt is changed while the return runs: the network is closed for that attempt, whatever the
// kill switch says. When it fails for good the status is "blocked", with the button that opens the network; with "off" the
// network opens, and it is "error".
func TestASettingChangedDuringTheReturn(t *testing.T) {
	for _, killSwitch := range []string{"off", "while"} {
		for _, code := range []string{"auth_rejected", "tunnel_failed"} {
			t.Run(killSwitch+"/"+code, func(t *testing.T) {
				fake := newSlowFake(2, "auth_rejected") // the return: only the setting ends it
				store := testSettings(t, killSwitch)
				manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
				defer manager.Close()
				subscription, err := manager.Events().Subscribe([]string{"status"})
				if err != nil {
					t.Fatal(err)
				}
				defer subscription.Close()
				var sub atomic.Pointer[SubState]
				sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
				manager.SubState = func(engine.Target) SubState { return *sub.Load() }
				leftOn(t, store, true)
				if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
					t.Fatal(err)
				}
				waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
				sub.Store(&SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2})
				manager.SubscriptionsChanged()
				waitForStarts(t, fake.Fake, 2)
				if code != "auth_rejected" {
					fake.SetFailStartCode(code)
				}
				if _, err := store.Set(map[string]json.RawMessage{"dns": json.RawMessage(`"9.9.9.9"`)}); err != nil {
					t.Fatal(err)
				}
				manager.SettingsChanged()
				ended := waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" || s.State == "blocked" })
				if targets := fake.Targets(); !targets[len(targets)-1].Hold {
					t.Fatal("the attempt after the setting did not hold the network: the test is not about it")
				}
				stops := fake.StopCount()
				if killSwitch == "off" {
					if ended.State != "error" || ended.Error != code || stops == 0 {
						t.Fatalf("the network was opened %d times and the status says %#v", stops, ended)
					}
					return
				}
				if ended.State != "blocked" || ended.Error != code {
					t.Fatalf("the network is closed and the status says %#v", ended)
				}
				if _, err := manager.Disconnect(context.Background()); err != nil { // "Unblock"
					t.Fatal(err)
				}
				waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "off" })
				if fake.StopCount() == stops {
					t.Fatal("the network was not opened")
				}
			})
		}
	}
}

// "always" keeps the network closed after a session with no subscription; turned down, it opens it, and the VPN is still to
// come back.
func TestTurningAlwaysDownOpensTheNetwork(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "always")
	leftOn(t, store, true)
	fake.SetProfiles()
	fake.SetFailStartCode("no_subscription")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "no_subscription" })
	stops := fake.StopCount()
	turnKillSwitch(t, manager, store, "while")
	staysPut(t, manager, fake, "error", 1)
	if fake.StopCount() == stops {
		t.Fatal("the network stayed closed")
	}
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	fake.SetFailStartCode("")
	manager.SubscriptionsChanged()
	waitForStatus(t, subscription.C, connected)
}

// missedChange must not make a circle: a session that ends again with nothing new about the subscription stays ended, also
// where the path is there and the engine says it is not; and either half of what it compares begins one attempt.
func TestAMissedChangeEndsWithItsAttempt(t *testing.T) {
	for _, c := range []struct {
		name, code string
		then       SubState
		want       uint64
	}{
		{"nothing new, no_subscription", "no_subscription", SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1}, 1},
		{"nothing new, refused", "auth_rejected", SubState{Paths: "key", Plan: "march", Valid: true, Synced: 9}, 1},
		{"another key", "auth_rejected", SubState{Paths: "other key", Plan: "march", Valid: true, Synced: 2}, 2},
		{"another plan", "auth_rejected", SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2}, 2},
		{"another key, no_subscription", "no_subscription", SubState{Paths: "other key", Plan: "march", Valid: true, Synced: 2}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			fake := newSlowFake(1, c.code)
			store := testSettings(t, "while")
			manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
			defer manager.Close()
			var sub atomic.Pointer[SubState]
			sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
			manager.SubState = func(engine.Target) SubState { return *sub.Load() }
			leftOn(t, store, true)
			if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
				t.Fatal(err)
			}
			waitForStarts(t, fake.Fake, 1)
			sub.Store(&c.then)
			fake.finish(t, manager)
			time.Sleep(600 * time.Millisecond) // time for several attempts
			staysPut(t, manager, fake.Fake, "error", c.want)
		})
	}
}

// A return failed; then the person connects, and that connection is their own.
func TestAPersonsConnectAfterAFailedReturn(t *testing.T) {
	var sub atomic.Pointer[SubState]
	sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
	manager, subscription, fake, store := comebackManager(t, "while")
	manager.SubState = func(engine.Target) SubState { return *sub.Load() }
	leftOn(t, store, true)
	fake.SetFailStartCode("auth_rejected")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
	fake.SetFailStartCode("tunnel_failed")
	sub.Store(&SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2})
	manager.SubscriptionsChanged()
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "tunnel_failed" })
	fake.SetFailStartCode("")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	if status := waitForStatus(t, subscription.C, connected); status.RenewedUnix != 0 {
		t.Fatalf("a person's connect is called a return: %#v", status)
	}
}

// A return held by "always" that ends with nothing to connect to: blocked, with the button; "always" turned down opens the
// network, as after any such session.
func TestAReturnWithoutASubscriptionUnderAlways(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "always")
	leftOn(t, store, true)
	fake.SetProfiles()
	fake.SetFailStartCode("no_subscription")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "no_subscription" })
	fake.SetProfiles(autoProfiles("p1", "p2")...) // there, and the engine still finds none
	manager.SubscriptionsChanged()
	waitForStarts(t, fake, 2)
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "no_subscription" })
	stops := fake.StopCount()
	turnKillSwitch(t, manager, store, "while")
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
	if fake.StopCount() == stops {
		t.Fatal("the network stayed closed")
	}
}

// A held session comes back and finds nothing to connect to: "while" has nothing to hold the network for. It opens, and the
// status is the "error" of an open network.
func TestAHeldReturnWithoutASubscriptionOpensTheNetwork(t *testing.T) {
	var sub atomic.Pointer[SubState]
	sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
	manager, subscription, fake, _ := refusedWhileUp(t, "while", &sub)
	stops := fake.StopCount()
	fake.SetFailStartCode("no_subscription")
	sub.Store(&SubState{Paths: "key", Plan: "april", Valid: true, Synced: 2})
	manager.SubscriptionsChanged()
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
	if fake.StopCount() == stops {
		t.Fatal("the network stayed closed")
	}
}

// The kill switch is turned down while the return runs: with "while" the attempt that began with the network closed ends with
// it closed, "off" opens the network at once and the return goes on so.
func TestTheKillSwitchTurnedDownDuringTheReturn(t *testing.T) {
	for _, to := range []string{"while", "off"} {
		t.Run(to, func(t *testing.T) {
			fake := &doorFake{slowFake: newSlowFake(2, "auth_rejected")}
			store := testSettings(t, "always")
			manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
			defer manager.Close()
			subscription, err := manager.Events().Subscribe([]string{"status"})
			if err != nil {
				t.Fatal(err)
			}
			defer subscription.Close()
			var sub atomic.Pointer[SubState]
			sub.Store(&SubState{Paths: "key", Plan: "march", Valid: true, Synced: 1})
			manager.SubState = func(engine.Target) SubState { return *sub.Load() }
			leftOn(t, store, true)
			fake.SetProfiles()
			fake.SetFailStartCode("no_subscription")
			if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
				t.Fatal(err)
			}
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "no_subscription" })
			fake.SetProfiles(autoProfiles("p1", "p2")...)
			fake.SetFailStartCode("")
			manager.SubscriptionsChanged()
			waitForStarts(t, fake.Fake, 2)
			turnKillSwitch(t, manager, store, to)
			fake.finish(t, manager)
			ended := waitForStatus(t, subscription.C, func(s Status) bool { return s.Error == "auth_rejected" })
			want, attempts := "blocked", 2
			if to == "off" {
				want, attempts = "error", 3
			}
			targets := fake.Targets()
			if len(targets) != attempts || !targets[1].Hold || targets[attempts-1].Hold != (to != "off") {
				t.Fatalf("the return went by %#v", targets)
			}
			if ended.State != want || fake.closed.Load() != (want == "blocked") {
				t.Fatalf("the network closed = %v and the status says %#v; want %s", fake.closed.Load(), ended, want)
			}
		})
	}
}

// A provider whose plan is another one at every refresh, and a key that stays refused: one attempt for a refresh, and none
// between them.
func TestOneAttemptForOneRefresh(t *testing.T) {
	manager, subscription, fake, store := comebackManager(t, "while")
	var refreshes atomic.Int64
	manager.SubState = func(engine.Target) SubState {
		n := refreshes.Load()
		return SubState{Paths: "key", Plan: time.Unix(n, 0).String(), Valid: true, Synced: n}
	}
	leftOn(t, store, true)
	fake.SetFailStartCode("auth_rejected")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
	for n := uint64(1); n <= 5; n++ {
		refreshes.Add(1)
		for range 3 { // the refresh, and signals that bring nothing
			manager.SubscriptionsChanged()
			staysPut(t, manager, fake, "error", n+1)
		}
	}
}
