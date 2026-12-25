package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

func TestWhatConnectsAfterACrash(t *testing.T) {
	list := func() ([]profile.Profile, error) {
		return []profile.Profile{{ID: "a", Sub: "s", Protocol: "awg"}}, nil
	}
	on := settings.Settings{LastServer: "a", LastSub: "s", LastOn: true, LastUp: true, KillSwitch: "off"}
	with := func(change func(*settings.Settings)) settings.Settings {
		s := on
		change(&s)
		return s
	}
	died, stopped := crash{crashed: true}, crash{}
	for _, c := range []struct {
		name   string
		s      settings.Settings
		last   crash
		want   string
		forget bool
	}{
		{"kill switch off", on, died, "connect", false},
		{"kill switch while", with(func(s *settings.Settings) { s.KillSwitch = "while" }), died, "resume", false},
		{"kill switch always", with(func(s *settings.Settings) { s.KillSwitch = "always" }), died, "resume", false},
		{"brought up by Auto-connect", with(func(s *settings.Settings) { s.LastOn, s.Autoconnect = false, true }), died, "connect", false},

		{"switched off", with(func(s *settings.Settings) { s.LastOn, s.LastUp = false, false }), died, "", false},
		{"switched off, Auto-connect", with(func(s *settings.Settings) { s.LastOn, s.LastUp, s.Autoconnect = false, false, true }), died, "", false},
		{"never came up", with(func(s *settings.Settings) { s.LastUp = false }), died, "", false},
		{"never came up, restore", with(func(s *settings.Settings) { s.LastUp, s.Restore = false, true }), died, "connect", false},
		{"the device was removed: no servers", with(func(s *settings.Settings) { s.LastSub = "gone" }), died, "", true},

		{"stopped or restarted, kill switch off", on, stopped, "", true},
		{"stopped or restarted, restore", with(func(s *settings.Settings) { s.Restore = true }), stopped, "connect", false},
		{"stopped or restarted, Auto-connect after a disconnect", with(func(s *settings.Settings) { s.LastOn, s.LastUp, s.Autoconnect = false, false, true }), stopped, "connect", false},
		{"stopped or restarted, kill switch while", with(func(s *settings.Settings) { s.KillSwitch = "while" }), stopped, "resume", false},

		{"again and again", on, crash{crashed: true, often: true}, "", true},
		{"again and again, restore", with(func(s *settings.Settings) { s.Restore = true }), crash{crashed: true, often: true}, "", true},
		{"again and again, but the network is held", with(func(s *settings.Settings) { s.KillSwitch = "while" }), crash{crashed: true, often: true}, "resume", false},

		{"the bypass was on", with(func(s *settings.Settings) { s.Mode = "bypass" }), crash{crashed: true, bypass: true}, "connect", false},
		{"the bypass was on, the server is gone", with(func(s *settings.Settings) { s.Mode, s.LastSub = "bypass", "gone" }), crash{crashed: true, bypass: true}, "connect", false},
		{"the bypass was on, no server ever", settings.Settings{Mode: "bypass", LastUp: true}, crash{crashed: true, bypass: true}, "connect", false},
		{"the bypass was chosen, the VPN was on", with(func(s *settings.Settings) { s.Mode = "bypass" }), died, "", true},
		{"the VPN was chosen, the bypass was on", on, crash{crashed: true, bypass: true}, "", true},
	} {
		if got, forget := whatConnectsAtStart(c.s, c.last, list); got != c.want || forget != c.forget {
			t.Errorf("%s: %q, forget %v; want %q, %v", c.name, got, forget, c.want, c.forget)
		}
	}
}

func TestARunThatWasNotStoppedIsACrash(t *testing.T) {
	var mark runMark // what Windows keeps between two runs
	at := time.Hour
	start := func() (*lastRun, crash) {
		return beginRun(mark, at, func(m runMark) { mark = m })
	}
	run, last := start()
	if last.crashed {
		t.Fatal("the first run after Windows started follows a crash")
	}
	run.up(true)
	run, last = start()
	if !last.crashed || !last.bypass || last.often {
		t.Fatalf("killed with the bypass on: %+v", last)
	}
	run.up(false)

	run.stopped()
	run.up(true) // a late event does not bring the mark back
	if _, last = start(); last.crashed {
		t.Fatal("a service that was stopped is taken for one that crashed")
	}
}

// A service that is slow to stop may be killed: that is no crash, so the mark does not wait for the end of the run. A run
// that ends at once writes it all the same.
func TestAStopIsWrittenAtOnce(t *testing.T) {
	saved := make(chan runMark, 9)
	run, _ := beginRun(runMark{}, 0, func(m runMark) { saved <- m })
	<-saved
	ctx, stop := context.WithCancel(context.Background())
	run.stoppedWith(ctx)
	stop()
	select {
	case mark := <-saved:
		if mark.Alive {
			t.Fatalf("%+v", mark)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("not written before the end of the run")
	}

	run, _ = beginRun(runMark{}, 0, func(m runMark) { saved <- m })
	<-saved
	run.stoppedWith(ctx)() // has ended already
	if mark := <-saved; mark.Alive {
		t.Fatalf("at the end: %+v", mark)
	}
}

func TestReturnsHaveALimit(t *testing.T) {
	var mark runMark
	at := time.Hour
	var last crash
	start := func(after time.Duration) crash {
		at += after
		_, last = beginRun(mark, at, func(m runMark) { mark = m })
		return last
	}
	start(0)
	for i := 1; i <= maxReturns; i++ {
		if last := start(20 * time.Second); !last.crashed || last.often {
			t.Fatalf("crash %d: %+v", i, last)
		}
	}
	if !start(20 * time.Second).often {
		t.Fatal("the service goes round")
	}
	if start(returnWindow).often {
		t.Fatal("an old loop counts for a crash much later")
	}
}

// "connected" waits in the queue while the person disconnects.
func TestALateConnectedDoesNotUndoADisconnect(t *testing.T) {
	store, err := settings.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, is := range []session.Status{{State: "off"}, {State: "blocked", Error: "kill_switch"}} {
		events := make(chan session.Event, 1)
		events <- session.Event{Name: "status", Data: session.Status{State: "connected", Route: "bypass"}}
		close(events)
		var bypass bool
		keepLastUp(events, store, func() (session.Status, error) { return is, nil }, func(b bool) { bypass = b })
		if store.Get().LastUp || !bypass {
			t.Errorf("%s: last_up %v, bypass %v", is.State, store.Get().LastUp, bypass)
		}
		_, _ = store.Set(map[string]json.RawMessage{"last_up": json.RawMessage("false")})
	}
}
