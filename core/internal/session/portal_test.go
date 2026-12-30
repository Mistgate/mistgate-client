package session

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// loginEngine knows whether the network is closed and how often the names were forgotten.
type loginEngine struct {
	*doorFake
	forgot atomic.Int64
	good   atomic.Uint64 // so many times it can be closed, 0: always
}

func (e *loginEngine) Hold() bool {
	if n := e.good.Load(); n != 0 && e.HoldCount() >= n {
		return false
	}
	return e.doorFake.Hold()
}

func (e *loginEngine) ForgetNames() { e.forgot.Add(1) }

// loginRig is a session on a network with a sign-in page.
type loginRig struct {
	*Manager
	t        *testing.T
	fake     *loginEngine
	settings *settings.Store
	mu       sync.Mutex
	answer   diag.Login
	off      time.Duration // the clock of the PC, as the look finds it
	untimed  bool          // the answer does not tell the time
	leaving  func()        // runs once, when a look is over and not yet taken in
	time     *pauseTime
	key      string
	asked    atomic.Int64
	wait     atomic.Pointer[chan struct{}] // a look does not end before this is closed
}

func newLoginRig(t *testing.T, killSwitch string, times loginTiming) *loginRig {
	t.Helper()
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	r := &loginRig{t: t, answer: diag.LoginAsked, key: "cafe", settings: testSettings(t, killSwitch),
		fake: &loginEngine{doorFake: &doorFake{slowFake: &slowFake{fake, 0, make(chan struct{})}}}}
	timing := defaultManagerTiming()
	timing.probeInterval, timing.probeRetryInterval = time.Hour, time.Hour
	r.time = newPauseTime()
	r.Manager = newManagerWithTimings(r.fake, r.settings.Get, timing, []time.Duration{time.Hour}, RouteState{Pauses: r.time.pauses(t.TempDir())})
	t.Cleanup(r.Close)
	r.loginTimes = &times
	r.Portal = &Portal{Ask: func(context.Context) (diag.Login, time.Duration, bool) {
		r.asked.Add(1)
		if wait := r.wait.Load(); wait != nil {
			<-*wait
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.answer, r.off, !r.untimed
	}, NetworkKey: func() string {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.leaving != nil && r.asked.Load() != 0 {
			r.leaving()
			r.leaving = nil
		}
		return r.key
	}}
	return r
}

func (r *loginRig) set(answer diag.Login, key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answer, r.key = answer, key
}

// lose is a session that was up and whose servers do not answer any more.
func (r *loginRig) lose() {
	r.t.Helper()
	connectTo(r.t, r.Manager, "p1")
	waitForManagerStatus(r.t, r.Manager, func(s Status) bool { return s.State == "connected" })
	r.fake.SetFailing("p1", "p2")
	r.NetworkChanged("resume", time.Hour)
}

func (r *loginRig) until(state, portal string) Status {
	r.t.Helper()
	return waitForManagerStatus(r.t, r.Manager, func(s Status) bool { return s.State == state && portalOf(s) == portal })
}

func (r *loginRig) open() Status {
	r.t.Helper()
	r.lose()
	r.until("reconnecting", "found")
	status, err := r.OpenLogin(context.Background())
	if err != nil || status.State != "sign_in" || portalOf(status) != "open" {
		r.t.Fatalf("open: %+v, %v", status, err)
	}
	if r.fake.closed.Load() {
		r.t.Fatal("the network is still closed")
	}
	return status
}

func portalOf(s Status) string {
	if s.Portal == nil {
		return ""
	}
	return s.Portal.State
}

// still: nothing but the test ends the opening, and no look runs unless the test wants one.
var still = loginTiming{open: time.Hour, tick: time.Hour, asleep: 3 * time.Hour, again: time.Hour, afterDone: time.Hour}

// quick looks all the time.
var quick = loginTiming{open: time.Hour, tick: 2 * time.Millisecond, asleep: time.Hour, again: time.Millisecond, afterDone: time.Hour}

// PRIVACY.md tells the person these numbers: change them there too.
func TestTheTimesArePromised(t *testing.T) {
	promised := loginTiming{open: 300 * time.Second, tick: 2 * time.Second, asleep: 10 * time.Second, again: 30 * time.Second, afterDone: 300 * time.Second}
	if defaultLoginTiming != promised {
		t.Errorf("%+v", defaultLoginTiming)
	}
}

func TestALoginPageIsFoundAfterAFailure(t *testing.T) {
	for kill, held := range map[string]bool{"while": true, "always": true, "off": false} {
		r := newLoginRig(t, kill, still)
		r.lose()
		status := r.until("reconnecting", "found")
		if status.Portal.Held != held || r.fake.closed.Load() != held || status.Portal.FoundUnix == 0 {
			t.Errorf("%s: %+v, closed %v", kill, *status.Portal, r.fake.closed.Load())
		}
		if r.fake.forgot.Load() == 0 {
			t.Errorf("%s: the names this network gave were kept", kill)
		}
	}
}

func TestNoLookWhereThereIsNothingToFind(t *testing.T) {
	for _, code := range []string{"offline", "auth_rejected", "no_ipv6"} {
		r := newLoginRig(t, "always", quick)
		r.fake.SetFailStartCode(code)
		connectTo(t, r.Manager, "p1")
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Error == code })
		time.Sleep(10 * time.Millisecond)
		if n := r.asked.Load(); n != 0 {
			t.Errorf("%s: looked %d times", code, n)
		}
	}
}

