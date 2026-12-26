package main

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// A service that dies at once with the VPN on would be brought down by its own return again and again: after this many
// returns within the window it comes up without the VPN, and the person connects by hand.
const (
	maxReturns   = 3
	returnWindow = 10 * time.Minute
)

// runMark is what one run of the service leaves for the next one. It lives until Windows restarts, so a mark that is there
// and still alive is of a service that ended in this same Windows session without being stopped: it crashed or was killed.
type runMark struct {
	Alive   bool    `json:"alive"`
	Bypass  bool    `json:"bypass"`  // what was up last: the bypass, not a tunnel
	Crashes []int64 `json:"crashes"` // ms since Windows started, as the clock may be set meanwhile
}

type lastRun struct {
	mu   sync.Mutex
	mark runMark
	save func(runMark)
}

// crash is how the last run ended, for whatConnectsAtStart.
type crash struct {
	crashed bool
	often   bool // more than maxReturns within the window
	bypass  bool // what was up was the bypass
}

func beginRun(old runMark, sinceBoot time.Duration, save func(runMark)) (*lastRun, crash) {
	mark := runMark{Alive: true, Bypass: old.Bypass}
	if old.Alive {
		for _, at := range append(old.Crashes, sinceBoot.Milliseconds()) {
			if sinceBoot.Milliseconds()-at < returnWindow.Milliseconds() {
				mark.Crashes = append(mark.Crashes, at)
			}
		}
	}
	save(mark)
	return &lastRun{mark: mark, save: save}, crash{crashed: old.Alive, often: len(mark.Crashes) > maxReturns, bypass: old.Bypass}
}

// stopped: the service was told to stop (by a person, an update or a shutdown). It is written at once, not at the end of
// the run: a service that is killed because it stops too slowly was stopped all the same.
func (l *lastRun) stopped() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.mark.Alive {
		l.mark = runMark{Bypass: l.mark.Bypass}
		l.save(l.mark)
	}
}

// up notes what came up, or is about to at the start of the service.
func (l *lastRun) up(bypass bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.mark.Bypass != bypass {
		l.mark.Bypass = bypass
		l.save(l.mark)
	}
}

// stoppedWith writes the mark when ctx, which a stop of the service cancels, ends. The returned function is for the end of
// the run: the process must not be gone before the mark is written. A run that ended by an error of its own keeps the mark,
// as a crash does: ctx is cancelled after it too.
func (l *lastRun) stoppedWith(ctx context.Context) func() {
	noteStopped = l.stopped
	late := context.AfterFunc(ctx, l.stopped)
	return func() {
		if !late() {
			l.stopped()
		}
	}
}

// noteStopped is for a stop that comes when the run has ended already, in the pause before the end of the service.
var noteStopped = func() {}

// whatConnectsAtStart is what the service does when it starts: "resume" (as for a tunnel that died: held as the kill switch
// says, with the attempts going on), "connect" or nothing. After a crash the VPN that was up comes back whatever the settings
// say, and one the person switched off does not, not even by Auto-connect. After any other end the settings decide. forget:
// last_up is no longer true, as the VPN stays off or has no server to come back to, and must not bring it back later.
func whatConnectsAtStart(configured settings.Settings, last crash, profiles func() ([]profile.Profile, error)) (begin string, forget bool) {
	gone := configured.Mode != "bypass" && configured.LastServer != "" && savedServerGone(configured, profiles)
	// a hold is not subject to the limit: without it the network would be open against the kill switch
	held, back := shouldResumeAtStart(configured), last.crashed && returns(configured, last)
	switch {
	case !gone && (held || back && configured.LastUp):
		return "resume", false
	case last.crashed && !back:
		return "", configured.LastUp
	case shouldConnectAtStart(configured) || endedBySubscription(configured, profiles):
		return "connect", held || back && configured.LastUp
	default:
		return "", configured.LastUp
	}
}

type pauser interface {
	PauseAtStart(ctx context.Context, target engine.Target, on, connect bool) bool
}

// goOnWithPause: a pause comes before what would connect now, and its end connects whatever autoconnect and restore say, as
// the person was promised. After too many crashes in a row an end that has passed does not.
func goOnWithPause(ctx context.Context, manager pauser, configured settings.Settings, last crash) bool {
	return manager.PauseAtStart(ctx, startTarget(configured), configured.LastOn, !last.often)
}

func startTarget(configured settings.Settings) engine.Target {
	return engine.Target{Server: configured.LastServer, Protocol: "auto", Sub: configured.LastSub}
}

type starter interface {
	Resume(context.Context, engine.Target) (session.Status, error)
	ConnectAtStart(context.Context, engine.Target) (session.Status, error)
}

// beginAtStart does it. A crash before anything is up must find what was begun here: that the VPN is on (last_on, as after
// a person's connect; Auto-connect may follow a disconnect of yesterday), and whether it is the bypass.
func beginAtStart(ctx context.Context, manager starter, begin string, forget bool, store *settings.Store, run *lastRun) {
	if forget {
		store.SetLastUp(false)
	}
	configured := store.Get()
	target := startTarget(configured)
	if begin != "" {
		run.up(configured.Mode == "bypass")
	}
	switch begin {
	case "resume":
		_, _ = manager.Resume(ctx, target)
	case "connect":
		_, _ = store.Set(map[string]json.RawMessage{"last_on": json.RawMessage("true")})
		_, _ = manager.ConnectAtStart(ctx, target)
	}
}

// returns says whether anything may connect after a crash at all.
func returns(configured settings.Settings, last crash) bool {
	switch bypass := configured.Mode == "bypass"; {
	case last.often, !configured.LastOn && !configured.LastUp: // a loop; switched off by the person
		return false
	case configured.LastUp && bypass && !last.bypass: // the VPN was on, and the change to the bypass had not come through
		return false
	default:
		return bypass || configured.LastServer != ""
	}
}
