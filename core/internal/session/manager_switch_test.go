package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

type holdOrderFake struct {
	*engine.Fake
	mu            sync.Mutex
	firstStart    context.Context
	holdSawActive bool
}

func (f *holdOrderFake) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	info, err := f.Fake.Start(ctx, target, report)
	if err == nil {
		f.mu.Lock()
		if f.firstStart == nil {
			f.firstStart = ctx
		}
		f.mu.Unlock()
	}
	return info, err
}

func (f *holdOrderFake) Hold() bool {
	f.mu.Lock()
	if f.firstStart != nil {
		select {
		case <-f.firstStart.Done():
		default:
			f.holdSawActive = true
		}
	}
	f.mu.Unlock()
	return f.Fake.Hold()
}

func TestConnectedServerSwitchKeepsKillSwitchHold(t *testing.T) {
	store := testSettings(t, "while")
	fake := engine.NewFake(engine.FakeConfig{})
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "first"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "connected" })
	holdsBefore := fake.HoldCount()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "second"}); err != nil {
		t.Fatal(err)
	}
	waitForStarts(t, fake, 2)
	targets := fake.Targets()
	if len(targets) != 2 || !targets[1].Hold || fake.HoldCount() <= holdsBefore {
		t.Fatalf("second attempt hold=%v; Hold calls=%d -> %d", len(targets) == 2 && targets[1].Hold, holdsBefore, fake.HoldCount())
	}
}

func TestSuccessfulConnectClearsAttemptCancelBeforeHold(t *testing.T) {
	store := testSettings(t, "while")
	fake := &holdOrderFake{Fake: engine.NewFake(engine.FakeConfig{})}
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "first"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "connected" })
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "second"}); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	sawActive := fake.holdSawActive
	fake.mu.Unlock()
	if !sawActive {
		t.Fatal("the completed attempt was cancelled before the engine held the network")
	}
}

func TestServerSwitchWhileTunnelIsVerifyingKeepsKillSwitchHold(t *testing.T) {
	store := testSettings(t, "while")
	fake := engine.NewFake(engine.FakeConfig{StepDelays: map[engine.Step]time.Duration{engine.StepVerify: time.Second}})
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "first"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "connecting" && s.Step == string(engine.StepVerify) })
	holdsBefore := fake.HoldCount()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "second"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for len(fake.Targets()) < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	targets := fake.Targets()
	if len(targets) != 2 || !targets[1].Hold || fake.HoldCount() <= holdsBefore {
		t.Fatalf("second attempt hold=%v; Hold calls=%d -> %d", len(targets) == 2 && targets[1].Hold, holdsBefore, fake.HoldCount())
	}
}

func TestConnectedServerSwitchWithKillSwitchOffStaysUnheld(t *testing.T) {
	store := testSettings(t, "off")
	fake := engine.NewFake(engine.FakeConfig{})
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "first"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "connected" })
	holdsBefore := fake.HoldCount()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "second"}); err != nil {
		t.Fatal(err)
	}
	waitForStarts(t, fake, 2)
	targets := fake.Targets()
	if len(targets) != 2 || targets[1].Hold || fake.HoldCount() != holdsBefore {
		t.Fatalf("second attempt hold=%v; Hold calls=%d -> %d", len(targets) == 2 && targets[1].Hold, holdsBefore, fake.HoldCount())
	}
}

// switched is a session that was up on p1 and was sent to another server; every attempt fails with code from then on.
func switched(t *testing.T, killSwitch, server, code string, console bool) (*Manager, *Subscription, *doorFake, *settings.Store) {
	t.Helper()
	fake := newDoorFake(0, console)
	store := testSettings(t, killSwitch)
	manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
	t.Cleanup(manager.Close)
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	connectTo(t, manager, "p1")
	waitForStatus(t, subscription.C, connected)
	fake.SetFailStartCode(code)
	connectTo(t, manager, server)
	return manager, subscription, fake, store
}

func connectTo(t *testing.T, manager *Manager, server string) {
	t.Helper()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: server, Protocol: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
}

func ended(s Status) bool { return s.State == "error" || s.State == "blocked" }

