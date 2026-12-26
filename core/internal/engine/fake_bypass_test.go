package engine

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/geo"
)

type bypassEvents struct {
	mu     sync.Mutex
	states []BypassState
	at     []time.Time
}

func (e *bypassEvents) add(state BypassState) {
	e.mu.Lock()
	e.states = append(e.states, state)
	e.at = append(e.at, time.Now())
	e.mu.Unlock()
}

func (e *bypassEvents) last() (BypassState, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.states) == 0 {
		return BypassState{}, 0
	}
	return e.states[len(e.states)-1], len(e.states)
}

// waitFor waits for an event the test is looking for.
func (e *bypassEvents) waitFor(t *testing.T, what string, ok func(BypassState) bool) BypassState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if state, n := e.last(); n > 0 && ok(state) {
			return state
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no event: %s", what)
	return BypassState{}
}

func fakeBypassRules() geo.Rules {
	rules := rulesOn("yt", "dc")
	rules.Bypass.Sites = []string{"example.com"}
	return rules
}

func newBypassFake(scenario string, step time.Duration) (*Fake, *bypassEvents) {
	events := &bypassEvents{}
	fake := NewFake(FakeConfig{
		Mode:       func() string { return "bypass" },
		Rules:      fakeBypassRules,
		OnBypass:   events.add,
		Bypass:     scenario,
		BypassStep: step,
	})
	return fake, events
}

func TestFakeBypassStartAndCheck(t *testing.T) {
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	// steps long enough that the first check is still under way when Start returns, however loaded the machine is
	fake, events := newBypassFake("", 100*time.Millisecond)
	info, err := fake.Start(context.Background(), Target{Server: "auto"}, nil)
	if err != nil || info.Route != "bypass" {
		t.Fatalf("Start = %+v, %v", info, err)
	}
	defer fake.Stop()
	state := fake.BypassState(false)
	if !state.Active || !state.Check.Running || !state.Check.First || state.Check.Total != 4 {
		t.Fatalf("state at the start = %+v: the first check is under way, of yt (2), dc (1) and one site", state)
	}
	done := events.waitFor(t, "the check is done", func(s BypassState) bool { return s.Active && !s.Check.Running })
	if done.Check.Done != 4 || done.Check.LastUnix == 0 || done.Allowlist {
		t.Fatalf("check = %+v", done.Check)
	}
	for _, p := range []string{"site", "video"} {
		if part, _ := partOf(done, "yt", p); part.Outcome != "bypass" || part.Strategy != 6 || part.Checking {
			t.Fatalf("yt %s = %+v", p, part)
		}
	}
	if part, _ := partOf(done, "dc", "chat"); part.Outcome != "self" {
		t.Fatalf("dc chat = %+v", part)
	}
	if len(done.Sites) != 1 || done.Sites[0].Outcome != "self" {
		t.Fatalf("sites = %+v", done.Sites)
	}
	if done.Catalog != nil {
		t.Fatal("the catalogue went out with an event")
	}
	if withCatalog := fake.BypassState(true); withCatalog.Catalog == nil || len(withCatalog.Catalog.Services) == 0 {
		t.Fatal("bypass.get has no catalogue")
	}

	// nothing of what the person chose is in the log
	if text := logged.String(); strings.Contains(text, "example") || strings.Contains(text, "yt") || strings.Contains(text, "dc") {
		t.Fatalf("the log names a service or a site: %q", text)
	}
}

func TestFakeBypassStopSaysItIsOff(t *testing.T) {
	fake, events := newBypassFake("", 2*time.Millisecond)
	if _, err := fake.Start(context.Background(), Target{Server: "auto"}, nil); err != nil {
		t.Fatal(err)
	}
	events.waitFor(t, "the check is done", func(s BypassState) bool { return s.Active && !s.Check.Running })
	fake.Stop()
	off := events.waitFor(t, "the bypass is off", func(s BypassState) bool { return !s.Active })
	for _, p := range off.Services[0].Parts {
		if p.Outcome != "unchecked" && p.Outcome != "quic_off" && p.Outcome != "unsupported" {
			t.Fatalf("a part has a result with the bypass off: %+v", p)
		}
	}
	if _, err := fake.BypassCheck(); !errors.Is(err, ErrBypassOff) {
		t.Fatalf("BypassCheck with the bypass off = %v", err)
	}
	if fake.StopCount() != 1 {
		t.Fatalf("stops = %d", fake.StopCount())
	}
}

