package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// pauseTime is the wall clock and the time since the system started: a sleep moves both, a person only the first.
type pauseTime struct {
	mu   sync.Mutex
	at   time.Time
	boot time.Duration
}

func newPauseTime() *pauseTime {
	return &pauseTime{at: time.Date(2026, 12, 26, 14, 40, 0, 0, time.UTC), boot: 5 * time.Hour}
}

func (p *pauseTime) pass(d time.Duration) { p.set(d, d) }

func (p *pauseTime) set(wall, boot time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.at, p.boot = p.at.Add(wall), p.boot+boot
}

// reboot begins the time since the start anew. The service of before is gone by then, or is about to be.
func (p *pauseTime) reboot(up time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.boot = up
}

func (p *pauseTime) pauses(dir string) Pauses {
	return Pauses{Dir: dir, Now: func() time.Time { p.mu.Lock(); defer p.mu.Unlock(); return p.at },
		Boot: func() time.Duration { p.mu.Lock(); defer p.mu.Unlock(); return p.boot }}
}

// pauseFake knows whether the network is open: closed by Hold, open again by Stop and by a start without a hold.
type pauseFake struct {
	*engine.Fake
	mu     sync.Mutex
	closed bool
	refuse bool // the firewall does not close
	onStop func()
}

func (f *pauseFake) note(closed bool) { f.mu.Lock(); f.closed = closed; f.mu.Unlock() }
func (f *pauseFake) isClosed() bool   { f.mu.Lock(); defer f.mu.Unlock(); return f.closed }
func (f *pauseFake) Hold() bool {
	f.mu.Lock()
	refuse := f.refuse
	f.mu.Unlock()
	if refuse {
		return false
	}
	f.note(true)
	return f.Fake.Hold()
}
func (f *pauseFake) SupportsHold() bool { return true }
func (f *pauseFake) Stop() {
	if f.onStop != nil {
		f.onStop()
	}
	f.note(false)
	f.Fake.Stop()
}

type pauseRig struct {
	t       *testing.T
	dir     string
	time    *pauseTime
	fake    *pauseFake
	store   *settings.Store
	manager *Manager
	events  *Subscription
	backoff time.Duration
	step    time.Duration
	routes  RouteState
}

func newPauseRig(t *testing.T, killSwitch string) *pauseRig {
	t.Helper()
	r := &pauseRig{t: t, dir: t.TempDir(), time: newPauseTime(), store: testSettings(t, killSwitch), backoff: 2 * time.Millisecond, step: time.Millisecond}
	r.boot()
	return r
}

// boot is a start of the service: the engine and the session are new, the file is as it was left.
func (r *pauseRig) boot() {
	r.t.Helper()
	if r.manager != nil {
		r.manager.Close()
	}
	r.fake = &pauseFake{Fake: engine.NewFake(engine.FakeConfig{StepDelay: r.step})}
	r.fake.SetProfiles(autoProfiles("p1", "p2")...)
	timing := defaultManagerTiming()
	timing.probeInterval = time.Hour
	r.routes.Pauses = r.time.pauses(r.dir)
	r.manager = newManagerWithTimings(r.fake, r.store.Get, timing, []time.Duration{r.backoff}, r.routes)
	r.t.Cleanup(r.manager.Close)
	var err error
	if r.events, err = r.manager.Events().Subscribe([]string{"status"}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *pauseRig) until(what string, match func(Status) bool) Status {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		status, err := r.manager.Status(context.Background())
		if err != nil {
			r.t.Fatal(err)
		}
		if match(status) {
			return status
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("no %s: %+v, pause %+v", what, status, status.Pause)
		}
		time.Sleep(time.Millisecond)
	}
}

func (r *pauseRig) connected(server string) {
	r.t.Helper()
	if _, err := r.manager.Connect(context.Background(), engine.Target{Server: server, Protocol: "auto", Sub: "sub"}); err != nil {
		r.t.Fatal(err)
	}
	r.until("connection", func(s Status) bool { return s.State == "connected" && s.ServerID == server })
}

func (r *pauseRig) pause(length string) Status {
	r.t.Helper()
	status, err := r.manager.Pause(context.Background(), length, r.store.Get().KillSwitch == "always")
	if err != nil {
		r.t.Fatal(err)
	}
	return status
}

// starts waits for that many starts of the engine in all. The end of a pause goes to the disk first, and a busy one may
// take its time: only a start that never comes is a failure here.
func (r *pauseRig) starts(want uint64) {
	r.t.Helper()
	for deadline := time.Now().Add(15 * time.Second); r.fake.StartCount() < want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("engine starts = %d; want at least %d", r.fake.StartCount(), want)
		}
	}
}

// awake lets time pass as the session sees it, look by look.
func (r *pauseRig) awake(d time.Duration) {
	r.t.Helper()
	for ; d > 0; d -= time.Second {
		r.time.pass(time.Second)
		r.look()
	}
}

// look waits until the session has seen the time: it looks after each answer, so the second one comes after a look.
func (r *pauseRig) look() Status {
	r.t.Helper()
	r.until("status", func(Status) bool { return true })
	return r.until("status", func(Status) bool { return true })
}

// wake is what the service hears after a sleep; it looks at the time then.
func (r *pauseRig) wake() { r.manager.NetworkChanged("resume", time.Hour) }

