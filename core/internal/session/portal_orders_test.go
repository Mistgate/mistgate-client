package session

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
)

// The orders of events around a network that wants a sign-in on its page, in the world of manager_orders_test.go: two
// networks, "home" and "cafe" with such a page, looks that take eight seconds, and a firewall that may refuse to close.
//
// The firewall may refuse any change of the rules, from the first one on or after some that it made.
type orderWifi struct {
	key    string
	signed bool      // the cafe lets everything through
	let    time.Time // since then

	pressed bool // portal.open runs
	open    bool // the network is open by it
	since   time.Time

	refuses int       // so many changes from now on, after
	good    int       // so many that it makes
	silent  bool      // it does not say whether it still has the rules before those it refuses
	mended  time.Time // since when it closes, at least once

	looks int                // under way
	cards map[orderCard]bool // what the looks have found
}

type orderCard struct {
	found int64
	key   string
}

const orderLook = 8 * time.Second

// All of these are asked with the world's mu held, and of nil where no network has a page.
func (f *orderWifi) page() bool    { return f != nil && f.key == "cafe" && !f.signed }
func (f *orderWifi) offline() bool { return f != nil && f.key == "" }
func (f *orderWifi) lets() bool    { return f != nil && (f.pressed || f.open) }

func (f *orderWifi) stopped() {
	if f != nil {
		if f.open = f.pressed; f.open {
			f.since = time.Now()
		}
	}
}

func (f *orderWifi) over() {
	if f != nil && f.open {
		f.open = false
	}
}

func (f *orderWifi) refusesNow() bool {
	switch {
	case f == nil:
		return false
	case f.good > 0:
		f.good--
		return false
	case f.refuses > 0:
		if f.refuses--; f.refuses == 0 {
			f.mended = time.Now()
		}
		return true
	}
	return false
}

func (w *orderWorld) portal() *Portal {
	key := func() (k string) { w.with(func() { k = w.wifi.key }); return k }
	return &Portal{NetworkKey: key, Ask: func(ctx context.Context) (diag.Login, time.Duration, bool) {
		var page bool
		var in string
		w.with(func() { page, in = w.wifi.page(), w.wifi.key; w.wifi.looks++ })
		defer w.with(func() { w.wifi.looks-- })
		select {
		case <-time.After(orderLook):
		case <-w.m.done:
			return diag.LoginUnknown, 0, false
		}
		if !page {
			return diag.LoginDone, 0, false
		}
		w.with(func() { w.wifi.cards[orderCard{time.Now().Unix(), in}] = true })
		return diag.LoginAsked, 0, false
	}}
}

// checkWifi holds the status against "A network that asks to sign in" in docs/ipc.md, with mu held.
func (w *orderWorld) checkWifi(s Status) {
	f := w.wifi
	if f == nil {
		return
	}
	signIn, stuck, now := s.State == "sign_in", s.Error == "cannot_close", time.Now()
	reason := s.Error == "auth_rejected" || s.Error == "no_subscription" || s.Error == "offline" // that the VPN is off ("kill_switch") is none: the page is there all the same
	tick := defaultLoginTiming.tick
	for _, rule := range []struct {
		name   string
		broken bool
	}{
		{"open for a sign-in means that the person asked, and open", signIn && (!f.open || w.closed.Load())},
		{"open for a sign-in is said", f.open && !signIn && w.set.KillSwitchNow() != "off" && s.State != "off"},
		{"open no longer than promised", signIn && !stuck && now.Sub(f.since) > defaultLoginTiming.open+tick},
		{"closed as soon as the firewall does it", signIn && stuck && (f.refuses == 0 || f.good > 0) && now.Sub(f.mended) > tick},
		{"closed at last where it could not be", s.CannotClose && (f.refuses == 0 || f.good > 0) && now.Sub(f.mended) > closeEvery},
		{"a sign-in closes it", signIn && !stuck && !f.page() && now.Sub(f.let) > 2*(orderLook+tick) && now.Sub(f.since) > 2*(orderLook+tick)},
		{"the bypass holds nothing", w.set.Mode == "bypass" && w.closed.Load()},
		{"the card says open when it is", (portalOf(s) == "open") != signIn},
		{"the card is about this network", s.Portal != nil && !stuck && !f.cards[orderCard{s.Portal.FoundUnix, f.key}]},
		{"the card does not say held of an open network", s.Portal != nil && s.Portal.Held && s.CannotClose},
		{"the card does not hide a reason of its own", s.Portal != nil && reason},
		{"an end has a reason", (s.State == "error" || s.State == "blocked") && s.Error == ""},
	} {
		if rule.broken {
			w.bad = append(w.bad, rule.name)
			w.note("BROKEN: %s (%s)", rule.name, portalOf(s))
		}
	}
}

