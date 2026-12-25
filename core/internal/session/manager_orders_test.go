package session

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// Every order of a few events against the real session, and after each of them the promises of docs/ipc.md. The errors that
// were found one by one in 2026-12 were each an order of two or three events nobody had thought of.
//
// ORDERS_DEPTH=4 goes one event deeper (minutes). It does not see Windows, the adapter, the store of the subscriptions, or
// two events within one moment.

// orderWorld is what is outside the session. The door is doorFake's; this adds a server that is up or not and takes the key
// or not, and a tunnel. The door moves as Real's does: an attempt closes or opens it when it begins, by its hold, and again at
// its tunnel, by the kill switch as it is then; one that fails without a hold opens it.
type orderWorld struct {
	*doorFake
	m    *Manager
	wifi *orderWifi // a network that may want a sign-in on its page (portal_orders_test.go); nil: none does

	run *orderRun // the attempt or the hold that has the door; nil after Stop

	mu        sync.Mutex
	set       settings.Settings
	up        bool
	takes     time.Time // the server takes the key from then on; zero: it refuses it
	removed   bool      // the device was taken off: no renewal brings it back
	sub       SubState
	key, plan int
	tunnel    bool
	unsure    bool // the last Hold left rules of which Windows does not say that it has them

	leaving   bool      // the person's disconnect runs
	ending    bool      // the service ends, and its rules with it
	had       bool      // the VPN was up since the person's last word
	through   bool      // and the session has gone on since, or the network was held for it over a restart
	open      bool      // the first connect began with the network open, and nothing has asked to close it since
	late      uint64    // "while" came during this attempt, which leaves the network as it was: the next one closes it
	changed   bool      // another DNS or path holds the network whatever the kill switch says, for the attempt that takes it
	wasClosed bool      // at the check before
	setAt     time.Time // the last change of the kill switch or the mode
	bad       []string
	log       []string
	began     time.Time
}

type orderRun struct{ hold, adapter, no bool } // no: the firewall refused its rules

// door is every change of the rules, with mu held: what it may do is asked here, not only of what is left after an event.
// With "always" nothing but the person's press on the sign-in opens the network. With "while" a session that was up keeps it
// closed, unless the person disconnects.
func (w *orderWorld) door(closed bool) {
	if was := w.closed.Load(); !closed && !w.wifi.lets() && !w.ending {
		switch ks := w.set.KillSwitchNow(); {
		case was && ks == "always":
			w.bad = append(w.bad, "always never opens")
			w.note("BROKEN: the network is opened with always")
		case was && ks == "while" && w.through && !w.leaving && w.StartCount() > w.late:
			w.bad = append(w.bad, "while does not open a session that was up")
			w.note("BROKEN: the network is opened with while")
		}
	}
	w.doorFake.set(closed)
}

// refused is asked at every change of the rules. Windows leaves the rules before it then: what was closed stays closed.
func (w *orderWorld) refused(what string) bool {
	no := w.wifi.refusesNow()
	if no {
		w.note("engine: %s refused", what)
	}
	return no
}

// keeps: the rules before close the network, and Windows says so.
func (w *orderWorld) keeps() bool { return w.closed.Load() && !w.silent() }

func (w *orderWorld) silent() bool { return w.wifi != nil && w.wifi.silent }

// perhaps: closed by rules of which Windows does not say that it has them, or did not at the last try.
func (w *orderWorld) perhaps() bool {
	return w.silent() || w.wifi != nil && time.Since(w.wifi.mended) <= closeEvery
}

func (w *orderWorld) note(format string, a ...any) {
	w.log = append(w.log, fmt.Sprintf("%7.2fs ", time.Since(w.began).Seconds())+fmt.Sprintf(format, a...))
}

func (w *orderWorld) with(change func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	change()
}

func (w *orderWorld) settings() (s settings.Settings) { w.with(func() { s = w.set }); return s }

