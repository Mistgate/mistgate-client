package session

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
)

func (r *loginRig) clock(off time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.off = off
}

// wrongClock is a session that lost its servers on a PC whose clock is off.
func wrongClock(t *testing.T, kill string, off time.Duration, times loginTiming) *loginRig {
	t.Helper()
	r := newLoginRig(t, kill, times)
	r.set(diag.LoginDone, "cafe")
	r.clock(off)
	r.lose()
	return r
}

func TestAFailureNamesTheWrongClock(t *testing.T) {
	for _, off := range []time.Duration{3 * time.Hour, -48 * time.Hour} {
		r := wrongClock(t, "while", off, still)
		status := waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "reconnecting" && s.ClockOff != 0 })
		if status.ClockOff != int64(off/time.Second) || status.Error == "" || status.Portal != nil {
			t.Errorf("%v: %+v", off, status)
		}
		if answer, err := r.Connect(context.Background(), engine.Target{Server: "p1", Protocol: "auto"}); err != nil || answer.State != "reconnecting" || answer.ClockOff != status.ClockOff {
			t.Errorf("%v: a connect answers %+v, %v", off, answer, err)
		}
	}
	r := wrongClock(t, "while", 0, still)
	waitForManagerStatus(t, r.Manager, func(Status) bool { return r.asked.Load() == 1 })
	time.Sleep(20 * time.Millisecond)
	if status, _ := r.Status(context.Background()); status.ClockOff != 0 {
		t.Errorf("a right clock: %+v", status)
	}
}

// What ends it: the VPN is up, the person disconnects, or the failure has another reason.
func TestTheWrongClockIsNotSaidForLonger(t *testing.T) {
	for name, act := range map[string]struct {
		do    func(*loginRig)
		state string
	}{
		"connected": {func(r *loginRig) { r.fake.SetFailing(); connectTo(r.t, r.Manager, "p2") }, "connected"},
		"off":       {func(r *loginRig) { _, _ = r.Disconnect(context.Background()) }, "off"},
		"offline": {func(r *loginRig) {
			r.fake.SetFailing()
			r.fake.SetFailStartCode("offline")
			r.NetworkChanged("resume", time.Hour)
		}, "reconnecting"},
	} {
		r := wrongClock(t, "while", 3*time.Hour, still)
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
		act.do(r)
		waitForManagerStatus(t, r.Manager, func(s Status) bool {
			return s.State == act.state && s.ClockOff == 0 && (name != "offline" || s.Error == "offline")
		})
	}
}

// The next failure may come before another look is due: after a disconnect the clock is as wrong as before. The window
// hears of it by an event.
func TestTheWrongClockOutlivesADisconnect(t *testing.T) {
	r := wrongClock(t, "while", 3*time.Hour, still)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
	if _, err := r.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	events, err := r.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer events.Close()
	connectTo(t, r.Manager, "p1")
	for {
		s := waitForStatus(t, events.C, func(Status) bool { return true })
		if s.State == "connecting" && s.ClockOff != 0 {
			t.Fatalf("before the attempt has failed: %+v", s)
		}
		if s.State == "error" && s.ClockOff != 0 {
			break
		}
	}
	if n := r.asked.Load(); n != 1 {
		t.Errorf("looked %d times", n)
	}
}

// It is not kept for the next failure after a connection: the look says it anew.
func TestTheWrongClockIsForgottenOnceUp(t *testing.T) {
	r := wrongClock(t, "while", 3*time.Hour, still)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
	r.fake.SetFailing()
	connectTo(t, r.Manager, "p1")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
	r.fake.SetFailing("p1", "p2")
	r.NetworkChanged("resume", time.Hour)
	if status := waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "reconnecting" && s.Error != "" }); status.ClockOff != 0 {
		t.Errorf("%+v", status)
	}
}