func TestFakeNoBypassInVPNMode(t *testing.T) {
	fake := NewFake(FakeConfig{Mode: func() string { return "vpn" }})
	info, err := fake.Start(context.Background(), Target{Server: "a", Protocol: "hysteria2"}, nil)
	if err != nil || info.Route != "" || info.Server != "a" {
		t.Fatalf("Start = %+v, %v", info, err)
	}
	if fake.BypassState(false).Active {
		t.Fatal("the bypass is on in the VPN mode")
	}
	if _, err := fake.BypassCheck(); !errors.Is(err, ErrBypassOff) {
		t.Fatalf("BypassCheck = %v", err)
	}
}

func TestFakeBypassCheckAgain(t *testing.T) {
	fake, events := newBypassFake("", 100*time.Millisecond)
	if _, err := fake.Start(context.Background(), Target{Server: "auto"}, nil); err != nil {
		t.Fatal(err)
	}
	defer fake.Stop()
	events.waitFor(t, "the first check is done", func(s BypassState) bool { return s.Active && !s.Check.Running })
	state, err := fake.BypassCheck()
	if err != nil || !state.Check.Running || state.Check.First || state.Check.Done != 0 || state.Check.Total != 4 {
		t.Fatalf("BypassCheck = %+v, %v", state.Check, err)
	}
	// a part not reached yet is being checked and still shows its last outcome
	if part, _ := partOf(state, "yt", "site"); !part.Checking || part.Outcome != "bypass" {
		t.Fatalf("yt site = %+v", part)
	}
	if again, err := fake.BypassCheck(); err != nil || again.Check.First || again.Check.Total != 4 {
		t.Fatalf("a call during a check = %+v, %v", again.Check, err)
	}
	events.waitFor(t, "the second check is done", func(s BypassState) bool { return s.Active && !s.Check.Running && s.Check.Done == 4 })
}

func TestFakeBypassScenarios(t *testing.T) {
	for scenario, want := range map[string]string{"allowlist": "allowlist", "closed": "address_closed", "exhausted": "exhausted", "stalls": "stalls"} {
		fake, events := newBypassFake(scenario, 2*time.Millisecond)
		if _, err := fake.Start(context.Background(), Target{Server: "auto"}, nil); err != nil {
			t.Fatal(err)
		}
		done := events.waitFor(t, scenario, func(s BypassState) bool { return s.Active && !s.Check.Running })
		fake.Stop()
		for _, p := range []struct{ service, part string }{{"yt", "site"}, {"yt", "video"}, {"dc", "chat"}} {
			if part, _ := partOf(done, p.service, p.part); part.Outcome != want {
				t.Fatalf("%s: %s/%s = %+v, want %s", scenario, p.service, p.part, part, want)
			}
		}
		if done.Sites[0].Outcome != want || done.Allowlist != (scenario == "allowlist") {
			t.Fatalf("%s: sites %+v, allowlist %v", scenario, done.Sites, done.Allowlist)
		}
	}
}

// No more than two events a second, however fast the checks go.
func TestFakeBypassEventRate(t *testing.T) {
	fake, events := newBypassFake("", 2*time.Millisecond)
	if _, err := fake.Start(context.Background(), Target{Server: "auto"}, nil); err != nil {
		t.Fatal(err)
	}
	events.waitFor(t, "the first check is done", func(s BypassState) bool { return s.Active && !s.Check.Running })
	for i := 0; i < 3; i++ {
		_, _ = fake.BypassCheck()
		time.Sleep(60 * time.Millisecond)
	}
	events.waitFor(t, "the last check is done", func(s BypassState) bool { return s.Active && !s.Check.Running && !s.Check.First })
	fake.Stop()
	events.waitFor(t, "off", func(s BypassState) bool { return !s.Active })
	events.mu.Lock()
	defer events.mu.Unlock()
	// the last event is the one for Stop; the others keep their distance
	for i := 1; i < len(events.at)-1; i++ {
		if gap := events.at[i].Sub(events.at[i-1]); gap < 450*time.Millisecond {
			t.Fatalf("events %d and %d are %v apart", i-1, i, gap)
		}
	}
	if len(events.at) < 2 {
		t.Fatalf("%d events", len(events.at))
	}
}
