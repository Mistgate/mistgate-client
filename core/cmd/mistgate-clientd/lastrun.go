package main

import (
	"context"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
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

// up notes what came up.
func (l *lastRun) up(bypass bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.mark.Bypass != bypass {
		l.mark.Bypass = bypass
		l.save(l.mark)
	}
}

// stoppedWith writes the mark when ctx, which a stop of the service cancels, ends. The returned function is for the end of
// the run: the process must not be gone before the mark is written.
func (l *lastRun) stoppedWith(ctx context.Context) func() {
	context.AfterFunc(ctx, l.stopped)
	return func() {
		if ctx.Err() != nil {
			l.stopped()
		}
	}
}

// whatConnectsAtStart is what the service does when it starts: "resume" (the network is held at once), "connect" or
// nothing. After a crash the VPN that was up comes back whatever the settings say, and one the person switched off does
// not, not even by Auto-connect. After any other end the settings decide. forget: last_up is no longer true, as the VPN
// stays off or has nothing to hold the network for, and must not bring it back at a later start.
func whatConnectsAtStart(configured settings.Settings, last crash, profiles func() ([]profile.Profile, error)) (begin string, forget bool) {
	gone := configured.Mode != "bypass" && configured.LastServer != "" && savedServerGone(configured, profiles)
	// a hold is not subject to the limit: without it the network would be open against the kill switch
	held := shouldResumeAtStart(configured)
	if held && !gone {
		return "resume", false
	}
	if last.crashed && !returns(configured, last, gone) {
		return "", configured.LastUp
	}
	if last.crashed && configured.LastUp && !gone || shouldConnectAtStart(configured) || endedBySubscription(configured, profiles) {
		return "connect", held
	}
	return "", configured.LastUp
}

// returns says whether anything may connect after a crash at all.
func returns(configured settings.Settings, last crash, gone bool) bool {
	switch bypass := configured.Mode == "bypass"; {
	case last.often, !configured.LastOn && !configured.LastUp: // a loop; switched off by the person
		return false
	case configured.LastUp && bypass != last.bypass: // the mode was changed and not connected yet: this one was not on
		return false
	default:
		return bypass || configured.LastServer != ""
	}
}
