package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"github.com/mistgate/mistgate-client/core/internal/subs"
)

// The service's own history: with real subscriptions, across a restart, without an address, and gone with a subscription.
func TestHistoryGoesWithTheSubscriptions(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	store, err := subs.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := store.Add(ctx, "hy2://auth@one.example:443#First\nhy2://auth@two.example:443#Second")
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := store.Profiles()
	if err != nil {
		t.Fatal(err)
	}
	fake := engine.NewFake(engine.FakeConfig{})
	fake.SetProfiles(profiles...)
	history := openHistory(dir, store)
	manager := newSession(fake, store, settings.Defaults, session.RouteState{History: history})
	for _, p := range profiles {
		if _, err := manager.Connect(ctx, engine.Target{Server: p.ID, Protocol: "auto", Sub: sub.ID}); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			if status, err := manager.Status(ctx); err == nil && status.State == "connected" && status.ServerID == p.ID {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("%+v, %v", status, err)
			}
		}
	}
	manager.Close()
	history.Flush()
	// The next service has subscriptions of its own: a late Flush of the first one has nothing to write.
	if store, err = subs.Open(dir); err != nil {
		t.Fatal(err)
	}
	history = openHistory(dir, store)
	moves, _ := json.Marshal(history.Moves())
	if text := string(moves); !strings.Contains(text, `"name":"First"`) || !strings.Contains(text, `"name":"Second"`) || strings.Contains(text, ".example") {
		t.Fatalf("after a restart: %s", text)
	}
	if err := store.Remove(sub.ID); err != nil {
		t.Fatal(err)
	}
	history = openHistory(dir, store) // the service died before it heard of it
	if data, err := os.ReadFile(filepath.Join(dir, "server-history.json")); err != nil || strings.Contains(string(data), "First") {
		t.Fatalf("the file after a start: %s, %v", data, err)
	}
	if moves := history.Moves(); len(moves.Moves) != 0 {
		t.Fatalf("after the subscription was removed: %+v", moves)
	}
	history.Flush()
	if data, err := os.ReadFile(filepath.Join(dir, "server-history.json")); err != nil || strings.Contains(string(data), "First") {
		t.Fatalf("the file: %s, %v", data, err)
	}
}