func (r *pauseRig) start(on, connect bool) bool {
	return r.manager.PauseAtStart(context.Background(), engine.Target{Server: "p2", Sub: "sub"}, on, connect)
}

func (r *pauseRig) kept() bool {
	data, err := os.ReadFile(filepath.Join(r.dir, pauseFile))
	return err == nil && string(data) != pauseNone
}

func paused(s Status) bool { return s.State == "paused" }

func code(err error) string {
	var coded *CodeError
	errors.As(err, &coded)
	if coded == nil {
		return ""
	}
	return coded.Code
}

func TestPauseAndReturn(t *testing.T) {
	for _, killSwitch := range []string{"off", "while", "always"} {
		t.Run(killSwitch, func(t *testing.T) {
			r := newPauseRig(t, killSwitch)
			r.connected("p2")
			r.fake.onStop = func() {
				if !r.kept() {
					t.Error("the VPN went down before the pause was written")
				}
			}
			status := r.pause("15m")
			r.fake.onStop = nil
			end := r.time.at.Add(15 * time.Minute).Unix()
			if status.State != "paused" || status.Server != "p2" || status.Pause == nil || *status.Pause != (PauseStatus{State: "on", UntilUnix: end, Open: true}) || r.fake.isClosed() {
				t.Fatalf("%+v, pause %+v, closed %v", status, status.Pause, r.fake.isClosed())
			}
			r.time.pass(15*time.Minute - time.Second)
			r.wake()
			if status := r.until("pause", func(Status) bool { return true }); !paused(status) || r.fake.StartCount() != 1 {
				t.Fatalf("a second before the end: %+v", status)
			}
			r.time.pass(time.Second)
			r.wake()
			up := r.until("return", connected)
			if up.ServerID != "p2" || up.Pause != nil || r.kept() {
				t.Fatalf("after the pause: %+v, pause %+v, the file is there: %v", up, up.Pause, r.kept())
			}
			if last := r.fake.Targets()[1]; last.Hold != (killSwitch == "always") {
				t.Fatalf("the connect after the pause holds the network: %v", last.Hold)
			}
			wantMoves(t, r.manager) // it is no move between servers
			// no event says that the VPN is up and has a pause
			for {
				select {
				case event := <-r.events.C:
					if s := event.Data.(Status); s.State == "connected" && s.Pause != nil || s.State == "paused" && s.Pause == nil {
						t.Fatalf("event %+v, pause %+v", s, s.Pause)
					}
					continue
				default:
				}
				break
			}
		})
	}
}

func TestPauseEndsByItsOwnTimer(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	mark := pauseMark{Start: r.time.at.Unix(), Until: r.time.at.Unix() + 1, BootMS: r.time.boot.Milliseconds()}
	if err := r.manager.pauses.save(mark, os.Rename); err != nil {
		t.Fatal(err)
	}
	r.boot()
	if !r.start(true, true) {
		t.Fatal("the pause was not taken up")
	}
	r.until("pause", paused)
	r.time.pass(time.Second)
	r.until("return", connected) // nobody woke it
}

// With "while" the network stays open when the VPN does not come back, and the status says so; attempts go on.
func TestPauseEndsAndTheServerDoesNotAnswer(t *testing.T) {
	for killSwitch, open := range map[string]bool{"off": true, "while": true, "always": false} {
		for _, failure := range []string{"no_server_answers", "tunnel_failed"} {
			t.Run(killSwitch+" "+failure, func(t *testing.T) {
				r := newPauseRig(t, killSwitch)
				r.connected("p1")
				r.pause("15m")
				r.fake.SetFailStartCode(failure)
				r.time.pass(15 * time.Minute)
				end := r.time.at.Unix()
				r.wake()
				r.starts(4)
				status := r.until("retry", func(s Status) bool { return s.State == "reconnecting" && s.Error == failure })
				if status.Pause == nil || *status.Pause != (PauseStatus{State: "ended", UntilUnix: end, Open: open}) || r.fake.isClosed() == open {
					t.Fatalf("%+v, pause %+v, closed %v", status, status.Pause, r.fake.isClosed())
				}
				r.awake(pauseFailed)
				r.until("word of the failure", func(s Status) bool { return s.Pause != nil && s.Pause.Failed })
				if !r.kept() {
					t.Fatal("the promise is gone before the VPN is up")
				}
				r.fake.SetFailStartCode("")
				if up := r.until("return", connected); up.Pause != nil || r.kept() {
					t.Fatalf("pause %+v, the file is there: %v", up.Pause, r.kept())
				}
			})
		}
	}
}

func TestPauseEndsWithAnEndedSubscription(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("1h")
	r.fake.SetFailStartCode("no_subscription")
	r.time.pass(time.Hour)
	r.wake()
	status := r.until("end", func(s Status) bool { return s.State == "error" })
	if status.Error != "no_subscription" || status.Pause == nil || !status.Pause.Failed || !status.Pause.Open || r.fake.isClosed() {
		t.Fatalf("%+v, pause %+v", status, status.Pause)
	}
}