const forever = 1 << 30

func firewall(name string, refuses, good int) orderEvent {
	return orderEvent{name, func(w *orderWorld) {
		w.with(func() { w.wifi.refuses, w.wifi.good, w.wifi.silent, w.wifi.mended = refuses, good, false, time.Now() })
	}}
}

var (
	evOpen = orderEvent{"open", func(w *orderWorld) {
		w.with(func() { w.wifi.pressed = true })
		_, _ = w.m.OpenLogin(context.Background())
		w.with(func() { w.wifi.pressed = false })
	}}
	evSigned = orderEvent{"signed in", func(w *orderWorld) {
		w.with(func() {
			if !w.wifi.signed {
				w.wifi.signed, w.wifi.let = true, time.Now()
			}
		})
	}}
	evSaysSo  = orderEvent{"says signed in", func(w *orderWorld) { _, _ = w.m.CloseLogin(context.Background(), true) }}
	evQuit    = orderEvent{"app quits", func(w *orderWorld) { _, _ = w.m.CloseLogin(context.Background(), false) }}
	evRefuses = firewall("firewall refuses", forever, 0)
	evOnce    = firewall("firewall closes once", forever, 1)
	evSecond  = firewall("firewall refuses the second", 1, 1)           // the attempt after the closing
	evThird   = firewall("firewall refuses from the third", forever, 2) // its tunnel
	evWorks   = firewall("firewall works", 0, 0)
	evSilent  = orderEvent{"firewall refuses and says nothing", func(w *orderWorld) { evRefuses.do(w); w.with(func() { w.wifi.silent = true }) }}
	evFive    = passes("+5min", 5*time.Minute+3*time.Second)

	evOther = orderEvent{"another network", func(w *orderWorld) {
		w.with(func() { w.wifi.key = map[string]string{"home": "cafe", "cafe": "home", "": "cafe"}[w.wifi.key] })
		w.m.NetworkChanged("network", 0)
	}}
	evGone = orderEvent{"no network", func(w *orderWorld) {
		w.with(func() { w.wifi.key = "" })
		w.m.NetworkChanged("network", 0)
	}}
	evMode = orderEvent{"the other mode", func(w *orderWorld) {
		w.with(func() {
			w.open, w.setAt = false, time.Now()
			if w.set.Mode == "bypass" {
				w.set.Mode, w.changed = "vpn", true // as another path
			} else {
				w.set.Mode = "bypass"
			}
		})
		w.m.SettingsChanged()
	}}
	evModeAtOnce = orderEvent{"the bypass, and connect before it is heard", func(w *orderWorld) {
		w.with(func() { w.open, w.changed, w.set.Mode, w.setAt = false, false, "bypass", time.Now() })
		evConnect.do(w)
	}}
	// ways to the states below
	evUnsaid = orderEvent{"the cafe, unnoticed", func(w *orderWorld) { w.with(func() { w.wifi.key = "cafe" }) }}
	evPick   = orderEvent{"another server", func(w *orderWorld) { // and when it fails, the session has ended, held
		w.with(func() { w.had, w.set.LastOn, w.set.LastServer = false, true, "auto" })
		_, _ = w.m.Connect(context.Background(), engine.Target{Server: "p2"})
	}}
	evFails = passes("+8.5s", 8500*time.Millisecond) // the first attempt has failed, the look after it runs
)

var orderCafe = []orderStart{
	{"open", []orderEvent{evConnect, evMinute, evOther, evMinute, evOpen}, 0},
	{"open, was blocked", []orderEvent{evConnect, evMinute, evUnsaid, evPick, evMinute, evOpen}, 0},
	{"found", []orderEvent{evConnect, evMinute, evOther, evMinute}, 1},
	{"looking", []orderEvent{evConnect, evMinute, evOther, evFails}, 1},
	{"open, was held for a DNS", []orderEvent{evConnect, evMinute, evUnsaid, evDNS, evMinute, evOpen}, 1},
	{"cannot close, another network", []orderEvent{evConnect, evMinute, evUnsaid, evPick, evMinute, evOpen, evRefuses, evOther}, 1},
}

