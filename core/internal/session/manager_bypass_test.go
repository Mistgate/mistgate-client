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

// A switch to the bypass is a new attempt, but the network is not held for it: the bypass never holds it.
func TestBypassSwitchDoesNotHold(t *testing.T) {
	store := testSettings(t, "off")
	path := func(configured settings.Settings, _ engine.Target, _ string) string {
		if configured.Mode == "bypass" {
			return "bypass"
		}
		return "forwarder"
	}
	fake := engine.NewFake(engine.FakeConfig{StepDelay: 1})
	manager := NewManager(fake, store.Get, RouteState{Path: path})
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "server-a", Protocol: "hysteria2"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "connected" })
	holds := fake.HoldCount()
	if _, err := store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"bypass"`)}); err != nil {
		t.Fatal(err)
	}
	manager.SettingsChanged()
	waitForStarts(t, fake, 2)
	waitForManagerStatus(t, manager, func(status Status) bool { return status.State == "connected" })
	if targets := fake.Targets(); len(targets) != 2 || targets[1].Hold || fake.HoldCount() != holds {
		t.Fatalf("switch to the bypass: targets %#v, holds %d -> %d", targets, holds, fake.HoldCount())
	}
}

// bypassThatFails is a manager in the bypass mode whose engine refuses every start with the code.
func bypassThatFails(t *testing.T, code string) (*Manager, *engine.Fake) {
	t.Helper()
	store := testSettings(t, "off")
	if _, err := store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"bypass"`)}); err != nil {
		t.Fatal(err)
	}
	fake := engine.NewFake(engine.FakeConfig{FailStartCode: code})
	manager := NewManager(fake, store.Get)
	t.Cleanup(manager.Close)
	return manager, fake
}

func inError(status Status) bool { return status.State == "error" }

// The status of a failure tells the bypass from the VPN: the setting may have been changed since.
func TestBypassFailureNamesTheBypass(t *testing.T) {
	manager, _ := bypassThatFails(t, "tunnel_failed")
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	if status := waitForManagerStatus(t, manager, inError); status.Route != "bypass" || status.Error != "tunnel_failed" {
		t.Fatalf("the bypass did not start: %#v", status)
	}

	vpn := NewManager(engine.NewFake(engine.FakeConfig{FailStartCode: "tunnel_failed"}), testSettings(t, "off").Get)
	defer vpn.Close()
	if _, err := vpn.Connect(context.Background(), engine.Target{Server: "server-a", Protocol: "hysteria2"}); err != nil {
		t.Fatal(err)
	}
	if status := waitForManagerStatus(t, vpn, inError); status.Route != "" {
		t.Fatalf("the VPN did not connect: %#v", status)
	}
}

// "offline" goes once there is a network, and only then; the failure stays, and the service starts nothing.
func TestBypassFailureForgetsOffline(t *testing.T) {
	manager, fake := bypassThatFails(t, "offline")
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, inError)
	events, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer events.Close()
	manager.NetworkChanged("network", 0) // another change: there is no network still
	status, err := manager.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.State != "error" || status.Error != "offline" {
		t.Fatalf("without a network: %#v", status)
	}
	fake.SetOnline(true)
	manager.NetworkChanged("network", 0)
	status, err = manager.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.State != "error" || status.Route != "bypass" || status.Error != "" {
		t.Fatalf("the network is back: %#v", status)
	}
	if starts := len(fake.Targets()); starts != 1 {
		t.Fatalf("the service started the bypass by itself: %d starts", starts)
	}
	if told := (<-events.C).Data.(Status); told.Error != "" || told.Route != "bypass" {
		t.Fatalf("the window was told %#v", told)
	}
}

// The network may come back while the attempt is ending, and then no change of it follows.
func TestBypassFailureIsNotOfflineWithANetwork(t *testing.T) {
	manager, fake := bypassThatFails(t, "offline")
	fake.SetOnline(true)
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	if status := waitForManagerStatus(t, manager, inError); status.Route != "bypass" || status.Error != "" {
		t.Fatalf("the network came back during the attempt: %#v", status)
	}
}

// Other reasons are not the network's: they stay.
func TestBypassFailureKeepsOtherReasons(t *testing.T) {
	manager, fake := bypassThatFails(t, "tunnel_failed")
	fake.SetOnline(true)
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, inError)
	manager.NetworkChanged("network", 0)
	if status, err := manager.Status(context.Background()); err != nil || status.Error != "tunnel_failed" {
		t.Fatalf("after a change of the network: %#v, %v", status, err)
	}
}

// The start with Windows before there is a network is no failure: the service goes on trying.
func TestBypassAtStartWaitsForTheNetwork(t *testing.T) {
	manager, _ := bypassThatFails(t, "offline")
	if _, err := manager.ConnectAtStart(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	status := waitForManagerStatus(t, manager, func(status Status) bool { return status.Error == "offline" })
	if status.State != "reconnecting" || status.Route != "" {
		t.Fatalf("the service tries by itself: %#v", status)
	}
}

// firewallFake has a firewall that may refuse its rules for a while.
type firewallFake struct {
	*engine.Fake
	takes atomic.Bool
}

func (f *firewallFake) Hold() bool       { return f.takes.Load() && f.Fake.Hold() }
func (*firewallFake) SupportsHold() bool { return true }

// A bypass that did not start, then the VPN's mode with the kill switch "always", and the network is closed only at a later
// try: what is told is the network, open and then closed, and nothing of the bypass.
func TestBypassFailureIsGoneWhenTheNetworkIsClosed(t *testing.T) {
	store := testSettings(t, "off")
	if _, err := store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"bypass"`)}); err != nil {
		t.Fatal(err)
	}
	fake := &firewallFake{Fake: engine.NewFake(engine.FakeConfig{FailStartCode: "offline"})}
	manager := NewManager(fake, store.Get)
	defer manager.Close()
	if _, err := manager.Connect(context.Background(), engine.Target{}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, manager, inError)
	if _, err := store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"vpn"`), "kill_switch": json.RawMessage(`"always"`)}); err != nil {
		t.Fatal(err)
	}
	manager.SettingsChanged()
	if open := waitForManagerStatus(t, manager, func(status Status) bool { return status.CannotClose }); open.State != "off" || open.Route != "" || open.Error != "" {
		t.Fatalf("the network cannot be closed: %#v", open)
	}
	fake.takes.Store(true)
	var status Status
	for deadline := time.Now().Add(3 * closeEvery); status.State != "blocked" && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var err error
		if status, err = manager.Status(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if status.State != "blocked" || status.Route != "" || status.Error != "kill_switch" {
		t.Fatalf("the network is closed: %#v", status)
	}
}