func (w *orderWorld) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	run := &orderRun{hold: target.Hold}
	bypass := w.settings().Mode == "bypass" // it needs no server
	w.with(func() {
		if ctx.Err() == nil {
			w.tunnel, w.run = false, run
			w.note("engine: start, hold %v", target.Hold)
			if target.Hold && w.refused("start") && !w.keeps() {
				w.run, run.no, w.changed = nil, true, false
				return
			}
			w.wifi.over()
			w.door(target.Hold)
		}
	})
	if run.no {
		return engine.Info{}, &engine.Failure{Code: "tunnel_failed", Err: fmt.Errorf("enable firewall rules")}
	}
	answers, refused := false, false
	info, err := w.doorFake.slowFake.Start(ctx, target, func(step engine.Step) {
		if step == engine.StepTunnel { // the server has answered and taken the key or not; what comes later is for the next attempt
			w.with(func() {
				answers, refused = w.up && !w.wifi.page(), w.takes.IsZero() || time.Now().Before(w.takes)
				if bypass {
					answers, refused = true, false
					if w.run == run { // its rules are for DNS only
						w.door(false)
					}
				} else if w.run == run && answers && !refused {
					if ks := w.set.KillSwitchNow(); w.refused("tunnel") {
						if run.no = true; ks == "off" {
							w.door(false)
						}
					} else {
						run.adapter = true
						w.door(ks != "off")
					}
				}
			})
		}
		report(step)
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil {
		switch {
		case ctx.Err() != nil:
			err = ctx.Err()
		case run.no:
			err = &engine.Failure{Code: "tunnel_failed", Err: fmt.Errorf("enable firewall rules")}
		case w.wifi.offline():
			err = &engine.Failure{Code: "offline", Err: fmt.Errorf("no network")}
		case !answers:
			err = &engine.Failure{Code: "no_server_answers", Err: fmt.Errorf("down")}
		case refused:
			err = &engine.Failure{Code: "auth_rejected", Err: fmt.Errorf("refused")}
		default:
			w.tunnel, w.had, w.through, w.open = true, true, true, false
			if bypass {
				info = engine.Info{Route: "bypass"}
			}
		}
	}
	w.note("engine: %v", err)
	if err != nil && ctx.Err() == nil {
		w.changed = false // with "off" the hold for a change was for this attempt alone
	}
	if err != nil && w.run == run {
		w.run = nil
		if !run.hold && ctx.Err() == nil {
			w.door(false)
		}
	}
	return info, err
}

func (w *orderWorld) Hold() bool {
	refused := false
	w.with(func() {
		refused = w.refused("hold") && !w.keeps()
		if w.unsure = refused && w.closed.Load(); refused {
			w.tunnel, w.run = false, nil
			return
		}
		w.wifi.over()
		w.tunnel, w.run = false, &orderRun{hold: true}
		w.note("engine: hold")
		w.door(true)
	})
	return !refused && w.doorFake.slowFake.Hold()
}

func (w *orderWorld) PerhapsClosed() (unsure bool) {
	w.with(func() { unsure = w.unsure && w.closed.Load() })
	return unsure
}

func (w *orderWorld) Stop() {
	w.with(func() {
		w.wifi.stopped()
		w.tunnel, w.run = false, nil
		w.note("engine: stop")
		w.door(false)
	})
	w.doorFake.slowFake.Stop()
}

func (w *orderWorld) Reapply() {
	w.with(func() {
		if w.run != nil && w.run.adapter {
			w.note("engine: reapply")
			if ks := w.set.KillSwitchNow(); !w.refused("reapply") || ks == "off" {
				w.door(ks != "off")
			}
		} else if w.run != nil && w.run.hold && !w.refused("reapply") {
			w.door(true)
		}
	})
}

func (w *orderWorld) Probe(context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.tunnel && w.set.Mode == "bypass" || w.tunnel && w.up && !w.wifi.page() && !w.wifi.offline() && !w.takes.IsZero() {
		return nil
	}
	return fmt.Errorf("no answer")
}

// paths is a sync that brought the paths, with the key as it is now, or none.
func (w *orderWorld) paths(there bool) {
	w.with(func() {
		w.plan++
		w.sub.Plan, w.sub.Synced = strconv.Itoa(w.plan), time.Now().Unix()
		paths := ""
		if there {
			paths = strconv.Itoa(w.key)
		}
		if paths != w.sub.Paths {
			w.SetStale(true)
		}
		if w.Stale() {
			w.changed, w.open = true, false
		}
		w.sub.Paths, w.sub.Valid = paths, there
		w.SetProfiles()
		if there {
			w.SetProfiles(autoProfiles("p1", "p2")...)
		}
	})
	w.m.SubscriptionsChanged()
}

func (w *orderWorld) end() {
	w.with(func() { w.ending = true })
	w.m.Close()
}

// start is what the service does with the session when it starts (run and shouldResumeAtStart in cmd/mistgate-clientd).
func (w *orderWorld) start() {
	var routes []RouteState
	if w.wifi != nil {
		routes = []RouteState{{Path: func(s settings.Settings, _ engine.Target, _ string) string { return "path " + s.Mode }}}
	}
	w.m = NewManager(w, w.settings, routes...)
	if w.wifi != nil {
		w.m.Portal = w.portal()
	}
	w.m.SubState = func(engine.Target) (s SubState) { w.with(func() { s = w.sub }); return s }
	s := w.settings()
	target := engine.Target{Server: "auto", Protocol: "auto"}
	if _, there := w.Select(target); !there { // nothing to hold the network for
		w.with(func() { w.set.LastUp, w.through = false, false })
		s.LastUp = false
	}
	switch {
	case s.LastServer == "":
	case s.LastUp && s.KillSwitch != "off":
		_, _ = w.m.Resume(context.Background(), target)
	case s.LastOn: // restore is on
		w.with(func() { w.open = s.KillSwitch != "always" })
		_, _ = w.m.ConnectAtStart(context.Background(), target)
	}
}

type orderEvent struct {
	name string
	do   func(w *orderWorld)
}

func killSwitchTo(value string) orderEvent {
	return orderEvent{"ks=" + value, func(w *orderWorld) {
		w.with(func() {
			w.changed = w.changed && (value != "off" || w.set.KillSwitch == "off") // the person's word: nothing is held any more
			w.set.KillSwitch, w.open, w.setAt = value, w.open && value != "always", time.Now()
			if !w.closed.Load() {
				w.late = w.StartCount()
			}
		})
		w.m.SettingsChanged()
	}}
}

// orderIdle is idleHold of ui/src/unblock.ts.
func orderIdle(s Status) bool {
	return s.State == "blocked" && (s.Error == "kill_switch" || s.Error == "no_subscription") ||
		s.CannotClose && (s.State == "off" || s.Error == "no_subscription")
}

func passes(name string, d time.Duration) orderEvent {
	return orderEvent{name, func(*orderWorld) { time.Sleep(d) }}
}

var (
	evConnect = orderEvent{"connect", func(w *orderWorld) {
		s, _ := w.m.Status(context.Background())
		w.with(func() {
			w.set.LastOn, w.set.LastServer = true, "auto"
			if s.State == "sign_in" {
				w.open = false
			} else if s.State != "reconnecting" || !w.through { // else the same session goes on
				w.had, w.through, w.open = false, false, !w.closed.Load() && w.set.KillSwitch != "always"
			}
		})
		_, _ = w.m.Connect(context.Background(), engine.Target{Server: "auto"})
		w.m.SettingsChanged()
	}}
	evDisconnect = orderEvent{"disconnect", func(w *orderWorld) {
		w.with(func() { w.leaving = true })
		_, _ = w.m.Disconnect(context.Background())
		w.with(func() { w.leaving, w.had, w.through, w.set.LastOn, w.set.LastUp = false, false, false, false, false })
		w.check("before its settings")
		w.m.SettingsChanged()
	}}
	evPress = orderEvent{"unblock", func(w *orderWorld) {
		// One press of what the window shows where the network is closed: "Unblock internet" (stripOf in
		// ui/src/live-portal.ts and ui/src/unblock.ts), or "Disconnect" while an attempt runs, which with "always" is followed by the other.
		s, _ := w.m.Status(context.Background())
		var closed bool
		w.with(func() { closed = w.closed.Load() && s.State != "connected" })
		if !closed {
			return
		}
		attempts := s.State == "connecting" || s.State == "reconnecting"
		if s.State != "blocked" && !s.PerhapsClosed && !attempts {
			w.with(func() { w.bad = append(w.bad, "a closed network has a button to open it") })
			return
		}
		if !orderIdle(s) {
			evDisconnect.do(w)
			s, _ = w.m.Status(context.Background())
		}
		if orderIdle(s) {
			evWhile.do(w)
		}
		synctest.Wait()
		if w.closed.Load() {
			w.with(func() { w.bad = append(w.bad, "a press opens the network") })
		}
	}}
	evDown = orderEvent{"server down", func(w *orderWorld) { w.with(func() { w.up = false }) }}
	evUp   = orderEvent{"server up", func(w *orderWorld) { w.with(func() { w.up = true }) }}
	evEnds = orderEvent{"plan ends", func(w *orderWorld) { // the server knows first
		w.with(func() { w.takes, w.sub.Valid = time.Time{}, false })
	}}
	evRenewed = orderEvent{"plan renewed", func(w *orderWorld) {
		if !w.removed {
			w.with(func() { w.takes = w.began })
			w.paths(true)
		}
	}}
	evNoPaths = orderEvent{"no paths", func(w *orderWorld) { w.with(func() { w.takes = time.Time{} }); w.paths(false) }}
	evRemoved = orderEvent{"device removed", func(w *orderWorld) {
		w.with(func() { w.removed, w.takes = true, time.Time{} })
		w.paths(false)
	}}
	evReturned = orderEvent{"device returned", func(w *orderWorld) { // the panel tells the app before the server
		w.with(func() {
			w.key++
			w.removed, w.takes, w.sub.Enrolled = false, time.Now().Add(5*time.Second), time.Now()
		})
		w.paths(true)
	}}
	evOff, evWhile, evAlways = killSwitchTo("off"), killSwitchTo("while"), killSwitchTo("always")
	evDNS                    = orderEvent{"dns", func(w *orderWorld) {
		w.with(func() {
			w.changed, w.open = true, false
			if w.set.DNS != "auto" {
				w.set.DNS = "auto"
			} else {
				w.set.DNS = "9.9.9.9"
			}
		})
		w.m.SettingsChanged()
	}}
	evNetwork = orderEvent{"network", func(w *orderWorld) { w.m.NetworkChanged("network", 0) }}
	evSleep   = orderEvent{"sleep", func(w *orderWorld) { time.Sleep(time.Hour); w.m.NetworkChanged("wake", time.Hour) }}
	evRestart = orderEvent{"service restart", func(w *orderWorld) {
		w.end()
		w.doorFake.set(false) // its firewall rules went with it
		w.with(func() {
			w.wifi.over()
			w.ending = false
			w.tunnel, w.changed, w.through = false, false, w.set.LastUp && w.set.KillSwitch != "off"
		})
		w.start()
	}}
	evMoment = passes("+1.7s", 1700*time.Millisecond) // the middle of an attempt
	evMinute = passes("+60s", time.Minute)
)

var orderEvents = []orderEvent{evConnect, evDisconnect, evDown, evUp, evEnds, evRenewed, evNoPaths, evRemoved, evReturned,
	evOff, evWhile, evAlways, evPress, evDNS, evNetwork, evSleep, evRestart, evMoment, evMinute}

// check holds the status and the door against docs/ipc.md.
// An attempt whose tunnel is there has set the door by the kill switch as it was then: "off" chosen after that opens it only
// at the attempt's end, a few seconds later.
func (w *orderWorld) check(when string) {
	synctest.Wait()
	s, err := w.m.Status(context.Background())
	if err != nil {
		w.bad = append(w.bad, "status: "+err.Error())
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	closed, ks := w.closed.Load(), w.set.KillSwitchNow()
	w.note("%s: %s %s, closed %v", when, s.State, s.Error, closed)
	held := w.through && w.wasClosed
	w.wasClosed = closed
	switch s.State { // keepLastUp
	case "connected":
		w.had, w.through, w.set.LastUp = true, true, true
	case "error":
		w.through, w.set.LastUp = false, false
	}
	if s.State == "connected" || s.State == "error" || s.State == "off" {
		w.changed = false
	}
	signIn := s.State == "sign_in" // the person has let the network open, see checkWifi
	attempts := s.State == "connecting" || s.State == "reconnecting"
	for _, rule := range []struct {
		name   string
		broken bool
	}{
		{"off means off", !w.set.LastOn && (w.tunnel || s.State != "off" && s.State != "blocked" && !(signIn && s.Error == "cannot_close" && (ks == "always" || time.Since(w.setAt) <= defaultLoginTiming.tick)))},
		{"blocked means closed", s.State == "blocked" && !closed},
		{"off and error mean open", (s.State == "off" || s.State == "error") && closed && !s.PerhapsClosed},
		{"connected means a tunnel", (s.State == "connected") != w.tunnel},
		{"always means closed, or it is said", ks == "always" && !closed && !signIn && !s.CannotClose},
		{"what is closed is not said to be open", s.CannotClose && closed && !s.PerhapsClosed},
		{"it is known unless Windows is silent", s.PerhapsClosed && !w.perhaps()},
		{"perhaps closed comes with cannot close", s.PerhapsClosed && !s.CannotClose},
		{"an open network has no button to open it", s.PerhapsClosed && !closed},
		{"with off it need not be closed", s.CannotClose && ks == "off"},
		{"while means closed once connected", ks == "while" && s.State == "connected" && !closed},
		{"only always blocks a session that was left off", ks != "always" && s.State == "blocked" && (!w.set.LastOn || s.Error == "kill_switch")},
		{"while holds a session that was up", ks == "while" && w.through && w.StartCount() > w.late && s.State == "reconnecting" && !closed && !s.CannotClose},
		{"while ends a held session closed", ks == "while" && held && s.State == "error" && !closed && !s.CannotClose},
		{"while and off leave a first connect open", w.open && attempts && !w.through && closed && !(w.run != nil && w.run.adapter)},
		{"off holds nothing", ks == "off" && closed && !(attempts && w.run != nil && w.run.adapter) && !(w.changed && (attempts || s.State == "blocked"))},
	} {
		if rule.broken {
			w.bad = append(w.bad, rule.name)
			w.note("BROKEN: %s", rule.name)
		}
	}
	w.checkWifi(s)
}

func runOrder(t *testing.T, killSwitch string, wifi bool, events []orderEvent) (bad, log []string) {
	synctest.Test(t, func(t *testing.T) {
		w := &orderWorld{doorFake: newDoorFake(0, false), up: true, began: time.Now(), key: 1}
		w.doorFake.Fake = engine.NewFake(engine.FakeConfig{StepDelay: 750 * time.Millisecond})
		w.SetProfiles(autoProfiles("p1", "p2")...)
		w.takes, w.sub = w.began, SubState{Paths: "1", Plan: "0", Valid: true}
		w.set = settings.Defaults()
		w.set.KillSwitch, w.set.Restore = killSwitch, true
		if wifi {
			w.wifi = &orderWifi{key: "home", cards: map[orderCard]bool{}}
		}
		w.start()
		for _, event := range events {
			if wifi {
				time.Sleep(time.Millisecond)
			}
			w.mu.Lock()
			held := w.closed.Load() && !w.tunnel
			w.note("> %s", event.name)
			w.mu.Unlock()
			event.do(w)
			w.check(event.name)
			if event.name == evOff.name && held && w.closed.Load() {
				if s, _ := w.m.Status(context.Background()); s.State == "blocked" {
					w.bad = append(w.bad, "off opens a blocked network")
				}
			}
		}
		time.Sleep(time.Minute)
		w.check("left alone")
		// All is well again, by what is still missing and no more: whoever left the VPN on has it back, and soon.
		s, _ := w.m.Status(context.Background())
		back := w.set.LastOn && (w.had || subscriptionEnded(s.Error))
		w.note("> well again")
		evUp.do(w)
		if wifi {
			evWorks.do(w)
			evSigned.do(w)
			if w.wifi.offline() {
				evOther.do(w)
			}
		}
		if w.removed {
			evReturned.do(w)
		} else if w.takes.IsZero() || w.sub.Paths == "" {
			evRenewed.do(w)
		}
		w.check("well again")
		time.Sleep(time.Minute)
		w.check("a minute later")
		s, _ = w.m.Status(context.Background())
		if back && !w.tunnel {
			w.bad = append(w.bad, "comes back by itself")
		} else if s.State == "connecting" {
			w.bad = append(w.bad, "an attempt ends")
		}
		w.end()
		synctest.Wait()
		bad, log = w.bad, w.log
	})
	return bad, log
}

type orderStart struct {
	name   string
	before []orderEvent
	less   int // events fewer than from the first one: it takes a few to reach
}

func TestEveryOrderOfEvents(t *testing.T) {
	everyOrder(t, false, []string{"off", "while", "always"}, orderEvents, []orderStart{
		{"idle", nil, 0},
		{"connected", []orderEvent{evConnect, evMinute}, 1},
		{"reconnecting", []orderEvent{evConnect, evMinute, evDown, evMinute}, 1},
		{"changing the DNS", []orderEvent{evConnect, evMinute, evDNS, evMoment}, 1},
		{"being refused", []orderEvent{evEnds, evConnect, evMoment}, 1},
		{"ended", []orderEvent{evConnect, evMinute, evNoPaths}, 1},
	})
}

func everyOrder(t *testing.T, wifi bool, killSwitches []string, all []orderEvent, starts []orderStart) {
	old := detectOtherVPN
	detectOtherVPN = func(context.Context) (diag.OtherVPN, error) { return diag.OtherVPN{}, nil }
	t.Cleanup(func() { detectOtherVPN = old })
	depth := 3
	if v, err := strconv.Atoi(os.Getenv("ORDERS_DEPTH")); err == nil {
		depth = v
	}
	var mu sync.Mutex
	total, found, first := 0, map[string]int{}, map[string]string{}
	try := func(t *testing.T, killSwitch string, events []orderEvent) {
		bad, log := runOrder(t, killSwitch, wifi, events)
		mu.Lock()
		defer mu.Unlock()
		total++
		if len(bad) == 0 {
			return
		}
		found[bad[0]]++
		if text := "kill switch " + killSwitch + "\n    " + strings.Join(log, "\n    "); first[bad[0]] == "" || len(text) < len(first[bad[0]]) {
			first[bad[0]] = text
		}
	}
	t.Run("from", func(t *testing.T) {
		for _, killSwitch := range killSwitches {
			for _, start := range starts {
				for _, event := range all {
					t.Run(killSwitch+", "+start.name+", "+event.name, func(t *testing.T) {
						t.Parallel()
						var deeper func(events []orderEvent, left int)
						deeper = func(events []orderEvent, left int) {
							try(t, killSwitch, events)
							if left == 0 {
								return
							}
							for _, next := range all {
								deeper(append(events[:len(events):len(events)], next), left-1)
							}
						}
						deeper(append(start.before[:len(start.before):len(start.before)], event), depth-1-start.less)
					})
				}
			}
		}
	})
	t.Logf("%d orders", total)
	for rule, n := range found {
		t.Errorf("%q is broken in %d orders, one of the shortest:\n  %s", rule, n, first[rule])
	}
}

// slowPick is an orderWorld whose pick of the fastest server takes nine seconds, all of them before the engine's start.
type slowPick struct{ *orderWorld }

func (s *slowPick) Fastest(ctx context.Context, _ engine.Target, _ string) (string, bool) {
	select {
	case <-time.After(9 * time.Second):
	case <-ctx.Done():
	}
	return "", false
}

// An attempt that is to hold the network holds it from its beginning, not from the engine's start: with "while" chosen in the
// pause before it, "always" would take it for closed.
func TestAlwaysWhileAServerIsPicked(t *testing.T) {
	old := detectOtherVPN
	detectOtherVPN = func(context.Context) (diag.OtherVPN, error) { return diag.OtherVPN{}, nil }
	t.Cleanup(func() { detectOtherVPN = old })
	synctest.Test(t, func(t *testing.T) {
		w := &orderWorld{doorFake: newDoorFake(0, false), up: true, began: time.Now(), key: 1}
		w.doorFake.Fake = engine.NewFake(engine.FakeConfig{StepDelay: 750 * time.Millisecond})
		w.SetProfiles(autoProfiles("p1", "p2")...)
		w.takes, w.sub = w.began, SubState{Paths: "1", Plan: "0", Valid: true}
		w.set = settings.Defaults()
		w.set.KillSwitch, w.set.OnServerDown, w.set.LastOn = "off", "fastest", true
		w.m = NewManager(&slowPick{w}, w.settings)
		_, _ = w.m.Connect(context.Background(), engine.Target{Server: "p1"})
		time.Sleep(10 * time.Second)
		evDown.do(w)
		for w.StartCount() < 3 { // two failures: the next attempt picks a server
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(3 * time.Second)
		starts := w.StartCount()
		evWhile.do(w)
		time.Sleep(3 * time.Second)
		w.check("the pick goes on")
		evAlways.do(w)
		w.check("always")
		if w.StartCount() != starts || len(w.bad) > 0 {
			t.Errorf("%d attempts reached the engine, want none; %v\n    %s", w.StartCount()-starts, w.bad, strings.Join(w.log, "\n    "))
		}
		w.m.Close()
	})
}