func TestLooksAreNotMoreOftenThanAllowed(t *testing.T) {
	r := newLoginRig(t, "always", still)
	r.lose()
	r.until("reconnecting", "found")
	for range 5 { // every one of them ends the pause between two attempts
		starts := r.fake.StartCount()
		r.NetworkChanged("network", 0)
		waitForStarts(t, r.fake.Fake, starts+1)
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Step == "" })
	}
	if n := r.asked.Load(); n != 1 {
		t.Errorf("looked %d times", n)
	}
}

func TestAnAnswerOfAnotherNetworkSaysNothing(t *testing.T) {
	r := newLoginRig(t, "always", still)
	wait := make(chan struct{})
	r.wait.Store(&wait)
	r.lose()
	waitUntilTrue(t, func() bool { return r.asked.Load() == 1 })
	r.set(diag.LoginAsked, "beef")
	close(wait)
	time.Sleep(10 * time.Millisecond)
	if status, _ := r.Status(context.Background()); status.Portal != nil {
		t.Errorf("%+v", *status.Portal)
	}
}

// The network is opened by the person alone.
func TestNothingElseOpensTheNetwork(t *testing.T) {
	r := newLoginRig(t, "always", quick)
	if _, err := r.OpenLogin(context.Background()); !noPortal(err) {
		t.Errorf("open with nothing found: %v", err)
	}
	r.lose()
	r.until("reconnecting", "found")
	stops := r.fake.StopCount()
	for _, key := range []string{"cafe", "beef", "cafe"} {
		r.set(diag.LoginAsked, key)
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Step == "" }) // between two attempts: a change begins the next
		starts := r.fake.StartCount()
		r.NetworkChanged("network", 0)
		waitForStarts(t, r.fake.Fake, starts+1)
		r.SettingsChanged()
	}
	r.until("reconnecting", "found")
	if _, err := r.CloseLogin(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if r.fake.StopCount() != stops || !r.fake.closed.Load() {
		t.Errorf("opened: %d stops more, closed %v", r.fake.StopCount()-stops, r.fake.closed.Load())
	}
}

func TestOpenIsRefusedWhereTheNetworkIsNotHeld(t *testing.T) {
	r := newLoginRig(t, "off", still)
	r.lose()
	r.until("reconnecting", "found")
	if _, err := r.OpenLogin(context.Background()); !noPortal(err) {
		t.Errorf("%v", err)
	}
}

func TestASecondOpenDoesNotAddTime(t *testing.T) {
	r := newLoginRig(t, "while", still)
	first := r.open()
	time.Sleep(1100 * time.Millisecond) // until_unix is in seconds
	second, err := r.OpenLogin(context.Background())
	if err != nil || second.Portal.UntilUnix != first.Portal.UntilUnix {
		t.Errorf("%+v, %v", second.Portal, err)
	}
}