// The kill switch keeps the network closed for a change of the server. When the new one does not answer it is closed still:
// "blocked", which has the button that opens it, and "error" only where the network is open.
func TestAFailedSwitchSaysWhetherTheNetworkIsClosed(t *testing.T) {
	for _, c := range []struct {
		name, killSwitch, server string
		console                  bool
		want                     string
	}{
		{"while, a named server", "while", "p2", false, "blocked"},
		{"while, Auto", "while", "auto", false, "blocked"},
		{"off, a named server", "off", "p2", false, "error"},
		{"off, Auto", "off", "auto", false, "error"},
		{"while, a console run", "while", "p2", true, "error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			manager, subscription, fake, _ := switched(t, c.killSwitch, c.server, "no_server_answers", c.console)
			status := waitForStatus(t, subscription.C, ended)
			if closed := fake.closed.Load(); status.State != c.want || status.Error != "no_server_answers" || closed != (c.want == "blocked") {
				t.Fatalf("%s %s with the network closed = %v; want %s", status.State, status.Error, closed, c.want)
			}
			if c.server == "auto" && fake.StartCount() < 3 {
				t.Fatalf("Auto gave up after %d attempts in all", fake.StartCount())
			}
			if status, err := manager.Disconnect(context.Background()); err != nil || status.State != "off" || fake.closed.Load() {
				t.Fatalf("after a disconnect: %#v, %v, closed = %v", status, err, fake.closed.Load())
			}
		})
	}
	t.Run("always goes on trying", func(t *testing.T) {
		_, subscription, fake, _ := switched(t, "always", "p2", "no_server_answers", false)
		waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "reconnecting" && s.Error == "no_server_answers" })
		if !fake.closed.Load() {
			t.Fatal("the network is open")
		}
	})
}

// "Connect" after that is a reconnect, held and tried again without end: to the server the person chooses now, and a
// disconnect ends it and opens the network.
func TestConnectAfterAFailedSwitch(t *testing.T) {
	for _, server := range []string{"p2", "p3", "auto"} { // the same again, a third one, Auto
		t.Run(server, func(t *testing.T) {
			manager, subscription, fake, _ := switched(t, "while", "p2", "no_server_answers", false)
			waitForStatus(t, subscription.C, ended)
			manager.Resync("same")
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Resync == "same" })
			before := fake.StartCount()
			connectTo(t, manager, server)
			status := waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "reconnecting" })
			if server != "p2" && (status.Server != server || status.ServerID != "") {
				t.Fatalf("on the way to %s the status names %q, %q", server, status.Server, status.ServerID)
			}
			if status.Error != "" || status.Resync != "" {
				t.Fatalf("the status still tells of the attempt before: %q, %q", status.Error, status.Resync)
			}
			waitForStarts(t, fake.Fake, before+3)
			for _, target := range fake.Targets()[before:] {
				if target.Server != server || !target.Hold {
					t.Fatalf("an attempt went to %q, hold = %v", target.Server, target.Hold)
				}
			}
			status, err := manager.Disconnect(context.Background())
			if err != nil || status.State != "off" || fake.closed.Load() {
				t.Fatalf("after a disconnect: %#v, %v, closed = %v", status, err, fake.closed.Load())
			}
		})
	}
}

// Other paths from the panel are a reason for a new attempt from "blocked" as from "error".
func TestResyncAfterAFailedSwitch(t *testing.T) {
	manager, subscription, fake, _ := switched(t, "while", "p2", "no_server_answers", false)
	waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == "no_server_answers" })
	fake.SetFailStartCode("")
	manager.Resync("changed")
	if status := waitForStatus(t, subscription.C, connected); status.ServerID != "p2" {
		t.Fatalf("connected to %q", status.ServerID)
	}
}

