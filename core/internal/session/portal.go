package session

import (
	"context"
	"log/slog"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/diag"
)

// Portal is what the session needs to help with a network that wants a sign-in on its page first. While the network is
// held, Windows' own look for such a page gets no answer, so the service looks itself (docs/ipc.md, "A network that asks
// to sign in").
type Portal struct {
	// Ask looks beside the VPN; it may take seconds. The duration is how far the clock of the PC is ahead of the time in the
	// answer, 0 when it is right; false: the answer did not tell the time. NetworkKey names the network, "" when there is none. Both run in
	// goroutines of their own, not in the actor.
	Ask        func(ctx context.Context) (diag.Login, time.Duration, bool)
	NetworkKey func() string
}

// PortalStatus is Status.Portal: there while the window has something to say about a sign-in. A new value for every
// change: the events that went out keep theirs.
type PortalStatus struct {
	State     string `json:"state"`                // found, open, closed (again, not signed in), passed (signed in, connecting)
	Held      bool   `json:"held"`                 // the kill switch keeps the network closed: the page needs portal.open
	FoundUnix int64  `json:"found_unix"`           // the same for as long as it is the same network
	UntilUnix int64  `json:"until_unix,omitempty"` // open: when it closes by itself
}

const (
	loginFound  = "found"
	loginOpen   = "open"
	loginClosed = "closed"
	loginPassed = "passed"
)

type loginTiming struct {
	open      time.Duration // how long the network stays open for the sign-in
	tick      time.Duration // how often it is looked at meanwhile
	asleep    time.Duration // a tick this late means the PC slept
	again     time.Duration // the least time between two looks after failed attempts
	afterDone time.Duration // the same in a network that has let a look through
}

var defaultLoginTiming = loginTiming{open: 5 * time.Minute, tick: 2 * time.Second, asleep: 10 * time.Second, again: 30 * time.Second, afterDone: 5 * time.Minute}

// login is the actor's side of it.
type login struct {
	phase string // "" or one of the four above
	found int64
	key   string // the network it was found in
	// asked: a look runs; its answer counts only with this number (seq moves on when the session does).
	seq    uint64
	asked  bool
	keyed  bool      // the key of the network is being read, to see whether it is still the same one
	looked time.Time // the last look after a failed attempt
	next   time.Time // no such look before this
	// The clock of the PC is wrong by off; 0: nothing is known against it. clock is what it showed then, less the time since
	// the system started: only setting the clock changes that.
	off   time.Duration
	clock time.Duration
	// While open:
	until          time.Time // with the monotonic clock; the wall clock is compared on its own, for a PC that slept
	last           time.Time
	ticker         *time.Ticker
	state, code    string // what the session was before
	kill           string // the kill switch as it was at the last look at the settings
	closing        bool   // the network must be closed and could not be yet; then:
	closingConnect bool   // connect
	closingStop    bool   // disconnect
}

type loginAnswer struct {
	seq    uint64
	answer diag.Login
	off    time.Duration
	known  bool          // off was told
	clock  time.Duration // clockNow as it was
	key    string        // of the network it began in
	same   bool          // that was still the network at the end
}
type loginKey struct {
	seq uint64
	key string
}
type loginOpenRequest struct {
	key   string // the network the person's press is for
	reply chan connectReply
}
type loginCloseRequest struct {
	signedIn bool
	reply    chan connectReply
}

func (m *Manager) loginTime() loginTiming {
	if m.loginTimes != nil {
		return *m.loginTimes
	}
	return defaultLoginTiming
}

// OpenLogin lets everything out beside the VPN for some minutes, so that a browser can show the network's page. Only a
// person's press leads here, and nothing else opens the network for a sign-in.
func (m *Manager) OpenLogin(ctx context.Context) (Status, error) {
	if m.Portal == nil {
		return Status{}, &CodeError{Code: "no_portal"}
	}
	reply := make(chan connectReply, 1)
	return m.askLogin(ctx, loginOpenRequest{m.Portal.NetworkKey(), reply}, reply)
}