// What closes the network without a sign-in: the session goes on as it was, closed.
func TestTheNetworkIsClosedAgain(t *testing.T) {
	short := still
	short.open, short.tick = 30*time.Millisecond, 5*time.Millisecond
	slept := still
	slept.tick, slept.asleep = 20*time.Millisecond, 10*time.Millisecond // every tick comes "late"
	for name, test := range map[string]struct {
		kill  string
		times loginTiming
		do    func(r *loginRig)
	}{
		"time":             {"while", short, func(*loginRig) {}},
		"time, always":     {"always", short, func(*loginRig) {}},
		"asleep":           {"while", slept, func(*loginRig) {}},
		"close now":        {"while", still, func(r *loginRig) { _, _ = r.CloseLogin(context.Background(), false) }},
		"always is chosen": {"while", still, func(r *loginRig) { setKillSwitch(r.t, r.settings, "always"); r.SettingsChanged() }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoginRig(t, test.kill, test.times)
			r.open()
			starts := r.fake.StartCount()
			test.do(r)
			defer func() { // the attempt that follows fails, and PRIVACY.md allows no look so soon
				waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "reconnecting" && s.Error == "no_server_answers" })
				asked := r.asked.Load()
				time.Sleep(10 * time.Millisecond)
				if r.asked.Load() != asked {
					t.Error("looked again at once")
				}
			}()
			status := r.until("reconnecting", "closed")
			if !r.fake.closed.Load() {
				t.Error("open")
			}
			if !status.Portal.Held || status.Portal.UntilUnix != 0 {
				t.Errorf("%+v", *status.Portal)
			}
			waitForStarts(t, r.fake.Fake, starts+1)
			if got := r.settings.Get().KillSwitch; test.kill == "always" && got != "always" {
				t.Errorf("the setting became %q", got)
			}
		})
	}
}

// The PC moved to a network with the internet that cannot be told from the first: the same kind, the same gateway. The next
// look gets through there, and that closes it; without such an answer only the time does.
func TestALookThatGetsThroughClosesALookalikeNetwork(t *testing.T) {
	short := quick
	short.open = 300 * time.Millisecond
	for answer, soon := range map[diag.Login]bool{diag.LoginDone: true, diag.LoginAsked: false, diag.LoginUnknown: false} {
		times := quick
		if !soon {
			times = short
		}
		r := newLoginRig(t, "while", times)
		r.open()
		began := time.Now()
		r.set(answer, "cafe")
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State != "sign_in" })
		if !r.fake.closed.Load() {
			t.Errorf("%v: open", answer)
		}
		if took := time.Since(began); !soon && took < short.open-50*time.Millisecond {
			t.Errorf("%v: closed after %v already", answer, took)
		}
	}
}

// What says the sign-in is done: closed first, then one connect by the person's own choice.
func TestAfterTheSignInItConnects(t *testing.T) {
	for name, test := range map[string]struct {
		times loginTiming
		do    func(r *loginRig)
	}{
		"a look gets through": {quick, func(r *loginRig) { r.set(diag.LoginDone, "cafe") }},
		"the person says so":  {still, func(r *loginRig) { _, _ = r.CloseLogin(context.Background(), true) }},
		"connect":             {still, func(r *loginRig) { connectTo(r.t, r.Manager, "p1") }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoginRig(t, "while", test.times)
			r.open()
			r.fake.SetFailing()
			starts, holds, forgot := r.fake.StartCount(), r.fake.HoldCount(), r.fake.forgot.Load()
			test.do(r)
			status := waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
			if status.Portal != nil {
				t.Errorf("connected: %+v", *status.Portal)
			}
			if n := r.fake.StartCount() - starts; n != 1 {
				t.Errorf("%d attempts", n)
			}
			targets := r.fake.Targets()
			if last := targets[len(targets)-1]; last.Server != "p1" || !last.Hold {
				t.Errorf("the attempt: %+v", last)
			}
			if r.fake.HoldCount() == holds {
				t.Error("the network was not closed before the attempt")
			}
			if r.fake.forgot.Load() == forgot {
				t.Error("the names were kept")
			}
			r.fake.SetFailing("p1", "p2") // lost again later: that sign-in is over
			r.NetworkChanged("resume", time.Hour)
			if status = waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "reconnecting" }); status.Portal != nil {
				t.Errorf("lost again: %+v", *status.Portal)
			}
		})
	}
}