func TestEveryOrderAroundASignIn(t *testing.T) {
	for i, want := range []string{"sign_in open 1", "sign_in open 0", "reconnecting found 1", "reconnecting  1", "sign_in open 0", "sign_in open 0"} {
		t.Run("reach "+orderCafe[i].name, func(t *testing.T) { // with so many looks under way; else the orders below would be of something else
			var got string
			before := append(orderCafe[i].before[:len(orderCafe[i].before):len(orderCafe[i].before)], orderEvent{"look", func(w *orderWorld) {
				s, _ := w.m.Status(context.Background())
				w.with(func() { got = fmt.Sprint(s.State, " ", portalOf(s), " ", w.wifi.looks) })
			}})
			if _, log := runOrder(t, "while", true, before); got != want {
				t.Fatalf("%q, want %q: %q", got, want, log)
			}
		})
	}
	everyOrder(t, true, []string{"while", "always"}, []orderEvent{evOpen, evSigned, evSaysSo, evQuit, evOther, evRefuses, evOnce, evSecond, evWorks,
		evDisconnect, evConnect, evEnds, evOff, evWhile, evAlways, evMoment, evFive}, orderCafe)
}

// What else may come in between: apart from the orders above, or there would be too many of them for the CI.
func TestEveryOrderOfTheRestAroundASignIn(t *testing.T) {
	starts := append([]orderStart(nil), orderCafe...)
	starts[1].less = 1
	everyOrder(t, true, []string{"while", "always"}, []orderEvent{evOpen, evSigned, evOther, evRefuses, evSilent, evThird, evWorks,
		evDisconnect, evPress, evConnect, evPick, evOff, evAlways, evDNS, evMode, evModeAtOnce, evGone, evRestart, evMoment}, starts)
}

// The network is held for another DNS and the firewall refuses; the person turns the kill switch off. Deeper than the orders
// above go.
func TestOffEndsAHoldForAnotherDNS(t *testing.T) {
	for _, refuses := range []orderEvent{evRefuses, evSilent} {
		for _, server := range []orderEvent{evDown, evUp} {
			for _, then := range []orderEvent{evMoment, evMinute} {
				if bad, log := runOrder(t, "while", true, []orderEvent{evConnect, evMinute, evDown, evMinute, refuses, evDNS, evMoment, server, evOff, then}); len(bad) != 0 {
					t.Errorf("%s, %s, %s: %q\n  %s", refuses.name, server.name, then.name, bad, strings.Join(log, "\n  "))
				}
			}
		}
	}
}

// With "always" rules that Windows is silent about stay through a disconnect and the end of the subscription, and go when the
// person turns it down.
func TestSilentRulesGoByThePersonsWord(t *testing.T) {
	for good := range 5 { // it falls silent at each of the changes in turn
		silent := orderEvent{fmt.Sprintf("silent after %d", good), func(w *orderWorld) {
			evSilent.do(w)
			w.with(func() { w.wifi.good = good })
		}}
		for _, end := range []orderEvent{evDisconnect, evNoPaths} {
			// in the bypass a subscription that is back does not begin the session, so it ends with the mode as it was
			for _, down := range [][]orderEvent{{evWhile}, {evOff}, {evMode, evMinute, evMode}} {
				for _, server := range []orderEvent{evUp, evDown} {
					events := append([]orderEvent{evConnect, evMinute, server, evMinute, silent, end, evMinute}, down...)
					if bad, log := runOrder(t, "always", true, append(events, evMinute)); len(bad) != 0 {
						t.Errorf("%s, %s, %s, %s: %q\n  %s", server.name, silent.name, end.name, down[0].name, bad, strings.Join(log, "\n  "))
					}
				}
			}
		}
	}
}

