package session

import (
	"context"
	"encoding/json"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// lateKeyRig is a session whose subscription says when the device was enrolled, before an engine that knows whether the
// network is closed.
type lateKeyRig struct {
	*Manager
	fake     *doorFake
	settings *settings.Store
	statuses <-chan Event
	enrolled atomic.Pointer[time.Time]
	markOf   func(server string, at time.Time) time.Time // of more than one subscription; set before the first connect
	keys     atomic.Int64                                // every enrolment is another key
	judged   atomic.Bool                                 // the session has looked at the key since the first attempt began
}

func newLateKeyRig(t *testing.T, killSwitch string, pauses ...time.Duration) *lateKeyRig {
	t.Helper()
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, FailCode: "auth_rejected"}) // of the servers in SetFailing
	fake.SetProfiles(autoProfiles("p1", "p2", "p3")...)
	r := &lateKeyRig{fake: &doorFake{slowFake: &slowFake{fake, 0, make(chan struct{})}}, settings: testSettings(t, killSwitch)}
	timing := defaultManagerTiming()
	timing.probeInterval, timing.probeRetryInterval = time.Hour, time.Hour
	timing.lateKeyPauses = pauses
	r.Manager = newManagerWithTimings(r.fake, r.settings.Get, timing, []time.Duration{time.Hour})
	t.Cleanup(r.Close)
	r.enrolled.Store(&time.Time{})
	r.SubState = func(target engine.Target) SubState {
		if fake.StartCount() != 0 {
			r.judged.Store(true)
		}
		at := *r.enrolled.Load()
		if r.markOf != nil {
			at = r.markOf(target.Server, at)
		}
		return SubState{Paths: string(rune('a' + r.keys.Load())), Plan: "march", Valid: true, Synced: 1, Enrolled: at}
	}
	subscription, err := r.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	r.statuses = subscription.C
	if _, err := r.Status(context.Background()); err != nil { // the manager runs: "always" has closed the network
		t.Fatal(err)
	}
	for len(subscription.C) != 0 {
		<-subscription.C
	}
	leftOn(t, r.settings, true)
	return r
}

func (r *lateKeyRig) enrol(ago time.Duration) {
	at := time.Now().Add(-ago)
	r.keys.Add(1)
	r.enrolled.Store(&at)
}