// CloseLogin closes it again; signedIn: the person says the sign-in is done, so a connect follows. Nothing happens when
// the network is not open for a sign-in.
func (m *Manager) CloseLogin(ctx context.Context, signedIn bool) (Status, error) {
	reply := make(chan connectReply, 1)
	return m.askLogin(ctx, loginCloseRequest{signedIn, reply}, reply)
}

func (m *Manager) askLogin(ctx context.Context, command any, reply chan connectReply) (Status, error) {
	if err := m.send(ctx, command); err != nil {
		return Status{}, err
	}
	select {
	case answer := <-reply:
		return answer.status, answer.err
	case <-ctx.Done():
		return Status{}, ctx.Err()
	case <-m.done:
		return Status{}, context.Canceled
	}
}

// loginCode: the failures behind which a page to sign in on may stand.
func loginCode(code string) bool {
	switch code {
	case "no_server_answers", "server_not_found", "verify_failed", "cert_rejected":
		return true
	}
	return false
}

// lookForLogin is called when an attempt has failed for good (the next one waits, or none comes).
func (m *Manager) lookForLogin(state *actorState, code string) {
	l := &state.login
	if m.Portal == nil || l.phase == loginOpen {
		return
	}
	if !loginCode(code) { // no network, a refused key, no subscription: that is what there is to say now
		l.seq++ // a look still under way must not bring the card back over it
		l.asked, l.keyed = false, false
		m.forgetLogin(state)
		return
	}
	if m.currentSettings().Mode == "bypass" || l.asked {
		return
	}
	if l.phase != loginPassed && time.Now().Before(l.next) {
		return
	}
	l.looked = time.Now()
	l.next = l.looked.Add(m.loginTime().again)
	m.ask(state)
}

func (m *Manager) ask(state *actorState) {
	state.login.asked = true
	seq, portal := state.login.seq, m.Portal
	go func() {
		before := portal.NetworkKey()
		answer := loginAnswer{seq: seq, answer: diag.LoginUnknown, key: before}
		if before != "" {
			was := m.clockNow()
			answer.answer, answer.off, answer.known = portal.Ask(context.Background())
			answer.clock = m.clockNow() // the person may set the clock before the answer is taken in
			if (answer.clock - was).Abs() > clockSetBy {
				answer.known = false // or during the look: by which of the two it was measured is not known
			}
			answer.same = portal.NetworkKey() == before
		}
		select {
		case m.commands <- answer:
		case <-m.done:
		}
	}()
}

// forgetLogin drops a finding that is over, and with it the names its network gave out.
func (m *Manager) forgetLogin(state *actorState) {
	if l := &state.login; l.phase != "" {
		l.phase, l.key = "", ""
		m.forgetNames()
	}
}

// checkNetwork reads the key of the network, without a look: what was found, and what the person allowed, was for one
// network. It takes no time to speak of, but it asks Windows, so not in the actor.
func (m *Manager) checkNetwork(state *actorState) {
	l := &state.login
	if m.Portal == nil || l.phase == "" || l.keyed {
		return
	}
	l.keyed = true
	seq, portal := l.seq, m.Portal
	go func() {
		select {
		case m.commands <- loginKey{seq, portal.NetworkKey()}:
		case <-m.done:
		}
	}()
}

func (m *Manager) networkChecked(state *actorState, k loginKey) {
	l := &state.login
	l.keyed = false
	if k.seq != l.seq || l.phase == "" || k.key == l.key {
		return
	}
	if l.phase == loginOpen {
		if l.closing {
			return // the tick goes on with it
		}
		if m.closeLogin(state, false); l.phase == loginOpen {
			return
		}
	}
	m.forgetLogin(state)
}