// The person connects after a pause that ended in a refusal: nothing of it is in the answer.
func TestPauseIsForgottenByAConnect(t *testing.T) {
	r := newPauseRig(t, "always")
	r.connected("p1")
	r.pause("15m")
	r.fake.SetFailStartCode("auth_rejected")
	r.time.pass(15 * time.Minute)
	r.wake()
	if s := r.until("refusal", func(s Status) bool { return s.State == "blocked" }); s.Pause == nil || !s.Pause.Failed || s.Pause.Open {
		t.Fatalf("%+v, pause %+v", s, s.Pause)
	}
	status, err := r.manager.Connect(context.Background(), engine.Target{Server: "p1", Protocol: "auto", Sub: "sub"})
	if err != nil || status.Pause != nil || r.kept() {
		t.Fatalf("%+v, pause %+v, %v", status, status.Pause, err)
	}
}

func TestPauseWhereItIsRefused(t *testing.T) {
	r := newPauseRig(t, "while")
	if _, err := r.manager.Pause(context.Background(), "1h", false); code(err) != "not_on" || r.kept() {
		t.Fatalf("off: %v", err)
	}
	r = newPauseRig(t, "always")
	pause := func(length string, confirmed bool) string {
		_, err := r.manager.Pause(context.Background(), length, confirmed)
		return code(err)
	}
	if got := pause("1h", true); got != "not_on" {
		t.Fatalf("switched off: %q", got)
	}
	r.connected("p1")
	if got := pause("1h", false); got != "needs_confirm" {
		t.Fatalf("not confirmed: %q", got)
	}
	if got := pause("2h", true); got != "bad_params" {
		t.Fatalf("another length: %q", got)
	}
	r.dir = filepath.Join(r.dir, "gone") // a manager whose directory is not there
	r.boot()
	r.connected("p1")
	if got := pause("1h", true); got != "pause_not_saved" {
		t.Fatalf("not written: %q", got)
	}
	if s := r.until("connection", func(Status) bool { return true }); s.State != "connected" || s.Pause != nil || r.fake.StopCount() != 0 {
		t.Fatalf("a refused pause left %+v", s)
	}
	if _, err := r.store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"bypass"`)}); err != nil {
		t.Fatal(err)
	}
	if got := pause("1h", true); got != "not_on" {
		t.Fatalf("in the bypass: %q", got)
	}
}

func TestPauseAndWhatThePersonDoes(t *testing.T) {
	ctx := context.Background()
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("1h")
	if status, err := r.manager.Disconnect(ctx); err != nil || status.State != "off" || status.Pause != nil || r.kept() {
		t.Fatalf("disconnect: %+v, %v, the file is there: %v", status, err, r.kept())
	}
	r.time.pass(2 * time.Hour)
	r.wake()
	if s := r.until("status", func(Status) bool { return true }); s.State != "off" || r.fake.StartCount() != 1 {
		t.Fatalf("a pause outlived the disconnect: %+v", s)
	}

	r.connected("p1")
	r.pause("1h")
	r.connected("p2") // the person picks another server
	if s := r.until("connection", connected); s.Pause != nil || r.kept() {
		t.Fatalf("connect: pause %+v, the file is there: %v", s.Pause, r.kept())
	}

	r.pause("1h")
	if status, err := r.manager.EndPause(ctx); err != nil || status.State != "connecting" || status.Pause != nil {
		t.Fatalf("turn on now: %+v, %v", status, err)
	}
	if s := r.until("connection", connected); s.ServerID != "p2" || r.kept() {
		t.Fatalf("turn on now went to %s, the file is there: %v", s.ServerID, r.kept())
	}
	starts := r.fake.StartCount()
	if status, err := r.manager.EndPause(ctx); err != nil || status.State != "connected" || r.fake.StartCount() != starts {
		t.Fatalf("without a pause: %+v, %v", status, err)
	}

	r.pause("1h")
	r.time.pass(50 * time.Minute)
	if status := r.pause("15m"); status.Pause.UntilUnix != r.time.at.Add(15*time.Minute).Unix() {
		t.Fatalf("a second pause ends at %d", status.Pause.UntilUnix)
	}
	r.time.pass(14 * time.Minute) // the first one is over by now
	r.wake()
	r.until("pause", paused)

	r = newPauseRig(t, "always")
	r.connected("p1")
	r.pause("1h")
	if status, err := r.manager.Disconnect(ctx); err != nil || status.State != "blocked" || status.Error != "kill_switch" || !r.fake.isClosed() || r.kept() {
		t.Fatalf("disconnect with always: %+v, %v", status, err)
	}
}

func TestPauseAndTheKillSwitchTurnedToAlways(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("1h")
	setKillSwitch(t, r.store, "off")
	r.manager.SettingsChanged()
	if s := r.until("status", func(Status) bool { return true }); !paused(s) {
		t.Fatalf("turned off: %+v", s)
	}
	r.fake.SetFailStartCode("no_server_answers")
	setKillSwitch(t, r.store, "always")
	r.manager.SettingsChanged()
	s := r.until("end of the pause", func(s Status) bool { return s.State == "reconnecting" })
	if !r.fake.isClosed() || s.Pause == nil || s.Pause.Open || s.Pause.UntilUnix != r.time.at.Unix() {
		t.Fatalf("closed %v, pause %+v", r.fake.isClosed(), s.Pause)
	}
	// and one that was confirmed stays, whatever else is set
	r = newPauseRig(t, "always")
	r.connected("p1")
	r.pause("1h")
	r.manager.SettingsChanged()
	if s := r.until("status", func(Status) bool { return true }); !paused(s) || r.fake.isClosed() {
		t.Fatalf("confirmed: %+v", s)
	}
}

func TestPauseAcrossAStart(t *testing.T) {
	const hour = time.Hour
	for _, c := range []struct {
		name        string
		kill        string
		wall, boot  time.Duration // what passed meanwhile; boot counts from a new start when reboot is set
		reboot      bool
		on, connect bool
		want        string // paused, connected, none
		left        time.Duration
	}{
		{"restart", "while", 10 * time.Minute, 10 * time.Minute, false, true, true, "paused", 50 * time.Minute},
		{"reboot, always", "always", 10 * time.Minute, time.Minute, true, true, true, "paused", 50 * time.Minute},
		{"over meanwhile", "while", 2 * hour, time.Minute, true, true, true, "connected", 0},
		{"over meanwhile, in a loop of crashes", "while", 2 * hour, 2 * hour, false, true, false, "none", 0},
		{"going on, in a loop of crashes", "while", 10 * time.Minute, 10 * time.Minute, false, true, false, "paused", 50 * time.Minute},
		{"switched off", "while", 10 * time.Minute, 10 * time.Minute, false, false, true, "none", 0},
		{"clock set back before the pause, reboot", "while", -hour, time.Minute, true, true, true, "connected", 0},
		{"clock set back, same start of Windows", "while", 0, hour, false, true, true, "connected", 0},
		{"clock set back a little, reboot", "while", -30 * time.Second, time.Minute, true, true, true, "paused", hour},
		{"up longer than before", "while", 10 * time.Minute, 5*hour + 5*time.Minute, true, true, true, "paused", 50 * time.Minute},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newPauseRig(t, c.kill)
			r.connected("p1")
			r.pause("1h")
			r.manager.Close()
			if !r.kept() {
				t.Fatal("the service stopped and took the pause with it")
			}
			r.time.set(c.wall, c.boot)
			if c.reboot {
				r.time.reboot(c.boot)
			}
			r.boot()
			if got := r.start(c.on, c.connect); got != (c.want != "none") {
				t.Fatalf("taken up: %v", got)
			}
			switch c.want {
			case "paused":
				if s := r.until("pause", paused); r.fake.isClosed() || r.fake.StartCount() != 0 || s.Pause == nil || !s.Pause.Open {
					t.Fatalf("%+v, pause %+v, closed %v", s, s.Pause, r.fake.isClosed())
				}
				r.time.pass(c.left - time.Second)
				r.wake()
				r.until("pause", paused)
				r.time.pass(time.Second)
				r.wake()
				if s := r.until("return", connected); s.ServerID != "p2" { // the server the settings name
					t.Fatalf("went to %s", s.ServerID)
				}
			case "connected":
				r.until("return", connected)
			default:
				if r.kept() != c.on {
					t.Fatalf("the file is there: %v", r.kept())
				}
			}
		})
	}
}

// A file that cannot be read says that there was a pause: the VPN comes back now rather than never.
func TestPauseWithoutAGoodFile(t *testing.T) {
	r := newPauseRig(t, "while")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.dir, pauseFile), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if write(pauseNone); r.start(true, true) {
		t.Fatal("no pause was taken for one")
	}
	for _, text := range []string{"", "{", `{"start":10,"until":5}`, fmt.Sprintf(`{"start":%d,"until":%d}`, r.time.at.Unix(), r.time.at.Add(48*time.Hour).Unix())} {
		write(text)
		if !r.start(true, true) {
			t.Fatalf("%q: the VPN does not come back", text)
		}
		r.until("return", connected)
		if r.kept() {
			t.Fatalf("%q is still there", text)
		}
		r.boot()
	}
	write("{")
	if r.start(false, true) || r.kept() {
		t.Fatal("a broken file after a disconnect")
	}
}

// What ends a pause for good is in the file: a crash before the VPN is up does not begin the pause again.
func TestPauseThatEndedDoesNotBeginAgain(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("1h")
	r.time.pass(20 * time.Minute)
	r.fake.SetFailStartCode("no_server_answers")
	setKillSwitch(t, r.store, "always")
	r.manager.SettingsChanged()
	r.until("end", func(s Status) bool { return s.State == "reconnecting" })
	setKillSwitch(t, r.store, "while")
	r.time.set(-30*time.Second, 0) // so little is no clock that was set back
	r.time.reboot(time.Minute)     // a reboot
	r.boot()
	if !r.start(true, true) {
		t.Fatal("the VPN does not come back")
	}
	r.until("return", connected)
}

// After a loop of crashes the VPN came up another way: the old file must not open the network at a later start.
func TestPauseFileGoesWhenTheVPNIsUp(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("15m")
	r.time.pass(time.Hour)
	r.boot()
	if r.start(true, false) || !r.kept() {
		t.Fatal("taken up in a loop of crashes, or forgotten")
	}
	if _, err := r.manager.Resume(context.Background(), engine.Target{Server: "p1", Protocol: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	r.until("connection", connected)
	if r.kept() {
		t.Fatal("the file outlived the return of the VPN")
	}
}

// A file that cannot be removed when the pause is over for the person goes later: the next start must not take it up.
func TestPauseFileIsRemovedAgain(t *testing.T) {
	r := newPauseRig(t, "always")
	r.connected("p1")
	r.pause("1h")
	file := filepath.Join(r.dir, pauseFile)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// held open by another program: Windows does not remove it then, but lets it be written
	held, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	r.connected("p1")
	if r.kept() || r.start(true, true) {
		t.Fatal("the pause is in the file that is held open")
	}
	held.Close()

	// a folder that is not empty can be neither removed nor written
	if err := errors.Join(os.RemoveAll(file), os.MkdirAll(filepath.Join(file, "in"), 0700)); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{pauses: r.time.pauses(r.dir)}
	actor := &actorState{pausing: pausing{state: "ended"}}
	manager.dropPause(actor)
	manager.syncPause(actor)
	if err := errors.Join(os.RemoveAll(file), os.WriteFile(file, data, 0600)); err != nil {
		t.Fatal(err)
	}
	manager.syncPause(actor)
	if r.kept() {
		t.Fatal("the pause is there still")
	}
	r.pause("1h")
	manager.syncPause(actor)
	if !r.kept() {
		t.Fatal("a later pause went too")
	}
}

// A new count that could not be written is written later.
func TestPauseIsWrittenAgain(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("1h")
	file, away := filepath.Join(r.dir, pauseFile), r.dir+"-away"
	if err := os.Rename(r.dir, away); err != nil {
		t.Fatal(err)
	}
	r.time.set(-3*time.Hour, 0)
	r.wake()
	want := r.time.at.Add(time.Hour).Unix()
	r.until("new count", func(s Status) bool { return s.Pause != nil && s.Pause.UntilUnix == want })
	if err := os.Rename(away, r.dir); err != nil {
		t.Fatal(err)
	}
	r.wake()
	r.until("pause", paused)
	if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), strconv.FormatInt(want, 10)) {
		t.Fatalf("%s, %v", data, err)
	}

	// its end too, while the server does not answer
	r.fake.SetFailStartCode("no_server_answers")
	if err := os.Rename(r.dir, away); err != nil {
		t.Fatal(err)
	}
	r.time.pass(time.Hour)
	r.wake()
	r.until("end", func(s Status) bool { return s.Pause != nil && s.Pause.State == "ended" })
	if err := os.Rename(away, r.dir); err != nil {
		t.Fatal(err)
	}
	r.look()
	if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), `"ended":true`) {
		t.Fatalf("%s, %v", data, err)
	}
}

// With "always" the attempts after a pause go round the servers as in any session: nothing else opens the network.
func TestPauseEndsOnAServerThatIsGone(t *testing.T) {
	r := newPauseRig(t, "always")
	if _, err := r.store.Set(map[string]json.RawMessage{"on_server_down": json.RawMessage(`"next"`)}); err != nil {
		t.Fatal(err)
	}
	r.connected("p1")
	r.pause("15m")
	r.fake.SetFailing("p1")
	r.time.pass(15 * time.Minute)
	r.wake()
	if s := r.until("return", connected); s.ServerID != "p2" {
		t.Fatalf("%+v", s)
	}
}

// afterPause pauses a session on p1 in "while" with the settings, ends the pause and hands over the rig.
func afterPause(t *testing.T, set map[string]string, fail func(*pauseRig)) *pauseRig {
	t.Helper()
	r := newPauseRig(t, "while")
	r.set(set)
	r.connected("p1")
	r.pause("15m")
	fail(r)
	r.time.pass(15 * time.Minute)
	r.wake()
	return r
}

func (r *pauseRig) set(values map[string]string) {
	r.t.Helper()
	raw := map[string]json.RawMessage{}
	for key, value := range values {
		raw[key] = json.RawMessage(value)
	}
	if _, err := r.store.Set(raw); err != nil {
		r.t.Fatal(err)
	}
}

// attempts are the servers of the attempts from the given one on.
func (r *pauseRig) attempts(from uint64) (servers []string) {
	for _, target := range r.fake.Targets()[from:] {
		servers = append(servers, target.Server)
		if target.Hold {
			r.t.Errorf("the attempt at %s holds the network", target.Server)
		}
	}
	return servers
}

// After a pause the VPN goes on to another server as the settings say, with the network open until it is up.
func TestPauseEndsAndGoesRound(t *testing.T) {
	for _, mode := range []string{"next", "fastest"} {
		for _, kill := range []string{"while", "off"} {
			t.Run(mode+" "+kill, func(t *testing.T) {
				r := afterPause(t, map[string]string{"on_server_down": `"` + mode + `"`, "kill_switch": `"` + kill + `"`}, func(r *pauseRig) {
					r.fake.SetFastest("p2")
					r.fake.SetFailing("p1")
				})
				if s := r.until("return", connected); s.ServerID != "p2" {
					t.Fatalf("%+v", s)
				}
				if got := r.attempts(1); got[0] != "p1" || got[1] != "p1" || r.fake.HoldCount() != 0 {
					t.Fatalf("attempts at %q, held %d times", got, r.fake.HoldCount())
				}
				wantMoves(t, r.manager, "p1>p2 no_server_answers service")
			})
		}
	}
}

func TestPauseEndsAndKeepsToTheServer(t *testing.T) {
	fail := func(r *pauseRig) { r.fake.SetFailing("p1") }
	r := afterPause(t, nil, fail) // the defaults
	r.starts(12)
	for _, server := range r.attempts(1) {
		if server != "p1" {
			t.Fatalf("went to %s", server)
		}
	}

	// no network is no failure of a server
	next := map[string]string{"on_server_down": `"next"`, "whitelist_auto": "true"}
	r = afterPause(t, next, func(r *pauseRig) {
		r.fake.SetProfiles(whitelistProfiles()...)
		r.fake.SetFailStartCode("offline")
	})
	r.starts(20)
	if s := r.until("status", func(Status) bool { return true }); s.Server != "p1" || s.WhitelistByRule {
		t.Fatalf("%+v", s)
	}
	r.fake.SetFailStartCode("")
	if s := r.until("return", connected); s.ServerID != "p1" {
		t.Fatalf("%+v", s)
	}

	// the service's own first connect at its start is as it was
	r = newPauseRig(t, "while")
	r.set(next)
	r.fake.SetFailing("p1")
	if _, err := r.manager.ConnectAtStart(context.Background(), engine.Target{Server: "p1", Protocol: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	r.starts(12)
	for _, server := range r.attempts(0) {
		if server != "p1" {
			t.Fatalf("a first connect went to %s", server)
		}
	}

	// "always" holds the network anyway, and goes round
	r = newPauseRig(t, "always")
	r.set(next)
	r.fake.SetFailing("p1")
	if _, err := r.manager.ConnectAtStart(context.Background(), engine.Target{Server: "p1", Protocol: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	if s := r.until("return", connected); s.ServerID != "p2" {
		t.Fatalf("%+v", s)
	}
}

func TestPauseEndsAndTheRuleForAllowlists(t *testing.T) {
	for _, server := range []string{"p1", "auto"} {
		t.Run(server, func(t *testing.T) {
			r := newPauseRig(t, "while")
			r.fake.SetProfiles(whitelistProfiles()...)
			r.set(map[string]string{"whitelist_auto": "true"})
			r.connected("p1")
			r.fake.SetFailing("p1", "p2", "p3")
			if server == "auto" {
				r.fake.SetFailing()
				connectTo(t, r.manager, "auto")
				r.until("Auto", connected)
				r.fake.SetFailing("p1", "p2", "p3")
			}
			r.manager.NetworkChanged("wake", time.Hour)
			r.until("the rule", func(s Status) bool { return s.State == "connected" && s.WhitelistByRule })
			before, starts := told(r.manager.Moves()), r.fake.StartCount()
			r.pause("15m")
			r.time.pass(15 * time.Minute)
			r.wake()
			s := r.until("return", connected)
			if s.ServerID != "wl" || !s.WhitelistByRule {
				t.Fatalf("%+v", s)
			}
			tried := r.attempts(starts) // counted anew: the ordinary ones first
			if len(tried) < 4 || slices.Contains(tried[:len(tried)-1], "wl") || server == "p1" && len(tried) != 7 {
				t.Fatalf("attempts at %q", tried)
			}
			wantMoves(t, r.manager, before...) // on the same path as before
		})
	}
}

func TestPauseEndsAndGoesRoundAfterAStart(t *testing.T) {
	r := newPauseRig(t, "while")
	r.set(map[string]string{"on_server_down": `"next"`})
	r.connected("p1")
	r.pause("15m")
	r.boot()
	r.start(true, true) // the settings name p2
	r.until("pause", paused)
	r.pause("1h") // once more: what was up is still known
	r.boot()
	r.fake.SetFailing("p2")
	r.time.pass(time.Hour)
	r.start(true, true)
	if s := r.until("return", connected); s.ServerID != "p1" {
		t.Fatalf("%+v", s)
	}
	r.attempts(0)
	wantMoves(t, r.manager) // it was on p1 before
}

// A pause of a VPN that had not been up yet is the same promise.
func TestPauseOfAFirstConnectGoesRound(t *testing.T) {
	r := newPauseRig(t, "while")
	r.step = 50 * time.Millisecond
	r.boot()
	r.set(map[string]string{"on_server_down": `"next"`})
	r.fake.SetFailing("p1")
	connectTo(t, r.manager, "p1")
	r.pause("15m")
	r.time.pass(15 * time.Minute)
	r.wake()
	if s := r.until("return", connected); s.ServerID != "p2" {
		t.Fatalf("%+v", s)
	}
}

// What the person begins is a connect as any other, during the pause and after it.
func TestPauseAndAConnectThatFails(t *testing.T) {
	next := map[string]string{"on_server_down": `"next"`}
	r := newPauseRig(t, "while")
	r.set(next)
	r.connected("p1")
	r.pause("15m")
	r.fake.SetFailing("p1")
	if _, err := r.manager.EndPause(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := r.until("end", func(s Status) bool { return s.State != "connecting" }); s.State != "error" || s.Pause != nil || r.kept() {
		t.Fatalf("%+v", s)
	}

	r = newPauseRig(t, "while")
	r.backoff = time.Hour
	r.boot()
	r.set(next)
	r.connected("p1")
	r.pause("15m")
	r.fake.SetFailing("p1")
	r.time.pass(15 * time.Minute)
	r.wake()
	r.until("attempts", func(s Status) bool { return s.State == "reconnecting" })
	connectTo(t, r.manager, "p1")
	if s := r.until("end", func(s Status) bool { return s.State == "error" || s.State == "connected" }); s.State != "error" || s.Pause != nil || r.kept() {
		t.Fatalf("%+v", s)
	}
}

// A change of settings between two attempts, once the service has turned to a server with another way through the PC: no
// setting of the way has changed, so the network stays open.
func TestPauseEndsAndTheRoundMeetsASetting(t *testing.T) {
	r := newPauseRig(t, "while")
	r.backoff = 300 * time.Millisecond
	r.routes.Path = func(s settings.Settings, target engine.Target, _ string) string { return target.Server + s.RouteMode }
	r.boot()
	r.set(map[string]string{"on_server_down": `"next"`})
	r.connected("p1")
	r.pause("15m")
	r.fake.SetFailing("p1")
	r.time.pass(15 * time.Minute)
	r.wake()
	r.until("the next server", func(s Status) bool { return s.State == "reconnecting" && s.Server == "p2" })
	r.manager.SettingsChanged()
	if s := r.until("return", connected); s.ServerID != "p2" || r.fake.HoldCount() != 0 {
		t.Fatalf("%+v, held %d times", s, r.fake.HoldCount())
	}
	r.attempts(1)
}

// One failure without a network is no reason for the path for allowlists, whatever setting changes then.
func TestPauseEndsAndTheHintWaits(t *testing.T) {
	for _, kill := range []string{"while", "always"} {
		r := newPauseRig(t, kill)
		r.backoff = time.Hour
		r.boot()
		r.fake.SetProfiles(whitelistProfiles()...)
		r.set(map[string]string{"whitelist_auto": "true"})
		r.connected("p1")
		r.pause("15m")
		r.fake.SetFailStartCode("offline")
		r.time.pass(15 * time.Minute)
		r.wake()
		r.until("attempt", func(s Status) bool { return s.State == "reconnecting" })
		r.manager.SettingsChanged()
		if s := r.look(); s.WhitelistHint || s.WhitelistByRule {
			t.Fatalf("%s: %+v", kill, s)
		}
	}
}

// Auto back on the path from before the pause has left none, though another did not answer.
func TestPauseEndsWhereItBegan(t *testing.T) {
	r := newPauseRig(t, "while")
	r.fake.SetFailing("p1")
	connectTo(t, r.manager, "auto")
	r.until("Auto", connected)
	before := told(r.manager.Moves())
	r.pause("15m")
	r.time.pass(15 * time.Minute)
	r.wake()
	if s := r.until("return", connected); s.ServerID != "p2" || s.Switched != nil {
		t.Fatalf("%+v, switched %+v", s, s.Switched)
	}
	wantMoves(t, r.manager, before...)
}

func TestPauseSaysWhetherTheNetworkIsOpen(t *testing.T) {
	r := newPauseRig(t, "always")
	r.connected("p1")
	r.pause("15m")
	r.fake.SetFailStartCode("no_server_answers")
	r.fake.mu.Lock()
	r.fake.refuse = true
	r.fake.mu.Unlock()
	r.time.pass(15 * time.Minute)
	r.wake()
	s := r.until("refusal", func(s Status) bool { return s.CannotClose })
	if s.Pause == nil || !s.Pause.Open {
		t.Fatalf("the firewall has not closed it: %+v, pause %+v", s, s.Pause)
	}

	closing := &Manager{engine: r.fake, getSettings: r.store.Get, pauses: r.time.pauses(""), hub: NewHub(4)}
	events, err := closing.hub.Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	r.fake.mu.Lock()
	r.fake.refuse = false
	r.fake.mu.Unlock()
	refused := &actorState{unclosed: true, status: Status{State: "error"}, pausing: pausing{state: "ended", seen: r.time.boot}}
	closing.notePause(refused)
	if closing.closeAgain(refused); !refused.status.Pause.Failed || refused.status.State != "blocked" {
		t.Fatalf("%+v", refused.status)
	}
	if told := (<-events.C).Data.(Status); told.Pause.Open {
		t.Fatal("the event says that the closed network is open")
	}

	manager := &Manager{getSettings: r.store.Get, pauses: r.time.pauses("")}
	for state, open := range map[string]bool{"sign_in": true, "blocked": false, "connecting": false} {
		actor := &actorState{status: Status{State: state}, pausing: pausing{state: "ended", seen: r.time.boot}}
		if manager.notePause(actor); actor.status.Pause.Open != open {
			t.Errorf("%s: open %v", state, actor.status.Pause.Open)
		}
	}
}

// The word of a failure comes while the first attempt still runs, but not for the time the PC slept.
func TestPauseFailedInTime(t *testing.T) {
	r := newPauseRig(t, "while")
	r.backoff = time.Hour
	r.boot()
	r.connected("p1")
	r.pause("15m")
	r.fake.SetFailStartCode("no_server_answers")
	r.time.pass(15 * time.Minute)
	r.wake()
	r.until("end", func(s Status) bool { return s.State == "reconnecting" && s.Step == "" })
	r.awake(20 * time.Second)
	r.time.pass(3 * time.Hour) // asleep between two attempts
	if s := r.look(); s.Pause == nil || s.Pause.Failed {
		t.Fatalf("before word of the wake-up: %+v", s.Pause)
	}
	r.wake()
	r.awake(pauseFailed - time.Second)
	if s := r.until("status", func(Status) bool { return true }); s.Pause == nil || s.Pause.Failed {
		t.Fatalf("too early after a sleep: %+v", s.Pause)
	}
	r.awake(time.Second)
	r.until("word of the failure", func(s Status) bool { return s.Pause != nil && s.Pause.Failed })

	manager := &Manager{getSettings: r.store.Get, pauses: r.time.pauses("")}
	actor := &actorState{status: Status{State: "connecting"}, pausing: pausing{state: "ended", seen: r.time.boot, awake: pauseFailed}}
	if manager.notePause(actor); !actor.status.Pause.Failed {
		t.Fatal("no word of a first attempt that takes too long")
	}
	// an attempt ended in an error, and the service begins another: the word stays until the VPN is up
	actor = &actorState{status: Status{State: "error"}, pausing: pausing{state: "ended", seen: r.time.boot}}
	manager.notePause(actor)
	actor.status.State = "reconnecting"
	if manager.notePause(actor); !actor.status.Pause.Failed {
		t.Fatal("the word of the failure went with the next attempt")
	}
}

// The kill switch was turned to "always" while no service ran: nobody has agreed to an open network.
func TestPauseThatWasNotConfirmedAtStart(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("1h")
	setKillSwitch(t, r.store, "always")
	r.boot()
	if r.start(true, false) || !r.kept() || r.fake.StartCount() != 0 {
		t.Fatal("it connects in a loop of crashes")
	}
	r.start(true, true)
	r.until("return", connected)
	if target := r.fake.Targets()[0]; !target.Hold {
		t.Fatal("the network was open on the way")
	}
}

// The clock is set back while the service runs: the pause is not longer for it, and the window counts down to its real end.
func TestPauseAndAClockSetBack(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("1h")
	r.time.pass(20 * time.Minute)
	r.time.set(-3*time.Hour, 0)
	r.wake()
	want := r.time.at.Add(40 * time.Minute).Unix()
	if s := r.until("status", func(Status) bool { return true }); !paused(s) || s.Pause.UntilUnix != want {
		t.Fatalf("%+v, pause %+v, want its end at %d", s, s.Pause, want)
	}
	r.time.set(5*time.Minute, time.Minute) // a reboot
	r.time.reboot(time.Minute)
	r.boot()
	r.start(true, true)
	if s := r.until("pause", paused); s.Pause.UntilUnix != want {
		t.Fatalf("after a reboot: %+v", s.Pause)
	}
	r.time.pass(35 * time.Minute)
	r.wake()
	r.until("return", connected)
}

func TestTomorrow(t *testing.T) {
	moscow := time.FixedZone("", 3*3600)
	for at, want := range map[string]string{
		"2026-12-26 14:40": "2026-12-27 06:00",
		"2026-12-26 23:59": "2026-12-27 06:00",
		"2026-12-27 00:30": "2026-12-27 06:00",
		"2026-12-27 04:59": "2026-12-27 06:00",
		"2026-12-27 05:00": "2026-12-28 06:00",
		"2026-12-27 06:00": "2026-12-28 06:00",
		"2026-12-31 07:00": "2027-01-01 06:00",
	} {
		now, err := time.ParseInLocation("2006-01-02 15:04", at, moscow)
		if err != nil {
			t.Fatal(err)
		}
		if got := tomorrow(now); got.Format("2006-01-02 15:04") != want || got.Sub(now) <= time.Hour || got.Sub(now) > pauseMost {
			t.Errorf("%s: %s, want %s", at, got, want)
		}
	}
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.manager.pauses.Zone = func() *time.Location { return moscow } // 17:40 there
	if got := r.pause("tomorrow").Pause.UntilUnix; got != time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("until %s", time.Unix(got, 0).UTC())
	}
}

// A pause while the session is only coming back, or has not come up yet: what ran must not bring the VPN up in it.
func TestPauseStopsAnAttempt(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.fake.SetFailing("p1", "p2")
	r.wake()
	r.starts(3)
	r.pause("15m")
	time.Sleep(20 * time.Millisecond)
	starts := r.fake.StartCount()
	time.Sleep(50 * time.Millisecond)
	if s := r.until("status", func(Status) bool { return true }); !paused(s) || r.fake.StartCount() != starts || r.fake.isClosed() {
		t.Fatalf("%+v after %d attempts more, closed %v", s, r.fake.StartCount()-starts, r.fake.isClosed())
	}
}

// A pause during a slow first connect: the attempt that runs must not end as a VPN that is up.
func TestPauseStopsAFirstConnect(t *testing.T) {
	r := newPauseRig(t, "while")
	r.step = 50 * time.Millisecond
	r.boot()
	slow := r.fake.Fake
	if _, err := r.manager.Connect(context.Background(), engine.Target{Server: "p1", Protocol: "auto", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	waitForStarts(t, slow, 1)
	r.pause("1h")
	for deadline := time.Now().Add(400 * time.Millisecond); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if s := r.until("status", func(Status) bool { return true }); !paused(s) || s.Step != "" {
			t.Fatalf("%+v", s)
		}
	}
	if slow.StartCount() != 1 {
		t.Fatalf("%d attempts", slow.StartCount())
	}
}
