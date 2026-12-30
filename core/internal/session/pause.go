package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/aside"
	"github.com/mistgate/mistgate-client/core/internal/engine"
)

// A pause is a VPN that is on and stands still until a time: the person wants it (last_on), the network is open, and the VPN
// comes back by itself. What is promised is in a file, so that it outlives the service and a reboot. The file goes when the
// VPN is up again or a person connects or disconnects, not when the time is over: a service that dies in between still
// owes the VPN. docs/ipc.md, "Pause".

const (
	pauseFile = "pause.json"
	pauseMost = 26 * time.Hour // until tomorrow is at most 25 hours, and one more in the night the clocks go back
	pauseTick = 30 * time.Second
	// pauseSlack: a clock set back by this much is an ordinary correction.
	pauseSlack = time.Minute
	// pauseFailed: a VPN that is not up so long after a pause has failed to come back. Attempts go on; the network of a PC that
	// has just woken up needs a few of them.
	pauseFailed = 30 * time.Second
	// pauseAsleep: the session looks every second (its traffic ticker), so a longer gap is a sleep of the PC.
	pauseAsleep = 10 * time.Second
)

// Pauses is where the pause is kept and how its time is told. Now and Boot are for one moment each: Boot is how long the
// system has been up, sleep included, and nobody can set it. Zone is the system's time zone now: Go reads it only once.
type Pauses struct {
	Dir  string // "" keeps it in memory
	Now  func() time.Time
	Boot func() time.Duration
	Zone func() *time.Location
}

var processStart = time.Now()

func (p Pauses) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p Pauses) boot() time.Duration {
	if p.Boot != nil {
		return p.Boot()
	}
	return time.Since(processStart)
}

// pauseMark is a pause as the file has it.
type pauseMark struct {
	Start  int64 `json:"start"`   // unix
	Until  int64 `json:"until"`   // unix
	BootMS int64 `json:"boot_ms"` // Boot at Start
	// Confirmed: the person has agreed to an open network though the kill switch is "always".
	Confirmed bool `json:"confirmed,omitempty"`
	// Ended: the time is over, whatever the clock says later, and the VPN is still owed.
	Ended bool `json:"ended,omitempty"`
	// Up is the id of the path that was up before: the VPN that is back on it has not moved.
	Up string `json:"up,omitempty"`
}

// PauseStatus is Status.Pause: while the VPN is paused, and after it until the VPN is up again.
type PauseStatus struct {
	State     string `json:"state"`            // on, ended
	UntilUnix int64  `json:"until_unix"`       // when it ends, or ended
	Failed    bool   `json:"failed,omitempty"` // ended: the VPN has not come up
	Open      bool   `json:"open"`             // the network is open, without a VPN
}

// pausing is the actor's side of it.
type pausing struct {
	state   string // "", on, ended
	mark    pauseMark
	seen    time.Duration // ended: Boot at the last look, and how long the PC has been awake since the end, or since it woke up
	awake   time.Duration
	failed  bool
	unsaved bool // the file is older than mark: syncPause writes it
	// undropped: there is no pause, but its file could not be removed: tried again (syncPause), or the next start would take it up.
	undropped bool
	tick      <-chan time.Time
}

type pauseRequest struct {
	length    string
	confirmed bool
	reply     chan connectReply
}
type pauseEndRequest struct{ reply chan connectReply }
type pauseStartRequest struct {
	target engine.Target
	mark   pauseMark
	reply  chan connectReply
}

// Pause takes the VPN down for "15m", "1h" or "tomorrow", and brings it back then. confirmed is the person's yes to an open
// network where the kill switch is "always". Another Pause during one begins its time anew.
func (m *Manager) Pause(ctx context.Context, length string, confirmed bool) (Status, error) {
	reply := make(chan connectReply, 1)
	return m.askLogin(ctx, pauseRequest{length, confirmed, reply}, reply)
}

