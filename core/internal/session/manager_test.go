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
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

func TestSessionScenarios(t *testing.T) {
	tests := []struct {
		name string
		run  func(*testing.T)
	}{
		{name: "connect disconnect event order", run: testConnectDisconnectEventOrder},
		{name: "replace connecting attempt", run: testConnectingAttemptIsReplaced},
		{name: "engine failure code", run: testEngineFailureSetsErrorCode},
		{name: "missing engine", run: testMissingEngineReturnsNoSubscription},
		{name: "dead tunnel reconnects with event order", run: testDeadTunnelReconnectsWithEventOrder},
		{name: "fatal retry blocks and connect retries", run: testFatalRetryBlocksAndConnectRetries},
		{name: "route change makes probe failure immediate", run: testRouteChangeMakesProbeFailureImmediate},
		{name: "one failed probe recovers without status change", run: testOneProbeFailureRecoversWithoutStatusChange},
		{name: "probe failures beyond the window reconnect", run: testProbeFailuresBeyondWindowReconnect},
		{name: "received tunnel bytes prevent reconnect", run: testReceivedTunnelBytesPreventReconnect},
		{name: "short sleep probes immediately with short patience", run: testShortSleepProbesImmediately},
		{name: "long sleep reconnects at once", run: testLongSleepReconnects},
		{name: "disconnect cancels retry wait", run: testDisconnectCancelsRetryWait},
		{name: "always holds at start and through disconnect", run: testAlwaysHoldsAtStartAndDisconnect},
		{name: "always failed connect retries while the network is held", run: testAlwaysFailedConnectRetries},
		{name: "always network event starts the next attempt", run: testAlwaysNetworkEventStartsAttempt},
		{name: "always fatal failure blocks without retries", run: testAlwaysFatalFailureBlocks},
		{name: "boot connect retries, a human connect does not", run: testBootConnectRetries},
		{name: "a human connect over a waiting boot connect", run: testBootConnectGivesWayToAHuman},
		{name: "no_subscription stops the engine and ends in error", run: testNoSubscriptionStopsTheEngine},
		{name: "a resync reports its result and a changed one retries at once", run: testResyncRetriesWhenChanged},
		{name: "a changed resync gives an ended first connect one new attempt", run: testResyncRestartsEndedConnect},
		{name: "the rule-selected allowlist path keeps its mark when the session ends", run: testWhitelistByRuleKeepsMarkOnError},
		{name: "always unavailable hold is not reported as blocked", run: testAlwaysUnavailableHoldIsNotBlocked},
		{name: "settings changes apply hold transitions", run: testSettingsChangesApplyHoldTransitions},
		{name: "off reconnect does not hold", run: testOffReconnectDoesNotHold},
		{name: "connected settings reapply firewall", run: testConnectedSettingsReapplyFirewall},
		{name: "route rules and list refresh do not reconnect", run: testRouteChangesDoNotReconnect},
		{name: "only AmneziaWG path transition reconnects", run: testOnlyAWGPathTransitionReconnects},
		{name: "next server after two failures, wrapping around", run: testNextServerAfterTwoFailures},
		{name: "whitelist auto switches after the ordinary round", run: testWhitelistAutoSwitchesAfterRound},
		{name: "whitelist hint rises and clears", run: testWhitelistHintRisesAndClears},
		{name: "subscription changes clear the whitelist hint", run: testWhitelistHintClearsOnSubscriptionChange},
		{name: "a failed first connect offers the whitelist path", run: testWhitelistHintAfterFailedFirstConnect},
		{name: "fastest: the third attempt goes to the quickest server", run: testFastestServerAfterTwoFailures},
		{name: "fastest with no answer falls back to the ring order", run: testFastestWithoutAnswerUsesRing},
		{name: "reconnect keeps the same server", run: testReconnectKeepsTheServer},
		{name: "next needs another server", run: testNextNeedsAnotherServer},
		{name: "first connect failure does not move on", run: testFirstConnectFailureStays},
		{name: "user connect after a switch goes to the chosen server", run: testConnectAfterSwitchGoesToChosen},
		{name: "dns and mtu changes restart the attempt", run: testDNSAndMTUChangesReconnect},
	}
	for _, test := range tests {
		t.Run(test.name, test.run)
	}
}

func TestProbeIsDead(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	if probeIsDead(now.Add(19*time.Second), now, 0, 0, time.Time{}, 5, 20*time.Second, 30*time.Second) {
		t.Fatal("probe streak was dead before 20 seconds")
	}
	if !probeIsDead(now.Add(20*time.Second), now, 0, 0, time.Time{}, 5, 20*time.Second, 30*time.Second) {
		t.Fatal("probe streak was not dead after 20 seconds")
	}
	if !probeIsDead(now.Add(5*time.Second), now, 0, 0, now, 2, 20*time.Second, 30*time.Second) {
		t.Fatal("two failures after a recent network event were not dead")
	}
	if probeIsDead(now.Add(5*time.Second), now, 0, 1024, now, 5, 20*time.Second, 30*time.Second) {
		t.Fatal("received tunnel bytes did not suppress the dead decision")
	}
	if probeIsDead(now.Add(31*time.Second), now.Add(15*time.Second), 0, 0, now, 1, 20*time.Second, 30*time.Second) {
		t.Fatal("old network event incorrectly used short patience")
	}
}

func testRouteChangesDoNotReconnect(t *testing.T) {
	store := testSettings(t, "off")
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	var available atomic.Bool
	var version atomic.Uint64
	routeState := RouteState{
		Effective: func(configured settings.Settings) string {
			if configured.RouteMode == "smart" && configured.RouteRegion == "ru" && available.Load() {
				return "smart:ru"
			}
			return "all"
		},
		Snapshot: func() geo.Routes {
			configured := store.Get()
			effective := "none"
			if available.Load() {
				effective = "ru"
			}
			return geo.Routes{Mode: configured.RouteMode, Region: configured.RouteRegion, Effective: effective, Available: available.Load(), Version: version.Load()}
		},
	}
	manager := NewManager(fake, store.Get, routeState)
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "server-a"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if _, err := store.Set(map[string]json.RawMessage{
		"route_mode":   json.RawMessage(`"smart"`),
		"route_region": json.RawMessage(`"ru"`),
	}); err != nil {
		t.Fatal(err)
	}
	manager.SettingsChanged()
	time.Sleep(25 * time.Millisecond)
	if fake.StartCount() != 1 {
		t.Fatalf("unavailable region caused reconnect: starts=%d", fake.StartCount())
	}
	available.Store(true)
	manager.SettingsChanged()
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" && status.Route == "smart:ru" })
	if got := fake.StartCount(); got != 1 {
		t.Fatalf("region availability caused reconnect: starts=%d", got)
	}
	version.Add(1)
	manager.RoutesChanged()
	time.Sleep(25 * time.Millisecond)
	if got := fake.StartCount(); got != 1 {
		t.Fatalf("region-list refresh caused reconnect: starts=%d", got)
	}
}