// loginAnswered takes in what a look brought.
func (m *Manager) loginAnswered(state *actorState, a loginAnswer) {
	l := &state.login
	if a.seq != l.seq {
		return
	}
	l.asked = false
	if l.phase == loginOpen {
		switch {
		case l.closing: // the tick goes on with it
		case a.key != "" && a.same && a.key == l.key:
			if a.answer == diag.LoginDone {
				m.closeLogin(state, true)
			}
		default: // another network, or none: what the person allowed was for that one
			if m.closeLogin(state, false); l.phase != loginOpen {
				m.forgetLogin(state)
			}
		}
		return
	}
	if !a.same { // it was asked of a network that is gone
		l.next = l.looked.Add(m.loginTime().again)
		if l.phase == loginPassed || a.key != l.key { // the one look after a sign-in is spent
			m.forgetLogin(state)
		}
		return
	}
	switch a.answer {
	case diag.LoginAsked:
		if l.key != a.key || l.phase == "" {
			l.found, l.key = time.Now().Unix(), a.key
			l.phase = loginFound
			slog.Info("the network asks to sign in on its page")
		} else if l.phase == loginPassed {
			l.phase = loginClosed // the sign-in was not finished after all
		}
		m.forgetNames() // the names it gave out for our servers may be its own address
	case diag.LoginDone:
		m.forgetLogin(state)
		l.next = time.Now().Add(m.loginTime().afterDone)
		if a.known {
			if l.off, l.clock = a.off, a.clock; l.off != 0 {
				slog.Info("the clock of the PC is wrong", "off_s", int64(l.off/time.Second))
			}
		}
	default:
		if l.key != a.key || l.phase == loginPassed {
			m.forgetLogin(state)
		}
	}
}

// openLogin opens the network. The attempts stop meanwhile.
func (m *Manager) openLogin(state *actorState, key string) error {
	l := &state.login
	if l.phase == loginOpen {
		return nil // the time is not made longer
	}
	if (l.phase != loginFound && l.phase != loginClosed) || !m.loginShown(state) || !m.loginHeld(state) || m.engine == nil {
		return &CodeError{Code: "no_portal"}
	}
	if key != l.key { // the page was found in another network
		m.forgetLogin(state)
		return &CodeError{Code: "no_portal"}
	}
	if state.runCancel != nil {
		state.runCancel()
		state.runCancel = nil
	}
	state.generation++ // a late result of that attempt changes nothing
	l.seq++
	l.asked, l.keyed, l.closing, l.closingConnect, l.closingStop = false, false, false, false, false
	l.phase, l.state, l.code = loginOpen, state.status.State, state.status.Error
	l.kill = m.currentSettings().KillSwitchNow()
	times := m.loginTime()
	l.last = time.Now()
	l.until = l.last.Add(times.open)
	l.ticker = time.NewTicker(times.tick)
	m.engine.Stop()
	state.status.State, state.status.Error, state.status.Step = "sign_in", "", ""
	state.status.SinceUnix = l.last.Unix()
	slog.Info("the network is open for the sign-in")
	return nil
}

// loginTick is nil unless the network is open for a sign-in.
func (l *login) loginTick() <-chan time.Time {
	if l.ticker == nil {
		return nil
	}
	return l.ticker.C
}

func (m *Manager) loginTicked(state *actorState) {
	l, now := &state.login, time.Now() // not the ticker's own time, which may have waited in its channel
	late := now.Round(0).Sub(l.last.Round(0)) >= m.loginTime().asleep || now.Round(0).Before(l.last.Round(0))
	l.last = now
	switch {
	case l.closing && l.closingStop:
		m.stopLogin(state)
	case l.closing:
		m.closeLogin(state, l.closingConnect)
	case late || !now.Before(l.until) || !now.Round(0).Before(l.until.Round(0)):
		m.closeLogin(state, false)
	default:
		m.checkNetwork(state) // a look may take longer than a tick
		if !l.asked {
			m.ask(state)
		}
	}
}

