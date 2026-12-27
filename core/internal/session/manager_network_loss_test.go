package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/auto"
	"github.com/mistgate/mistgate-client/core/internal/engine"
)

// lossRig is a rig whose engine can say that the network has changed.
func lossRig(t *testing.T, tune func(*managerTiming), ids ...string) (*rig, chan struct{}) {
	t.Helper()
	changed := make(chan struct{}, 1)
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond, Changed: changed})
	fake.SetProfiles(autoProfiles(ids...)...)
	c, mem := newClock(), auto.Open("")
	manager, events, store := qualityManager(t, fake, mem, c, func(timing *managerTiming) {
		quickProbes(timing)
		timing.probeFailureWindow = 20 * time.Millisecond
		if tune != nil {
			tune(timing)
		}
	})
	return &rig{fake, c, mem, manager, events, store}, changed
}

func (r *rig) blamesNobody(t *testing.T) {
	t.Helper()
	for id, stat := range r.mem.Stats("net") {
		if stat.Bad != 0 {
			t.Errorf("%s is marked as failed: %#v", id, stat)
		}
	}
}

func reconnecting(s Status) bool { return s.State == "reconnecting" }

// shakes changes the network, and a second goes by once the session knows.
func (r *rig) shakes(t *testing.T) {
	t.Helper()
	r.told(t, "network", 0)
}

func (r *rig) told(t *testing.T, reason string, asleep time.Duration) {
	t.Helper()
	r.manager.NetworkChanged(reason, asleep)
	if _, err := r.manager.Status(context.Background()); err != nil { // answered after the change
		t.Fatal(err)
	}
	r.c.advance(time.Second)
}

// dies ends the connection: its probes fail until it does. It returns the path of the next one.
func (r *rig) dies(t *testing.T) string {
	t.Helper()
	r.fake.SetProbeErr(errors.New("no answer"))
	waitForStatus(t, r.events.C, reconnecting)
	r.fake.SetProbeErr(nil)
	return waitForStatus(t, r.events.C, connected).ServerID
}

// A network that goes and comes back is no fault of the path.
func TestALostNetworkIsNotThePathsFault(t *testing.T) {
	r, _ := lossRig(t, nil, "p1", "p2")
	first := r.connect(t).ServerID
	for range 2 { // within ten minutes
		r.shakes(t)
		if again := r.dies(t); again != first {
			t.Fatalf("it went from %q to %q", first, again)
		}
		r.c.advance(4 * time.Minute)
	}
	r.blamesNobody(t)
}

// Nor is a sleep of the PC.
func TestASleepIsNotThePathsFault(t *testing.T) {
	r, _ := lossRig(t, nil, "p1", "p2")
	first := r.connect(t).ServerID
	for range 2 {
		r.c.advance(3 * time.Minute)
		r.manager.NetworkChanged("resume", 3*time.Minute)
		waitForStatus(t, r.events.C, reconnecting)
		if again := waitForStatus(t, r.events.C, connected).ServerID; again != first {
			t.Fatalf("it went from %q to %q", first, again)
		}
	}
	r.blamesNobody(t)
}

// The connection may be found dead before the service hears of the sleep.
func TestASleepToldAfterTheDeathIsNotThePathsFault(t *testing.T) {
	r, _ := lossRig(t, nil, "p1", "p2")
	first := r.connect(t).ServerID
	for range 2 {
		r.c.advance(3 * time.Minute)
		if again := r.dies(t); again != first {
			t.Fatalf("it went from %q to %q", first, again)
		}
		r.c.advance(5 * time.Second)
		r.told(t, "resume", 30*time.Second)
	}
	r.blamesNobody(t)
}

// A path that is dead after the network has come back is found as fast as ever: the change explains one death, not the next.
func TestADeadPathIsFoundRightAfterAChangeOfTheNetwork(t *testing.T) {
	r, _ := lossRig(t, nil, "p1", "p2")
	first := r.connect(t).ServerID
	r.shakes(t)
	r.dies(t)
	r.dies(t)
	if again := r.dies(t); again == first {
		t.Fatalf("it is still on %q", again)
	}
	if avoid := r.mem.Avoid("net", r.c.now()); len(avoid) != 1 || avoid[0] != first {
		t.Fatalf("set aside: %v", avoid)
	}
}

