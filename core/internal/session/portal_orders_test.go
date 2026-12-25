package session

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
)

// The orders of events around a network that wants a sign-in on its page, in the world of manager_orders_test.go: two
// networks, "home" and "cafe" with such a page, looks that take eight seconds, and a firewall that may refuse to close.
//
// The firewall refuses only while the network is open for a sign-in, and to the very end of the closing. What a refusal
// does to a session without a sign-in is not looked at here.
type orderWifi struct {
	key    string
	signed bool // the cafe lets everything through

	pressed bool // portal.open runs
	open    bool // the network is open by it
	since   time.Time
	shut    time.Time // when it was closed again

	refuses bool
	good    int       // so many times it closes all the same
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
func (f *orderWifi) page() bool { return f != nil && f.key == "cafe" && !f.signed }
func (f *orderWifi) lets() bool { return f != nil && (f.pressed || f.open) }

func (f *orderWifi) stopped() {
	if f != nil {
		if f.open = f.pressed; f.open {
			f.since = time.Now()
		}
	}
}

func (f *orderWifi) over() {
	if f != nil && f.open {
		f.open, f.shut = false, time.Now()
	}
}

func (f *orderWifi) refusesNow() bool {
	if f == nil || !f.refuses || !f.open && !f.shut.Equal(time.Now()) {
		return false
	}
	if f.good > 0 {
		f.good--
		return false
	}
	return true
}

func (w *orderWorld) portal() *Portal {
	key := func() (k string) { w.with(func() { k = w.wifi.key }); return k }
	return &Portal{NetworkKey: key, Ask: func(ctx context.Context) diag.Login {
		var page bool
		var in string
		w.with(func() { page, in = w.wifi.page(), w.wifi.key; w.wifi.looks++ })
		defer w.with(func() { w.wifi.looks-- })
		select {
		case <-time.After(orderLook):
		case <-w.m.done:
			return diag.LoginUnknown
		}
		if !page {
			return diag.LoginDone
		}
		w.with(func() { w.wifi.cards[orderCard{time.Now().Unix(), in}] = true })
		return diag.LoginAsked
	}}
}

// checkWifi holds the status against "A network that asks to sign in" in docs/ipc.md, with mu held.
func (w *orderWorld) checkWifi(s Status) {
	f := w.wifi
	if f == nil {
		return
	}
	signIn, stuck, now := s.State == "sign_in", s.Error == "cannot_close", time.Now()
	reason := s.Error == "auth_rejected" || s.Error == "no_subscription" // that the VPN is off ("kill_switch") is none: the page is there all the same
	tick := defaultLoginTiming.tick
	for _, rule := range []struct {
		name   string
		broken bool
	}{
		{"open for a sign-in means that the person asked, and open", signIn && (!f.open || w.closed.Load())},
		{"open for a sign-in is said", f.open && !signIn && w.set.KillSwitchNow() != "off" && s.State != "off"},
		{"open no longer than promised", signIn && !stuck && now.Sub(f.since) > defaultLoginTiming.open+tick},
		{"closed as soon as the firewall does it", signIn && stuck && (!f.refuses || f.good > 0) && now.Sub(f.mended) > tick},
		{"the card says open when it is", (portalOf(s) == "open") != signIn},
		{"the card is about this network", s.Portal != nil && !stuck && !f.cards[orderCard{s.Portal.FoundUnix, f.key}]},
		{"the card does not hide a reason of its own", s.Portal != nil && reason},
		{"an end has a reason", (s.State == "error" || s.State == "blocked") && s.Error == ""},
	} {
		if rule.broken {
			w.bad = append(w.bad, rule.name)
			w.note("BROKEN: %s (%s)", rule.name, portalOf(s))
		}
	}
}

func firewall(name string, refuses bool, good int) orderEvent {
	return orderEvent{name, func(w *orderWorld) {
		w.with(func() { w.wifi.refuses, w.wifi.good, w.wifi.mended = refuses, good, time.Now() })
	}}
}

var (
	evOpen = orderEvent{"open", func(w *orderWorld) {
		w.with(func() { w.wifi.pressed = true })
		_, _ = w.m.OpenLogin(context.Background())
		w.with(func() { w.wifi.pressed = false })
	}}
	evSigned  = orderEvent{"signed in", func(w *orderWorld) { w.with(func() { w.wifi.signed = true }) }}
	evSaysSo  = orderEvent{"says signed in", func(w *orderWorld) { _, _ = w.m.CloseLogin(context.Background(), true) }}
	evQuit    = orderEvent{"app quits", func(w *orderWorld) { _, _ = w.m.CloseLogin(context.Background(), false) }}
	evRefuses = firewall("firewall refuses", true, 0)
	evOnce    = firewall("firewall closes once", true, 1)
	evWorks   = firewall("firewall works", false, 0)
	evFive    = passes("+5min", 5*time.Minute+3*time.Second)

	evOther = orderEvent{"another network", func(w *orderWorld) {
		w.with(func() { w.wifi.key = map[string]string{"home": "cafe", "cafe": "home"}[w.wifi.key] })
		w.m.NetworkChanged("network", 0)
	}}
	// ways to the states below
	evUnsaid = orderEvent{"the cafe, unnoticed", func(w *orderWorld) { w.with(func() { w.wifi.key = "cafe" }) }}
	evPick   = orderEvent{"another server", func(w *orderWorld) { // and when it fails, the session has ended, held
		w.with(func() { w.had = false })
		_, _ = w.m.Connect(context.Background(), engine.Target{Server: "p2"})
	}}
	evFails = passes("+8.5s", 8500*time.Millisecond) // the first attempt has failed, the look after it runs
)

var orderCafe = []orderStart{
	{"open", []orderEvent{evConnect, evMinute, evOther, evMinute, evOpen}, 0},
	{"open, was blocked", []orderEvent{evConnect, evMinute, evUnsaid, evPick, evMinute, evOpen}, 0},
	{"found", []orderEvent{evConnect, evMinute, evOther, evMinute}, 1},
	{"looking", []orderEvent{evConnect, evMinute, evOther, evFails}, 1},
	{"cannot close, another network", []orderEvent{evConnect, evMinute, evUnsaid, evPick, evMinute, evOpen, evRefuses, evOther}, 1},
}

func TestEveryOrderAroundASignIn(t *testing.T) {
	for i, want := range []string{"sign_in open 1", "sign_in open 0", "reconnecting found 1", "reconnecting  1", "sign_in open 0"} {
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
	everyOrder(t, true, []string{"while", "always"}, []orderEvent{evOpen, evSigned, evSaysSo, evQuit, evOther, evRefuses, evOnce, evWorks,
		evDisconnect, evConnect, evEnds, evOff, evWhile, evAlways, evMoment, evFive}, orderCafe)
}