func testOnlyAWGPathTransitionReconnects(t *testing.T) {
	store := testSettings(t, "off")
	path := func(configured settings.Settings, target engine.Target, protocol string) string {
		if protocol == "" || protocol == "auto" {
			protocol = target.Protocol
		}
		if protocol == "awg" && configured.RouteMode == "all" {
			return "native"
		}
		return "forwarder"
	}
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	manager := NewManager(fake, store.Get, RouteState{Path: path})
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "server-a", Protocol: "awg"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "connected" })
	setRouteMode(t, store, "smart")
	manager.SettingsChanged()
	waitForStarts(t, fake, 2)
	waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "connected" })
	if targets := fake.Targets(); len(targets) != 2 || !targets[1].Hold {
		t.Fatalf("AWG path transition targets = %#v; want held reconnect", targets)
	}
	setRouteMode(t, store, "selected")
	manager.SettingsChanged()
	time.Sleep(25 * time.Millisecond)
	if got := fake.StartCount(); got != 2 {
		t.Fatalf("smart-to-selected change reconnected AWG: starts=%d", got)
	}

	hy2Settings := testSettings(t, "off")
	hy2 := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	hy2Manager := NewManager(hy2, hy2Settings.Get, RouteState{Path: path})
	defer hy2Manager.Close()
	if _, err := hy2Manager.Connect(context.Background(), engine.Target{Server: "server-b", Protocol: "hysteria2"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, hy2Manager, func(status Status) bool { return status.State == "connected" })
	setRouteMode(t, hy2Settings, "selected")
	hy2Manager.SettingsChanged()
	time.Sleep(25 * time.Millisecond)
	if got := hy2.StartCount(); got != 1 {
		t.Fatalf("Hysteria2 route change reconnected: starts=%d", got)
	}
}

// The mode of the routes changes while the VPN comes up as before: the actor hears of the change only after that, or hears
// in time but does not know yet that Auto has picked AmneziaWG, whose way depends on the mode. Without another way there is
// no new attempt, but the region is looked for again, as the start has cleared it.
func TestRouteModeChangesAsTheVPNComesUp(t *testing.T) {
	for _, test := range []struct {
		name, protocol, from, to string
		told                     bool // before it is up
		starts                   uint64
	}{
		{"another way, heard after", "awg", "all", "smart", false, 2},
		{"another way, heard before the pick is known", "awg", "all", "smart", true, 2},
		{"the same way, heard after", "awg", "selected", "smart", false, 1},
		{"the same way, heard before", "hysteria2", "all", "smart", true, 1},
		{"no change", "awg", "all", "all", true, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := testSettings(t, "while")
			setRouteMode(t, store, test.from)
			fake := &slowFake{engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond}), 1, make(chan struct{})}
			profiles := autoProfiles("p1")
			profiles[0].Protocol = test.protocol
			fake.SetProfiles(profiles...)
			looked := make(chan struct{}, 8)
			manager := NewManager(fake, store.Get, RouteState{
				Path: func(configured settings.Settings, _ engine.Target, protocol string) string {
					if protocol == "awg" && configured.RouteMode == "all" {
						return "native"
					}
					return "forwarder"
				},
				Refresh: func(changed func()) { looked <- struct{}{}; changed() },
			})
			defer manager.Close()
			look := func() {
				t.Helper()
				select {
				case <-looked:
				case <-time.After(5 * time.Second):
					t.Fatal("the region was not looked for")
				}
			}
			connectAuto(t, manager)
			waitForStarts(t, fake.Fake, 1)
			setRouteMode(t, store, test.to)
			if test.told {
				manager.SettingsChanged()
				if test.from != test.to {
					look()
				}
			}
			fake.finish(t, manager)
			if test.starts == 2 {
				waitForStarts(t, fake.Fake, 2)
			}
			if test.from != test.to {
				look()
			}
			waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "connected" })
			manager.SettingsChanged()
			staysPut(t, manager, fake.Fake, "connected", test.starts)
			if len(looked) != 0 {
				t.Fatal("the region was looked for again and again")
			}
			if targets := fake.Targets(); test.starts == 2 && !targets[1].Hold {
				t.Fatalf("the network was open on the way: %+v", targets)
			}
		})
	}
}

// routedFake comes up with the routes it is told, one attempt after another, whatever the settings are.
type routedFake struct {
	*engine.Fake
	routes []string
}

func (f *routedFake) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	info, err := f.Fake.Start(ctx, target, report)
	info.Route = f.routes[min(int(f.StartCount()), len(f.routes))-1]
	return info, err
}