// One look gets through, the connect fails and the page is there again: closed, and it stays so.
func TestAPageThatIsThereAgainOpensNothing(t *testing.T) {
	r := newLoginRig(t, "while", quick)
	r.open()
	r.set(diag.LoginDone, "cafe")
	r.until("reconnecting", "passed")
	r.set(diag.LoginAsked, "cafe")
	r.until("reconnecting", "closed")
	stops := r.fake.StopCount()
	for range 10 {
		asked := r.asked.Load()
		waitUntilTrue(t, func() bool {
			r.NetworkChanged("network", 0)
			time.Sleep(3 * time.Millisecond)
			return r.asked.Load() > asked
		})
	}
	if status, _ := r.Status(context.Background()); portalOf(status) != "closed" || r.fake.StopCount() != stops || !r.fake.closed.Load() {
		t.Errorf("%s, %d stops more, closed %v", portalOf(status), r.fake.StopCount()-stops, r.fake.closed.Load())
	}
}

func TestAnotherNetworkEndsTheOpening(t *testing.T) {
	for _, key := range []string{"beef", ""} {
		r := newLoginRig(t, "while", quick)
		r.open()
		starts := r.fake.StartCount()
		r.set(diag.LoginDone, key) // that network's internet says nothing of this sign-in
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State != "sign_in" && s.Portal == nil })
		if !r.fake.closed.Load() {
			t.Errorf("%q: open", key)
		}
		waitForStarts(t, r.fake.Fake, starts+1)
	}
}

func TestDisconnectEndsTheOpening(t *testing.T) {
	short := still
	short.open, short.tick = 300*time.Millisecond, 5*time.Millisecond
	for kill, want := range map[string]string{"while": "off", "always": "blocked"} {
		r := newLoginRig(t, kill, short)
		r.open()
		status, err := r.Disconnect(context.Background())
		if err != nil || status.State != want || status.Portal != nil || r.fake.closed.Load() != (want == "blocked") {
			t.Errorf("%s: %+v, closed %v, %v", kill, status, r.fake.closed.Load(), err)
		}
		time.Sleep(short.open + 50*time.Millisecond) // the time of the opening is over: nothing connects by itself
		if status, _ = r.Status(context.Background()); status.State != want {
			t.Errorf("%s: later %+v", kill, status)
		}
	}
}

func TestOffEndsTheCountAndLeavesTheNetworkOpen(t *testing.T) {
	r := newLoginRig(t, "while", still)
	r.open()
	setKillSwitch(t, r.settings, "off")
	r.SettingsChanged()
	status := r.until("reconnecting", "found")
	if status.Portal.Held || r.fake.closed.Load() {
		t.Errorf("%+v, closed %v", *status.Portal, r.fake.closed.Load())
	}
}

// Nothing may say "closed" while the firewall refuses.
func TestItGoesOnClosingUntilItIsClosed(t *testing.T) {
	times := still
	times.tick = 5 * time.Millisecond
	for name, signedIn := range map[string]bool{"close": false, "signed in": true} {
		t.Run(name, func(t *testing.T) {
			r := newLoginRig(t, "while", times)
			r.open()
			r.fake.SetFailing()
			r.fake.SetHoldResult(false)
			r.fake.console = true // the door stays open too
			status, err := r.CloseLogin(context.Background(), signedIn)
			if err != nil || status.State != "sign_in" || status.Error != "cannot_close" || portalOf(status) != "open" {
				t.Fatalf("%+v, %v", status, err)
			}
			holds := r.fake.HoldCount()
			waitUntilTrue(t, func() bool { return r.fake.HoldCount() >= holds+2 })
			if status, _ = r.Status(context.Background()); status.State != "sign_in" {
				t.Fatalf("%+v", status)
			}
			r.fake.SetHoldResult(true)
			waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
		})
	}
}

