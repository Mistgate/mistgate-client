package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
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
		{"kill switch off", on, died, "resume", false},
		{"kill switch while", with(func(s *settings.Settings) { s.KillSwitch = "while" }), died, "resume", false},
		{"kill switch always", with(func(s *settings.Settings) { s.KillSwitch = "always" }), died, "resume", false},
		{"brought up by Auto-connect", with(func(s *settings.Settings) { s.LastOn, s.Autoconnect = false, true }), died, "resume", false},

		{"switched off", with(func(s *settings.Settings) { s.LastOn, s.LastUp = false, false }), died, "", false},
		{"switched off, Auto-connect", with(func(s *settings.Settings) { s.LastOn, s.LastUp, s.Autoconnect = false, false, true }), died, "", false},
		{"never came up", with(func(s *settings.Settings) { s.LastUp = false }), died, "", false},
		{"never came up, restore", with(func(s *settings.Settings) { s.LastUp, s.Restore = false, true }), died, "connect", false},
		{"the device was removed: no servers", with(func(s *settings.Settings) { s.LastSub = "gone" }), died, "", true},

		{"the device was removed, Auto-connect", with(func(s *settings.Settings) { s.LastSub, s.Autoconnect = "gone", true }), died, "connect", true},

		{"stopped or restarted, kill switch off", on, stopped, "", true},
		{"stopped or restarted, restore", with(func(s *settings.Settings) { s.Restore = true }), stopped, "connect", false},
		{"stopped or restarted, Auto-connect after a disconnect", with(func(s *settings.Settings) { s.LastOn, s.LastUp, s.Autoconnect = false, false, true }), stopped, "connect", false},
		{"stopped or restarted, kill switch while", with(func(s *settings.Settings) { s.KillSwitch = "while" }), stopped, "resume", false},

		{"again and again", on, crash{crashed: true, often: true}, "", true},
		{"again and again, restore", with(func(s *settings.Settings) { s.Restore = true }), crash{crashed: true, often: true}, "", true},
		{"again and again, but the network is held", with(func(s *settings.Settings) { s.KillSwitch = "while" }), crash{crashed: true, often: true}, "resume", false},

		{"the bypass was on", with(func(s *settings.Settings) { s.Mode = "bypass" }), crash{crashed: true, bypass: true}, "resume", false},
		{"the bypass was on, the server is gone", with(func(s *settings.Settings) { s.Mode, s.LastSub = "bypass", "gone" }), crash{crashed: true, bypass: true}, "resume", false},
		{"the bypass was on, no server ever", settings.Settings{Mode: "bypass", LastUp: true}, crash{crashed: true, bypass: true}, "resume", false},
		{"on the way from the VPN to the bypass", with(func(s *settings.Settings) { s.Mode = "bypass" }), died, "", true},
		{"on the way from the VPN to the bypass, kill switch while", with(func(s *settings.Settings) { s.Mode, s.KillSwitch = "bypass", "while" }), died, "", true},
		{"on the way from the bypass to the VPN", on, crash{crashed: true, bypass: true}, "resume", false},
		{"on the way from the bypass to the VPN, kill switch while", with(func(s *settings.Settings) { s.KillSwitch = "while" }), crash{crashed: true, bypass: true}, "resume", false},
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
	connected := func() bool {
		events := make(chan session.Event, 1)
		events <- session.Event{Name: "status", Data: session.Status{State: "connected", Route: "bypass"}}
		close(events)
		var bypass bool
		keepLastUp(events, store, func(b bool) { bypass = b })
		if !bypass {
			t.Error("what came up is not noted")
		}
		return store.Get().LastUp
	}
	if !connected() { // by Auto-connect: nobody called connect
		t.Fatal("last_up is not set")
	}
	store.SwitchedOff()
	if connected() {
		t.Fatal("a late event switched the VPN on again")
	}
	if _, err := store.Set(map[string]json.RawMessage{"last_on": json.RawMessage("true")}); err != nil || !connected() {
		t.Fatal("last_up is not set after a new connect")
	}
}

type begun struct{ how, server string }

func (b *begun) Resume(_ context.Context, target engine.Target) (session.Status, error) {
	b.how, b.server = "resume", target.Server
	return session.Status{}, nil
}