// stopLogin is a disconnect while the network is open: with "always" it ends closed, so not before it is. The
// session does not come back meanwhile. false: not yet.
func (m *Manager) stopLogin(state *actorState) bool {
	shut := false
	if l := &state.login; l.phase == loginOpen && m.currentSettings().KillSwitchNow() == "always" {
		if shut = m.shutLogin(state, false); !shut {
			l.closingStop = true
			return false
		}
	}
	m.stop(state, shut)
	return true
}

// shutLogin closes the network that was open for a sign-in and says whether it is closed. Until it is, the status stays
// "sign_in" and the tick tries again: nothing may say "closed" before.
func (m *Manager) shutLogin(state *actorState, connect bool) bool {
	l := &state.login
	if !m.loginToShut(state) {
		state.holdReconnect = false // held for a change of the DNS or the MTU before; the person has opened it since
	} else if !m.engine.Hold() {
		l.closing, l.closingConnect, l.closingStop = true, connect, false
		if state.status.Error != "cannot_close" {
			state.status.Error = "cannot_close"
			slog.Warn("the network could not be closed after the sign-in, trying again")
			m.hub.Publish("status", state.status)
		}
		return false
	}
	l.end()
	m.forgetNames()
	m.checkNetwork(state) // it may have become another one while the firewall refused
	return true
}

// loginToShut: the network that is open for a sign-in is to be closed at the end. The kill switch may have been "off" all
// the time, with the network held for a change of the DNS or the MTU.
func (m *Manager) loginToShut(state *actorState) bool {
	configured := m.currentSettings()
	return configured.KillSwitchNow() != "off" || state.login.kill == "off" && configured.Mode != "bypass"
}

func (l *login) end() {
	if l.ticker != nil {
		l.ticker.Stop()
		l.ticker = nil
	}
	l.seq++
	l.asked, l.keyed, l.closing, l.closingConnect, l.closingStop = false, false, false, false, false
}

// closeLogin closes the network. Then the session goes on as it was before; with connect it goes to work at once, by the
// person's own choice of a server.
func (m *Manager) closeLogin(state *actorState, connect bool) {
	l := &state.login
	if l.phase != loginOpen || !m.shutLogin(state, connect) {
		return
	}
	state.status.Error, state.status.SinceUnix = "", time.Now().Unix()
	l.phase = loginClosed
	if connect {
		l.phase = loginPassed
		slog.Info("the network is closed again, connecting")
	} else {
		slog.Info("the network is closed again, no sign-in")
		l.looked = time.Now()
		l.next = l.looked.Add(m.loginTime().again) // the looks of the open network were the last for a while
		if l.state == "blocked" {
			state.status.State, state.status.Error = l.state, l.code
			return
		}
	}
	state.status.State = "reconnecting"
	target := state.target
	if connect {
		target.Server = state.userServer
		m.setChoice(state, target)
		state.target, state.status.Server, state.status.ServerID = target, target.Server, ""
	}
	state.bootConnect = false
	state.connectAttempts, state.connectStarted = 0, time.Now()
	state.retryIndex = 0
	state.noFailures()
	target.Hold = m.retryHold(state, m.currentSettings())
	m.startAttempt(state, target)
}

// leaveLogin is for a person who connects while the network is open: closed first, then the connect goes on as one that
// brings the session back. false: it could not be closed, and the tick goes on trying.
func (m *Manager) leaveLogin(state *actorState) bool {
	if state.login.phase != loginOpen {
		return true
	}
	if !m.shutLogin(state, true) {
		return false
	}
	state.login.phase = loginPassed
	state.status.State, state.status.Error = "reconnecting", ""
	return true
}

// loginSettings is for a change of the settings while the network is open.
func (m *Manager) loginSettings(state *actorState) {
	if state.login.phase != loginOpen {
		return
	}
	configured := m.currentSettings()
	if l := state.login; l.closingStop {
		return // the tick goes on with it, by the setting as it is then
	}
	if configured.KillSwitchNow() == "off" && state.login.kill == "off" && configured.Mode != "bypass" {
		return
	}
	if configured.KillSwitchNow() == "off" {
		m.closeLogin(state, false) // the count ends; the network is as the setting has it
		state.login.phase = loginFound
	} else if configured.KillSwitchNow() == "always" && state.login.kill != "always" {
		m.closeLogin(state, false)
	}
	state.login.kill = configured.KillSwitchNow()
}

