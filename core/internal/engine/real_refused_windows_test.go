package engine

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/firewall"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// fakeRules is Windows' firewall as internal/firewall uses it: a change that is refused leaves the rules before it.
type fakeRules struct {
	mu      sync.Mutex
	rules   string // "", "dns" or "closed"
	refuses bool
	silent  bool // it does not say whether it still has them
	history []string
}

func (f *fakeRules) set(rules string) {
	if f.rules != rules {
		f.rules, f.history = rules, append(f.history, rules)
	}
}

func (f *fakeRules) now() string { f.mu.Lock(); defer f.mu.Unlock(); return f.rules }

func (f *fakeRules) refuse(yes bool) { f.mu.Lock(); defer f.mu.Unlock(); f.refuses = yes }

func (f *fakeRules) hush(yes bool) { f.mu.Lock(); defer f.mu.Unlock(); f.silent = yes }

func newFakeRules(t *testing.T) *fakeRules {
	f := &fakeRules{}
	enableFirewall = func(_ uint64, open, _ bool, _ []netip.Addr) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.refuses {
			return errors.New("refused")
		}
		f.set(map[bool]string{true: "dns", false: "closed"}[open])
		return nil
	}
	disableFirewall = func() { f.mu.Lock(); defer f.mu.Unlock(); f.set("") }
	firewallCloses = func() (bool, bool) { f.mu.Lock(); defer f.mu.Unlock(); return f.rules == "closed", !f.silent }
	t.Cleanup(func() {
		enableFirewall, disableFirewall, firewallCloses = firewall.EnableFirewall, firewall.DisableFirewall, firewall.Closes
	})
	return f
}

func refusedReal(t *testing.T, killSwitch string) (*Real, *fakeRules, func(string)) {
	f := newFakeRules(t)
	var mu sync.Mutex
	set := settings.Defaults()
	set.KillSwitch = killSwitch
	r := NewReal(nil, func() settings.Settings { mu.Lock(); defer mu.Unlock(); return set }, nil)
	t.Cleanup(r.Stop)
	return r, f, func(to string) { mu.Lock(); defer mu.Unlock(); set.KillSwitch = to }
}

func TestARefusalLeavesAClosedNetworkClosed(t *testing.T) {
	r, f, _ := refusedReal(t, "always")
	if !r.Hold() {
		t.Fatal("not held")
	}
	f.refuse(true)
	if !r.Hold() {
		t.Error("said to be open, and the rules before close it")
	}
	// an attempt that holds goes on by them too, as far as it gets: here there are no profiles
	_, err := r.Start(context.Background(), Target{Hold: true}, nil)
	var failed *Failure
	if !errors.As(err, &failed) || failed.Code != "no_subscription" {
		t.Errorf("the attempt: %v", err)
	}
	if len(f.history) != 1 || f.now() != "closed" {
		t.Errorf("the rules went %q", f.history)
	}
	r.Stop() // the person's word opens it, refusal or not
	if f.now() != "" {
		t.Errorf("after Stop: %q", f.now())
	}
}

func TestARefusalOverAnOpenNetworkIsSaid(t *testing.T) {
	for _, before := range []string{"", "dns"} { // the rules for DNS close nothing
		r, f, _ := refusedReal(t, "always")
		f.set(before)
		f.refuse(true)
		if r.Hold() || f.now() != "" {
			t.Errorf("over %q: said to be held, or rules are left: %q", before, f.now())
		}
	}
}

func TestAnAttemptThatHoldsNothingOpensAfterARefusal(t *testing.T) {
	r, f, _ := refusedReal(t, "while")
	r.Hold()
	f.refuse(true)
	r.Hold()
	_, _ = r.Start(context.Background(), Target{}, nil)
	if f.now() != "" {
		t.Errorf("left: %q", f.now())
	}
}

// Rules that were refused are tried again: the ones before are of another moment (the local network, the adapter).
func TestRefusedRulesAreTriedAgain(t *testing.T) {
	r, f, _ := refusedReal(t, "always")
	r.Hold()
	f.refuse(true)
	r.Hold()
	set := make(chan struct{}, 9)
	was := enableFirewall
	r.mu.Lock() // the rules are set with it held
	enableFirewall = func(a uint64, open, lan bool, dns []netip.Addr) error {
		err := was(a, open, lan, dns)
		if err == nil {
			set <- struct{}{}
		}
		return err
	}
	r.mu.Unlock()
	f.refuse(false)
	select {
	case <-set:
	case <-time.After(10 * time.Second):
		t.Fatal("not tried again")
	}
}

// The protection is switched off with the tunnel up, and Windows refuses the rules for that: those that close go all the same.
func TestOffOpensAfterARefusal(t *testing.T) {
	r, f, set := refusedReal(t, "while")
	r.Hold()
	f.refuse(true)
	set("off")
	r.mu.Lock()
	err := r.applyRules(r.current, true, 7, nil, true)
	r.mu.Unlock()
	if err == nil || f.now() != "" {
		t.Errorf("err %v, left %q", err, f.now())
	}
}

// Windows refuses and does not say whether it still has the rules before: they are not taken away, and the network is not said
// to be closed. The person's word opens it.
func TestSilenceTakesNoRulesAway(t *testing.T) {
	r, f, _ := refusedReal(t, "always")
	r.Hold()
	f.refuse(true)
	f.hush(true)
	if r.Hold() || f.now() != "closed" || !r.PerhapsClosed() {
		t.Errorf("said to be closed, or open, or %q", f.now())
	}
	if _, err := r.Start(context.Background(), Target{Hold: true}, nil); err == nil || r.Hold() || f.now() != "closed" {
		t.Errorf("an attempt: %v, %q", err, f.now())
	}
	if len(f.history) != 1 {
		t.Errorf("the rules went %q", f.history)
	}
	f.refuse(false)
	if !r.Hold() || r.PerhapsClosed() {
		t.Error("not closed when it works again")
	}
	f.refuse(true)
	r.Hold()
	if _, _ = r.Start(context.Background(), Target{}, nil); f.now() != "" || r.PerhapsClosed() {
		t.Errorf("left: %q", f.now())
	}
	if r.Hold() || r.PerhapsClosed() {
		t.Error("an open network that cannot be closed is not said to be open")
	}
}

// The attempt reaches its tunnel with the protection off, and Windows refuses the rules for that.
func TestAnAttemptWithOffOpensAfterARefusal(t *testing.T) {
	r, f, set := refusedReal(t, "while")
	for _, silent := range []bool{false, true} {
		f.hush(silent)
		f.refuse(false)
		r.Hold()
		f.refuse(true)
		set("off")
		if err := r.closeAround(r.current, 7, nil); err == nil || f.now() != "" {
			t.Errorf("err %v, left %q", err, f.now())
		}
	}
}

// A refusal that lasts is two lines in the log, however often it is tried.
func TestARefusalIsSaidOnce(t *testing.T) {
	r, f, _ := refusedReal(t, "always")
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(was)
	r.Hold()
	for _, refuses := range []bool{true, false} {
		f.refuse(refuses)
		for range 5 {
			r.Hold()
			r.Reapply()
		}
	}
	if n := strings.Count(log.String(), "\n"); n != 2 {
		t.Errorf("%d lines: %s", n, log.String())
	}
}