func (r *lateKeyRig) connect(t *testing.T, server string) {
	t.Helper()
	if _, err := r.Connect(context.Background(), engine.Target{Server: server, Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
}

func (r *lateKeyRig) attempts(t *testing.T, n uint64) {
	t.Helper()
	waitFor(t, "the attempt", func() bool { return r.fake.StartCount() >= n })
}

// pausing waits until the first attempt was refused and the session waits to make another.
func (r *lateKeyRig) pausing(t *testing.T) (Status, uint64) {
	t.Helper()
	waitFor(t, "the refusal", r.judged.Load)
	time.Sleep(30 * time.Millisecond)             // an attempt that did not wait would have begun
	status, err := r.Status(context.Background()) // answered after the refusal has been dealt with
	if err != nil {
		t.Fatal(err)
	}
	return status, r.fake.StartCount()
}

// inThePause does act in the pause that follows the first refusal of a new key. What a busy machine did too late, it does
// again in a longer pause: act must assert nothing itself. It returns what the session was after act, still in the pause.
func inThePause(t *testing.T, killSwitch, server string, refuse, act func(*lateKeyRig)) (r *lateKeyRig, after Status, closed bool) {
	t.Helper()
	for pause := 150 * time.Millisecond; pause < 2*time.Second; pause *= 2 {
		r = newLateKeyRig(t, killSwitch, pause)
		refuse(r)
		r.enrol(0)
		began := time.Now() // the pause cannot end before this and its length
		r.connect(t, server)
		before, starts := r.pausing(t)
		act(r)
		var err error
		if after, err = r.Status(context.Background()); err != nil {
			t.Fatal(err)
		}
		closed = r.fake.closed.Load()
		if time.Since(began) >= pause {
			r.Close()
			continue
		}
		if before.State != "connecting" || starts != 1 {
			t.Fatalf("in the pause: %#v, %d attempts", before, starts)
		}
		return r, after, closed
	}
	t.Fatal("this machine is too slow to act within a second")
	return nil, Status{}, false
}

// pauseEnds sleeps past the end of the pause: what was left of it would begin an attempt now.
func (r *lateKeyRig) pauseEnds() { time.Sleep(r.timing.lateKeyPauses[0] + 50*time.Millisecond) }

func refuseAll(r *lateKeyRig) { r.fake.SetFailStartCode("auth_rejected") }

func refused(s Status) bool {
	return s.Error == "auth_rejected" && (s.State == "error" || s.State == "blocked")
}

const short = 5 * time.Millisecond

// The panel tells the app of the new key before it tells the server: the refusals of that moment are not shown, and the
// network stays as the attempt had it.
func TestANewKeyThatTheServerDoesNotKnowYet(t *testing.T) {
	for _, c := range []struct {
		name, killSwitch string
		first            bool   // a person's first connect; else the return of a session that had ended
		held             bool   // it had ended with the network closed
		state            string // shown all the while
		closed           bool
	}{
		{"first connect", "while", true, false, "connecting", false},
		{"first connect, always", "always", true, false, "connecting", true},
		{"a return, the network open", "while", false, false, "connecting", false},
		{"a return, the network held", "while", false, true, "reconnecting", true},
		{"a return, always", "always", false, true, "reconnecting", true},
		{"a return, no kill switch", "off", false, false, "connecting", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newLateKeyRig(t, c.killSwitch, short, short, 100*time.Millisecond, short)
			r.fake.SetFailStartCode("auth_rejected")
			if c.held && c.killSwitch == "while" { // it was up, and died with its key
				r.fake.SetFailStartCode("")
				r.connect(t, "p1")
				waitForStatus(t, r.statuses, connected)
				r.refusalPatience = 0
				r.fake.SetFailStartCode("auth_rejected")
				r.fake.SetStale(true)
				r.SubscriptionsChanged()
				waitForStatus(t, r.statuses, func(s Status) bool { return s.State == "blocked" && refused(s) })
			} else if !c.first {
				r.connect(t, "p1")
				waitForStatus(t, r.statuses, refused)
			}
			before := r.fake.StartCount()
			r.enrol(0)
			if c.first {
				r.connect(t, "p1")
			} else {
				r.SubscriptionsChanged()
			}
			r.attempts(t, before+3) // two refusals more, and the third is followed by the longer pause
			waitFor(t, "the end of the attempt", func() bool { return r.fake.StartCount() == before+3 })
			if c.closed != r.fake.closed.Load() {
				t.Errorf("between the attempts the network is closed: %v", !c.closed)
			}
			r.fake.SetFailStartCode("")
			for up := false; !up; {
				s := waitForStatus(t, r.statuses, func(Status) bool { return true })
				if up = s.State == "connected"; !up && (s.State != c.state || s.Error != "") {
					t.Fatalf("shown on the way: %s %q", s.State, s.Error)
				}
				if up && (s.RenewedUnix == 0) != c.first {
					t.Errorf("renewed_unix = %d", s.RenewedUnix)
				}
			}
			if got := r.fake.StartCount(); got != before+4 {
				t.Errorf("%d attempts, want 4", got-before)
			}
		})
	}
}

// The attempts are few: after them, and with a key that is not new, a refusal ends the session as it always did.
func TestANewKeyIsNotTriedForEver(t *testing.T) {
	r := newLateKeyRig(t, "while", short, short, short)
	r.fake.SetFailStartCode("auth_rejected")
	ends := func(what string, attempts uint64) {
		t.Helper()
		before := r.fake.StartCount()
		r.connect(t, "p1")
		waitForStatus(t, r.statuses, refused)
		staysPut(t, r.Manager, r.fake.Fake, "error", before+attempts)
		if t.Failed() {
			t.Fatal(what)
		}
	}
	ends("no enrolment", 1)
	r.enrol(time.Minute)
	ends("an enrolment long ago", 1)
	r.enrol(0)
	ends("a new key", 4)
	ends("the same key again", 1)
	r.enrol(0)
	ends("another new key", 4)
	r.enrol(defaultManagerTiming().lateKeyWindow - time.Millisecond)
	ends("no time left for the pause", 1)
	r.enrol(0)
	r.fake.SetFailStartCode("tunnel_failed")
	before := r.fake.StartCount()
	r.connect(t, "p1")
	waitForStatus(t, r.statuses, func(s Status) bool { return s.State == "error" && s.Error == "tunnel_failed" })
	staysPut(t, r.Manager, r.fake.Fake, "error", before+1)
}

// The person does not have to wait for the pause to end, and nothing of it is left behind.
func TestThePauseOfANewKeyGivesWay(t *testing.T) {
	t.Run("disconnect", func(t *testing.T) {
		for killSwitch, want := range map[string]Status{"while": {State: "off"}, "always": {State: "blocked", Error: "kill_switch"}} {
			var said Status
			var err error
			r, status, closed := inThePause(t, killSwitch, "p1", refuseAll, func(r *lateKeyRig) { said, err = r.Disconnect(context.Background()) })
			if err != nil || said.State != want.State || said.Error != want.Error {
				t.Fatalf("%s: disconnect answers %#v, %v", killSwitch, said, err)
			}
			if status.State != want.State || status.Error != want.Error {
				t.Fatalf("%s: %#v", killSwitch, status)
			}
			if closed != (killSwitch == "always") {
				t.Errorf("%s: the network is closed: %v", killSwitch, closed)
			}
			r.pauseEnds()
			staysPut(t, r.Manager, r.fake.Fake, want.State, 1)
		}
	})
	t.Run("another server", func(t *testing.T) {
		r, _, _ := inThePause(t, "while", "p1", refuseAll, func(r *lateKeyRig) {
			r.fake.SetFailStartCode("")
			r.connect(t, "p2")
		})
		if s := waitForStatus(t, r.statuses, connected); s.ServerID != "p2" {
			t.Fatalf("connected to %q", s.ServerID)
		}
		r.pauseEnds()
		staysPut(t, r.Manager, r.fake.Fake, "connected", 2)
	})
	t.Run("the network changed", func(t *testing.T) {
		r := newLateKeyRig(t, "while", 20*time.Second)
		r.fake.SetFailStartCode("auth_rejected")
		r.enrol(0)
		r.connect(t, "p1")
		if status, starts := r.pausing(t); status.State != "connecting" || starts != 1 {
			t.Fatalf("in the pause: %#v, %d attempts", status, starts)
		}
		r.fake.SetFailStartCode("")
		r.NetworkChanged("network", 0)
		waitForStatus(t, r.statuses, connected)
		if targets := r.fake.Targets(); targets[1].Hold {
			t.Error("a first connect goes on with the network closed")
		}
	})
	t.Run("a long sleep", func(t *testing.T) {
		r, _, _ := inThePause(t, "while", "p1", refuseAll, func(r *lateKeyRig) {
			r.fake.SetFailStartCode("")
			r.NetworkChanged("resume", time.Hour)
		})
		waitForStatus(t, r.statuses, connected)
		staysPut(t, r.Manager, r.fake.Fake, "connected", 2)
	})
	t.Run("another DNS", func(t *testing.T) {
		r, _, _ := inThePause(t, "while", "p1", refuseAll, func(r *lateKeyRig) {
			r.fake.SetFailStartCode("")
			if _, err := r.settings.Set(map[string]json.RawMessage{"dns": json.RawMessage(`"9.9.9.9"`)}); err != nil {
				t.Fatal(err)
			}
			r.SettingsChanged()
		})
		waitForStatus(t, r.statuses, connected)
		r.pauseEnds()
		staysPut(t, r.Manager, r.fake.Fake, "connected", 2)
	})
	t.Run("always during the attempt", func(t *testing.T) {
		r := newLateKeyRig(t, "while", 20*time.Second)
		r.fake.slow = 1
		r.fake.SetFailStartCode("auth_rejected")
		r.enrol(0)
		r.connect(t, "p1")
		r.attempts(t, 1)
		turnKillSwitch(t, r.Manager, r.settings, "always")
		waitFor(t, "the network to close", r.fake.closed.Load)
		r.attempts(t, 2) // the same attempt again, with the network closed
		staysPut(t, r.Manager, r.fake.Fake, "connecting", 2)
		if !r.fake.closed.Load() {
			t.Error("the refusal opened the network")
		}
	})
	t.Run("the kill switch", func(t *testing.T) {
		var starts uint64
		r, status, closed := inThePause(t, "while", "p1", refuseAll, func(r *lateKeyRig) {
			turnKillSwitch(t, r.Manager, r.settings, "always")
			_, starts = r.pausing(t) // after the change
			r.fake.SetFailStartCode("")
		})
		if status.State != "connecting" || starts != 1 {
			t.Fatalf("always in the pause: %#v, %d attempts", status, starts)
		}
		if !closed {
			t.Error("always leaves the network open until the next attempt")
		}
		waitForStatus(t, r.statuses, connected)
		if targets := r.fake.Targets(); !targets[1].Hold {
			t.Error("the next attempt left the network open")
		}
		r, _, closed = inThePause(t, "always", "p1", refuseAll, func(r *lateKeyRig) {
			turnKillSwitch(t, r.Manager, r.settings, "off")
			r.fake.SetFailStartCode("")
		})
		if closed {
			t.Error("off leaves the network closed until the next attempt")
		}
		waitForStatus(t, r.statuses, connected)
		if targets := r.fake.Targets(); targets[1].Hold {
			t.Error("the next attempt closed the network")
		}
	})
}

// One server has the new key and another has not: Auto goes on to the one it has not asked, and round again when all refuse.
func TestAutoTakesAServerThatKnowsTheNewKey(t *testing.T) {
	r := newLateKeyRig(t, "while", short, short, short, short, short)
	r.fake.SetFailStartCode("auth_rejected")
	r.enrol(0)
	r.connect(t, "auto")
	waitForStatus(t, r.statuses, refused)
	if got, want := avoidedBy(r.fake.Fake), []string{"", "p1", "p1,p2", "", "p1", "p1,p2"}; !slices.Equal(got, want) {
		t.Errorf("avoided %q, want %q", got, want)
	}

	one := newLateKeyRig(t, "while", short)
	one.fake.SetFailing("p1")
	one.enrol(0)
	one.connect(t, "auto")
	if s := waitForStatus(t, one.statuses, connected); s.ServerID != "p2" || s.Switched != nil {
		t.Errorf("connected to %q, switched %+v: nothing is wrong with the first server", s.ServerID, s.Switched)
	}
}

// The refusals of a new key do not use up the few paths a first connect goes through when servers do not answer.
func TestLateRefusalsAreNotCountedAsFailedPaths(t *testing.T) {
	r := newLateKeyRig(t, "while", short, short, short, short, 100*time.Millisecond)
	r.fake.slow = 6
	r.fake.SetFailStartCode("auth_rejected")
	r.enrol(0)
	r.connect(t, "auto")
	r.attempts(t, 5) // the sixth is p3's turn: it does not answer, and then the servers know the key
	r.fake.SetFailStartCode("no_server_answers")
	r.attempts(t, 6)
	r.fake.SetFailStartCode("")
	r.fake.finish(t, r.Manager)
	if s := waitForStatus(t, r.statuses, func(s Status) bool { return s.State != "connecting" }); s.State != "connected" {
		t.Fatalf("ended in %s %q", s.State, s.Error)
	}
}

// A session that is coming back waits up to half a minute between its attempts: an enrolment meanwhile ends that wait.
func TestAnEnrolmentEndsTheWaitOfAReconnect(t *testing.T) {
	r := newLateKeyRig(t, "while", short, short)
	r.connect(t, "p1")
	waitForStatus(t, r.statuses, connected)
	r.fake.SetFailStartCode("auth_rejected")
	r.fake.SetStale(true)
	r.SubscriptionsChanged()
	waitForStatus(t, r.statuses, func(s Status) bool { return s.State == "reconnecting" && s.Error == "auth_rejected" })
	r.SubscriptionsChanged() // nothing new
	staysPut(t, r.Manager, r.fake.Fake, "reconnecting", 2)
	r.enrol(0)
	r.SubscriptionsChanged()
	r.attempts(t, 3)
	r.fake.SetFailStartCode("")
	for up := false; !up; {
		s := waitForStatus(t, r.statuses, func(Status) bool { return true })
		if up = s.State == "connected"; !up && s.Error != "" {
			t.Errorf("the refusal of the old key is still shown: %s %q", s.State, s.Error)
		}
	}
	if targets := r.fake.Targets(); !targets[len(targets)-1].Hold {
		t.Error("the reconnect left the network open")
	}
}

// The refusal of an attempt that had begun with the old key says nothing about the new one.
func TestAnEnrolmentDuringTheAttempt(t *testing.T) {
	r := newLateKeyRig(t, "while", short)
	r.fake.slow = 1
	r.fake.SetFailStartCode("auth_rejected")
	r.connect(t, "p1")
	r.attempts(t, 1)
	r.enrol(0)
	r.fake.SetFailStartCode("")
	r.fake.finish(t, r.Manager)
	if s := waitForStatus(t, r.statuses, func(s Status) bool { return s.State != "connecting" }); s.State != "connected" {
		t.Fatalf("ended in %s %q", s.State, s.Error)
	}
}

// Two subscriptions, one of them enrolled a moment ago: a refusal of the other one's server is a refusal.
func TestANewKeySaysNothingOfAnotherSubscription(t *testing.T) {
	for _, server := range []string{"p1", "auto"} {
		r := newLateKeyRig(t, "while", short, short)
		r.markOf = func(asked string, at time.Time) time.Time {
			if asked == "p1" {
				return time.Time{}
			}
			return at
		}
		r.fake.SetFailStartCode("auth_rejected")
		r.enrol(0)
		r.connect(t, server)
		waitForStatus(t, r.statuses, refused)
		staysPut(t, r.Manager, r.fake.Fake, "error", 1)
	}
}

// Both were enrolled, one after the other: Auto does not get the attempts of the newer one anew each time it passes the older.
func TestTwoNewKeysShareTheAttempts(t *testing.T) {
	r := newLateKeyRig(t, "while", short, short, short, short)
	r.markOf = func(asked string, at time.Time) time.Time {
		if asked == "p2" {
			return at.Add(-time.Second)
		}
		return at
	}
	r.fake.SetFailStartCode("auth_rejected")
	r.enrol(0)
	r.connect(t, "auto")
	waitForStatus(t, r.statuses, refused)
	staysPut(t, r.Manager, r.fake.Fake, "error", 5)
}

// A change of the subscriptions during the pause does not send Auto back to the server that has just refused the key.
func TestAChangeOfTheSubscriptionsKeepsWhoRefusedTheNewKey(t *testing.T) {
	r, _, _ := inThePause(t, "while", "auto", func(r *lateKeyRig) { r.fake.SetFailing("p1") }, func(r *lateKeyRig) { r.SubscriptionsChanged() })
	if s := waitForStatus(t, r.statuses, func(s Status) bool { return s.State != "connecting" }); s.State != "connected" || s.ServerID != "p2" {
		t.Fatalf("ended in %s %q on %q", s.State, s.Error, s.ServerID)
	}
}

// A reconnect of Auto: one server does not know the new key yet, another is dead. The first is asked again right after.
func TestADeadServerSendsAutoBackToTheOneThatRefused(t *testing.T) {
	r := newLateKeyRig(t, "while", short)
	r.backoff[0] = short
	r.connect(t, "auto")
	waitForStatus(t, r.statuses, connected)
	r.fake.SetFailing("p1") // refuses
	r.fake.slow = 3
	r.enrol(0)
	r.fake.SetStale(true)
	r.SubscriptionsChanged()
	r.attempts(t, 2)
	r.fake.SetFailStartCode("no_server_answers")
	r.attempts(t, 3)
	r.fake.SetFailing()
	r.fake.SetFailStartCode("")
	r.fake.finish(t, r.Manager)
	if s := waitForStatus(t, r.statuses, connected); s.ServerID != "p1" {
		t.Errorf("came back to %q, avoiding %q", s.ServerID, avoidedBy(r.fake.Fake))
	}
}