// EndPause connects now, to what was on before. Without a pause nothing happens.
func (m *Manager) EndPause(ctx context.Context) (Status, error) {
	reply := make(chan connectReply, 1)
	return m.askLogin(ctx, pauseEndRequest{reply}, reply)
}

// PauseAtStart goes on with the pause that an earlier run of the service has left, and connects to target when it is over;
// false: there is none. on says whether the person has the VPN on (last_on): otherwise a file that is there is a leftover.
// connect: the service may connect by itself now (it is not in a loop of crashes).
func (m *Manager) PauseAtStart(ctx context.Context, target engine.Target, on, connect bool) bool {
	mark, ok := m.pauses.load()
	if !ok {
		return false
	}
	if !on {
		m.pauses.drop()
		return false
	}
	if _, over := m.leftAtStart(mark); over && !connect {
		return false
	}
	reply := make(chan connectReply, 1)
	_, err := m.askLogin(ctx, pauseStartRequest{target, mark, reply}, reply)
	return err == nil
}

func (p Pauses) path() string { return filepath.Join(p.Dir, pauseFile) }

func (p Pauses) load() (mark pauseMark, ok bool) {
	if p.Dir == "" {
		return mark, false
	}
	data, err := aside.Read(p.path())
	if errors.Is(err, os.ErrNotExist) || err == nil && string(data) == pauseNone {
		return mark, false
	}
	if err != nil || json.Unmarshal(data, &mark) != nil || mark.length() > pauseMost {
		slog.Warn("the pause that was kept could not be read")
		return pauseMark{Until: p.now().Unix(), Ended: true}, true // there was one: the VPN comes back now rather than never
	}
	return mark, true
}

func (p Pauses) save(mark pauseMark, replace func(from, to string) error) error {
	if p.Dir == "" {
		return nil
	}
	data, err := json.Marshal(mark)
	if err != nil {
		return err
	}
	return writeWhole(p.path(), data, replace)
}

// pauseNone in the file is no pause either: for one that cannot be removed. An empty file is one that cannot be read.
const pauseNone = "null"

// drop says whether no pause is left for the next start.
func (p Pauses) drop() bool {
	if p.Dir == "" {
		return true
	}
	err := os.Remove(p.path())
	return err == nil || errors.Is(err, os.ErrNotExist) || os.WriteFile(p.path(), []byte(pauseNone), 0600) == nil
}

func (k pauseMark) length() time.Duration { return time.Duration(k.Until-k.Start) * time.Second }

// left is how long the pause goes on. It is over at its end by the clock, or once its whole length has passed since it
// began by the time the system has been up, whichever is first: so a clock that was set back does not make it longer. After a
// reboot that second count says nothing, so a service that starts counts what is left anew; then (atStart) a clock before the
// beginning ends it, and else what is left is never more than its length.
func (p Pauses) left(mark pauseMark, atStart bool) (left time.Duration, over bool) {
	now := p.now()
	left = min(time.Unix(mark.Until, 0).Sub(now), mark.length())
	passed := p.boot() - time.Duration(mark.BootMS)*time.Millisecond // below zero after a reboot, and says nothing then
	left = min(left, mark.length()-passed)
	return left, mark.Ended || left <= 0 || atStart && now.Before(time.Unix(mark.Start, 0).Add(-pauseSlack))
}

// anew is the rest of a pause, counted from now by both clocks.
func (p Pauses) anew(mark pauseMark, left time.Duration) pauseMark {
	now := p.now()
	mark.Start, mark.Until, mark.BootMS = now.Unix(), now.Add(left).Unix(), p.boot().Milliseconds()
	return mark
}

// tomorrow is the next 6:00, or the one after it when that is an hour away or less.
func tomorrow(now time.Time) time.Time {
	at := time.Date(now.Year(), now.Month(), now.Day(), 6, 0, 0, 0, now.Location())
	for !at.After(now.Add(time.Hour)) {
		at = time.Date(at.Year(), at.Month(), at.Day()+1, 6, 0, 0, 0, at.Location())
	}
	return at
}

