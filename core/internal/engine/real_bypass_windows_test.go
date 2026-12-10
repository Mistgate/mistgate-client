//go:build windows

package engine

import (
	"context"
	"errors"
	"testing"
	"time"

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
