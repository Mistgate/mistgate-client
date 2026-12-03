package session

import (
	"context"
	"encoding/json"
	"testing"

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