// An attempt that ends after the person opened the network changes nothing.
func TestALateAttemptDoesNotTouchTheOpening(t *testing.T) {
	for range 50 {
		r := newLoginRig(t, "while", still)
		r.lose()
		r.until("reconnecting", "found")
		r.fake.SetFailing()
		r.NetworkChanged("network", 0) // an attempt begins, and it would come up
		if _, err := r.OpenLogin(context.Background()); err != nil {
			continue // the attempt was quicker: connected, nothing to open
		}
		time.Sleep(20 * time.Millisecond)
		if status, _ := r.Status(context.Background()); status.State != "sign_in" || r.fake.closed.Load() {
			t.Errorf("%+v, closed %v", status, r.fake.closed.Load())
		}
		return
	}
	t.Error("the attempt was quicker every time")
}

// What is said of a sign-in ends with a failure that has nothing to do with it: the window must show that one.
func TestAnotherFailureEndsTheFinding(t *testing.T) {
	for _, code := range []string{"auth_rejected", "no_subscription", "offline"} {
		for _, phase := range []string{"found", "closed", "passed"} {
			r := newLoginRig(t, "always", still)
			if phase == "found" {
				r.lose()
			} else {
				r.open()
			}
			forgot := r.fake.forgot.Load()
			switch phase {
			case "found":
				r.until("reconnecting", "found")
				waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Step == "" })
				r.fake.SetFailStartCode(code)
				r.NetworkChanged("network", 0)
			case "closed", "passed":
				r.fake.SetFailStartCode(code)
				if _, err := r.CloseLogin(context.Background(), phase == "passed"); err != nil {
					t.Fatal(err)
				}
			}
			status := waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Error == code })
			if status = waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Portal == nil }); status.Error != code {
				t.Errorf("%s after %s: %+v", code, phase, status)
			}
			if r.fake.forgot.Load() == forgot {
				t.Errorf("%s after %s: the names were kept", code, phase)
			}
		}
	}
}

// The person left the cafe without a sign-in, for a network that lets a look through: the names the cafe gave go too.
func TestTheNamesGoWithTheFinding(t *testing.T) {
	once := still
	once.again = 0 // a change of the network is what begins a look
	r := newLoginRig(t, "always", once)
	r.lose()
	r.until("reconnecting", "found")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Step == "" })
	forgot := r.fake.forgot.Load()
	r.set(diag.LoginDone, "cafe")
	r.NetworkChanged("network", 0)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Portal == nil })
	if r.fake.forgot.Load() == forgot {
		t.Error("the names were kept")
	}
}

// heldWithOff is a page that was found, and then an attempt for another DNS, which holds the network with "off" too for as long
// as it runs: until the end of the test.
func (r *loginRig) heldWithOff() {
	r.t.Helper()
	r.lose()
	r.until("reconnecting", "found")
	r.fake.slow = r.fake.StartCount() + 1
	if _, err := r.settings.Set(map[string]json.RawMessage{"dns": json.RawMessage(`"9.9.9.9"`)}); err != nil {
		r.t.Fatal(err)
	}
	r.SettingsChanged()
	waitForStarts(r.t, r.fake.Fake, r.fake.slow)
	waitForManagerStatus(r.t, r.Manager, func(s Status) bool { return portalOf(s) == "found" && s.Portal.Held })
}

// The kill switch is off, but the network is held: another DNS is being set. The closing is as sure as with it.
func TestAHeldNetworkIsClosedWithTheKillSwitchOffToo(t *testing.T) {
	r := newLoginRig(t, "off", still)
	r.heldWithOff()
	if _, err := r.OpenLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.fake.SetHoldResult(false)
	if status, err := r.CloseLogin(context.Background(), false); err != nil || status.State != "sign_in" || status.Error != "cannot_close" {
		t.Errorf("%+v, %v", status, err)
	}
}