// Setting the clock is seen without another look; a sleep and the time that passes change nothing.
func TestTheClockIsSet(t *testing.T) {
	const hour = time.Hour
	for name, test := range map[string]struct {
		wall, boot time.Duration
		want       time.Duration
	}{
		"right":            {-3 * hour, 0, 0},
		"nearly":           {-3*hour + 20*time.Minute, 5 * time.Second, 0},
		"past the mark":    {-5 * hour, time.Second, -2 * hour},
		"further off":      {24 * hour, 0, 27 * hour},
		"the PC slept":     {8 * hour, 8 * hour, 3 * hour},
		"a tick of a sync": {2 * time.Second, 0, 3 * hour},
	} {
		r := wrongClock(t, "while", 3*hour, still)
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff == int64(3*hour/time.Second) })
		r.time.set(test.wall, test.boot)
		if status, _ := r.Status(context.Background()); (time.Duration(status.ClockOff)*time.Second-test.want).Abs() > time.Minute || test.want == 0 && status.ClockOff != 0 {
			t.Errorf("%s: %d s, want %v", name, status.ClockOff, test.want)
		}
		if status, _ := r.Status(context.Background()); test.want == 3*hour && status.ClockOff != int64(3*hour/time.Second) {
			t.Errorf("%s: told anew, %d s", name, status.ClockOff)
		}
		if n := r.asked.Load(); n != 1 {
			t.Errorf("%s: looked %d times", name, n)
		}
	}
}