// The mode changed between the look of the session and that of the engine, and back again before the VPN was up: only the
// route that the engine came up with tells of it.
func TestRouteModeThatTheEngineFound(t *testing.T) {
	for _, test := range []struct {
		mode, route string // of the settings
		found       string // by the first attempt
		starts      uint64
	}{
		{"vpn", "all", "smart:ru", 2},
		{"vpn", "smart", "all", 2},
		{"vpn", "all", "bypass", 2},
		{"bypass", "all", "all", 2},
		{"vpn", "smart", "smart:ru", 1},
		{"vpn", "all", "all", 1},
	} {
		t.Run(test.mode+" "+test.route+" found "+test.found, func(t *testing.T) {
			store := testSettings(t, "while")
			setRouteMode(t, store, test.route)
			if _, err := store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"` + test.mode + `"`)}); err != nil {
				t.Fatal(err)
			}
			after := test.route
			if test.mode == "bypass" {
				after = "bypass"
			}
			fake := &routedFake{engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond}), []string{test.found, after}}
			manager := NewManager(fake, store.Get, RouteState{Path: func(configured settings.Settings, _ engine.Target, _ string) string {
				if configured.Mode == "bypass" {
					return "bypass"
				}
				if configured.RouteMode == "all" {
					return "native"
				}
				return "forwarder"
			}})
			defer manager.Close()
			if _, err := manager.Connect(context.Background(), engine.Target{Server: "server-a", Protocol: "awg"}); err != nil {
				t.Fatal(err)
			}
			waitForStarts(t, fake.Fake, test.starts)
			waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "connected" })
			staysPut(t, manager, fake.Fake, "connected", test.starts)
		})
	}
}

func setRouteMode(t *testing.T, store *settings.Store, mode string) {
	t.Helper()
	encoded, err := json.Marshal(mode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set(map[string]json.RawMessage{"route_mode": encoded}); err != nil {
		t.Fatal(err)
	}
}

func waitForStarts(t *testing.T, fake *engine.Fake, want uint64) {
	t.Helper()
	deadline := time.After(time.Second)
	for fake.StartCount() < want {
		select {
		case <-deadline:
			t.Fatalf("engine starts = %d; want at least %d", fake.StartCount(), want)
		case <-time.After(time.Millisecond):
		}
	}
}

func testAlwaysHoldsAtStartAndDisconnect(t *testing.T) {
	store := testSettings(t, "always")
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	status, err := manager.Status(context.Background())
	if err != nil || status.State != "blocked" || status.Error != "kill_switch" {
		t.Fatalf("startup status = %#v, %v; want blocked/kill_switch", status, err)
	}
	if got := fake.HoldCount(); got != 1 {
		t.Fatalf("startup Hold() calls = %d, want 1", got)
	}
	status, err = manager.Disconnect(context.Background())
	if err != nil || status.State != "blocked" || status.Error != "kill_switch" {
		t.Fatalf("Disconnect() = %#v, %v; want blocked/kill_switch", status, err)
	}
	status, err = manager.Connect(context.Background(), engine.Target{Server: "server-a"})
	if err != nil || status.State != "connecting" {
		t.Fatalf("Connect() = %#v, %v; want normal connect", status, err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if targets := fake.Targets(); len(targets) != 1 || !targets[0].Hold {
		t.Fatalf("Start targets = %#v, want Hold true", targets)
	}
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := receiveStatus(t, subscription.C); got.State != "blocked" || got.Error != "kill_switch" {
		t.Fatalf("disconnect event = %#v, want blocked/kill_switch", got)
	}
	fake.SetFailStartCode("offline")
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "server-b"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Error == "offline" })
}

func retryManager(t *testing.T, fake *engine.Fake, killSwitch string, backoff time.Duration) (*Manager, *Subscription) {
	t.Helper()
	store := testSettings(t, killSwitch)
	timing := defaultManagerTiming()
	timing.probeInterval = time.Hour
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{backoff})
	t.Cleanup(manager.Close)
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	return manager, subscription
}

// A first connect that fails while the network is held (Wi-Fi not back yet after a wake) is retried, not left for a button.
func testAlwaysFailedConnectRetries(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "offline"})
	manager, subscription := retryManager(t, fake, "always", 5*time.Millisecond)
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Error == "offline" })
	waitForStarts(t, fake, 2)
	fake.SetFailStartCode("")
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	for _, target := range fake.Targets() {
		if !target.Hold {
			t.Fatal("an attempt did not hold the network")
		}
	}
}

func testAlwaysNetworkEventStartsAttempt(t *testing.T) {
	changed := make(chan struct{}, 1)
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "offline", Changed: changed})
	manager, subscription := retryManager(t, fake, "always", time.Hour)
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Error == "offline" })
	fake.SetFailStartCode("")
	changed <- struct{}{}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if got := fake.StartCount(); got != 2 {
		t.Fatalf("Start() calls = %d, want the failed attempt and the one the event started", got)
	}
}

// The refusals that do not pass are not retried: the network stays held and the status says why.
func testAlwaysFatalFailureBlocks(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "auth_rejected"})
	manager, subscription := retryManager(t, fake, "always", 5*time.Millisecond)
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "blocked" && status.Error == "auth_rejected" })
	time.Sleep(50 * time.Millisecond)
	if got := fake.StartCount(); got != 1 {
		t.Fatalf("Start() calls = %d, want no automatic retry", got)
	}
}

// The service's own connect at boot waits for the network (open, with no hold); a human's connect shows the error.
func testBootConnectRetries(t *testing.T) {
	changed := make(chan struct{}, 1)
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "offline", Changed: changed})
	manager, subscription := retryManager(t, fake, "while", time.Hour)
	if _, err := manager.ConnectAtStart(context.Background(), engine.Target{Server: "server-a"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Error == "offline" })
	fake.SetFailStartCode("")
	changed <- struct{}{}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if got := fake.StartCount(); got != 2 {
		t.Fatalf("Start() calls = %d, want the failed attempt and the one the network event started", got)
	}
	for _, target := range fake.Targets() {
		if target.Hold {
			t.Fatal("a boot attempt held the network")
		}
	}

	human := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "offline"})
	byHuman, events := retryManager(t, human, "while", 5*time.Millisecond)
	if _, err := byHuman.Connect(context.Background(), engine.Target{Server: "server-a"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, events.C, func(status Status) bool { return status.State == "error" && status.Error == "offline" })
	time.Sleep(50 * time.Millisecond)
	if got := human.StartCount(); got != 1 {
		t.Fatalf("Start() calls = %d, want no retry of a human's connect", got)
	}
}

// A human who connects over a waiting boot connect gets an ordinary first connect.
func testBootConnectGivesWayToAHuman(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "offline"})
	manager, subscription := retryManager(t, fake, "while", time.Hour)
	if _, err := manager.ConnectAtStart(context.Background(), engine.Target{Server: "server-a"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" })
	status, err := manager.Connect(context.Background(), engine.Target{Server: "server-a"})
	if err != nil || status.State != "connecting" {
		t.Fatalf("Connect() = %#v, %v; want a first connect", status, err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "error" && status.Error == "offline" })
}

// There is nothing to connect to: the hold of the attempt is let go (the engine is stopped) and the session ends in
// error with the code, however it was started.
func testNoSubscriptionStopsTheEngine(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "no_subscription"})
	manager, subscription := retryManager(t, fake, "while", 5*time.Millisecond)
	if _, err := manager.Resume(context.Background(), engine.Target{Server: "gone"}); err != nil {
		t.Fatal(err)
	}
	status := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "error" })
	if status.Error != "no_subscription" || fake.StopCount() == 0 {
		t.Fatalf("status = %#v, Stop() calls = %d; want error/no_subscription with the engine stopped", status, fake.StopCount())
	}
	time.Sleep(30 * time.Millisecond)
	if got := fake.StartCount(); got != 1 {
		t.Fatalf("Start() calls = %d, want no retry", got)
	}

	// "always" keeps the network closed while the VPN is off: held again, and the status says so
	held := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "no_subscription"})
	always, events := retryManager(t, held, "always", 5*time.Millisecond)
	if _, err := always.Resume(context.Background(), engine.Target{Server: "gone"}); err != nil {
		t.Fatal(err)
	}
	status = waitForStatus(t, events.C, func(status Status) bool { return status.Error == "no_subscription" })
	if status.State != "blocked" || held.StopCount() != 0 || held.HoldCount() < 3 {
		t.Fatalf("status = %#v, Stop() calls = %d, Hold() calls = %d; want blocked with the hold kept", status, held.StopCount(), held.HoldCount())
	}
}

func testAlwaysUnavailableHoldIsNotBlocked(t *testing.T) {
	store := testSettings(t, "always")
	holdResult := false
	fake := engine.NewFake(engine.FakeConfig{HoldResult: &holdResult, FailStartCode: "offline"})
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	status, err := manager.Status(context.Background())
	if err != nil || status.State != "off" {
		t.Fatalf("startup status = %#v, %v; want ordinary off", status, err)
	}
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	status = waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "error" })
	if status.Error != "offline" {
		t.Fatalf("failure status = %#v, want ordinary error/offline", status)
	}
	if got := fake.HoldCount(); got < 2 {
		t.Fatalf("Hold() calls = %d, want startup and failed attempt", got)
	}
}

func testSettingsChangesApplyHoldTransitions(t *testing.T) {
	store := testSettings(t, "while")
	fake := engine.NewFake(engine.FakeConfig{})
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	setKillSwitch(t, store, "always")
	manager.SettingsChanged()
	status := waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "blocked" })
	if status.Error != "kill_switch" {
		t.Fatalf("status = %#v, want blocked/kill_switch", status)
	}
	setKillSwitch(t, store, "while")
	manager.SettingsChanged()
	status = waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "off" })
	if status.Error != "" {
		t.Fatalf("status after leaving always = %#v, want off", status)
	}
}

func testOffReconnectDoesNotHold(t *testing.T) {
	store := testSettings(t, "off")
	changed := make(chan struct{}, 1)
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, Changed: changed})
	timing := defaultManagerTiming()
	timing.probeInterval = time.Hour
	timing.probeRetryInterval = 5 * time.Millisecond
	timing.probeFailureWindow = time.Hour
	timing.networkEventGrace = time.Second
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{time.Second})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	fake.SetProbeErr(errors.New("dead tunnel"))
	changed <- struct{}{}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" })
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if targets := fake.Targets(); len(targets) != 2 || targets[0].Hold || targets[1].Hold {
		t.Fatalf("Start targets = %#v, want unheld initial and retry", targets)
	}
}

func testConnectedSettingsReapplyFirewall(t *testing.T) {
	store := testSettings(t, "while")
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if _, err := store.Set(map[string]json.RawMessage{"lan": json.RawMessage(`false`)}); err != nil {
		t.Fatal(err)
	}
	manager.SettingsChanged()
	deadline := time.After(time.Second)
	for fake.ReapplyCount() == 0 {
		select {
		case <-deadline:
			t.Fatal("Reapply() was not called")
		case <-time.After(time.Millisecond):
		}
	}
}

func testSettings(t *testing.T, killSwitch string) *settings.Store {
	t.Helper()
	store, err := settings.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if killSwitch != "while" {
		setKillSwitch(t, store, killSwitch)
	}
	return store
}

func setKillSwitch(t *testing.T, store *settings.Store, value string) {
	t.Helper()
	if _, err := store.Set(map[string]json.RawMessage{"kill_switch": json.RawMessage(`"` + value + `"`)}); err != nil {
		t.Fatal(err)
	}
}

func waitForManagerStatus(t *testing.T, manager *Manager, match func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		status, err := manager.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if match(status) {
			return status
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out waiting for manager status")
	return Status{}
}

func waitForProbeCount(t *testing.T, fake *engine.Fake, want uint64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fake.ProbeCount() >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("Probe() calls = %d, want at least %d", fake.ProbeCount(), want)
}

func testConnectDisconnectEventOrder(t *testing.T) {
	manager := NewManager(engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond}), settings.Defaults)
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()

	status, err := manager.Connect(context.Background(), engine.Target{Server: "auto", Protocol: "auto"})
	if err != nil || status.State != "connecting" {
		t.Fatalf("Connect() = %#v, %v; want connecting", status, err)
	}
	want := []struct{ state, step string }{
		{"connecting", "resolve"},
		{"connecting", "handshake"},
		{"connecting", "tunnel"},
		{"connecting", "verify"},
		{"connected", ""},
	}
	for _, expected := range want {
		got := receiveStatus(t, subscription.C)
		if got.State != expected.state || got.Step != expected.step {
			t.Fatalf("status event = %q/%q, want %q/%q", got.State, got.Step, expected.state, expected.step)
		}
	}

	status, err = manager.Disconnect(context.Background())
	if err != nil || status.State != "off" {
		t.Fatalf("Disconnect() = %#v, %v; want off", status, err)
	}
	if got := receiveStatus(t, subscription.C); got.State != "off" || got.SinceUnix != 0 {
		t.Fatalf("disconnect event = %#v, want zero off status", got)
	}
}

func testConnectingAttemptIsReplaced(t *testing.T) {
	manager := NewManager(engine.NewFake(engine.FakeConfig{StepDelay: 35 * time.Millisecond}), settings.Defaults)
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()

	if _, err := manager.Connect(context.Background(), engine.Target{Server: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "second"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case event, ok := <-subscription.C:
			if !ok {
				t.Fatal("status subscription closed before connection completed")
			}
			status := event.Data.(Status)
			if status.State == "connected" {
				if status.Server != "second" || status.Protocol != "auto" {
					t.Fatalf("connected server = %q, want replacement target", status.Server)
				}
				return
			}
		case <-deadline:
			t.Fatal("replacement did not connect")
		}
	}
}

func testEngineFailureSetsErrorCode(t *testing.T) {
	manager := NewManager(engine.NewFake(engine.FakeConfig{FailAt: engine.StepHandshake, FailCode: "offline"}), settings.Defaults)
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case event := <-subscription.C:
			status := event.Data.(Status)
			if status.State == "error" {
				if status.Error != "offline" || status.Step != "" {
					t.Fatalf("failure status = %#v", status)
				}
				return
			}
		case <-deadline:
			t.Fatal("engine failure status was not published")
		}
	}
}

func testMissingEngineReturnsNoSubscription(t *testing.T) {
	manager := NewManager(nil, settings.Defaults)
	defer manager.Close()
	status, err := manager.Connect(context.Background(), engine.Target{})
	codeError, ok := err.(*CodeError)
	if !ok || codeError.Code != "no_subscription" {
		t.Fatalf("Connect() error = %#v, want no_subscription", err)
	}
	if status.State != "error" || status.Error != "no_subscription" {
		t.Fatalf("Connect() status = %#v, want no_subscription error", status)
	}
}

func testDeadTunnelReconnectsWithEventOrder(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: 5 * time.Millisecond})
	timing := defaultManagerTiming()
	timing.probeInterval = 5 * time.Millisecond
	timing.probeRetryInterval = 5 * time.Millisecond
	timing.probeFailureWindow = 25 * time.Millisecond
	manager := newManagerWithTimings(fake, settings.Defaults, timing, []time.Duration{10 * time.Millisecond})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()

	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })

	fake.SetProbeErr(errors.New("tunnel is dead"))
	got := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Step == "" })
	if got.Error != "" {
		t.Fatalf("first reconnect status error = %q, want empty before an attempt fails", got.Error)
	}
	fake.SetProbeErr(nil)
	for _, expected := range []struct{ state, step string }{
		{"reconnecting", "resolve"},
		{"reconnecting", "handshake"},
		{"reconnecting", "tunnel"},
		{"reconnecting", "verify"},
		{"connected", ""},
	} {
		got := receiveStatus(t, subscription.C)
		if got.State != expected.state || got.Step != expected.step {
			t.Fatalf("reconnect status event = %q/%q, want %q/%q", got.State, got.Step, expected.state, expected.step)
		}
	}
	targets := fake.Targets()
	if len(targets) != 2 || targets[0].Hold || !targets[1].Hold {
		t.Fatalf("Start targets = %#v, want initial open attempt then held retry", targets)
	}
}

func testFatalRetryBlocksAndConnectRetries(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	timing := defaultManagerTiming()
	timing.probeInterval = 5 * time.Millisecond
	timing.probeRetryInterval = 2 * time.Millisecond
	timing.probeFailureWindow = time.Millisecond
	timing.refusalPatience = 30 * time.Millisecond // refused for longer than this: given up
	manager := newManagerWithTimings(fake, settings.Defaults, timing, []time.Duration{10 * time.Millisecond})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "server-a", Protocol: "awg"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	fake.SetFailStartCode("auth_rejected")
	fake.SetProbeErr(errors.New("tunnel is dead"))
	// not at the first refusal: the session keeps reconnecting, with the reason shown
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Error == "auth_rejected" })
	blocked := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "blocked" })
	if blocked.Error != "auth_rejected" {
		t.Fatalf("blocked status error = %q, want auth_rejected", blocked.Error)
	}

	fake.SetFailStartCode("")
	fake.SetProbeErr(nil)
	status, err := manager.Connect(context.Background(), engine.Target{})
	if err != nil || status.State != "reconnecting" {
		t.Fatalf("Connect() from blocked = %#v, %v; want reconnecting", status, err)
	}
	connected := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if connected.Server != "server-a" || connected.Protocol != "awg" {
		t.Fatalf("manual retry connected to %q/%q, want retained target", connected.Server, connected.Protocol)
	}
	status, err = manager.Disconnect(context.Background())
	if err != nil || status.State != "off" {
		t.Fatalf("Disconnect() = %#v, %v; want off", status, err)
	}
	targets := fake.Targets()
	// the first, then held retries while the refusal is given time, then the manual one
	if len(targets) < 3 || targets[0].Hold || !targets[1].Hold || !targets[len(targets)-1].Hold {
		t.Fatalf("Start targets = %#v, want held automatic and manual retries", targets)
	}
}

func testRouteChangeMakesProbeFailureImmediate(t *testing.T) {
	changed := make(chan struct{}, 1)
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, Changed: changed})
	timing := defaultManagerTiming()
	timing.probeInterval = time.Hour
	timing.probeRetryInterval = 5 * time.Millisecond
	timing.probeFailureWindow = time.Hour
	timing.networkEventGrace = time.Second
	manager := newManagerWithTimings(fake, settings.Defaults, timing, []time.Duration{time.Second})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	fake.SetProbeErr(errors.New("tunnel is dead"))
	changed <- struct{}{}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" })
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if got := fake.ProbeCount(); got != 2 {
		t.Fatalf("Probe() calls = %d, want two route-triggered failures", got)
	}
	targets := fake.Targets()
	if len(targets) != 2 || !targets[1].Hold {
		t.Fatalf("Start targets = %#v, want a held retry", targets)
	}
}

func testOneProbeFailureRecoversWithoutStatusChange(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{
		StepDelay: time.Millisecond,
		ProbeErrs: []error{errors.New("transient probe loss"), nil},
	})
	timing := defaultManagerTiming()
	timing.probeInterval = 10 * time.Millisecond
	timing.probeRetryInterval = 5 * time.Millisecond
	timing.probeFailureWindow = 100 * time.Millisecond
	manager := newManagerWithTimings(fake, settings.Defaults, timing, []time.Duration{time.Second})
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "connected" })
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	waitForProbeCount(t, fake, 2)
	select {
	case event := <-subscription.C:
		t.Fatalf("unexpected status change after a failed probe and recovery: %#v", event.Data)
	case <-time.After(20 * time.Millisecond):
	}
	status, err := manager.Status(context.Background())
	if err != nil || status.State != "connected" {
		t.Fatalf("status after recovery = %#v, %v; want connected", status, err)
	}
}

func testProbeFailuresBeyondWindowReconnect(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, ProbeErr: errors.New("dead tunnel")})
	timing := defaultManagerTiming()
	timing.probeInterval = 5 * time.Millisecond
	timing.probeRetryInterval = 5 * time.Millisecond
	timing.probeFailureWindow = 25 * time.Millisecond
	timing.networkEventGrace = time.Second
	manager := newManagerWithTimings(fake, settings.Defaults, timing, []time.Duration{time.Second})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" })
	fake.SetProbeErr(nil)
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	targets := fake.Targets()
	if len(targets) != 2 || !targets[1].Hold {
		t.Fatalf("Start targets = %#v, want held reconnect after sustained probe failures", targets)
	}
}

func testReceivedTunnelBytesPreventReconnect(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, ProbeErr: errors.New("probe unavailable")})
	timing := defaultManagerTiming()
	timing.probeInterval = 5 * time.Millisecond
	timing.probeRetryInterval = 5 * time.Millisecond
	timing.probeFailureWindow = 25 * time.Millisecond
	timing.networkEventGrace = time.Second
	manager := newManagerWithTimings(fake, settings.Defaults, timing, []time.Duration{time.Second})
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "connected" })
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Millisecond)
		defer ticker.Stop()
		var received uint64
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				received += receivedAliveThreshold
				fake.SetReceived(received)
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)
	status, err := manager.Status(context.Background())
	close(stop)
	<-done
	if err != nil || status.State != "connected" {
		t.Fatalf("status while tunnel bytes arrived = %#v, %v; want connected", status, err)
	}
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func testShortSleepProbesImmediately(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, ProbeErr: errors.New("dead tunnel")})
	timing := defaultManagerTiming()
	timing.probeInterval = time.Hour
	timing.probeRetryInterval = 300 * time.Millisecond // wide: the status between the two failures is read below
	timing.probeFailureWindow = time.Hour
	timing.networkEventGrace = time.Second
	manager := newManagerWithTimings(fake, settings.Defaults, timing, []time.Duration{time.Second})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	manager.NetworkChanged("resume", 119*time.Second)
	waitForProbeCount(t, fake, 1)
	status, err := manager.Status(context.Background())
	if err != nil || status.State != "connected" {
		t.Fatalf("status after first wake probe = %#v, %v; want connected", status, err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" })
	if got := fake.ProbeCount(); got != 2 {
		t.Fatalf("Probe() calls after short wake = %d, want two failures", got)
	}
}

func testLongSleepReconnects(t *testing.T) {
	for _, killSwitch := range []string{"off", "while"} {
		longSleepReconnects(t, killSwitch)
	}
}

func longSleepReconnects(t *testing.T, killSwitch string) {
	store := testSettings(t, killSwitch)
	fake := engine.NewFake(engine.FakeConfig{StepDelay: 3 * time.Millisecond})
	timing := defaultManagerTiming()
	timing.probeInterval = time.Hour
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{time.Second})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	manager.NetworkChanged("resume", 120*time.Second)
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" })
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	targets := fake.Targets()
	if len(targets) != 2 || targets[1].Hold != (killSwitch != "off") {
		t.Fatalf("kill switch %s: Start targets = %#v, want an immediate reconnect, held only with the kill switch", killSwitch, targets)
	}
	if got := fake.ProbeCount(); got != 0 {
		t.Fatalf("Probe() calls after long sleep = %d, want immediate reconnect without probing", got)
	}
}

func testDisconnectCancelsRetryWait(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	timing := defaultManagerTiming()
	timing.probeInterval = 5 * time.Millisecond
	timing.probeRetryInterval = 2 * time.Millisecond
	timing.probeFailureWindow = time.Millisecond
	manager := newManagerWithTimings(fake, settings.Defaults, timing, []time.Duration{40 * time.Millisecond})
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	fake.SetFailStartCode("offline")
	fake.SetProbeErr(errors.New("tunnel is dead"))
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Error == "offline" })
	if got := fake.StartCount(); got != 2 {
		t.Fatalf("Start() calls before disconnect = %d, want initial plus one retry", got)
	}
	status, err := manager.Disconnect(context.Background())
	if err != nil || status.State != "off" {
		t.Fatalf("Disconnect() = %#v, %v; want off", status, err)
	}
	starts := fake.StartCount()
	timer := time.NewTimer(60 * time.Millisecond)
	defer timer.Stop()
	<-timer.C
	if got := fake.StartCount(); got != starts {
		t.Fatalf("Start() calls after disconnect = %d, want %d", got, starts)
	}
}

// downedManager connects to server "a" with a dead link and failing attempts; servers are a, b, c in the fake.
func downedManager(t *testing.T, onServerDown string, servers ...string) (*Manager, *engine.Fake, *Subscription) {
	t.Helper()
	store := testSettings(t, "off")
	if _, err := store.Set(map[string]json.RawMessage{"on_server_down": json.RawMessage(`"` + onServerDown + `"`)}); err != nil {
		t.Fatal(err)
	}
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetServers(servers...)
	timing := defaultManagerTiming()
	timing.probeInterval = 5 * time.Millisecond
	timing.probeRetryInterval = 2 * time.Millisecond
	timing.probeFailureWindow = time.Millisecond
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{2 * time.Millisecond})
	t.Cleanup(manager.Close)
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "a"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	fake.SetFailStartCode("offline")
	fake.SetProbeErr(errors.New("tunnel is dead"))
	return manager, fake, subscription
}

func attemptedServers(fake *engine.Fake) string {
	var out string
	for _, target := range fake.Targets() {
		out += target.Server
	}
	return out
}

func testNextServerAfterTwoFailures(t *testing.T) {
	manager, fake, subscription := downedManager(t, "next", "a", "b", "c")
	// the status names the server being tried
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Server == "b" })
	waitForStarts(t, fake, 10)
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	// connect, then two attempts on each server of the ring, wrapping back to the chosen one
	if got := attemptedServers(fake); len(got) < 10 || got[:10] != "aaabbccaab" {
		t.Fatalf("attempted servers = %q, want prefix aaabbccaab", got)
	}
}

func whitelistManager(t *testing.T, enabled bool) (*Manager, *engine.Fake, *Subscription) {
	t.Helper()
	store := testSettings(t, "off")
	patch := map[string]json.RawMessage{}
	if enabled {
		patch["whitelist_auto"] = json.RawMessage(`true`)
	} else {
		patch["on_server_down"] = json.RawMessage(`"next"`)
	}
	if _, err := store.Set(patch); err != nil {
		t.Fatal(err)
	}
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetProfiles(
		profile.Profile{ID: "ordinary-a", Sub: "sub", Protocol: "hysteria2"},
		profile.Profile{ID: "ordinary-b", Sub: "sub", Protocol: "vless"},
		profile.Profile{ID: "marked", Sub: "sub", Protocol: "hysteria2", Purpose: profile.PurposeWhitelist},
	)
	timing := defaultManagerTiming()
	timing.probeInterval = 5 * time.Millisecond
	timing.probeRetryInterval = 2 * time.Millisecond
	timing.probeFailureWindow = time.Millisecond
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{2 * time.Millisecond})
	t.Cleanup(manager.Close)
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "auto", Protocol: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	fake.SetFailStartCode("offline")
	fake.SetProbeErr(errors.New("tunnel is dead"))
	return manager, fake, subscription
}

// The commonest meeting with an allowlist network: the very first connect fails. The hint rises for a failure of the
// network and not for a refused account, and never when the subscription has no marked path.
func testWhitelistHintAfterFailedFirstConnect(t *testing.T) {
	for _, c := range []struct {
		code   string
		marked bool
		want   bool
	}{{"offline", true, true}, {"auth_rejected", true, false}, {"offline", false, false}} {
		store := testSettings(t, "off")
		fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
		profiles := []profile.Profile{{ID: "ordinary-a", Sub: "sub", Protocol: "hysteria2"}}
		if c.marked {
			profiles = append(profiles, profile.Profile{ID: "marked", Sub: "sub", Protocol: "hysteria2", Purpose: profile.PurposeWhitelist})
		}
		fake.SetProfiles(profiles...)
		fake.SetFailStartCode(c.code)
		manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{2 * time.Millisecond})
		subscription, err := manager.Events().Subscribe([]string{"status"})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = manager.Connect(context.Background(), engine.Target{Server: "auto", Protocol: "auto", Sub: "sub"})
		failed := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "error" })
		if failed.WhitelistHint != c.want || failed.Purpose != "" {
			t.Fatalf("%s, marked path %v: hint %v, purpose %q", c.code, c.marked, failed.WhitelistHint, failed.Purpose)
		}
		subscription.Close()
		manager.Close()
	}
}

func testWhitelistAutoSwitchesAfterRound(t *testing.T) {
	manager, fake, subscription := whitelistManager(t, true)
	status := waitForStatus(t, subscription.C, func(status Status) bool {
		return status.State == "reconnecting" && status.WhitelistByRule && status.Purpose == profile.PurposeWhitelist
	})
	if status.WhitelistHint {
		t.Fatalf("rule-selected status also has a hint: %#v", status)
	}
	waitForStarts(t, fake, 7)
	found := false
	for _, target := range fake.Targets() {
		if target.Server == "marked" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no attempt reached the marked path: %#v", fake.Targets())
	}
	current, err := manager.Status(context.Background())
	if err != nil || current.Purpose != profile.PurposeWhitelist || !current.WhitelistByRule {
		t.Fatalf("status RPC = %#v, %v; want the rule-selected marked path", current, err)
	}
	wire, err := json.Marshal(current)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(wire, &fields) != nil || string(fields["purpose"]) != `"whitelist"` ||
		string(fields["whitelist_by_rule"]) != "true" || len(fields["whitelist_hint"]) != 0 {
		t.Fatalf("rule-selected status wire fields = %s, %v", wire, err)
	}
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func testWhitelistHintRisesAndClears(t *testing.T) {
	manager, fake, subscription := whitelistManager(t, false)
	hint := waitForStatus(t, subscription.C, func(status Status) bool {
		return status.State == "reconnecting" && status.WhitelistHint
	})
	if hint.Purpose != "" || hint.WhitelistByRule {
		t.Fatalf("ordinary path hint status = %#v", hint)
	}
	wire, err := json.Marshal(hint)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(wire, &fields) != nil || string(fields["whitelist_hint"]) != "true" ||
		len(fields["purpose"]) != 0 || len(fields["whitelist_by_rule"]) != 0 {
		t.Fatalf("hint status wire fields = %s, %v", wire, err)
	}
	fake.SetFailStartCode("")
	connected := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if connected.WhitelistHint || connected.Purpose != "" {
		t.Fatalf("ordinary success did not clear the hint: %#v", connected)
	}
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "marked", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	selected := waitForStatus(t, subscription.C, func(status Status) bool {
		return status.State == "connected" && status.ServerID == "marked"
	})
	if selected.Purpose != profile.PurposeWhitelist || selected.WhitelistByRule || selected.WhitelistHint {
		t.Fatalf("manually selected marked path status = %#v", selected)
	}
	targets := fake.Targets()
	if len(targets) == 0 || targets[len(targets)-1].Server != "marked" {
		t.Fatalf("named connect did not reach the marked path: %#v", targets)
	}
}

func testWhitelistHintClearsOnSubscriptionChange(t *testing.T) {
	manager, _, subscription := whitelistManager(t, false)
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.WhitelistHint })
	manager.SubscriptionsChanged()
	status, err := manager.Status(context.Background())
	if err != nil || status.WhitelistHint {
		t.Fatalf("status after subscription change = %#v, %v; want no hint", status, err)
	}
}

func testFastestServerAfterTwoFailures(t *testing.T) {
	store := testSettings(t, "off")
	if _, err := store.Set(map[string]json.RawMessage{"on_server_down": json.RawMessage(`"fastest"`)}); err != nil {
		t.Fatal(err)
	}
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetServers("a", "b", "c")
	fake.SetFastest("c")
	timing := defaultManagerTiming()
	timing.probeInterval = 5 * time.Millisecond
	timing.probeRetryInterval = 2 * time.Millisecond
	timing.probeFailureWindow = time.Millisecond
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{2 * time.Millisecond})
	t.Cleanup(manager.Close)
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "a"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	fake.SetFailStartCode("offline")
	fake.SetProbeErr(errors.New("tunnel is dead"))
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Server == "c" })
	waitForStarts(t, fake, 8)
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	// connect and two attempts on a, then the pick c (two attempts); the next pick may not be c, nothing else answers,
	// so the ring goes on from a (two attempts), and the pick after that is c again
	if got := attemptedServers(fake); len(got) < 8 || got[:8] != "aaaccaac" {
		t.Fatalf("attempted servers = %q, want prefix aaaccaac", got)
	}
}

func testFastestWithoutAnswerUsesRing(t *testing.T) {
	manager, fake, _ := downedManager(t, "fastest", "a", "b", "c")
	waitForStarts(t, fake, 10)
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	// nothing answers: the same order as "next"
	if got := attemptedServers(fake); len(got) < 10 || got[:10] != "aaabbccaab" {
		t.Fatalf("attempted servers = %q, want prefix aaabbccaab", got)
	}
}

func testReconnectKeepsTheServer(t *testing.T) {
	manager, fake, _ := downedManager(t, "reconnect", "a", "b", "c")
	waitForStarts(t, fake, 8)
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, target := range fake.Targets() {
		if target.Server != "a" {
			t.Fatalf("attempt %d went to %q, want a", i, target.Server)
		}
	}
}

func testNextNeedsAnotherServer(t *testing.T) {
	manager, fake, _ := downedManager(t, "next", "a")
	waitForStarts(t, fake, 8)
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, target := range fake.Targets() {
		if target.Server != "a" {
			t.Fatalf("attempt %d went to %q, want a", i, target.Server)
		}
	}
}

func testFirstConnectFailureStays(t *testing.T) {
	store := testSettings(t, "off")
	if _, err := store.Set(map[string]json.RawMessage{"on_server_down": json.RawMessage(`"next"`)}); err != nil {
		t.Fatal(err)
	}
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "offline"})
	fake.SetServers("a", "b")
	manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{2 * time.Millisecond})
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "a"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "error" && status.Error == "offline" })
	time.Sleep(30 * time.Millisecond)
	if got := attemptedServers(fake); got != "a" {
		t.Fatalf("attempted servers = %q, want a single attempt on a", got)
	}
}

func testConnectAfterSwitchGoesToChosen(t *testing.T) {
	manager, fake, subscription := downedManager(t, "next", "a", "b", "c")
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Server == "b" })
	fake.SetFailStartCode("")
	fake.SetProbeErr(nil)
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	connected := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if connected.Server != "a" {
		t.Fatalf("connected to %q after the user's connect, want the chosen server a", connected.Server)
	}
	targets := fake.Targets()
	if last := targets[len(targets)-1]; last.Server != "a" {
		t.Fatalf("last attempt went to %q, want a", last.Server)
	}
}

func testDNSAndMTUChangesReconnect(t *testing.T) {
	store := testSettings(t, "off")
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "a"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	set := func(key, value string) {
		t.Helper()
		if _, err := store.Set(map[string]json.RawMessage{key: json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
		manager.SettingsChanged()
	}
	set("last_on", "true") // not a connection setting
	set("restore", "true")
	set("on_server_down", `"next"`)
	time.Sleep(25 * time.Millisecond)
	if got := fake.StartCount(); got != 1 {
		t.Fatalf("unrelated settings caused a reconnect: starts=%d", got)
	}
	for i, change := range []struct{ key, value string }{{"dns", `"9.9.9.9"`}, {"mtu", `1400`}} {
		set(change.key, change.value)
		waitForStarts(t, fake, uint64(i+2))
		waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	}
	if targets := fake.Targets(); !targets[1].Hold || !targets[2].Hold {
		t.Fatalf("Start targets = %#v, want held restarts", targets)
	}
}

func waitForStatus(t *testing.T, events <-chan Event, match func(Status) bool) Status {
	t.Helper()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("status subscription closed before matching status")
			}
			status := event.Data.(Status)
			if match(status) {
				return status
			}
		case <-deadline.C:
			t.Fatal("timed out waiting for matching status")
			return Status{}
		}
	}
}

func receiveStatus(t *testing.T, events <-chan Event) Status {
	t.Helper()
	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("status subscription closed")
		}
		return event.Data.(Status)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for status event")
		return Status{}
	}
}

// After no server answered, the service asks the panel again and tells the session how it ended: the status carries it,
// and only other settings ("changed") start the next attempt before the backoff is over.
func testResyncRetriesWhenChanged(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailStartCode: "no_server_answers"})
	manager, subscription := retryManager(t, fake, "always", time.Hour)
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.Error == "no_server_answers" })
	manager.Resync("running")
	waitForStatus(t, subscription.C, func(status Status) bool { return status.Resync == "running" && status.ResyncUnix != 0 })
	manager.Resync("same")
	waitForStatus(t, subscription.C, func(status Status) bool { return status.Resync == "same" })
	time.Sleep(50 * time.Millisecond)
	if got := fake.StartCount(); got != 1 {
		t.Fatalf("Start() calls = %d, want no attempt before the backoff is over", got)
	}
	fake.SetFailStartCode("")
	manager.Resync("changed")
	status := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if got := fake.StartCount(); got != 2 || status.Resync != "" {
		t.Fatalf("Start() calls = %d, resync = %q; want a new attempt at once and no resync once connected", got, status.Resync)
	}
}

// A first connect that ended in an error is not retried by itself; other settings from the panel are a reason for one
// new attempt, and one only. The status says why while it runs.
func testResyncRestartsEndedConnect(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: 20 * time.Millisecond, FailStartCode: "no_server_answers"})
	manager, subscription := retryManager(t, fake, "off", time.Hour)
	_, _ = manager.Connect(context.Background(), engine.Target{})
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "error" && status.Error == "no_server_answers" })
	manager.Resync("running")
	manager.Resync("same")
	waitForStatus(t, subscription.C, func(status Status) bool { return status.Resync == "same" })
	if got := fake.StartCount(); got != 1 {
		t.Fatalf("Start() calls = %d, want no attempt after the same settings", got)
	}
	manager.Resync("changed")
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connecting" && status.Resync == "changed" })
	failed := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "error" })
	time.Sleep(50 * time.Millisecond)
	if got := fake.StartCount(); got != 2 || failed.Error != "no_server_answers" {
		t.Fatalf("Start() calls = %d, error = %q; want exactly one new attempt", got, failed.Error)
	}
	fake.SetFailStartCode("")
	manager.Resync("changed")
	connected := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if got := fake.StartCount(); got != 3 || connected.Resync != "" {
		t.Fatalf("Start() calls = %d, resync = %q", got, connected.Resync)
	}
}

// Auto moved to the path for allowlists by the rule and that session ended: the status still names the path's purpose
// and the rule, so the window can say that it was the allowlist channel that did not come up.
func testWhitelistByRuleKeepsMarkOnError(t *testing.T) {
	_, fake, subscription := whitelistManager(t, true)
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "reconnecting" && status.WhitelistByRule })
	fake.SetFailStartCode("unsupported_os") // a failure no retry answers
	ended := waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "blocked" || status.State == "error" })
	if ended.Purpose != profile.PurposeWhitelist || !ended.WhitelistByRule {
		t.Fatalf("ended session = %#v; want the purpose and the rule kept", ended)
	}
}

// "always" chosen while a person's connect still refreshes the subscription closes the network and begins the attempt again,
// and so does "off", which opens it; the refresh goes on to its end, and the attempt waits for it.
func TestAKillSwitchKeepsTheRefreshOfAConnect(t *testing.T) {
	for _, c := range []struct{ from, to string }{{"while", "always"}, {"always", "off"}} {
		t.Run(c.to, func(t *testing.T) { killSwitchDuringRefresh(t, c.from, c.to) })
	}
}

func killSwitchDuringRefresh(t *testing.T, from, to string) {
	fake := newDoorFake(0, false)
	store := testSettings(t, from)
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	begun, let := make(chan struct{}), make(chan struct{})
	var refreshed atomic.Int32
	manager.BeforeConnect = func(ctx context.Context, _ engine.Target) {
		close(begun) // a second one would panic
		select {
		case <-let:
			refreshed.Add(1)
		case <-ctx.Done():
		}
	}
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	connectTo(t, manager, "p1")
	<-begun
	turnKillSwitch(t, manager, store, to)
	if to == "always" {
		waitFor(t, "the network to close", fake.closed.Load)
	}
	staysPut(t, manager, fake.Fake, "connecting", 0)
	close(let)
	waitForStatus(t, subscription.C, connected)
	if refreshed.Load() != 1 || fake.StartCount() != 1 {
		t.Fatalf("%d refreshes came to their end before %d attempts; want one before the only one", refreshed.Load(), fake.StartCount())
	}
}

func TestADisconnectEndsTheRefreshOfAnAttemptBegunAgain(t *testing.T) {
	for _, c := range []struct{ from, to string }{{"while", "always"}, {"always", "off"}} {
		t.Run(c.to, func(t *testing.T) { disconnectDuringRefresh(t, c.from, c.to) })
	}
}

func disconnectDuringRefresh(t *testing.T, from, to string) {
	fake := newDoorFake(0, false)
	store := testSettings(t, from)
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	begun, ended, over := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer close(over)
	manager.BeforeConnect = func(ctx context.Context, _ engine.Target) {
		close(begun)
		select {
		case <-ctx.Done():
			close(ended)
		case <-over: // the test has failed: the manager waits for this one as it closes
		}
	}
	connectTo(t, manager, "p1")
	<-begun
	turnKillSwitch(t, manager, store, to)
	if to == "always" {
		waitFor(t, "the network to close", fake.closed.Load)
	}
	staysPut(t, manager, fake.Fake, "connecting", 0)
	select {
	case <-ended:
		t.Fatal("the refresh was dropped")
	default:
	}
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the refresh goes on after the disconnect")
	}
}

func TestBeforeConnectOnlyFromOff(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	manager := NewManager(fake, testSettings(t, "off").Get)
	defer manager.Close()
	var calls atomic.Int32
	manager.BeforeConnect = func(context.Context, engine.Target) { calls.Add(1) }
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "server-a"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" })
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "server-b"}); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, subscription.C, func(status Status) bool { return status.State == "connected" && status.Server == "server-b" })
	if calls.Load() != 1 {
		t.Fatalf("want one refresh, on the connect from off: %d", calls.Load())
	}
}

// lagFake ends an attempt that was called off only when it is let, as an adapter that is being taken down does.
type lagFake struct {
	*doorFake
	lag chan struct{}
}

func (f *lagFake) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	info, err := f.doorFake.Start(ctx, target, report)
	if ctx.Err() != nil {
		<-f.lag
	}
	return info, err
}

func TestAConnectClosesTheNetworkBeforeTheOldAttemptHasEnded(t *testing.T) {
	changed := make(chan struct{}, 1)
	inner := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, Changed: changed})
	fake := &lagFake{&doorFake{slowFake: &slowFake{inner, 2, make(chan struct{})}}, make(chan struct{})}
	store := testSettings(t, "off")
	timing := defaultManagerTiming()
	timing.probeRetryInterval = 5 * time.Millisecond
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{time.Millisecond})
	defer manager.Close()
	defer close(fake.lag)
	connectTo(t, manager, "p1")
	waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "connected" })
	inner.SetProbeErr(errors.New("dead tunnel"))
	changed <- struct{}{}
	waitForStarts(t, inner, 2)
	turnKillSwitch(t, manager, store, "while")
	if fake.closed.Load() {
		t.Fatal("the network is closed already, the test says nothing")
	}
	connectTo(t, manager, "p1")
	if !fake.closed.Load() {
		t.Error("the network is open while the attempt before ends")
	}
}

// openFake leaves the network open at the last step of an attempt, whatever was chosen meanwhile.
type openFake struct{ *doorFake }

func (f *openFake) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	info, err := f.doorFake.Start(ctx, target, report)
	f.set(false)
	return info, err
}

func TestAnAttemptThatFailsWithAlwaysEndsClosed(t *testing.T) {
	for _, code := range []string{"verify_failed", "auth_rejected"} { // tried again, and the end of the session
		fake := &openFake{&doorFake{slowFake: newSlowFake(1, code)}}
		store := testSettings(t, "always")
		manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{time.Hour})
		defer manager.Close()
		connectTo(t, manager, "p1")
		close(fake.let)
		waitForManagerStatus(t, manager, func(s Status) bool { return s.Error == code })
		if !fake.closed.Load() {
			t.Errorf("%s: the network is open with always", code)
		}
	}
}

// aliveFake notes a Hold that finds the attempt before still going: such an attempt may set its rules after the Hold.
type aliveFake struct {
	*doorFake
	mu    sync.Mutex
	going context.Context
	early atomic.Bool
}

func (f *aliveFake) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	f.note(ctx)
	defer f.note(nil)
	return f.doorFake.Start(ctx, target, report)
}

func (f *aliveFake) note(ctx context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.going = ctx
}

func (f *aliveFake) Hold() bool {
	f.mu.Lock()
	if f.going != nil && f.going.Err() == nil {
		f.early.Store(true)
	}
	f.mu.Unlock()
	return f.doorFake.Hold()
}

func TestAnAttemptIsCalledOffBeforeTheNetworkIsClosed(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *Manager, *settings.Store){
		"connect": func(t *testing.T, manager *Manager, _ *settings.Store) { connectTo(t, manager, "p2") },
		"wake":    func(_ *testing.T, manager *Manager, _ *settings.Store) { manager.NetworkChanged("wake", time.Hour) },
		"dns": func(t *testing.T, manager *Manager, store *settings.Store) {
			if _, err := store.Set(map[string]json.RawMessage{"dns": json.RawMessage(`"9.9.9.9"`)}); err != nil {
				t.Fatal(err)
			}
			manager.SettingsChanged()
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &aliveFake{doorFake: newDoorFake(1, false)}
			store := testSettings(t, "always")
			manager := newManagerWithTimings(fake, store.Get, defaultManagerTiming(), []time.Duration{time.Millisecond})
			defer manager.Close()
			connectTo(t, manager, "p1")
			waitForStarts(t, fake.Fake, 1)
			holds := fake.HoldCount()
			change(t, manager, store)
			waitForStarts(t, fake.Fake, 2)
			if fake.HoldCount() == holds {
				t.Fatal("the network was not closed, the test says nothing")
			}
			if fake.early.Load() {
				t.Error("the network was closed before the attempt was called off")
			}
		})
	}
}