func (b *begun) ConnectAtStart(_ context.Context, target engine.Target) (session.Status, error) {
	b.how, b.server = "connect", target.Server
	return session.Status{}, nil
}

// The service dies again before what it began at its start is up.
func TestACrashDuringTheConnectAtStart(t *testing.T) {
	list := func() ([]profile.Profile, error) {
		return []profile.Profile{{ID: "a", Sub: "s", Protocol: "awg"}}, nil
	}
	for name, patch := range map[string]string{
		"Auto-connect after a disconnect of yesterday": `{"last_server":"a","last_sub":"s","autoconnect":true,"kill_switch":"off"}`,
		"the bypass was on when Windows restarted":     `{"last_server":"a","last_sub":"s","restore":true,"last_on":true,"last_up":true,"mode":"bypass"}`,
	} {
		store, err := settings.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		var values map[string]json.RawMessage
		if err := json.Unmarshal([]byte(patch), &values); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Set(values); err != nil {
			t.Fatal(err)
		}
		var mark runMark
		for i := range 2 {
			run, last := beginRun(mark, time.Hour, func(m runMark) { mark = m })
			manager := &begun{}
			begin, forget := whatConnectsAtStart(store.Get(), last, list)
			beginAtStart(context.Background(), manager, begin, forget, store, run)
			if last.crashed != (i == 1) || manager.how == "" || manager.server != "a" {
				t.Errorf("%s, start %d: %+v", name, i+1, manager)
			}
		}
		store.SwitchedOff()
		_, last := beginRun(mark, time.Hour, func(runMark) {})
		if begin, _ := whatConnectsAtStart(store.Get(), last, list); begin != "" {
			t.Errorf("%s: %q after a disconnect", name, begin)
		}
	}
}

// Nothing to come back to: one attempt that ends at once, and nothing goes round.
func TestACrashWithTheDeviceRemovedTriesOnce(t *testing.T) {
	store, err := settings.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set(map[string]json.RawMessage{"last_server": json.RawMessage(`"a"`), "last_on": json.RawMessage("true"), "last_up": json.RawMessage("true"),
		"autoconnect": json.RawMessage("true"), "kill_switch": json.RawMessage(`"off"`)}); err != nil {
		t.Fatal(err)
	}
	fake := engine.NewFake(engine.FakeConfig{FailStartCode: "no_subscription"})
	manager := session.NewManager(fake, store.Get)
	defer manager.Close()
	run, last := beginRun(runMark{Alive: true}, time.Hour, func(runMark) {})
	begin, forget := whatConnectsAtStart(store.Get(), last, func() ([]profile.Profile, error) { return nil, nil })
	beginAtStart(context.Background(), manager, begin, forget, store, run)
	var status session.Status
	for range 200 {
		if status, err = manager.Status(context.Background()); err != nil || status.State == "error" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(1200 * time.Millisecond) // the first pause between two attempts is a second
	if status.Error != "no_subscription" || fake.StartCount() > 1 || store.Get().LastUp {
		t.Fatalf("%+v after %d attempts, last_up %v", status, fake.StartCount(), store.Get().LastUp)
	}
}

type pausedBefore struct {
	target      engine.Target
	on, connect bool
}

func (p *pausedBefore) PauseAtStart(_ context.Context, target engine.Target, on, connect bool) bool {
	p.target, p.on, p.connect = target, on, connect
	return on
}

func TestAPauseGoesOnAtStart(t *testing.T) {
	s := settings.Settings{LastServer: "a", LastSub: "s", LastOn: true} // neither autoconnect nor restore
	var p pausedBefore
	if !goOnWithPause(context.Background(), &p, s, crash{}) || p.target.Server != "a" || p.target.Sub != "s" || !p.on || !p.connect {
		t.Fatalf("%+v", p)
	}
	if goOnWithPause(context.Background(), &p, s, crash{often: true}); p.connect {
		t.Fatal("connects in a loop of crashes")
	}
	s.LastOn = false
	if goOnWithPause(context.Background(), &p, s, crash{}) || p.on {
		t.Fatal("a pause after the person had disconnected")
	}
}