func TestTheBypassDoesNotBlameTheClock(t *testing.T) {
	r := wrongClock(t, "off", 3*time.Hour, still)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
	if _, err := r.settings.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"bypass"`)}); err != nil {
		t.Fatal(err)
	}
	if status, _ := r.Status(context.Background()); status.ClockOff != 0 {
		t.Errorf("%+v", status)
	}
}

// The attempt that a connect replaces may stand at the first step, where the new one begins: what the connect has cleared is
// told all the same.
func TestAConnectAtTheFirstStepIsTold(t *testing.T) {
	r := newLoginRig(t, "while", still)
	r.fake.slow = 2
	defer close(r.fake.let)
	connectTo(t, r.Manager, "p1")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
	r.NetworkChanged("resume", time.Hour)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "reconnecting" && s.Step == "resolve" })
	r.Resync("same")
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.Resync == "same" })
	events, err := r.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer events.Close()
	connectTo(t, r.Manager, "p1")
	if told := waitForStatus(t, events.C, func(Status) bool { return true }); told.Step != "resolve" || told.Resync != "" {
		t.Errorf("%+v", told)
	}
}

// A failure of another kind hides it, and does not make the clock right: the next one is the clock's again, though no look
// is due yet.
func TestTheWrongClockOutlivesAnotherReason(t *testing.T) {
	for _, code := range []string{"auth_rejected", "tunnel_failed", "no_ipv6", "offline"} {
		r := wrongClock(t, "while", 3*time.Hour, still)
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
		fails := func(code string) Status {
			r.fake.SetFailStartCode(code)
			connectTo(t, r.Manager, "p1")
			return waitForManagerStatus(t, r.Manager, func(s Status) bool {
				return s.Error == code && s.Step == "" && s.State != "connecting"
			})
		}
		if s := fails(code); s.ClockOff != 0 {
			t.Errorf("%s: the clock is blamed: %+v", code, s)
		}
		if s := fails("cert_rejected"); s.ClockOff != 3*3600 {
			t.Errorf("after %s: %+v", code, s)
		}
		if n := r.asked.Load(); n != 1 {
			t.Errorf("%s: looked %d times", code, n)
		}
	}
}

// With "always" a disconnect ends blocked, by the person's own choice.
func TestTheWrongClockIsNotSaidOfADisconnect(t *testing.T) {
	r := wrongClock(t, "always", 3*time.Hour, still)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
	if s, err := r.Disconnect(context.Background()); err != nil || s.State != "blocked" || s.ClockOff != 0 {
		t.Errorf("%+v, %v", s, err)
	}
}

// Nobody asks: the event comes by itself.
func TestAClockThatIsSetIsTold(t *testing.T) {
	r := wrongClock(t, "while", 3*time.Hour, still)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
	events, err := r.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	defer events.Close()
	r.time.set(-3*time.Hour, 0)
	select {
	case e := <-events.C:
		if s := e.Data.(Status); s.ClockOff != 0 {
			t.Errorf("%+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Error("no event")
	}
}

// The clock was set between the answer and the moment the session takes it in.
func TestTheClockIsSetDuringTheLook(t *testing.T) {
	r := newLoginRig(t, "while", still)
	r.set(diag.LoginDone, "cafe")
	r.clock(3 * time.Hour)
	r.leaving = func() { r.time.set(-3*time.Hour, 0) }
	r.lose()
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return r.asked.Load() == 1 && s.Error != "" })
	time.Sleep(50 * time.Millisecond)
	if s, _ := r.Status(context.Background()); s.ClockOff != 0 {
		t.Errorf("%+v", s)
	}
}

// An answer without a time says nothing of the clock.
func TestAnAnswerWithoutATimeKeepsTheFinding(t *testing.T) {
	r := wrongClock(t, "while", 3*time.Hour, quick)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
	r.mu.Lock()
	r.off, r.untimed, r.key = 0, true, "beef"
	r.mu.Unlock()
	r.NetworkChanged("network", 0)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return r.asked.Load() >= 2 })
	time.Sleep(50 * time.Millisecond)
	if s, _ := r.Status(context.Background()); s.ClockOff != 3*3600 {
		t.Errorf("%+v", s)
	}
}

// The window takes a failure told again without the clock for a clock that was set, so another reason never comes with the
// clock of before, and is told once.
func TestAnotherReasonComesWithoutTheClock(t *testing.T) {
	for _, code := range []string{"auth_rejected", "no_subscription"} {
		r := wrongClock(t, "while", 3*time.Hour, still)
		waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
		events, err := r.Events().Subscribe([]string{"status"})
		if err != nil {
			t.Fatal(err)
		}
		r.fake.SetFailStartCode(code)
		connectTo(t, r.Manager, "p1")
		told := 0
		wait := time.After(5 * time.Second)
	listen:
		for {
			select {
			case e := <-events.C:
				if s := e.Data.(Status); s.Error == code && s.Step == "" {
					if told++; s.ClockOff != 0 {
						t.Errorf("%s: with the clock of before: %+v", code, s)
					}
					wait = time.After(100 * time.Millisecond) // is it told again?
				}
			case <-wait:
				break listen
			}
		}
		events.Close()
		if told != 1 {
			t.Errorf("%s: told %d times", code, told)
		}
	}
}

// It was set while the look ran: the difference may be of before that or of after, so it is not taken.
func TestTheClockIsSetWhileTheAnswerComes(t *testing.T) {
	r := newLoginRig(t, "while", still)
	r.set(diag.LoginDone, "cafe")
	r.clock(3 * time.Hour)
	ask := r.Portal.Ask
	r.Portal.Ask = func(ctx context.Context) (diag.Login, time.Duration, bool) {
		login, off, known := ask(ctx)
		r.time.set(-3*time.Hour, 0)
		return login, off, known
	}
	r.lose()
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return r.asked.Load() == 1 && s.Error != "" })
	time.Sleep(50 * time.Millisecond)
	if s, _ := r.Status(context.Background()); s.ClockOff != 0 {
		t.Errorf("%+v", s)
	}
}

// An hour and 20 seconds, and 40 seconds less is under the hour.
func TestTheClockIsSetByALittle(t *testing.T) {
	r := wrongClock(t, "while", time.Hour+20*time.Second, still)
	waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.ClockOff != 0 })
	r.time.set(-40*time.Second, 0)
	if s, _ := r.Status(context.Background()); s.ClockOff != 0 {
		t.Errorf("%+v", s)
	}
}