// The network was held for another DNS, and is open for the sign-in when the person takes a setting that holds nothing: the
// count ends, and neither that nor the attempt after it closes the network.
func TestNothingIsHeldAfterTheCountByOff(t *testing.T) {
	for _, c := range []struct{ kill, name, value string }{
		{"off", "mode", `"bypass"`},
		{"while", "mode", `"bypass"`},
		{"while", "kill_switch", `"off"`},
	} {
		t.Run(c.kill+", "+c.name, func(t *testing.T) { testNothingIsHeld(t, c.kill, c.name, c.value, false) })
		t.Run(c.kill+", "+c.name+", connect comes first", func(t *testing.T) { testNothingIsHeld(t, c.kill, c.name, c.value, true) })
	}
}

func testNothingIsHeld(t *testing.T, kill, name, value string, connectFirst bool) {
	r := newLoginRig(t, kill, still)
	set := func(name, value string) {
		if _, err := r.settings.Set(map[string]json.RawMessage{name: json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
		r.SettingsChanged()
	}
	if kill == "off" {
		r.heldWithOff()
	} else {
		connectTo(t, r.Manager, "p1")
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
		r.fake.SetFailing("p1", "p2")
		set("dns", `"9.9.9.9"`)
		r.until("reconnecting", "found")
	}
	if _, err := r.OpenLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	holds, starts := r.fake.HoldCount(), r.fake.StartCount()
	if connectFirst { // the window sends it as soon as the setting is written
		if _, err := r.settings.Set(map[string]json.RawMessage{name: json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
		connectTo(t, r.Manager, "p1")
	} else {
		set(name, value)
	}
	waitForStarts(t, r.fake.Fake, starts+1)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State != "sign_in" && s.Step == "" })
	if targets := r.fake.Targets(); targets[len(targets)-1].Hold || r.fake.HoldCount() != holds || r.fake.closed.Load() {
		t.Errorf("held: %+v, closed %v", targets[len(targets)-1], r.fake.closed.Load())
	}
}

// The finding was for one network: in another one the card goes, and a press on it opens nothing.
func TestAFindingIsForItsNetwork(t *testing.T) {
	for _, key := range []string{"beef", ""} {
		r := newLoginRig(t, "always", still)
		r.lose()
		r.until("reconnecting", "found")
		r.set(diag.LoginUnknown, key)
		if status, err := r.OpenLogin(context.Background()); !noPortal(err) || status.Portal != nil || !r.fake.closed.Load() {
			t.Errorf("%q: opened: %+v, %v", key, status, err)
		}
		if status, err := r.OpenLogin(context.Background()); !noPortal(err) || !r.fake.closed.Load() { // nothing is found now
			t.Errorf("%q: opened by a second press: %+v, %v", key, status, err)
		}

		r = newLoginRig(t, "always", still)
		r.lose()
		r.until("reconnecting", "found")
		r.set(diag.LoginUnknown, key)
		r.NetworkChanged("network", 0)
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Portal == nil })
	}
}

// The network that is open is left behind while a look still waits for its answer.
func TestAnotherNetworkIsNotOpenForAsLongAsALookTakes(t *testing.T) {
	ticks := still
	ticks.tick = 5 * time.Millisecond
	for name, test := range map[string]struct {
		times loginTiming
		do    func(r *loginRig)
	}{
		"told":     {still, func(r *loginRig) { r.NetworkChanged("network", 0) }},
		"not told": {ticks, func(*loginRig) {}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoginRig(t, "while", test.times)
			r.open()
			wait := make(chan struct{})
			defer close(wait)
			r.wait.Store(&wait)
			r.set(diag.LoginUnknown, "beef")
			test.do(r)
			waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State != "sign_in" && s.Portal == nil })
			if !r.fake.closed.Load() {
				t.Error("open")
			}
		})
	}
}