func (m *Manager) pause(state *actorState, length string, confirmed bool) error {
	configured := m.currentSettings()
	switch state.status.State {
	case "connected", "connecting", "reconnecting", "paused":
	default:
		return &CodeError{Code: "not_on"}
	}
	if m.engine == nil || configured.Mode == "bypass" || state.status.Route == "bypass" {
		return &CodeError{Code: "not_on"}
	}
	always := configured.KillSwitchNow() == "always"
	if always && !confirmed {
		return &CodeError{Code: "needs_confirm"}
	}
	now := m.pauses.now()
	mark := pauseMark{Start: now.Unix(), BootMS: m.pauses.boot().Milliseconds(), Confirmed: always, Up: state.up.ID}
	if mark.Up == "" {
		mark.Up = state.pausing.mark.Up // a pause after a pause, with no VPN in between
	}
	switch length {
	case "15m":
		mark.Until = mark.Start + 15*60
	case "1h":
		mark.Until = mark.Start + 60*60
	case "tomorrow":
		if m.pauses.Zone != nil {
			now = now.In(m.pauses.Zone())
		}
		mark.Until = tomorrow(now).Unix()
	default:
		return &CodeError{Code: "bad_params"}
	}
	// first the promise, then the VPN: a service that dies in between comes back to a pause, not to a VPN that is off
	if err := m.pauses.save(mark, aside.Replace); err != nil { // the person is told, so it is worth a wait
		return &CodeError{Code: "pause_not_saved"}
	}
	target := state.target
	target.Server = state.userServer // not where "next" had moved the session
	m.standStill(state, target, mark)
	return nil
}

// standStill opens the network and waits.
func (m *Manager) standStill(state *actorState, target engine.Target, mark pauseMark) {
	if state.runCancel != nil {
		state.runCancel()
		state.runCancel = nil
	}
	if state.probeCancel != nil {
		state.probeCancel()
		state.probeCancel = nil
	}
	state.login.dropLogin()
	m.endLive(state)
	state.generation++ // a late result of what ran changes nothing
	state.nextReason, state.prefer, state.returned = "", "", false
	state.left, state.up, state.person = leftPath{}, MovePath{}, false
	resetProbeStreak(state)
	state.probePending = false
	state.retryIndex = 0
	state.noFailures()
	state.holdReconnect, state.bootConnect, state.unclosed = false, false, false
	state.endedBy, state.renewed = "", false
	target.Hold = false
	state.target, state.userServer = target, target.Server
	m.engine.Stop()
	state.status = Status{State: "paused", SinceUnix: time.Now().Unix(), Server: target.Server, Protocol: target.Protocol}
	state.pausing = pausing{state: "on", mark: mark}
	m.setPauseTick(state)
	m.notePause(state)
	m.hub.Publish("status", state.status)
	slog.Info("the VPN is paused")
}

func (m *Manager) setPauseTick(state *actorState) {
	left, _ := m.pauses.left(state.pausing.mark, false)
	state.pausing.tick = time.After(max(0, min(left, pauseTick))) // a timer may not count the sleep of the PC
}

// checkPause ends a pause whose time has come. It runs on every tick, when the PC wakes up and when the settings change.
func (m *Manager) checkPause(state *actorState) {
	p := &state.pausing
	if p.state != "on" {
		return
	}
	left, over := m.pauses.left(p.mark, false)
	if m.currentSettings().KillSwitchNow() == "always" && !p.mark.Confirmed {
		over = true // the person has just asked for a network that is closed without the VPN
	}
	if over {
		m.pauseOver(state)
		return
	}
	if time.Unix(p.mark.Until, 0).Sub(m.pauses.now()) > left+pauseSlack {
		// the clock was set back: the same rest by the clock as it is now, for the window and for a reboot
		p.mark, p.unsaved = m.pauses.anew(p.mark, left), true
	}
	m.setPauseTick(state)
}