// Another DNS server or packet size during a first connect needs a new attempt, and that one holds the network whatever the
// kill switch says.
func TestASettingChangedDuringAFirstConnect(t *testing.T) {
	for _, killSwitch := range []string{"off", "while"} {
		for key, value := range map[string]string{"dns": `"9.9.9.9"`, "mtu": `1300`} {
			t.Run(killSwitch+"/"+key, func(t *testing.T) {
				fake := newDoorFake(1, false)
				fake.SetFailing("p1")
				store := testSettings(t, killSwitch)
				manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
				defer manager.Close()
				subscription, err := manager.Events().Subscribe([]string{"status"})
				if err != nil {
					t.Fatal(err)
				}
				defer subscription.Close()
				connectTo(t, manager, "p1")
				waitForStarts(t, fake.Fake, 1)
				if _, err := store.Set(map[string]json.RawMessage{key: json.RawMessage(value)}); err != nil {
					t.Fatal(err)
				}
				manager.SettingsChanged()
				fake.finish(t, manager)
				if status := waitForStatus(t, subscription.C, ended); status.State != "blocked" || !fake.closed.Load() {
					t.Fatalf("%s %s with the network closed = %v; want blocked", status.State, status.Error, fake.closed.Load())
				}
				if killSwitch == "off" { // nothing of the settings asks for that hold now
					manager.SettingsChanged()
					if status := waitForStatus(t, subscription.C, ended); status.State != "error" || fake.closed.Load() {
						t.Fatalf("after another setting: %s with the network closed = %v", status.State, fake.closed.Load())
					}
					connectTo(t, manager, "p1")
					waitForStatus(t, subscription.C, ended)
					if targets := fake.Targets(); targets[len(targets)-1].Hold || fake.closed.Load() {
						t.Fatal("the next connect closed the network")
					}
				}
				if _, err := manager.Disconnect(context.Background()); err != nil || fake.closed.Load() {
					t.Fatalf("the network was not opened: %v", err)
				}
			})
		}
	}
}