// dropLogin forgets all of it: the person has disconnected, or the VPN is up.
func (l *login) dropLogin() {
	l.end()
	l.phase, l.key, l.found = "", "", 0 // not the clock: it is as wrong as before
}

// loginMoved: the network has changed, maybe to one that has let no look through yet.
func (m *Manager) loginMoved(state *actorState) {
	if l := &state.login; !l.looked.IsZero() {
		l.next = l.looked.Add(m.loginTime().again)
	}
	m.checkNetwork(state)
}

func (m *Manager) loginShown(state *actorState) bool {
	switch state.status.State {
	case "reconnecting", "blocked", "error", "sign_in":
		return true
	}
	return false
}

func (m *Manager) loginHeld(state *actorState) bool {
	if state.unclosed { // it was to be, and the firewall refused: a browser gets to the page as things are
		return false
	}
	return state.status.State == "blocked" || state.status.State == "reconnecting" && m.retryHold(state, m.currentSettings())
}

// syncLogin keeps Status.Portal true after every command, so that nothing else has to think of it.
func (m *Manager) syncLogin(state *actorState) {
	m.syncClosed(state)
	l := &state.login
	m.syncClock(state)
	if state.status.State == "connected" && l.phase != "" {
		l.dropLogin()
	}
	var now *PortalStatus
	if l.phase != "" && m.loginShown(state) {
		now = &PortalStatus{State: l.phase, FoundUnix: l.found, Held: m.loginHeld(state)}
		if l.phase == loginOpen {
			now.UntilUnix = l.until.Unix()
		}
	}
	was := state.status.Portal
	if now == nil && was == nil || now != nil && was != nil && *now == *was {
		return
	}
	state.status.Portal = now
	m.hub.Publish("status", state.status)
}

const (
	clockEnough = time.Hour   // as the look has it
	clockSetBy  = time.Minute // less than this is the clock's own drift, not a hand
)

// clockNow is the clock of the PC less the time since the system started, which a sleep moves too.
func (m *Manager) clockNow() time.Duration {
	return time.Duration(m.pauses.now().UnixMilli())*time.Millisecond - m.pauses.boot()
}

// syncClock keeps Status.ClockOff true after every command.
func (m *Manager) syncClock(state *actorState) {
	if m.noteClock(state) {
		m.hub.Publish("status", state.status)
	}
}

// noteClock sets it and says whether it is another one now. A failure has it noted before it is told: the same failure told
// once more without the clock is the sign that the clock was set. The window says it in place of the reason of a failure, so it
// is there only with one that a wrong clock can bring; it is remembered through the others. The loop turns at least with every
// report of the traffic, so a clock that is set is seen in a second.
func (m *Manager) noteClock(state *actorState) bool {
	l := &state.login
	if l.off != 0 && state.status.State == "connected" {
		l.off = 0
	}
	if l.off != 0 {
		now := m.clockNow()
		off := l.off + now - l.clock
		if (now - l.clock).Abs() > clockSetBy {
			l.off, l.clock = off, now
		}
		if off.Abs() < clockEnough {
			l.off = 0
		}
	}
	var off int64
	if l.off != 0 && m.loginShown(state) && state.status.State != "sign_in" && (state.status.Error == "" || loginCode(state.status.Error)) && m.currentSettings().Mode != "bypass" {
		off = int64(l.off / time.Second)
	}
	changed := off != state.status.ClockOff
	state.status.ClockOff = off
	return changed
}

func (m *Manager) forgetNames() {
	if names, ok := m.engine.(interface{ ForgetNames() }); ok {
		names.ForgetNames()
	}
}
