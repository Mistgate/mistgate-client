//go:build windows

package engine

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

func TestBypassModeRoute(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	configured := settings.Defaults()
	configured.Mode = "bypass"
	if route := r.EffectiveRoute(configured); route != "bypass" {
		t.Fatalf("EffectiveRoute = %q", route)
	}
	if path := r.RoutePath(configured, Target{Server: "auto"}, ""); path != "bypass" {
		t.Fatalf("RoutePath = %q", path)
	}
	configured.Mode = "vpn"
	if path := r.RoutePath(configured, Target{Server: "auto"}, ""); path == "bypass" {
		t.Fatal("a VPN mode took the bypass path")
	}
}

func TestServiceDomains(t *testing.T) {
	domains := ServiceDomains("yt")
	if len(domains) == 0 {
		t.Fatal("the built-in set has no domains for yt")
	}
	if ServiceDomains("no-such-service") != nil {
		t.Fatal("an unknown service has domains")
	}
}

// With the bypass off the window still gets the catalogue and the services, none of them checked, and a check is refused.
func TestRealBypassStateOff(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	state := r.BypassState(true)
	if state.Active || state.Catalog == nil || len(state.Catalog.Services) == 0 || len(state.Services) == 0 {
		t.Fatalf("state = %+v", state)
	}
	for _, service := range state.Services {
		if service.On {
			t.Fatalf("%s is on with no rules", service.ID)
		}
		for _, part := range service.Parts {
			if part.Outcome == "bypass" || part.Outcome == "self" || part.Outcome == "address_closed" {
				t.Fatalf("%s/%s = %+v with the bypass off", service.ID, part.ID, part)
			}
		}
	}
	if r.BypassState(false).Catalog != nil {
		t.Fatal("an event carries the catalogue")
	}
	if _, err := r.BypassCheck(); !errors.Is(err, ErrBypassOff) {
		t.Fatalf("BypassCheck = %v", err)
	}
}

// With the bypass on, the state is the run's: its network, and what the memory holds for it.
func TestRealBypassStateOn(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	run := &bypassRun{}
	run.setNetwork("wifi", true, time.Unix(1_800_000_000, 0))
	run.begin(true, []bypassKey{{Service: "yt", Part: "site"}})
	r.bypassRun.Store(run)
	r.bypassOn.Store(true)
	state := r.BypassState(false)
	if !state.Active || state.Network.Kind != "wifi" || !state.Network.Known || state.Network.ChangedUnix != 1_800_000_000 || !state.Check.Running || !state.Check.First {
		t.Fatalf("state = %+v", state)
	}
	// the last event of a run says it is off, whatever the flag still says
	if last := r.bypassState(false, false); last.Active || last.Check.Running {
		t.Fatalf("final state = %+v", last)
	}
}

// What an event of the bypass is published from the run: one at the start, one at the end, and the last says it is off.
func TestRealKeepBypassPublishesAndSaysOff(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	events := make(chan BypassState, 8)
	r.OnBypass = func(s BypassState) { events <- s }
	run := &bypassRun{}
	pub := newBypassPublisher()
	pub.every = 10 * time.Millisecond
	r.bypassRun.Store(run)
	r.bypassOn.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.keepBypass(ctx, r.bypassMemory(), newDNSChain(ctx), bypassNetwork{}, run, pub)
	}()
	pub.signal()
	select {
	case s := <-events:
		if !s.Active {
			t.Fatalf("first event = %+v", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event after a signal")
	}
	cancel()
	<-done
	var last BypassState
	for len(events) > 0 {
		last = <-events
	}
	if last.Active {
		t.Fatalf("the last event says the bypass is on: %+v", last)
	}
}

// An old run that ends after a new one has begun does not say "off": the new run's state is the truth then.
func TestRealKeepBypassOfOldRunStaysSilent(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	events := make(chan BypassState, 8)
	r.OnBypass = func(s BypassState) { events <- s }
	old, next := &bypassRun{}, &bypassRun{}
	r.bypassRun.Store(old)
	r.bypassOn.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.keepBypass(ctx, r.bypassMemory(), newDNSChain(ctx), bypassNetwork{}, old, newBypassPublisher())
	}()
	r.bypassRun.Store(next) // the next run is up before the old one is out of its loop
	cancel()
	<-done
	select {
	case s := <-events:
		t.Fatalf("the old run published %+v after the new one began", s)
	default:
	}
}

func TestChangesBypassState(t *testing.T) {
	for _, c := range []struct {
		event flow.Event
		want  bool
	}{
		{flow.Event{Kind: flow.EventOpened, Service: "xs", Part: "site"}, true},
		{flow.Event{Kind: flow.EventBroken, Service: "xs", Part: "site"}, true},
		{flow.Event{Kind: flow.EventOpened, Name: "example.com"}, true},
		{flow.Event{Kind: flow.EventOpened}, false},                // a name outside the set, only counted
		{flow.Event{Kind: flow.EventFailed, Service: "xs"}, false}, // a failure changes no result
		{flow.Event{Kind: flow.EventFailed, Name: "example.com"}, false},
	} {
		if got := changesBypassState(c.event); got != c.want {
			t.Fatalf("%+v: %v, want %v", c.event, got, c.want)
		}
	}
}

// A new network: the run's state follows, one event is due, and the log says known or new and nothing else.
func TestAnnounceBypassNetwork(t *testing.T) {
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)
	run, pub := &bypassRun{}, newBypassPublisher()
	announceBypassNetwork(run, pub, "mobile", false)
	if run.network.Kind != "mobile" || run.network.Known || run.network.ChangedUnix == 0 || len(pub.sig) != 1 {
		t.Fatalf("run = %+v, signals %d", run.network, len(pub.sig))
	}
	announceBypassNetwork(run, pub, "wifi", true)
	if !run.network.Known || run.network.Kind != "wifi" {
		t.Fatalf("run = %+v", run.network)
	}
	text := logged.String()
	if !strings.Contains(text, "network changed (new)") || !strings.Contains(text, "network changed (known)") || strings.Contains(text, "mobile") || strings.Contains(text, "wifi") {
		t.Fatalf("log = %q", text)
	}
}

// An IDN entered as UTF-8 is stored as punycode, so the names flows carry find it.
func TestOwnBypassSiteIDN(t *testing.T) {
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.SetRules(geo.Rules{Bypass: geo.Selection{Sites: []string{"Пример.РФ"}}}); err != nil {
		t.Fatal(err)
	}
	r := &Real{geo: store}
	for name, want := range map[string]bool{"xn--e1afmkfd.xn--p1ai": true, "www.xn--e1afmkfd.xn--p1ai": true, "example.com": false} {
		if got := r.ownBypassSite(name); got != want {
			t.Errorf("ownBypassSite(%q) = %t", name, got)
		}
	}
}