// A connect writes last_on, so the settings change while its first attempt runs. That says nothing of the kill switch: a
// first connect stays as open as it began, for Auto's next paths and for another server picked before there is a tunnel.
func TestAFirstConnectStaysOpenWhenSettingsChange(t *testing.T) {
	begin := func(t *testing.T, server string) (*Manager, *Subscription, *doorFake) {
		fake := newDoorFake(1, false)
		fake.SetFailing("p1", "p2", "p3")
		manager := newManagerWithTimings(fake, testSettings(t, "while").Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
		t.Cleanup(manager.Close)
		subscription, err := manager.Events().Subscribe([]string{"status"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(subscription.Close)
		connectTo(t, manager, server)
		waitForStarts(t, fake.Fake, 1)
		manager.SettingsChanged()
		return manager, subscription, fake
	}
	check := func(t *testing.T, subscription *Subscription, fake *doorFake, attempts int) {
		t.Helper()
		status := waitForStatus(t, subscription.C, ended)
		if status.State != "error" || fake.closed.Load() || len(fake.Targets()) != attempts {
			t.Fatalf("%s %s with the network closed = %v after %d attempts", status.State, status.Error, fake.closed.Load(), len(fake.Targets()))
		}
		for i, target := range fake.Targets() {
			if target.Hold {
				t.Fatalf("attempt %d closed the network", i+1)
			}
		}
	}
	t.Run("Auto", func(t *testing.T) {
		manager, subscription, fake := begin(t, "auto")
		fake.finish(t, manager)
		check(t, subscription, fake, 3)
	})
	t.Run("another server", func(t *testing.T) {
		manager, subscription, fake := begin(t, "p1")
		connectTo(t, manager, "p2")
		check(t, subscription, fake, 2)
	})
}

// The kill switch turned off in the settings opens a "blocked" network, and the session has ended as it had: "error" with the
// same code. Turned down from "always" to "while" it leaves the network closed.
func TestTheKillSwitchTurnedOffOpensABlockedNetwork(t *testing.T) {
	for _, c := range []struct{ killSwitch, code string }{{"while", "no_server_answers"}, {"while", "auth_rejected"}, {"always", "auth_rejected"}} {
		t.Run(c.killSwitch+"/"+c.code, func(t *testing.T) {
			manager, subscription, fake, store := switched(t, c.killSwitch, "p2", c.code, false)
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "blocked" && s.Error == c.code })
			if c.killSwitch == "always" {
				setKillSwitch(t, store, "while")
				manager.SettingsChanged()
				if status, err := manager.Status(context.Background()); err != nil || status.State != "blocked" || !fake.closed.Load() {
					t.Fatalf("always to while: %s with the network closed = %v, %v", status.State, fake.closed.Load(), err)
				}
			}
			setKillSwitch(t, store, "off")
			manager.SettingsChanged()
			if status := waitForStatus(t, subscription.C, ended); status.State != "error" || status.Error != c.code || fake.closed.Load() {
				t.Fatalf("turned off: %s %s with the network closed = %v", status.State, status.Error, fake.closed.Load())
			}
			connectTo(t, manager, "p3")
			waitForStatus(t, subscription.C, ended)
			if targets := fake.Targets(); targets[len(targets)-1].Hold || fake.closed.Load() {
				t.Fatal("the next connect closed the network")
			}
		})
	}
}

// Turned off while a held change of the server is under way it opens the network at once, and the change goes on.
func TestTheKillSwitchTurnedOffDuringASwitch(t *testing.T) {
	fake := newDoorFake(2, false)
	store := testSettings(t, "while")
	manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	connectTo(t, manager, "p1")
	waitForStatus(t, subscription.C, connected)
	connectTo(t, manager, "p2")
	waitForStarts(t, fake.Fake, 2)
	if !fake.closed.Load() {
		t.Fatal("the change is not held: the test is not about it")
	}
	setKillSwitch(t, store, "off")
	manager.SettingsChanged()
	status := waitForStatus(t, subscription.C, connected)
	if targets := fake.Targets(); status.ServerID != "p2" || len(targets) != 3 || targets[2].Hold || fake.closed.Load() {
		t.Fatalf("on %s after %d attempts, the network closed = %v", status.ServerID, len(targets), fake.closed.Load())
	}
}

// The servers go from the subscription while the VPN is up: the network was held for the attempt that found nothing, and
// what the person connects to next is a first connect, open.
func TestConnectAfterTheServersWereGone(t *testing.T) {
	for _, killSwitch := range []string{"off", "while"} {
		t.Run(killSwitch, func(t *testing.T) {
			fake := newDoorFake(0, false)
			manager := newManagerWithTimings(fake, testSettings(t, killSwitch).Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
			defer manager.Close()
			subscription, err := manager.Events().Subscribe([]string{"status"})
			if err != nil {
				t.Fatal(err)
			}
			defer subscription.Close()
			connectTo(t, manager, "p1")
			waitForStatus(t, subscription.C, connected)
			fake.SetProfiles()
			fake.SetFailStartCode("no_subscription")
			fake.SetStale(true)
			manager.SubscriptionsChanged()
			if status := waitForStatus(t, subscription.C, ended); status.State != "error" || status.Error != "no_subscription" || fake.closed.Load() {
				t.Fatalf("%s %s with the network closed = %v", status.State, status.Error, fake.closed.Load())
			}
			fake.SetStale(false)
			fake.SetProfiles(autoProfiles("p2")...)
			fake.SetFailStartCode("no_server_answers")
			connectTo(t, manager, "p2")
			if status := waitForStatus(t, subscription.C, ended); status.State != "error" || fake.closed.Load() {
				t.Fatalf("the next connect: %s %s with the network closed = %v", status.State, status.Error, fake.closed.Load())
			}
		})
	}
}

// Nothing to connect to: the status says whether the network is closed, however the session came to it.
func TestNoServersSaysWhetherTheNetworkIsClosed(t *testing.T) {
	for _, c := range []struct {
		killSwitch string
		console    bool
		want       string
	}{{"always", false, "blocked"}, {"always", true, "error"}, {"while", false, "error"}, {"off", false, "error"}} {
		for _, way := range []string{"while connected", "at start", "a connect"} {
			t.Run(fmt.Sprintf("%s, console %v, %s", c.killSwitch, c.console, way), func(t *testing.T) {
				fake := newDoorFake(0, c.console)
				manager := newManagerWithTimings(fake, testSettings(t, c.killSwitch).Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
				defer manager.Close()
				subscription, err := manager.Events().Subscribe([]string{"status"})
				if err != nil {
					t.Fatal(err)
				}
				defer subscription.Close()
				if way == "while connected" {
					connectTo(t, manager, "p1")
					waitForStatus(t, subscription.C, connected)
				}
				fake.SetProfiles()
				fake.SetFailStartCode("no_subscription")
				fake.SetStale(true)
				switch way {
				case "while connected":
					manager.SubscriptionsChanged()
				case "at start":
					if _, err := manager.ConnectAtStart(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
						t.Fatal(err)
					}
				default:
					connectTo(t, manager, "p1")
				}
				status := waitForStatus(t, subscription.C, func(s Status) bool { return s.Error == "no_subscription" })
				if status.State != c.want || fake.closed.Load() != (c.want == "blocked") {
					t.Fatalf("%s with the network closed = %v; want %s", status.State, fake.closed.Load(), c.want)
				}
			})
		}
	}
}

// The subscription ends while the VPN is on, and its servers stop answering or refuse the key before a refresh takes them off
// the list. The network is closed for the retries; the first one that sees the empty list ends them.
func TestServersGoneWhileRetrying(t *testing.T) {
	for _, c := range []struct{ killSwitch, code, want string }{
		{"while", "no_server_answers", "error"},
		{"while", "auth_rejected", "error"},
		{"always", "no_server_answers", "blocked"}, // a refused key is "blocked" there at once
	} {
		t.Run(c.killSwitch+"/"+c.code, func(t *testing.T) {
			fake := newDoorFake(0, false)
			timing := defaultManagerTiming()
			timing.probeInterval, timing.probeRetryInterval, timing.probeFailureWindow = 10*time.Millisecond, 5*time.Millisecond, 10*time.Millisecond
			manager := newManagerWithTimings(fake, testSettings(t, c.killSwitch).Get, timing, []time.Duration{5 * time.Millisecond})
			defer manager.Close()
			subscription, err := manager.Events().Subscribe([]string{"status"})
			if err != nil {
				t.Fatal(err)
			}
			defer subscription.Close()
			connectTo(t, manager, "p1")
			waitForStatus(t, subscription.C, connected)
			fake.SetFailStartCode(c.code)
			fake.SetProbeErr(errors.New("dead"))
			waitForStatus(t, subscription.C, func(s Status) bool { return s.State == "reconnecting" && s.Error == c.code })
			if !fake.closed.Load() {
				t.Fatal("the retries leave the network open: the test is not about it")
			}
			fake.SetProfiles()
			fake.SetFailStartCode("no_subscription")
			manager.SubscriptionsChanged()
			status := waitForStatus(t, subscription.C, func(s Status) bool { return s.Error == "no_subscription" })
			if status.State != c.want || fake.closed.Load() != (c.want == "blocked") {
				t.Fatalf("%s with the network closed = %v; want %s", status.State, fake.closed.Load(), c.want)
			}
			staysPut(t, manager, fake.Fake, c.want, fake.StartCount())
		})
	}
}

// Held by "always" with no servers, also after a return that found none, a person's connect is a new one: the subscription is
// refreshed first, for it may have been renewed, and Auto is Auto, not the server named before. Without a renewal it ends as
// it was, and the network is closed all along.
func TestConnectFromAHoldWithoutServers(t *testing.T) {
	for _, returned := range []bool{false, true} {
		for _, renewed := range []bool{false, true} {
			t.Run(fmt.Sprintf("after a return %v, renewed %v", returned, renewed), func(t *testing.T) {
				fake := newDoorFake(0, false)
				store := testSettings(t, "always")
				leftOn(t, store, true)
				manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{5 * time.Millisecond})
				defer manager.Close()
				var gone atomic.Bool
				var refreshes atomic.Int32
				manager.BeforeConnect = func(context.Context, engine.Target) {
					if !gone.Load() {
						return
					}
					refreshes.Add(1)
					if renewed { // and nobody knew
						fake.SetStale(false)
						fake.SetProfiles(autoProfiles("p1", "p2")...)
						fake.SetFailStartCode("")
					}
				}
				subscription, err := manager.Events().Subscribe([]string{"status"})
				if err != nil {
					t.Fatal(err)
				}
				defer subscription.Close()
				noServers := func(s Status) bool { return s.State == "blocked" && s.Error == "no_subscription" }
				connectTo(t, manager, "p1")
				waitForStatus(t, subscription.C, connected)
				stops := fake.StopCount()
				fake.SetProfiles()
				fake.SetFailStartCode("no_subscription")
				fake.SetStale(true)
				manager.SubscriptionsChanged()
				waitForStatus(t, subscription.C, noServers)
				if returned {
					fake.SetProfiles(autoProfiles("p1")...) // there, and the engine finds none
					manager.SubscriptionsChanged()
					waitForStarts(t, fake.Fake, 3)
					waitForStatus(t, subscription.C, noServers)
				}
				gone.Store(true)
				starts := fake.StartCount()
				connectTo(t, manager, "auto")
				if renewed {
					if status := waitForStatus(t, subscription.C, connected); status.RenewedUnix != 0 {
						t.Fatalf("a person's connect is called a return: %#v", status)
					}
				} else {
					waitForStatus(t, subscription.C, noServers)
					staysPut(t, manager, fake.Fake, "blocked", starts+1)
				}
				targets := fake.Targets()
				if last := targets[len(targets)-1]; last.Server != "auto" || !last.Hold || refreshes.Load() != 1 {
					t.Fatalf("%d refreshes, then an attempt on %#v", refreshes.Load(), last)
				}
				if fake.StopCount() != stops || !fake.closed.Load() {
					t.Fatal("the network was opened")
				}
			})
		}
	}
}