// Whatever has closed the network, and at whichever of its changes the firewall begins to refuse, or falls silent as well: the
// press opens it, and it stays open.
func TestAPressOpensTheNetwork(t *testing.T) {
	ends := [][]orderEvent{{evDisconnect}, {evEnds}, {evNoPaths}, {evDown}, {evDNS}, {evDown, evMinute, evPick}, {evEnds, evMinute, evAlways}}
	for _, killSwitch := range []string{"off", "while", "always"} {
		for good := range 5 {
			for _, refuses := range []orderEvent{evWorks, evRefuses, evSilent} {
				refuses := orderEvent{fmt.Sprintf("%s after %d", refuses.name, good), func(w *orderWorld) {
					refuses.do(w)
					w.with(func() { w.wifi.good = good })
				}}
				for _, end := range ends {
					for _, wait := range []orderEvent{evMoment, evMinute} {
						events := append([]orderEvent{evConnect, evMinute, refuses}, end...)
						if bad, log := runOrder(t, killSwitch, true, append(events, wait, evPress, evMinute)); len(bad) != 0 {
							t.Errorf("%s, %s, %s: %q\n  %s", killSwitch, refuses.name, end[len(end)-1].name, bad, strings.Join(log, "\n  "))
						}
					}
				}
			}
		}
	}
}

// Another DNS with the kill switch off, or turned off in the same moment, while the firewall refuses, at each of its changes in
// turn, and may be silent: the hold for it ends with its attempt.
func TestWithOffNoRefusalKeepsTheNetworkClosed(t *testing.T) {
	atOnce := orderEvent{"off and dns at once", func(w *orderWorld) {
		w.with(func() { w.set.KillSwitch, w.setAt = "off", time.Now() })
		evDNS.do(w)
	}}
	for _, start := range []struct {
		killSwitch string
		change     orderEvent
	}{{"off", evDNS}, {"while", atOnce}} {
		for good := range 5 {
			for _, refuses := range []orderEvent{evRefuses, evSilent} {
				refuses := orderEvent{fmt.Sprintf("%s after %d", refuses.name, good), func(w *orderWorld) {
					refuses.do(w)
					w.with(func() { w.wifi.good = good })
				}}
				for _, before := range [][]orderEvent{{evMinute}, {evDown}, {evDown, evMinute}} {
					events := append([]orderEvent{evConnect, evMinute}, before...)
					if bad, log := runOrder(t, start.killSwitch, true, append(events, refuses, start.change, evMinute, evNetwork, evMoment)); len(bad) != 0 {
						t.Errorf("%s, %s, %s: %q\n  %s", start.killSwitch, before[0].name, refuses.name, bad, strings.Join(log, "\n  "))
					}
				}
			}
		}
	}
}

// The key is another one, and the server learns of it only seconds later: with "off" the network is not held for all the
// attempts until then.
func TestWithOffAHoldIsNotForALateKey(t *testing.T) {
	if bad, log := runOrder(t, "off", false, []orderEvent{evConnect, evMinute, evReturned, evMoment, evMoment, evMoment, evMoment}); len(bad) != 0 {
		t.Errorf("%q\n  %s", bad, strings.Join(log, "\n  "))
	}
}

// In a first connect Auto goes on to its next path at once: with "off" that one is not held for another DNS any more.
func TestWithOffAHoldIsNotForAutosNextPath(t *testing.T) {
	if bad, log := runOrder(t, "off", false, []orderEvent{evDown, evConnect, evMoment, evDNS, evMoment, evMoment, evMoment}); len(bad) != 0 {
		t.Errorf("%q\n  %s", bad, strings.Join(log, "\n  "))
	}
}

// Windows refuses once and is silent, and takes the rules of the attempt that follows: from then on the network is closed for
// certain, and nothing says "perhaps".
func TestPerhapsEndsWithAnAttemptThatCloses(t *testing.T) {
	for good := range 4 {
		once := orderEvent{fmt.Sprintf("refuses one after %d, silently", good), func(w *orderWorld) {
			evSilent.do(w)
			w.with(func() { w.wifi.refuses, w.wifi.good = 1, good })
		}}
		for _, next := range []orderEvent{evNetwork, evConnect, evDNS} {
			if bad, log := runOrder(t, "always", true, []orderEvent{evConnect, evMinute, evDown, evMinute, once, next, evMoment, evMoment, evMoment}); len(bad) != 0 {
				t.Errorf("%s, %s: %q\n  %s", once.name, next.name, bad, strings.Join(log, "\n  "))
			}
		}
	}
}