// pauseOver connects as the service does at its own start: with the network as open as before a first connect ("always"
// closes it), and attempts that go on.
func (m *Manager) pauseOver(state *actorState) {
	slog.Info("the pause is over, connecting")
	if now := m.pauses.now().Unix(); state.pausing.mark.Until > now {
		state.pausing.mark.Until = now
	}
	state.pausing.state, state.pausing.tick, state.pausing.seen = "ended", nil, m.pauses.boot()
	state.pausing.mark.Ended = true
	state.pausing.unsaved = m.pauses.save(state.pausing.mark, os.Rename) != nil // the older one may go on after a crash
	_, _ = m.connect(state, state.target, true)
}

// dropPause: the promise is kept, or the person has decided anew.
// A file that this run has not taken up (after a loop of crashes) goes too.
func (m *Manager) dropPause(state *actorState) {
	told := state.status.Pause != nil
	state.pausing, state.status.Pause = pausing{}, nil
	if told && state.status.State == "sign_in" { // the network may refuse to close, and then no other status follows
		m.hub.Publish("status", state.status)
	}
	state.pausing.undropped = !m.pauses.drop()
}

// leftAtStart: a pause that was not confirmed is over too when the kill switch is "always" by now.
func (m *Manager) leftAtStart(mark pauseMark) (left time.Duration, over bool) {
	left, over = m.pauses.left(mark, true)
	return left, over || m.currentSettings().KillSwitchNow() == "always" && !mark.Confirmed
}

func (m *Manager) pauseAtStart(state *actorState, target engine.Target, mark pauseMark) error {
	if m.engine == nil || state.status.State != "off" && (state.status.State != "blocked" || state.status.Error != "kill_switch") {
		return &CodeError{Code: "not_on"}
	}
	if target.Server == "" {
		target.Server = "auto"
	}
	if target.Protocol == "" {
		target.Protocol = "auto"
	}
	left, over := m.leftAtStart(mark)
	if over {
		state.target = target
		state.pausing = pausing{mark: mark}
		m.pauseOver(state)
		return nil
	}
	mark = m.pauses.anew(mark, left)
	m.standStill(state, target, mark)
	state.pausing.unsaved = m.pauses.save(mark, os.Rename) != nil
	return nil
}

// syncPause keeps Status.Pause true after every command, as syncLogin does with its own.
func (m *Manager) syncPause(state *actorState) {
	if state.pausing.unsaved { // tried again after every command, so none of them waits for the file
		state.pausing.unsaved = m.pauses.save(state.pausing.mark, os.Rename) != nil
	}
	if state.pausing.undropped {
		state.pausing.undropped = !m.pauses.drop()
	}
	if m.notePause(state) {
		m.hub.Publish("status", state.status)
	}
}

// notePause sets it and says whether it is another one now. A status that is about to go out has it noted first.
func (m *Manager) notePause(state *actorState) bool {
	p := &state.pausing
	var now *PauseStatus
	if p.state != "" {
		if p.state == "ended" {
			at := m.pauses.boot()
			if gap := at - p.seen; gap < pauseAsleep {
				p.awake += gap
			} else {
				p.awake = 0 // the network of a PC that has just woken up may not be there yet
			}
			p.seen = at
			p.failed = p.failed || state.status.State == "error" || state.status.State == "blocked" || p.awake >= pauseFailed
		}
		now = &PauseStatus{State: p.state, UntilUnix: p.mark.Until, Failed: p.failed}
		switch state.status.State {
		case "paused", "sign_in":
			now.Open = true
		case "connecting", "reconnecting", "error":
			now.Open = state.unclosed || m.currentSettings().KillSwitchNow() != "always" && !state.holdReconnect
		}
	}
	was := state.status.Pause
	if now == nil && was == nil || now != nil && was != nil && *now == *was {
		return false
	}
	state.status.Pause = now
	return true
}