// Long after the change it explains nothing.
func TestAnOldChangeOfTheNetworkExplainsNothing(t *testing.T) {
	r, _ := lossRig(t, nil, "p1", "p2")
	first := r.connect(t).ServerID
	again := first
	for range 2 {
		r.shakes(t)
		r.c.advance(2 * time.Minute)
		again = r.dies(t)
	}
	if again == first {
		t.Fatalf("it is still on %q", again)
	}
}

// A network that changes all the time does not hide a poor path for ever.
func TestAChangeOfTheNetworkExplainsOnlySoMuch(t *testing.T) {
	r, _ := lossRig(t, nil, "p1", "p2")
	first := r.connect(t).ServerID
	for range troubleMost + 1 {
		r.shakes(t)
		if again := r.dies(t); again != first {
			t.Fatalf("it left %q too soon", first)
		}
	}
	r.shakes(t)
	if again := r.dies(t); again == first {
		t.Fatalf("it is still on %q", again)
	}
}

// Without a network no path answers a background probe, and the connection's own probe fails too.
func TestBackgroundProbesOfALostNetworkBlameNobody(t *testing.T) {
	round := func(t *testing.T, own error) *rig {
		r, _ := lossRig(t, func(timing *managerTiming) { timing.probeInterval, timing.probeFailureWindow = time.Hour, time.Hour }, "p1", "p2", "p3")
		r.connect(t)
		r.fake.SetProbeErr(own)
		r.idle(40 * time.Minute)
		r.measured(t, 1)
		return r
	}
	t.Run("the network is away", func(t *testing.T) { round(t, errors.New("no network")).blamesNobody(t) })
	t.Run("it is there", func(t *testing.T) {
		stats := round(t, nil).mem.Stats("net")
		if stats["p2"].Bad == 0 || stats["p3"].Bad == 0 {
			t.Fatalf("two paths that do not answer: %#v", stats)
		}
	})
	t.Run("it changed in the middle", func(t *testing.T) {
		r, _ := lossRig(t, nil, "p1", "p2")
		state := &actorState{}
		r.manager.troubled(state, 0)
		r.manager.noteRound(state, measureResult{began: r.c.now(), net: "net", ids: []string{"p2", "p3"},
			rtts: map[string]time.Duration{"p3": time.Millisecond}}, true)
		if stats := r.mem.Stats("net"); stats["p2"].Bad != 0 || stats["p3"].OK == 0 {
			t.Fatalf("one answered, one did not: %#v", stats)
		}
	})
}

// A stall that begins with a change of the network is not the path's.
func TestAStallOfALostNetworkBlamesNobody(t *testing.T) {
	r, _ := lossRig(t, func(timing *managerTiming) {
		timing.probeFailureWindow, timing.networkEventGrace = time.Hour, time.Nanosecond // only the stall ends it
	}, "p1", "p2")
	r.connect(t)
	starts := r.fake.StartCount()
	r.shakes(t)
	r.fake.SetProbeErr(errors.New("no network"))
	for range 40 {
		if r.fake.StartCount() == starts {
			feedStall(r.fake, r.c, 1)
		}
	}
	waitForStatus(t, r.events.C, reconnecting)
	r.blamesNobody(t)
}

// Nor is a connection that carried nothing because the network went as it came up.
func TestAFreezeOfALostNetworkBlamesNobody(t *testing.T) {
	for _, lost := range []bool{true, false} {
		r, changed := lossRig(t, func(timing *managerTiming) {
			timing.probeInterval, timing.proofDelayMin, timing.proofDelayMax = time.Hour, 200*time.Millisecond, 201*time.Millisecond
		}, "p1", "p2")
		r.fake.SetProof("", "freeze")
		first := r.connect(t).ServerID
		if lost {
			changed <- struct{}{}
		}
		if again := waitForStatus(t, r.events.C, func(s Status) bool { return connected(s) && s.ServerID != first }); again.Reason != "freeze" {
			t.Fatalf("status = %#v", again)
		}
		if bad := r.mem.Stats("net")[first].Bad != 0; bad == lost {
			t.Errorf("network lost %t: the path is marked %t", lost, bad)
		}
	}
}

// The clock of the service cannot be set: its times carry the monotonic reading, which Sub goes by.
func TestTheClockOfTheScoresIsMonotonic(t *testing.T) {
	fake := engine.NewFake(engine.FakeConfig{})
	manager := NewManager(fake, testSettings(t, "off").Get)
	t.Cleanup(manager.Close)
	if now := manager.auto.now().String(); !strings.Contains(now, " m=") {
		t.Fatalf("auto.now = %s", now)
	}
}