// "Disconnect" with "always" while the firewall refuses: not a word of "off" with the network open.
func TestDisconnectGoesOnClosing(t *testing.T) {
	times := still
	times.tick = 5 * time.Millisecond
	for name, meanwhile := range map[string]func(r *loginRig){
		"":                func(*loginRig) {},
		"the window went": func(r *loginRig) { _, _ = r.CloseLogin(context.Background(), false) },
		"signed in":       func(r *loginRig) { _, _ = r.CloseLogin(context.Background(), true) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoginRig(t, "always", times)
			r.open()
			r.fake.SetHoldResult(false)
			r.fake.console = true // the door stays open too
			status, err := r.Disconnect(context.Background())
			if err != nil || status.State != "sign_in" || status.Error != "cannot_close" || portalOf(status) != "open" {
				t.Fatalf("%+v, %v", status, err)
			}
			meanwhile(r)
			holds, starts := r.fake.HoldCount(), r.fake.StartCount()
			waitUntilTrue(t, func() bool { return r.fake.HoldCount() >= holds+2 })
			r.fake.SetHoldResult(true)
			waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" && s.Portal == nil })
			time.Sleep(20 * time.Millisecond)
			if n := r.fake.StartCount() - starts; n != 0 {
				t.Errorf("%d attempts", n)
			}
		})
	}
}

// Closed for the disconnect or the connect once: a firewall that would refuse a second time must not open it again.
func TestItIsClosedOnce(t *testing.T) {
	r := newLoginRig(t, "always", still)
	r.open()
	holds := r.fake.HoldCount()
	r.fake.good.Store(holds + 1)
	status, err := r.Disconnect(context.Background())
	if err != nil || status.State != "blocked" || status.Error != "kill_switch" || !r.fake.closed.Load() {
		t.Errorf("%+v, closed %v, %v", status, r.fake.closed.Load(), err)
	}

	r = newLoginRig(t, "always", still)
	r.open()
	r.fake.SetFailing()
	holds = r.fake.HoldCount()
	connectTo(t, r.Manager, "p1")
	if n := r.fake.HoldCount() - holds; n != 1 {
		t.Errorf("closed %d times for a connect", n)
	}
}

// Another network came while the firewall refused to close: closed at last, the card of the first one goes too. Here no
// attempt follows that would look again.
func TestAnotherNetworkWhileItCannotBeClosed(t *testing.T) {
	times := still
	times.tick = 5 * time.Millisecond
	r := newLoginRig(t, "while", times)
	connectTo(t, r.Manager, "p1")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
	r.fake.SetFailing("p1", "p2")
	connectTo(t, r.Manager, "p2") // another server picked while connected: when it fails, the session has ended, held
	r.until("blocked", "found")
	if _, err := r.OpenLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.fake.SetHoldResult(false)
	r.set(diag.LoginUnknown, "beef")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Error == "cannot_close" })
	r.fake.SetHoldResult(true)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "blocked" && s.Portal == nil })
}

// A look that began before an attempt was refused its key has its answer after it.
func TestALateLookDoesNotHideAnotherFailure(t *testing.T) {
	r := newLoginRig(t, "always", still)
	wait := make(chan struct{})
	r.wait.Store(&wait)
	r.lose()
	waitUntilTrue(t, func() bool { return r.asked.Load() == 1 })
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Step == "" })
	r.fake.SetFailStartCode("auth_rejected")
	r.NetworkChanged("network", 0)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Error == "auth_rejected" })
	close(wait)
	time.Sleep(20 * time.Millisecond)
	if status, _ := r.Status(context.Background()); status.Portal != nil || status.Error != "auth_rejected" {
		t.Errorf("%+v, %+v", status, status.Portal)
	}
}

// The person picked Auto while the network was open: that is where the connect goes, not to the server before.
func TestAutoPickedMeanwhileIsKept(t *testing.T) {
	r := newLoginRig(t, "while", still)
	r.open()
	r.fake.SetFailing()
	connectTo(t, r.Manager, "auto")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
	targets := r.fake.Targets()
	if last := targets[len(targets)-1]; last.Server != "auto" {
		t.Errorf("%+v", last)
	}
}

func noPortal(err error) bool {
	var code *CodeError
	return errors.As(err, &code) && code.Code == "no_portal"
}

func waitUntilTrue(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it did not come")
		}
	}
}
