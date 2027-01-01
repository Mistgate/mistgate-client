package session

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/auto"
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

type Status struct {
	State string `json:"state"`
	Step  string `json:"step"`
	// StepUnix is when Step was set: a step may take long (a DNS tunnel session comes up in up to 90 s), and the window
	// can show that time is passing.
	StepUnix        int64  `json:"step_unix,omitempty"`
	SinceUnix       int64  `json:"since_unix"`
	Server          string `json:"server"`
	ServerID        string `json:"server_id"` // while connected: the id of the server in use
	Protocol        string `json:"protocol"`
	Route           string `json:"route"`
	Error           string `json:"error"`
	Purpose         string `json:"purpose,omitempty"`
	WhitelistByRule bool   `json:"whitelist_by_rule,omitempty"`
	WhitelistHint   bool   `json:"whitelist_hint,omitempty"`
	// Auto: the path in use was picked by Auto (not named by the person). Reason is why: known, only, failover or fastest.
	Auto   bool   `json:"auto,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Resync: the service asked the panel for the subscription again because no server answered: "running", then how it
	// ended: "changed" (other settings, a new attempt is made at once), "same" or "failed". ResyncUnix is when it was set.
	Resync     string `json:"resync,omitempty"`
	ResyncUnix int64  `json:"resync_unix,omitempty"`
	// Switched: the last move Auto made by itself in this session, and why; the person's own connect or disconnect clears it.
	Switched *Switched `json:"switched,omitempty"`
	// RenewedUnix: when the VPN came back by itself because the subscription names the path again (comeBack); 0 when a
	// person or the start of the service connected it.
	RenewedUnix int64 `json:"renewed_unix,omitempty"`
	// OtherVPN: another VPN is on this PC while this session runs (looked for once, when connect begins). Only a warning:
	// the connect goes on and the other VPN's routes are left alone.
	OtherVPN *OtherVPN `json:"other_vpn,omitempty"`
	// Portal: the network wants a sign-in on its page first (portal.go sets it, after every command).
	Portal *PortalStatus `json:"portal,omitempty"`
	// ClockOff: seconds the clock of the PC is ahead of the real time (behind: negative), from an hour on; with a failed
	// connect only (portal.go sets it, after every command).
	ClockOff int64 `json:"clock_off_s,omitempty"`
	// Pause: the VPN is paused, or was and is not up again yet (pause.go sets it, after every command).
	Pause *PauseStatus `json:"pause,omitempty"`
	// CannotClose: the network is open though the kill switch wants it closed: the firewall refuses. The service goes on
	// trying (closeAgain). While the network is open for a sign-in the error "cannot_close" says it instead.
	CannotClose bool `json:"cannot_close,omitempty"`
	// PerhapsClosed comes with it where the network may be closed all the same: Windows does not say whether it still has the
	// rules before. Only then is there anything to unblock.
	PerhapsClosed bool `json:"perhaps_closed,omitempty"`
}

// OtherVPN is what the window needs for its banner. State is "default_route" when that VPN owns the route that wins for
// all traffic (a strong sign: Mistgate's traffic may not get out), "present" when it is only up.
type OtherVPN struct {
	Engine string `json:"engine"` // amnezia, happ, mihomo, wireguard, openvpn, outline, v2ray, singbox, hiddify; tap, wintun or other when unnamed
	State  string `json:"state"`
}

// detectOtherVPN is a variable so that a test can put a finding in its place.
var detectOtherVPN = diag.DetectOtherVPN

// lookForOtherVPN looks once, cheaply, and never holds the connect up for long. The log carries the engines and the state,
// not the adapters' names (a person's own names may be personal).
func lookForOtherVPN() *OtherVPN {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	found, _ := detectOtherVPN(ctx)
	if len(found.Adapters) == 0 {
		return nil
	}
	result := &OtherVPN{Engine: found.Adapters[0], State: "present"}
	for _, kind := range found.Adapters { // a named engine tells the person more than an unnamed adapter
		if kind != "tap" && kind != "wintun" && kind != "other" {
			result.Engine = kind
			break
		}
	}
	if found.DefaultRoute {
		result.State = "default_route"
	} else if result.Engine == "tap" || result.Engine == "wintun" || result.Engine == "other" {
		// an unnamed adapter that takes no traffic (Tailscale, say, without an exit node) lives beside Mistgate: no banner
		slog.Info("other vpn found", "engine", strings.Join(found.Adapters, ","), "state", "present_unnamed")
		return nil
	}
	slog.Info("other vpn found", "engine", strings.Join(found.Adapters, ","), "state", result.State)
	return result
}

// Switched is the path Auto left and why: the cause is one of the codes of a failed attempt (no_server_answers,
// verify_failed, server_not_found, tunnel_failed...), session_lost (the connection died) or degraded (the path was poor).
type Switched struct {
	FromProtocol string `json:"from_protocol"`
	FromServer   string `json:"from_server"`
	Reason       string `json:"reason"`
	Unix         int64  `json:"unix"`
}

// leftPath is the path the session is leaving because it failed, noted until the path it goes to is up (pathUp turns it into
// a move of the history and, for Auto, into Status.Switched).
type leftPath struct {
	MovePath
	reason string
}

type RouteState struct {
	Effective func(settings.Settings) string
	Path      func(settings.Settings, engine.Target, string) string
	Snapshot  func() geo.Routes
	Refresh   func(func())
	// Auto is the memory of the paths that worked in this network; the zero value is no memory.
	Auto AutoMemory
	// History keeps the moves between servers; without it the manager keeps them in memory.
	History *History
	// Pauses is where a pause is kept; the zero value keeps it in memory.
	Pauses Pauses
}

type CodeError struct {
	Code string
}

func (e *CodeError) Error() string { return e.Code }

type Manager struct {
	engine             engine.Engine
	getSettings        func() settings.Settings
	routes             RouteState
	auto               AutoMemory
	history            *History
	pauses             Pauses
	lastRoutes         geo.Routes
	hasRoutes          bool
	hub                *Hub
	commands           chan any
	done               chan struct{}
	once               sync.Once
	probeInterval      time.Duration
	probeRetryInterval time.Duration
	probeFailureWindow time.Duration
	networkEventGrace  time.Duration
	longSleepThreshold time.Duration
	refusalPatience    time.Duration
	timing             managerTiming // the timings of the watch of Auto's connection (quality.go)
	backoff            []time.Duration
	// BeforeConnect runs before the first attempt of a person's connect from off (not a reconnect, a switch or the
	// connect at boot), so that attempt uses fresh profiles. It must return within a few seconds. Set before Connect.
	BeforeConnect func(ctx context.Context, target engine.Target)
	// SubState reads the subscription a target belongs to, for comeBack after a refused key. It only looks at what is in
	// memory: the actor waits for it. The attempts call it too, from their own goroutines. Set before Connect; without it
	// every change of a subscription is worth an attempt.
	SubState func(target engine.Target) SubState
	// Portal looks for a network that wants a sign-in first; nil: nobody looks. Set before Connect.
	Portal     *Portal
	loginTimes *loginTiming // for the tests; nil is defaultLoginTiming
}

// RefusalRetry is the least time between two attempts of comeBack with a refused key and nothing new. The service counts
// from it when to refresh the subscription once more.
const RefusalRetry = 10 * time.Minute

// SubState is what comeBack compares to tell a renewal from any other change of a subscription.
type SubState struct {
	Paths  string // a digest of its paths with their keys; "" when it has none
	Plan   string // its end and its traffic limit
	Valid  bool   // it has not ended, its traffic is not used up and the panel has not stopped it
	Synced int64  // unix of the last successful refresh
	// Enrolled is when this device got a new key from its panel, by the monotonic clock; zero when it has not since the
	// service began.
	Enrolled time.Time
}

// refusal is the subscription as the last attempt found it, and when that attempt began.
type refusal struct {
	SubState
	at time.Time
}

type statusRequest struct{ reply chan Status }
type connectRequest struct {
	target  engine.Target
	atStart bool // begun by the service itself at boot, not asked for by a person
	reply   chan connectReply
}
type connectReply struct {
	status Status
	err    error
}
type disconnectRequest struct{ reply chan Status }
type resumeRequest struct {
	target engine.Target
	reply  chan Status
}
type settingsChangedRequest struct{}
type subscriptionsChangedRequest struct{}
type resyncRequest struct{ result string }
type networkChangedRequest struct {
	reason string
	asleep time.Duration
}
type attemptStep struct {
	generation uint64
	step       engine.Step
}
type attemptResult struct {
	generation uint64
	info       engine.Info
	err        error
	server     string // the server the attempt picked for itself ("fastest"), "" if it did not
	// what the memory of Auto was asked: the network's key and kind, and the path the attempt was told to go to
	net, kind, prefer string
	refused           refusal           // the subscription as the attempt found it
	hold              bool              // the attempt closed the network, whatever the settings have become since
	settings          settings.Settings // read right before the engine began
}
type probeResult struct {
	generation uint64
	at         time.Time
	took       time.Duration // how long Probe ran
	received   uint64
	err        error
}
type closeRequest struct{ reply chan (<-chan struct{}) }

type actorState struct {
	status             Status
	target             engine.Target
	generation         uint64
	runCancel          context.CancelFunc
	runAgain           context.CancelFunc // runCancel for an attempt that begins again: a refresh of the subscription goes on to its end
	unclosed           bool               // the network is open though it was to be closed, see hold
	closeTick          <-chan time.Time   // the next try
	runHolds           bool               // the attempt that runs closed the network when it began
	runReapply         bool               // the kill switch changed during it, maybe after its tunnel had set the rules
	probeCancel        context.CancelFunc
	workerDone         <-chan struct{}
	routeSettings      settings.Settings
	attemptPath        string
	holdReconnect      bool
	probeFailures      int
	probeStreakStart   time.Time
	probeReceivedStart uint64
	lastNetworkEvent   time.Time
	probePending       bool
	retryIndex         int
	refusedSince       time.Time // the first refusal of the key in this run of reconnects; zero when there was none
	// The quick attempts after an enrolment (lateKey): the one they are counted for, how many were made, and the paths of
	// Auto that have refused its key in this round.
	enrolled  time.Time
	lateTries int
	latePaths []string
	// userServer is what the user asked for; for a named server state.target.Server moves off it when on_server_down is "next".
	userServer string
	// failures counts failed reconnect attempts in a row on state.target.Server.
	failures int
	// fastest: the next attempt picks the quickest server itself (on_server_down "fastest" after two failures; not for Auto).
	fastest   bool
	selection engine.Selection
	// A round is complete after each ordinary path in the selected failover order has failed twice.
	roundFailures   map[string]int
	whitelistManual bool
	// bootConnect: the connect is the service's own, made at boot (the network may not be there yet). It is a first
	// connect that keeps trying, so it never holds the network and never moves to another server, but for
	// "always", which holds it anyway, and after a pause, where it moves as a reconnect does.
	bootConnect bool
	// connectAttempts and connectStarted bound how long a first connect of Auto goes from path to path (see nextPath).
	connectAttempts int
	connectStarted  time.Time
	// endedBy is the subscription's word that had ended the session when the kill switch "always" took its place in the
	// status (blocked, kill_switch): comeBack still goes by it, and so does the end of that hold.
	endedBy string
	refused refusal // what the last attempt went by (worthAnother)
	// renewed: the connect is comeBack's own; once it is up the status says so (RenewedUnix). A return that failed, for any
	// reason, is still owed: comeBack goes on by it.
	renewed bool
	// refreshFirst: the next attempt begins a person's connect from off and refreshes the subscription first.
	refreshFirst bool
	// deadPath is the path of the connection that died and was not replaced yet: another one is a failover.
	deadPath string
	// shortDeath is the path whose last connection died young (see noteDeath); "" when the last one lived long or none died.
	shortDeath string
	trouble    netTrouble // the network's own part in it (quality.go)
	// autoNet and autoPath: the network and path of the last success that has not had its round trip noted yet.
	autoNet, autoPath string
	// The watch of the connection that is up (quality.go).
	liveID     uint64
	liveCtx    context.Context
	liveCancel context.CancelFunc
	liveNet    string // the memory's key of the network; "" when Auto has no memory, then nothing is watched
	// nextReason is what the status says (freeze, degraded) of the connect that follows a move the session made by itself;
	// prefer is the path that connect goes to at once.
	nextReason, prefer string
	left               leftPath
	up                 MovePath // the last path that was up in this session; a disconnect ends it
	person             bool     // the connect that has not come up yet is a person's
	proofFreezes       int      // moves made for a freeze in a row: one at most
	samples            []auto.Sample
	counters           []counterSample // the last window or so, to tell a stall
	stalled            bool            // the last look at the counters said stall
	// Looking for another path while the connection is poor: a search runs (searching), has found one (candidate, since
	// candidateSince) and waits for the line to be quiet (quietSince); after a search that found none the next waits until
	// nextSearch. switches is every move Auto made by itself in this process, for the limits on them.
	searching                  bool
	candidate                  string
	candidateSince, quietSince time.Time
	nextSearch                 time.Time
	switches                   []auto.Switch
	// The background probes of the other paths (quality.go): measured is the history of this process, over every
	// connection (the limits are the process's); measuring is a round that runs; the next is due at nextMeasure, which was
	// set for measureMode.
	measured    []auto.Probe
	measuring   bool
	nextMeasure time.Time
	measureMode string
	// liveSince is when the connection came up (the clock of the memory). whitelistSince is when the rule took the session
	// to the path for allowlists; returned says the connection in use (or being made) is a return from that path, which a
	// failure sends back to it (see returnNow).
	liveSince, whitelistSince time.Time
	returned                  bool
	login                     login   // portal.go
	pausing                   pausing // pause.go
}

func (s *actorState) noFailures() { s.failures, s.fastest = 0, false }

type managerTiming struct {
	probeInterval      time.Duration
	probeRetryInterval time.Duration
	probeFailureWindow time.Duration
	networkEventGrace  time.Duration
	longSleepThreshold time.Duration
	refusalPatience    time.Duration
	refusalRetry       time.Duration // see RefusalRetry
	// lateKeyPauses come before the attempts that follow a refusal of a key the panel has just made, one each; none begins
	// later than lateKeyWindow after the enrolment (see lateKey).
	lateKeyPauses []time.Duration
	lateKeyWindow time.Duration
	// proofDelayMin and proofDelayMax: how long after a connection came up Auto checks that data goes through it.
	proofDelayMin, proofDelayMax time.Duration
	// trafficEvery is how often the connection's counters are read; stallFor is how long data may go out with none coming
	// back before that is a stall.
	trafficEvery, stallFor time.Duration
	// quietFor is how long the speed must stay low for a move (by choice) to go; quietLimit, how long it waits for that
	// before it goes anyway; searchEvery, how long after a search that found nothing the next may begin.
	quietFor, quietLimit, searchEvery time.Duration
	// measureHealthy and measureBad: about how often other paths are probed while the connection is well, and while it is
	// poor or on the path for allowlists (each time 70 to 130 percent of it).
	measureHealthy, measureBad time.Duration
	// upgradeOnPath is how long a connection must have been on its path for a move to a quicker one by choice.
	upgradeOnPath time.Duration
}

func defaultManagerTiming() managerTiming {
	return managerTiming{
		proofDelayMin:  2 * time.Second,
		proofDelayMax:  5 * time.Second,
		trafficEvery:   time.Second,
		stallFor:       6 * time.Second,
		quietFor:       5 * time.Second,
		quietLimit:     time.Minute,
		searchEvery:    3 * time.Minute,
		measureHealthy: 30 * time.Minute,
		measureBad:     10 * time.Minute,
		upgradeOnPath:  auto.UpgradeOnPath,
		// Measured on the dev stand under packet loss (2026-11): the 20 s window is what keeps a live AmneziaWG link from
		// being torn down (it fails single probes, up to three in a row, with no loss at all); the period only moves
		// how soon a real cut is noticed (27 to 37 s with these values).
		probeInterval:      10 * time.Second,
		probeRetryInterval: 5 * time.Second,
		probeFailureWindow: 20 * time.Second,
		networkEventGrace:  30 * time.Second,
		longSleepThreshold: 120 * time.Second,
		// A session that was up and is refused on its way back is not given up at once: a server may refuse an account that
		// is fine (too many connections it has not yet noticed are dead, a panel in the middle of an update). A server
		// forgets a dead connection within about 15 minutes at the latest; a key that is really gone stays refused.
		refusalPatience: 10 * time.Minute,
		refusalRetry:    RefusalRetry,
		// Measured on a real panel (2026-12): it tells the servers 0.2 s after the enrolment, and the app connects within
		// 0.1 s. A server far away or busy gets some seconds more.
		lateKeyPauses: []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 3 * time.Second, 5 * time.Second, 5 * time.Second, 5 * time.Second},
		lateKeyWindow: 30 * time.Second,
	}
}

func NewManager(eng engine.Engine, getSettings func() settings.Settings, routes ...RouteState) *Manager {
	return newManager(eng, getSettings, 0, []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		15 * time.Second, 30 * time.Second,
	}, routes...)
}

func newManager(eng engine.Engine, getSettings func() settings.Settings, probeInterval time.Duration, backoff []time.Duration, routes ...RouteState) *Manager {
	timing := defaultManagerTiming()
	if probeInterval > 0 {
		timing.probeInterval = probeInterval
	}
	return newManagerWithTimings(eng, getSettings, timing, backoff, routes...)
}

func newManagerWithTimings(eng engine.Engine, getSettings func() settings.Settings, timing managerTiming, backoff []time.Duration, routes ...RouteState) *Manager {
	defaults := defaultManagerTiming()
	if timing.probeInterval <= 0 {
		timing.probeInterval = defaults.probeInterval
	}
	if timing.probeRetryInterval <= 0 {
		timing.probeRetryInterval = defaults.probeRetryInterval
	}
	if timing.probeFailureWindow <= 0 {
		timing.probeFailureWindow = defaults.probeFailureWindow
	}
	if timing.refusalPatience <= 0 {
		timing.refusalPatience = defaults.refusalPatience
	}
	if timing.refusalRetry <= 0 {
		timing.refusalRetry = defaults.refusalRetry
	}
	if len(timing.lateKeyPauses) == 0 {
		timing.lateKeyPauses = defaults.lateKeyPauses
	}
	if timing.lateKeyWindow <= 0 {
		timing.lateKeyWindow = defaults.lateKeyWindow
	}
	if timing.networkEventGrace <= 0 {
		timing.networkEventGrace = defaults.networkEventGrace
	}
	if timing.longSleepThreshold <= 0 {
		timing.longSleepThreshold = defaults.longSleepThreshold
	}
	if timing.proofDelayMin <= 0 {
		timing.proofDelayMin = defaults.proofDelayMin
	}
	if timing.proofDelayMax <= 0 {
		timing.proofDelayMax = defaults.proofDelayMax
	}
	if timing.trafficEvery <= 0 {
		timing.trafficEvery = defaults.trafficEvery
	}
	if timing.stallFor <= 0 {
		timing.stallFor = defaults.stallFor
	}
	if timing.quietFor <= 0 {
		timing.quietFor = defaults.quietFor
	}
	if timing.quietLimit <= 0 {
		timing.quietLimit = defaults.quietLimit
	}
	if timing.searchEvery <= 0 {
		timing.searchEvery = defaults.searchEvery
	}
	if timing.measureHealthy <= 0 {
		timing.measureHealthy = defaults.measureHealthy
	}
	if timing.measureBad <= 0 {
		timing.measureBad = defaults.measureBad
	}
	if timing.upgradeOnPath <= 0 {
		timing.upgradeOnPath = defaults.upgradeOnPath
	}
	if len(backoff) == 0 {
		backoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}
	}
	m := &Manager{
		timing:             timing,
		engine:             eng,
		getSettings:        getSettings,
		hub:                NewHub(DefaultEventQueue),
		commands:           make(chan any, 32),
		done:               make(chan struct{}),
		probeInterval:      timing.probeInterval,
		probeRetryInterval: timing.probeRetryInterval,
		probeFailureWindow: timing.probeFailureWindow,
		refusalPatience:    timing.refusalPatience,
		networkEventGrace:  timing.networkEventGrace,
		longSleepThreshold: timing.longSleepThreshold,
		backoff:            append([]time.Duration(nil), backoff...),
	}
	if len(routes) != 0 {
		m.routes = routes[0]
		m.auto = routes[0].Auto
		m.history = routes[0].History
		m.pauses = routes[0].Pauses
	}
	if m.history == nil {
		m.history = OpenHistory("")
	}
	go m.run()
	return m
}

func (m *Manager) Events() *Hub { return m.hub }

// Moves are the moves between servers of the last days.
func (m *Manager) Moves() Moves { return m.history.Moves() }

func (m *Manager) SettingsChanged() {
	select {
	case m.commands <- settingsChangedRequest{}:
	case <-m.done:
	}
}

func (m *Manager) SubscriptionsChanged() {
	select {
	case m.commands <- subscriptionsChangedRequest{}:
	case <-m.done:
	}
}

// Resync tells the session that the subscription was asked for again after no server answered ("running"), and what
// came of it ("changed", "same", "failed"). Only a session that is trying to connect keeps it; "changed" starts the next
// attempt at once, as a change of network does.
func (m *Manager) Resync(result string) {
	select {
	case m.commands <- resyncRequest{result}:
	case <-m.done:
	}
}

func (m *Manager) NetworkChanged(reason string, asleep time.Duration) {
	select {
	case m.commands <- networkChangedRequest{reason: reason, asleep: asleep}:
	case <-m.done:
	}
}

func (m *Manager) RoutesChanged() {
	if m.routes.Refresh != nil {
		m.routes.Refresh(m.SettingsChanged)
	} else {
		m.SettingsChanged()
	}
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	reply := make(chan Status, 1)
	if err := m.send(ctx, statusRequest{reply: reply}); err != nil {
		return Status{}, err
	}
	select {
	case status := <-reply:
		return status, nil
	case <-ctx.Done():
		return Status{}, ctx.Err()
	case <-m.done:
		return Status{}, errors.New("session manager stopped")
	}
}

func (m *Manager) Connect(ctx context.Context, target engine.Target) (Status, error) {
	return m.sendConnect(ctx, connectRequest{target: target})
}

// ConnectAtStart is the connect the service makes when it starts (Auto-connect, restore). The network may not be up
// yet, so while the failure is only that, it keeps trying (backoff and network events) until a person disconnects or
// connects. A person's Connect is not retried: they see the error.
func (m *Manager) ConnectAtStart(ctx context.Context, target engine.Target) (Status, error) {
	return m.sendConnect(ctx, connectRequest{target: target, atStart: true})
}

func (m *Manager) sendConnect(ctx context.Context, request connectRequest) (Status, error) {
	reply := make(chan connectReply, 1)
	request.reply = reply
	if err := m.send(ctx, request); err != nil {
		return Status{}, err
	}
	select {
	case result := <-reply:
		return result.status, result.err
	case <-ctx.Done():
		return Status{}, ctx.Err()
	case <-m.done:
		return Status{}, errors.New("session manager stopped")
	}
}

// Resume is for the first moments of a service that started with the VPN left on (last_on): a crash, an update, a
// reboot. The network was open while no service ran. The session takes the road of a tunnel that died: the network is
// held at once, unless the kill switch is off, and the status is reconnecting, with the usual retries. It does nothing when a
// session is already there.
func (m *Manager) Resume(ctx context.Context, target engine.Target) (Status, error) {
	reply := make(chan Status, 1)
	if err := m.send(ctx, resumeRequest{target: target, reply: reply}); err != nil {
		return Status{}, err
	}
	select {
	case status := <-reply:
		return status, nil
	case <-ctx.Done():
		return Status{}, ctx.Err()
	case <-m.done:
		return Status{}, errors.New("session manager stopped")
	}
}

func (m *Manager) Disconnect(ctx context.Context) (Status, error) {
	reply := make(chan Status, 1)
	if err := m.send(ctx, disconnectRequest{reply: reply}); err != nil {
		return Status{}, err
	}
	select {
	case status := <-reply:
		return status, nil
	case <-ctx.Done():
		return Status{}, ctx.Err()
	case <-m.done:
		return Status{}, errors.New("session manager stopped")
	}
}

func (m *Manager) send(ctx context.Context, command any) error {
	select {
	case m.commands <- command:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-m.done:
		return errors.New("session manager stopped")
	}
}

func (m *Manager) Close() {
	m.once.Do(func() {
		reply := make(chan (<-chan struct{}), 1)
		var workerDone <-chan struct{}
		select {
		case m.commands <- closeRequest{reply: reply}:
			workerDone = <-reply
		case <-m.done:
		}
		<-m.done
		if workerDone != nil {
			<-workerDone
		}
	})
}

func (m *Manager) run() {
	// This goroutine owns actorState; engine workers report through commands.
	defer close(m.done)
	defer m.hub.Close()
	state := actorState{status: Status{State: "off"}}
	if m.routes.Snapshot != nil {
		m.lastRoutes = m.routes.Snapshot()
		m.hasRoutes = true
	}
	if m.engine != nil && m.currentSettings().KillSwitchNow() == "always" && m.hold(&state) {
		state.status = Status{State: "blocked", SinceUnix: time.Now().Unix(), Error: "kill_switch"}
		m.hub.Publish("status", state.status)
	}
	traffic := time.NewTicker(m.timing.trafficEvery)
	defer traffic.Stop()
	var healthTimer, retryTimer, proofTimer *time.Timer
	var healthC, retryC, proofC <-chan time.Time
	changed := (<-chan struct{})(nil)
	if m.engine != nil {
		changed = m.engine.Changed()
	}
	// A terminal session event bypasses the network-probe grace period. A
	// per-run channel also remembers a failure between Start and its result.
	terminal, _ := m.engine.(interface{ SessionDone() <-chan struct{} })
	var sessionDone <-chan struct{}
	clearTimer := func(timer **time.Timer, ch *<-chan time.Time) {
		if *timer != nil && !(*timer).Stop() {
			select {
			case <-(*timer).C:
			default:
			}
		}
		*ch = nil
	}
	resetTimer := func(timer **time.Timer, ch *<-chan time.Time, delay time.Duration) {
		if *timer == nil {
			*timer = time.NewTimer(delay)
		} else {
			if !(*timer).Stop() {
				select {
				case <-(*timer).C:
				default:
				}
			}
			(*timer).Reset(delay)
		}
		*ch = (*timer).C
	}
	defer clearTimer(&healthTimer, &healthC)
	defer clearTimer(&retryTimer, &retryC)
	defer clearTimer(&proofTimer, &proofC)

	for {
		if state.status.State != "connected" {
			sessionDone = nil
		}
		m.syncLogin(&state)
		m.syncPause(&state)
		select {
		case <-state.pausing.tick:
			m.checkPause(&state)
		case <-state.closeTick:
			m.closeAgain(&state)
		case <-state.login.loginTick():
			m.loginTicked(&state)
		case raw := <-m.commands:
			switch request := raw.(type) {
			case statusRequest:
				m.syncClock(&state) // the clock may have been set since the last command
				request.reply <- state.status
			case connectRequest:
				clearTimer(&healthTimer, &healthC)
				clearTimer(&retryTimer, &retryC)
				m.dropPause(&state)
				status, err := m.connect(&state, request.target, request.atStart)
				state.person = !request.atStart
				m.syncLogin(&state)
				status.Portal, status.CannotClose, status.PerhapsClosed, status.ClockOff = state.status.Portal, state.status.CannotClose, state.status.PerhapsClosed, state.status.ClockOff
				request.reply <- connectReply{status: status, err: err}
			case resumeRequest:
				m.resume(&state, request.target)
				request.reply <- state.status
			case pauseRequest:
				err := m.pause(&state, request.length, request.confirmed)
				if err == nil {
					clearTimer(&healthTimer, &healthC)
					clearTimer(&retryTimer, &retryC)
				}
				request.reply <- connectReply{status: state.status, err: err}
			case pauseEndRequest:
				var err error
				if state.pausing.state == "on" {
					m.dropPause(&state)
					_, err = m.connect(&state, state.target, false)
					state.person = true
				}
				request.reply <- connectReply{status: state.status, err: err}
			case pauseStartRequest:
				err := m.pauseAtStart(&state, request.target, request.mark)
				request.reply <- connectReply{status: state.status, err: err}
			case disconnectRequest:
				clearTimer(&healthTimer, &healthC)
				clearTimer(&retryTimer, &retryC)
				m.dropPause(&state)
				m.stopLogin(&state)
				m.syncLogin(&state)
				request.reply <- state.status
			case loginOpenRequest:
				err := m.openLogin(&state, request.key)
				if err == nil {
					clearTimer(&retryTimer, &retryC)
				}
				m.syncLogin(&state)
				request.reply <- connectReply{status: state.status, err: err}
			case loginCloseRequest:
				if state.login.closingStop { // after "Disconnect" only a connect brings the VPN back
					m.stopLogin(&state)
				} else {
					m.closeLogin(&state, request.signedIn)
				}
				m.syncLogin(&state)
				request.reply <- connectReply{status: state.status}
			case loginAnswer:
				m.loginAnswered(&state, request)
			case loginKey:
				m.networkChecked(&state, request)
			case settingsChangedRequest:
				m.loginSettings(&state)
				m.settingsChanged(&state)
				m.checkPause(&state)
			case subscriptionsChangedRequest:
				m.subscriptionsChanged(&state)
			case resyncRequest:
				unanswered := (state.status.State == "error" || state.status.State == "blocked") && state.status.Error == "no_server_answers"
				if state.status.State == "connecting" || state.status.State == "reconnecting" || state.status.State == "error" || unanswered {
					state.status.Resync, state.status.ResyncUnix = request.result, time.Now().Unix()
					m.hub.Publish("status", state.status)
					if request.result == "changed" && state.status.State == "reconnecting" {
						clearTimer(&retryTimer, &retryC)
						m.networkChanged(&state, "resync", 0, time.Now())
					} else if request.result == "changed" && unanswered {
						// the session had ended: one new attempt, as if the person pressed the button, and the status keeps saying why
						clearTimer(&healthTimer, &healthC)
						clearTimer(&retryTimer, &retryC)
						target := state.target
						target.Server = state.userServer
						if _, err := m.connect(&state, target, false); err == nil {
							state.status.Resync, state.status.ResyncUnix = request.result, time.Now().Unix()
							m.hub.Publish("status", state.status)
						}
					}
				}
			case networkChangedRequest:
				clearTimer(&healthTimer, &healthC)
				clearTimer(&retryTimer, &retryC)
				m.networkChanged(&state, request.reason, request.asleep, time.Now())
				m.checkPause(&state) // the PC may have slept through its end
			case attemptStep:
				if request.generation == state.generation && state.runHolds {
					state.unclosed = false // it closes the network before its first step
				}
				if request.generation == state.generation && (state.status.State == "connecting" || state.status.State == "reconnecting") && state.status.Step != string(request.step) {
					state.status.Step, state.status.StepUnix = string(request.step), time.Now().Unix()
					m.hub.Publish("status", state.status)
				}
			case attemptResult:
				if request.generation != state.generation || (state.status.State != "connecting" && state.status.State != "reconnecting") {
					continue
				}
				state.status.Step = ""
				state.fastest = false
				state.refused = request.refused
				if request.server != "" {
					// the attempt moved itself to another server; the retries and a later reconnect stay there
					state.target.Server, state.status.Server = request.server, request.server
					state.failures = 0
					m.setPurpose(&state, state.target)
				}
				if request.err != nil {
					if state.runCancel != nil {
						state.runCancel()
						state.runCancel = nil
					}
					if request.hold && m.currentSettings().KillSwitchNow() == "off" {
						// held for another DNS, MTU or path, and only for the attempt that takes it: "off" must not cut the internet when
						// the server is out of reach
						request.hold, state.holdReconnect, state.target.Hold = false, false, false
						m.engine.Stop()
					}
					code := engine.ErrorCode(request.err)
					if pause, again := m.lateKey(&state, code, request.info.ServerID); again {
						// Nothing has gone wrong yet: the state stays, no path is blamed, and the network is as it is.
						slog.Info("connect: the server does not know the new key yet, trying again")
						state.connectAttempts--
						if state.status.Error != "" { // of the old key
							state.status.Error = ""
							m.hub.Publish("status", state.status)
						}
						resetTimer(&retryTimer, &retryC, pause)
						continue
					}
					// A path that answered and carried nothing is marked, and so is the known one that did not answer. A race
					// nobody answered names no culprit (it reports its first path): an outage of the network itself would
					// put the best paths aside for hours.
					bad := request.info.ServerID
					switch {
					case state.returned && code != "offline" && !fatalReconnectCode(code):
						// A return from the path for allowlists that fails, whatever the code (but a network that is not there),
						// is two failures: the path is put aside, and serverDown sends the session back to the allowlist path.
						if bad == "" {
							bad = request.prefer
						}
						m.auto.Paths.Failure(request.net, bad, m.auto.now())
						m.auto.Paths.Failure(request.net, bad, m.auto.now())
					case code == "verify_failed" || code == "no_server_answers" && bad != "" && bad == request.prefer:
						m.auto.Paths.Failure(request.net, bad, m.auto.now())
					}
					if code != "offline" && state.left.ID == "" && request.info.ServerID != "" {
						// the first path to fail is the one the move is made from
						state.left = leftPath{MovePath: m.movePath(&state, request.info), reason: code}
					}
					// the reason is the engine's own fixed wording; any other error may name an address
					var failed *engine.Failure
					reason := ""
					if errors.As(request.err, &failed) {
						reason = failed.Error()
					}
					// in the message itself: the log ring keeps the message only
					slog.Warn("connect failed: " + code + " (" + state.status.Protocol + "; " + reason + ")")
					if m.nextPath(&state, code, request.info.ServerID) {
						continue
					}
					always := m.currentSettings().KillSwitchNow() == "always"
					afterPause := state.pausing.state == "ended" // serverDown counts there, and gives the hint in its time
					retry := false
					held := request.hold // the network is closed when this attempt has ended the session
					byRule := state.status.WhitelistByRule
					switch {
					case code == "kill_switch_unsupported":
						m.engine.Stop()
						held = false
						state.holdReconnect = false
						state.status.State = "error"
						state.status.Error = code
						state.status.Purpose = ""
						clearTimer(&retryTimer, &retryC)
					case code == "no_subscription":
						// nothing to connect to, so nothing to hold the network for: let go of it as a disconnect does
						// ("always" keeps it closed while the VPN is off, there as here)
						if held = always && m.hold(&state); !held && !(always && m.canHold()) { // see stop
							m.engine.Stop()
						}
						state.holdReconnect = false
						state.status.State = "error"
						state.status.Error = code
						state.status.Purpose = ""
						clearTimer(&retryTimer, &retryC)
					case always:
						// a failed attempt is no dead end while the network is held: it may only be late
						if held = m.hold(&state); !held && (fatalReconnectCode(code) || !m.canHold()) {
							state.status.State = "error"
						} else if fatalReconnectCode(code) {
							state.status.State = "blocked"
						} else {
							retry = true
						}
						if !retry {
							state.status.Error = code
							state.status.Purpose = ""
							clearTimer(&retryTimer, &retryC)
						}
						if !fatalReconnectCode(code) && !afterPause {
							m.offerWhitelist(&state)
						}
					case state.bootConnect:
						if !afterPause {
							// no serverDown here, so nothing would end the round that the paths of a first connect were marked in
							state.roundFailures = make(map[string]int)
						}
						if bootRetryCode(code) || afterPause && !fatalReconnectCode(code) {
							retry = true
						} else {
							state.status.State = "error"
							state.status.Error = code
							state.status.Purpose = ""
						}
						if !fatalReconnectCode(code) && !afterPause {
							m.offerWhitelist(&state)
						}
					case state.status.State == "reconnecting":
						if fatalReconnectCode(code) && !m.stillPatient(&state, code) {
							state.status.State = "error"
							state.status.Error = code
							state.status.Purpose = ""
							clearTimer(&retryTimer, &retryC)
						} else {
							retry = true
						}
					default:
						state.status.State = "error"
						state.status.Error = code
						state.status.Purpose = ""
						if !fatalReconnectCode(code) {
							m.offerWhitelist(&state)
						}
					}
					if byRule && !retry && code != "no_subscription" {
						// the window words the end of the channel for allowlists in its own way: the mark outlives the session
						state.status.Purpose = profile.PurposeWhitelist
					}
					if retry {
						if state.status.State != "reconnecting" {
							state.status.State = "reconnecting"
							state.status.SinceUnix = time.Now().Unix()
						}
						state.status.Error = code
						// The service's own first connect keeps to its server, but for "always" and after a pause, which goes on with
						// a session the person had. Without a network it says nothing of a server: the PC has just started or woken up.
						goRound := !state.bootConnect || code != "offline" && (always || afterPause)
						if goRound && m.currentSettings().Mode != "bypass" { // the bypass has no server to go round
							failedServer := request.info.ServerID
							if failedServer == "" {
								failedServer = state.target.Server
							}
							m.serverDown(&state, failedServer, code)
						}
						delay := m.backoffAt(state.retryIndex)
						if state.retryIndex < len(m.backoff)-1 {
							state.retryIndex++
						}
						resetTimer(&retryTimer, &retryC, delay)
					} else if state.status.State == "error" {
						state.bootConnect = false
						// Where the attempt held the network it stays closed: "blocked" says so and has the button that opens it.
						// Hold makes it sure and tells whether it can be: a console run has no firewall.
						if held && m.hold(&state) {
							state.status.State = "blocked"
						} else if request.settings.Mode == "bypass" {
							state.status.Route = "bypass" // it is the bypass that did not start, not the VPN
							m.networkBack(&state)         // it may have come back while the attempt ended
						}
					}
					m.notePause(&state)
					m.noteClock(&state)
					m.hub.Publish("status", state.status)
					m.lookForLogin(&state, code)
					m.missedChange(&state)
				} else {
					state.status.State = "connected"
					state.status.Error = ""
					state.status.Resync, state.status.ResyncUnix = "", 0
					state.status.Server = request.info.Server
					state.status.ServerID = request.info.ServerID
					state.status.Protocol = request.info.Protocol
					if terminal != nil {
						sessionDone = terminal.SessionDone()
					}
					state.status.Route = request.info.Route
					state.status.Purpose = request.info.Purpose
					state.status.WhitelistHint = false
					m.pathUp(&state, request)
					if state.status.Route == "" && m.routes.Effective != nil {
						state.status.Route = m.routes.Effective(m.currentSettings())
					}
					used := settingsUsed(request.settings, request.info.Route)
					state.attemptPath = m.routePath(used, state.target, state.status.Protocol)
					state.status.SinceUnix = time.Now().Unix()
					if state.renewed {
						state.renewed, state.status.RenewedUnix = false, state.status.SinceUnix
					}
					resetProbeStreak(&state)
					state.retryIndex = 0
					state.refusedSince = time.Time{}
					state.latePaths = nil
					state.failures = 0
					state.roundFailures = make(map[string]int)
					state.holdReconnect = false
					state.bootConnect = false
					state.runCancel = nil
					if state.runReapply {
						m.engine.Reapply()
					}
					m.notePause(&state)
					m.hub.Publish("status", state.status)
					resetTimer(&healthTimer, &healthC, m.probeInterval)
					if m.autoLive(&state) && !m.currentSettings().Game {
						resetTimer(&proofTimer, &proofC, m.proofDelay())
					} else {
						clearTimer(&proofTimer, &proofC)
					}
					// The routes changed as it came up. Word of that may have come before this, when it did nothing: the protocol
					// that Auto picks was not known, and the start of the engine clears the region that it found.
					state.routeSettings.RouteMode, state.routeSettings.RouteRegion = used.RouteMode, used.RouteRegion
					configured := m.currentSettings()
					if configured.RouteMode != used.RouteMode || configured.RouteRegion != used.RouteRegion ||
						m.routePath(configured, state.target, state.status.Protocol) != state.attemptPath {
						m.settingsChanged(&state)
					}
				}
				m.publishRoutes(&state)
			case proofResult:
				m.proofDone(&state, request)
			case searchResult:
				m.searchDone(&state, request)
			case measureResult:
				m.measureDone(&state, request)
			case probeResult:
				if request.generation != state.generation || state.status.State != "connected" {
					continue
				}
				if state.probeCancel != nil {
					state.probeCancel()
				}
				state.probeCancel = nil
				m.noteProbe(&state, request)
				if request.err == nil {
					resetProbeStreak(&state)
					m.noteRTT(&state)
				} else {
					received := state.probeFailures > 0 && receivedSince(state.probeReceivedStart, request.received) >= receivedAliveThreshold
					if received {
						resetProbeStreak(&state)
					} else {
						if state.probeFailures == 0 {
							state.probeStreakStart = request.at
							state.probeReceivedStart = request.received
						}
						state.probeFailures++
					}
				}
				pending := state.probePending
				state.probePending = false
				if request.err != nil && (probeIsDead(request.at, state.probeStreakStart, state.probeReceivedStart, request.received, state.lastNetworkEvent, state.probeFailures, m.probeFailureWindow, m.networkEventGrace) ||
					m.diedStalled(&state, request)) {
					clearTimer(&healthTimer, &healthC)
					m.beginReconnect(&state, false)
					continue
				}
				if pending {
					m.startProbe(&state)
				} else if request.err != nil {
					resetTimer(&healthTimer, &healthC, m.probeRetryInterval)
				} else {
					resetTimer(&healthTimer, &healthC, m.probeInterval)
				}
			case closeRequest:
				workerDone := state.workerDone
				clearTimer(&healthTimer, &healthC)
				clearTimer(&retryTimer, &retryC)
				m.stop(&state, false)
				request.reply <- workerDone
				return
			}
		case <-traffic.C:
			if state.status.State == "connected" && m.engine != nil {
				stats := m.engine.Stats()
				m.hub.Publish("traffic", stats)
				m.watch(&state, stats)
			}
		case <-proofC:
			proofC = nil
			m.startProof(&state)
		case <-healthC:
			healthC = nil
			if state.status.State == "connected" && state.probeCancel == nil {
				m.startProbe(&state)
			}
		case <-retryC:
			retryC = nil
			if waits(&state) {
				m.retry(&state)
			}
		case <-sessionDone:
			// A replacement or manual stop can also close the previous
			// channel. Only the active session is allowed to trigger a retry.
			if current := terminal.SessionDone(); sessionDone != current {
				sessionDone = current
				continue
			}
			clearTimer(&healthTimer, &healthC)
			clearTimer(&proofTimer, &proofC)
			m.beginReconnect(&state, false)
		case _, ok := <-changed:
			if !ok {
				changed = nil
				continue
			}
			clearTimer(&healthTimer, &healthC)
			clearTimer(&retryTimer, &retryC)
			m.networkChanged(&state, "network", 0, time.Now())
		}
	}
}

func (m *Manager) connect(state *actorState, target engine.Target, atStart bool) (Status, error) {
	// the person who connects from there has just seen the list: Auto is their choice
	fromLogin := state.login.phase == loginOpen
	shut := fromLogin && m.loginToShut(state) // by leaveLogin, just now: not once more, that may fail and open it
	if !m.leaveLogin(state) {
		// the network that was open for a sign-in could not be closed yet: this connect follows when it is
		if target.Server != "" {
			state.target, state.userServer = target, target.Server
		}
		state.left = leftPath{} // what was lost is not why this one begins
		return state.status, nil
	}
	// a boot connect waiting for the network is a first connect still: a person's connect over it starts afresh
	// Where "always" alone holds the network (kill_switch, no_subscription) there is no session to bring back: a connect
	// from there is a new one, with the subscription refreshed first, and a person who picks Auto after a named server must
	// get Auto.
	reconnecting := state.status.State == "reconnecting" && !state.bootConnect ||
		state.status.State == "blocked" && state.status.Error != "kill_switch" && state.status.Error != "no_subscription"
	settingsNow := m.currentSettings()
	// StepVerify means an in-progress attempt has brought its tunnel up; replacing it must keep the firewall closed.
	connectingWithTunnel := state.status.State == "connecting" &&
		(state.target.Hold || state.status.Step == string(engine.StepVerify))
	switching := (state.status.State == "connected" || connectingWithTunnel) && settingsNow.KillSwitchNow() != "off"
	if reconnecting {
		// not state.target.Server: that may be a server "next" moved to. A session that has ended is another matter: whoever
		// picks Auto after a server that did not answer must get Auto.
		if target.Server == "" || target.Server == "auto" && state.status.State == "reconnecting" && !fromLogin {
			target.Server = state.userServer
		}
		if target.Protocol == "" || target.Protocol == "auto" {
			target.Protocol = state.target.Protocol
		}
	}
	if target.Server == "" {
		target.Server = "auto"
	}
	if target.Protocol == "" {
		target.Protocol = "auto"
	}
	if settingsNow.Mode == "bypass" {
		state.holdReconnect = false // it never holds the network, and this may come before word of the change of the mode
	}
	target.Hold = state.holdReconnect || holdFor(settingsNow, reconnecting) || switching
	if m.engine == nil {
		state.generation++
		state.status = Status{State: "error", SinceUnix: time.Now().Unix(), Server: target.Server, Protocol: target.Protocol, Error: "no_subscription"}
		m.hub.Publish("status", state.status)
		return state.status, &CodeError{Code: "no_subscription"}
	}
	otherVPN := lookForOtherVPN()
	m.setChoice(state, target)
	m.endLive(state)
	state.nextReason, state.prefer, state.proofFreezes, state.returned = "", "", 0, false
	state.left, state.status.Switched = leftPath{}, nil
	state.endedBy, state.renewed, state.status.RenewedUnix = "", false, 0
	state.shortDeath = ""
	// a session that is brought back holds the network as the kill switch says, whoever began it: it is no boot connect,
	// whose retries leave the network open
	state.bootConnect = atStart && !reconnecting
	state.connectAttempts, state.connectStarted = 0, time.Now()
	state.latePaths = nil

	state.unclosed = false
	if target.Hold { // now: the end of the attempt before, the refresh and the pick of a server come before the engine's start
		if state.runCancel != nil {
			state.runCancel() // first: an attempt that is just beginning would open the network again
		}
		if !shut {
			m.hold(state)
		}
	}
	if reconnecting {
		state.status.OtherVPN = otherVPN
		state.status.Resync, state.status.ResyncUnix = "", 0
		if state.runCancel != nil {
			state.runCancel()
			state.runCancel = nil
		}
		if state.probeCancel != nil {
			state.probeCancel()
			state.probeCancel = nil
		}
		if state.status.State == "blocked" {
			if target.Server != state.userServer {
				state.status.Server, state.status.ServerID, state.status.Protocol = target.Server, "", target.Protocol
			}
			state.status.State = "reconnecting"
			state.status.Error = ""
			state.status.Step = ""
			state.status.SinceUnix = time.Now().Unix()
			m.hub.Publish("status", state.status)
		}
		state.retryIndex = 0
		state.noFailures()
		state.userServer = target.Server
		state.target = target
		state.status.Step = "" // the attempt before may stand at the first step too: what this connect has changed is told
		m.startAttempt(state, target)
		return state.status, nil
	}

	state.refreshFirst = !atStart && state.runCancel == nil && state.status.State != "connected" && state.status.State != "connecting"
	if state.runCancel != nil || state.status.State == "connected" || state.status.State == "connecting" {
		if state.runCancel != nil {
			state.runCancel()
			state.runCancel = nil
		}
		if !target.Hold {
			m.engine.Stop()
		}
	}
	if state.probeCancel != nil {
		state.probeCancel()
		state.probeCancel = nil
	}
	state.userServer = target.Server
	state.target = target
	state.holdReconnect = false
	resetProbeStreak(state)
	state.probePending = false
	state.retryIndex = 0
	state.noFailures()
	state.status = Status{
		State:     "connecting",
		Step:      string(engine.StepResolve),
		StepUnix:  time.Now().Unix(),
		SinceUnix: time.Now().Unix(),
		Server:    target.Server,
		Protocol:  target.Protocol,
		Purpose:   state.selection.Home.Purpose,
		OtherVPN:  otherVPN,
	}
	m.notePause(state)
	m.hub.Publish("status", state.status)
	m.startAttempt(state, target)
	return state.status, nil
}

func (m *Manager) resume(state *actorState, target engine.Target) {
	// idle: nothing yet, or the held network of "always" at start
	idle := state.status.State == "off" || state.status.State == "blocked" && state.status.Error == "kill_switch"
	if m.engine == nil || !idle {
		return
	}
	if target.Server == "" {
		target.Server = "auto"
	}
	if target.Protocol == "" {
		target.Protocol = "auto"
	}
	m.setChoice(state, target)
	if target.Hold = holdFor(m.currentSettings(), true); target.Hold {
		m.hold(state)
	}
	state.userServer = target.Server
	state.holdReconnect = false
	resetProbeStreak(state)
	state.probePending = false
	state.retryIndex = 0
	state.noFailures()
	state.status = Status{
		State:     "reconnecting",
		SinceUnix: time.Now().Unix(),
		Server:    target.Server,
		Protocol:  target.Protocol,
		Purpose:   state.selection.Home.Purpose,
	}
	m.hub.Publish("status", state.status)
	m.startAttempt(state, target)
}

func (m *Manager) setChoice(state *actorState, target engine.Target) {
	state.selection = engine.Selection{}
	if m.engine != nil {
		if selected, ok := m.engine.Select(target); ok {
			state.selection = selected
		}
	}
	state.roundFailures = make(map[string]int)
	state.deadPath = ""
	state.whitelistManual = target.Server != "" && target.Server != "auto" && state.selection.Home.Purpose == profile.PurposeWhitelist
	state.status.Purpose = state.selection.Home.Purpose
	state.status.WhitelistByRule = false
	state.status.WhitelistHint = false
}

func (m *Manager) setPurpose(state *actorState, target engine.Target) {
	state.status.Purpose = ""
	if m.engine != nil {
		if selected, ok := m.engine.Select(target); ok {
			state.status.Purpose = selected.Home.Purpose
		}
	}
}

func (m *Manager) subscriptionsChanged(state *actorState) {
	hadHint := state.status.WhitelistHint
	state.status.WhitelistHint = false
	if !state.status.WhitelistByRule {
		choice := state.target
		if state.userServer != "" {
			choice.Server = state.userServer
		}
		m.setChoice(state, choice)
		m.setPurpose(state, state.target)
	}
	if hadHint {
		m.hub.Publish("status", state.status)
	}
	go m.history.Flush() // the moves of a subscription that was removed go from the disk now
	if m.auto.Paths != nil && m.auto.PathIDs != nil {
		// the ids come from the subscriptions' parsed profiles: not work for the actor
		go func() { m.auto.Paths.Keep(m.auto.PathIDs()) }()
	}
	if m.comeBack(state) {
		return
	}
	if state.status.State == "reconnecting" && waits(state) && m.enrolledAt(state, state.userServer).After(state.refused.at) {
		state.status.Error = "" // the key that was refused is not the device's any more: no reason to wait the pause out
		m.retry(state)
		return
	}
	if state.status.State == "connected" && m.engine != nil && m.engine.Stale() {
		m.reconnectRoute(state, m.currentSettings()) // the path this tunnel runs on is another one now, or gone
	}
}

// comeBack connects again where the subscription's own word had ended the session (it ran out, the device was taken off,
// the key was refused), once a change of it names the chosen path again, for whoever left the VPN on (last_on). A session
// the person ended is "off", or held by the kill switch with no endedBy, and stays so.
func (m *Manager) comeBack(state *actorState) bool {
	ended := state.status.State == "error" || state.status.State == "blocked"
	code := state.status.Error
	if code == "kill_switch" {
		code = state.endedBy
	}
	configured := m.currentSettings()
	if m.engine == nil || !ended || !subscriptionEnded(code) && (code == "" || !state.renewed) || !configured.LastOn || configured.Mode == "bypass" {
		return false
	}
	target := state.target
	target.Server = state.userServer // not where "next" had moved the session
	if _, ok := m.engine.Select(target); !ok {
		state.refused.Paths = "" // gone: whatever comes back is new, the same key too
		return false
	}
	if code != "no_subscription" && !m.worthAnother(state, target) {
		return false
	}
	slog.Info("subscription: the path is there again, connecting")
	// Left by the reconnect that ended the session. Whether this one holds the network is for connect to say: a session that
	// is blocked goes on held by the kill switch, one that ended in an error has left the network open.
	state.holdReconnect = false
	_, _ = m.connect(state, target, true)
	state.renewed = true
	return true
}

// missedChange is for a subscription that changed while the attempt that has just ended the session ran: its signal found
// nothing to do. The next attempt goes by the subscription as it is now, so this ends with it.
func (m *Manager) missedChange(state *actorState) {
	if m.SubState == nil || state.status.State != "error" && state.status.State != "blocked" {
		return
	}
	target := state.target
	target.Server = state.userServer
	if now := m.SubState(target); now.Paths != state.refused.Paths || now.Plan != state.refused.Plan {
		m.comeBack(state)
	}
}

// worthAnother says whether a key that was refused may be taken now. A renewal keeps the path and the key, and the server
// may refuse a key before the panel says that the subscription ended, or take it again only after the panel says it was
// renewed. So: the paths are not the same; or the plan is another one, or valid again; or, with nothing new, a refresh
// went through since the last attempt and that is refusalRetry ago. Any other signal is not worth an attempt.
func (m *Manager) worthAnother(state *actorState, target engine.Target) bool {
	if m.SubState == nil {
		return true
	}
	last, now := &state.refused, m.SubState(target)
	if now.Paths != last.Paths {
		return true
	}
	if !now.Valid {
		last.Valid = false // the same plan, valid again later, is a renewal
		return false
	}
	return now.Plan != last.Plan || !last.Valid || now.Synced > last.at.Unix() && time.Since(last.at) >= m.timing.refusalRetry
}

// enrolledAt is when the device was enrolled in the subscription of a server of the session (SubState.Enrolled).
func (m *Manager) enrolledAt(state *actorState, server string) time.Time {
	if m.SubState == nil {
		return time.Time{}
	}
	target := state.target
	target.Server = server
	return m.SubState(target).Enrolled
}

// lateKey says whether a refusal may only mean that the server has not heard of the key yet, and how long to wait before
// the next attempt: the panel has just enrolled this device, and it tells the app before the servers. The attempts are few
// and counted for the enrolment, whoever began them; after them, and with any older key, a refusal is a refusal. Auto
// takes another path meanwhile, whose server may know the key already.
func (m *Manager) lateKey(state *actorState, code, failed string) (time.Duration, bool) {
	if code != "auth_rejected" {
		state.latePaths = nil // another server does not answer: those that refused may know the key by now
		return 0, false
	}
	server := failed // the subscription is that of the server that refused
	if server == "" {
		server = state.userServer
	}
	enrolled := m.enrolledAt(state, server)
	if enrolled.After(state.enrolled) {
		state.enrolled, state.lateTries = enrolled, 0
	}
	pauses := m.timing.lateKeyPauses
	if enrolled.IsZero() || state.lateTries >= len(pauses) || time.Since(enrolled)+pauses[state.lateTries] > m.timing.lateKeyWindow {
		state.latePaths = nil
		return 0, false
	}
	pause := pauses[state.lateTries]
	state.lateTries++
	if isAuto(state.userServer) && failed != "" {
		state.latePaths = append(state.latePaths, failed)
		if !slices.ContainsFunc(state.selection.Order, func(path string) bool { return !slices.Contains(state.latePaths, path) }) {
			state.latePaths = nil // all have refused it: from the quickest again
		}
	}
	return pause, true
}

// subscriptionEnded says whether a session's last error is the subscription's own word: it names no path, or its key is
// refused.
func subscriptionEnded(code string) bool { return code == "no_subscription" || code == "auth_rejected" }

func (m *Manager) startAttempt(state *actorState, target engine.Target) {
	previousDone := state.workerDone
	state.generation++
	generation := state.generation
	ctx, cancel := context.WithCancel(context.Background())
	refreshing, stopRefresh := context.WithCancel(context.Background())
	state.runCancel = func() { cancel(); stopRefresh() }
	state.runAgain, state.runHolds, state.runReapply = cancel, target.Hold, false
	target.Avoid = append(avoidedPaths(state.roundFailures), state.latePaths...) // only Auto looks at it
	target.Prefer, state.prefer = state.prefer, ""                               // set by a move of the session; the memory may name one in its place
	// the memory may name a path to go to at once, but only before this round has failed once
	var known []auto.Path
	if m.auto.Paths != nil && len(state.roundFailures) == 0 {
		for _, id := range state.selection.Order {
			known = append(known, auto.Path{ID: id, Via: state.selection.Via[id]})
		}
	}
	state.connectAttempts++
	state.target = target
	state.routeSettings = m.currentSettings()
	state.attemptPath = m.routePath(state.routeSettings, target, "")
	if state.status.Step != string(engine.StepResolve) {
		state.status.Step, state.status.StepUnix = string(engine.StepResolve), time.Now().Unix()
		m.hub.Publish("status", state.status)
	}
	done := make(chan struct{})
	state.workerDone = done
	pick, home := state.fastest, target
	refreshFirst := state.refreshFirst
	state.refreshFirst = false
	home.Server, home.Avoid = state.userServer, nil // Fastest leaves out Target.Avoid now: the pick of a named server never did
	go func() {
		defer close(done)
		defer stopRefresh()
		if previousDone != nil {
			<-previousDone
		}
		if refreshFirst && m.BeforeConnect != nil {
			m.BeforeConnect(refreshing, target)
		}
		netKey, netKind := m.auto.consult(&target, known)
		// the pick takes up to a few seconds of handshakes, which the actor must not wait for
		var picked string
		if pick {
			if picked = m.fastest(ctx, home, target.Server); picked != "" {
				target.Server = picked
			}
		}
		if err := ctx.Err(); err != nil {
			return
		}
		found := refusal{at: time.Now()}
		if m.SubState != nil {
			found.SubState = m.SubState(home)
		}
		configured := m.currentSettings()
		info, err := m.engine.Start(ctx, target, func(step engine.Step) {
			select {
			case m.commands <- attemptStep{generation: generation, step: step}:
			case <-ctx.Done():
			case <-m.done:
			}
		})
		select {
		case m.commands <- attemptResult{generation: generation, info: info, err: err, server: picked, net: netKey, kind: netKind, prefer: target.Prefer, refused: found, hold: target.Hold, settings: configured}:
		case <-m.done:
		}
	}()
}

func (m *Manager) startProbe(state *actorState) {
	previousDone := state.workerDone
	state.generation++
	generation := state.generation
	ctx, cancel := context.WithCancel(context.Background())
	state.probeCancel = cancel
	done := make(chan struct{})
	state.workerDone = done
	go func() {
		defer close(done)
		if previousDone != nil {
			<-previousDone
		}
		if err := ctx.Err(); err != nil {
			return
		}
		started := time.Now()
		err := m.engine.Probe(ctx)
		result := probeResult{generation: generation, at: time.Now(), took: time.Since(started), received: m.engine.Received(), err: err}
		select {
		case m.commands <- result:
		case <-m.done:
		}
	}()
}

func (m *Manager) networkChanged(state *actorState, reason string, asleep time.Duration, now time.Time) {
	m.loginMoved(state)
	active := state.status.State == "connected" || state.status.State == "connecting" || state.status.State == "reconnecting"
	if !active {
		if m.networkBack(state) {
			m.hub.Publish("status", state.status)
		}
		return
	}
	state.lastNetworkEvent = now
	m.troubled(state, reason, asleep)
	resetProbeStreak(state)
	state.probePending = false
	if asleep >= m.longSleepThreshold {
		// held only if the kill switch says so: "off" must not cut the internet when the server is out of reach
		m.beginReconnect(state, false)
		return
	}
	if state.status.State == "connected" {
		if state.probeCancel != nil {
			state.probePending = true
		} else {
			m.startProbe(state)
		}
	} else if waits(state) {
		// The network is another one now: how long the old one was silent says nothing about it. Found live: the adapter
		// came back after three minutes, the attempt made at once failed (no name service yet), and the next waited the
		// 30 s that the dead network had earned.
		state.retryIndex = 0
		m.retry(state)
	}
}

// networkBack takes "offline" off a bypass that did not start once there is a network: the reason is not true any more.
// The failure stays, and nothing is started: that is the person's to do. It says whether the status has changed.
func (m *Manager) networkBack(state *actorState) bool {
	if state.status.State != "error" || state.status.Route != "bypass" || state.status.Error != "offline" {
		return false
	}
	network, ok := m.engine.(interface{ Online() bool })
	if !ok || !network.Online() {
		return false
	}
	state.status.Error = ""
	return true
}

// waits says whether the session is between two attempts: "reconnecting", or "connecting" after a refusal of lateKey.
func waits(state *actorState) bool {
	return state.runCancel == nil && (state.status.State == "reconnecting" || state.status.State == "connecting")
}

// retry makes the next attempt of a session that waits. A first connect goes on as open as it was.
func (m *Manager) retry(state *actorState) {
	target := state.target
	if state.status.State == "reconnecting" {
		target.Hold = m.retryHold(state, m.currentSettings())
	}
	if target.Hold && m.engine != nil { // the kill switch may have changed in the pause
		m.hold(state)
	}
	m.startAttempt(state, target)
}

func (m *Manager) beginReconnect(state *actorState, hold bool) {
	if state.status.State != "connected" && state.status.State != "connecting" && state.status.State != "reconnecting" {
		return
	}
	state.holdReconnect = state.holdReconnect || hold
	target := state.target
	target.Hold = m.retryHold(state, m.currentSettings())
	if state.runCancel != nil {
		state.runCancel()
		state.runCancel = nil
	}
	if target.Hold && m.engine != nil {
		m.hold(state)
	}
	if state.probeCancel != nil {
		state.probeCancel()
		state.probeCancel = nil
	}
	state.probePending = false
	resetProbeStreak(state)
	if m.autoOwn(state) {
		m.noteDeath(state)
	}
	m.endLive(state)
	if state.status.State == "connected" {
		state.deadPath = state.status.ServerID
		state.left = leftPath{MovePath: state.up, reason: "session_lost"}
	}
	state.status.State = "reconnecting"
	state.status.Step = ""
	state.status.Route = ""
	state.status.Auto, state.status.Reason = false, ""
	state.status.Error = ""
	state.status.SinceUnix = time.Now().Unix()
	state.retryIndex = 0
	state.noFailures()
	m.hub.Publish("status", state.status)
	m.startAttempt(state, target)
}

const receivedAliveThreshold uint64 = 1024

func receivedSince(start, current uint64) uint64 {
	if current < start {
		return 0
	}
	return current - start
}

func resetProbeStreak(state *actorState) {
	state.probeFailures = 0
	state.probeStreakStart = time.Time{}
	state.probeReceivedStart = 0
}

func probeIsDead(now, streakStart time.Time, receivedAtStart, receivedNow uint64, lastNetworkEvent time.Time, failures int, failureWindow, eventGrace time.Duration) bool {
	if failures == 0 || streakStart.IsZero() || receivedSince(receivedAtStart, receivedNow) >= receivedAliveThreshold {
		return false
	}
	if !lastNetworkEvent.IsZero() {
		age := now.Sub(lastNetworkEvent)
		if age >= 0 && age < eventGrace && failures >= 2 {
			return true
		}
	}
	return now.Sub(streakStart) >= failureWindow
}

// stop ends the session. shut: the network has just been closed for it, and is not to be closed once more: that may fail.
func (m *Manager) stop(state *actorState, shut bool) {
	if state.runCancel != nil {
		state.runCancel()
		state.runCancel = nil
	}
	if state.probeCancel != nil {
		state.probeCancel()
		state.probeCancel = nil
	}
	state.login.dropLogin()
	always := m.currentSettings().KillSwitchNow() == "always"
	held := shut || m.engine != nil && always && m.hold(state)
	m.endLive(state)
	state.nextReason, state.prefer, state.returned = "", "", false
	state.left, state.up = leftPath{}, MovePath{}
	state.generation++
	if held {
		state.status = Status{State: "blocked", SinceUnix: time.Now().Unix(), Error: "kill_switch"}
	} else {
		// A refused Hold has opened what does not close the network. If it left anything, that may: with "always" only the
		// person's change of the setting takes it away.
		if m.engine != nil && !(always && m.canHold()) {
			m.engine.Stop()
		}
		state.status = Status{State: "off"}
		state.target = engine.Target{}
	}
	resetProbeStreak(state)
	state.probePending = false
	state.retryIndex = 0
	state.noFailures()
	state.holdReconnect = false
	state.bootConnect = false
	state.endedBy, state.renewed = "", false
	m.hub.Publish("status", state.status)
}

const closeEvery = 2 * time.Second

func (m *Manager) canHold() bool {
	able, ok := m.engine.(interface{ SupportsHold() bool })
	return !ok || able.SupportsHold()
}

// hold closes the network and says whether it is closed. If not, the status says so and closeAgain goes on trying.
func (m *Manager) hold(state *actorState) bool {
	held := m.engine.Hold()
	state.unclosed = !held && m.canHold()
	return held
}

// wantsClosed is asked while the network is open against the setting: it may have changed, or the session gone.
func (m *Manager) wantsClosed(state *actorState) bool {
	switch configured := m.currentSettings(); {
	case state.status.State == "connected" || state.status.State == "sign_in" || state.status.State == "paused":
		return false
	case configured.KillSwitchNow() == "always":
		return true
	case state.status.State == "off" || state.status.Error == "no_subscription":
		return false
	default:
		return configured.KillSwitchNow() != "off"
	}
}

// syncClosed makes the status say it and keeps the tries going; called with syncLogin, after every command.
func (m *Manager) syncClosed(state *actorState) {
	if state.unclosed && !m.wantsClosed(state) {
		state.unclosed = false
		if state.status.State == "off" || state.status.State == "error" {
			m.engine.Stop() // the rules that were perhaps left, see stop
		}
	}
	if !state.unclosed {
		state.closeTick = nil
	} else if state.closeTick == nil {
		state.closeTick = time.After(closeEvery)
	}
	unsure, ok := m.engine.(interface{ PerhapsClosed() bool })
	if perhaps := state.unclosed && ok && unsure.PerhapsClosed(); state.status.CannotClose != state.unclosed || state.status.PerhapsClosed != perhaps {
		if state.unclosed && !state.status.CannotClose {
			slog.Warn("the network could not be closed, trying again")
		}
		state.status.CannotClose, state.status.PerhapsClosed = state.unclosed, perhaps
		m.hub.Publish("status", state.status)
	}
}

func (m *Manager) closeAgain(state *actorState) {
	state.closeTick = nil
	if !m.wantsClosed(state) || state.runCancel != nil || !m.hold(state) { // an attempt closes it by itself, and says so
		return
	}
	slog.Info("the network is closed now")
	switch state.status.State {
	case "off":
		state.status = Status{State: "blocked", SinceUnix: time.Now().Unix(), Error: "kill_switch"}
	case "error":
		state.status.State = "blocked"
	}
	m.notePause(state)
	m.hub.Publish("status", state.status)
}

func (m *Manager) settingsChanged(state *actorState) {
	configured := m.currentSettings()
	if configured.WhitelistAuto && state.status.WhitelistHint && !state.status.WhitelistByRule && !state.whitelistManual && state.selection.Whitelist != "" {
		m.chooseWhitelist(state)
		m.hub.Publish("status", state.status)
	}
	routeSettingsChanged := state.routeSettings.RouteMode != configured.RouteMode || state.routeSettings.RouteRegion != configured.RouteRegion
	// The adapter takes its DNS and MTU when it is configured, so a new value needs a new attempt, held like a path change.
	// The bypass takes no DNS of the person's: its questions go to the chain of resolvers.
	adapterChanged := state.routeSettings.DNS != configured.DNS && configured.Mode != "bypass" || state.routeSettings.MTU != configured.MTU
	// A hold for another DNS, MTU or path goes when the person turns the kill switch off; one that begins now ends with its
	// attempt.
	turnedOff := configured.KillSwitchNow() == "off" && state.routeSettings.KillSwitchNow() != "off"
	switch state.status.State {
	case "connected":
		path := m.routePath(configured, state.target, state.status.Protocol)
		if state.attemptPath != "" && path != state.attemptPath || adapterChanged {
			m.reconnectRoute(state, configured)
		} else {
			state.routeSettings = configured
			state.attemptPath = path
			if m.routes.Effective != nil {
				if route := m.routes.Effective(configured); route != state.status.Route {
					state.status.Route = route
					m.hub.Publish("status", state.status)
				}
			}
			if m.engine != nil {
				m.engine.Reapply()
			}
		}
	case "connecting", "reconnecting":
		switched := state.routeSettings.KillSwitchNow() != configured.KillSwitchNow()
		path := m.routePath(configured, state.target, "")
		// not attemptPath: that is of the server the last attempt went to, and the next one may go to another (serverDown)
		if state.attemptPath != "" && path != m.routePath(state.routeSettings, state.target, "") || adapterChanged {
			m.reconnectRoute(state, configured)
		} else {
			state.routeSettings = configured
			state.attemptPath = path
		}
		if turnedOff {
			state.holdReconnect = false
		}
		// Auto's next path in a first connect goes on with this target: as open as the attempt before it, unless "always" came
		// meanwhile. A connect itself changes settings (last_on), so this runs in nearly every one.
		wasHeld := state.target.Hold
		state.target.Hold = state.holdReconnect || holdFor(configured, state.target.Hold || state.status.State == "reconnecting" && !state.bootConnect)
		before := state.runCancel
		wasRunning := before != nil
		// An attempt that begins again leaves the refresh of the subscription to go on; a disconnect ends that one as well.
		both := func(first, second context.CancelFunc) context.CancelFunc { return func() { first(); second() } }
		state.runReapply = state.runReapply || wasRunning && switched
		if configured.KillSwitchNow() == "always" && wasRunning && state.runHolds {
			if switched && m.engine != nil {
				m.engine.Reapply() // its tunnel may have opened the network by "off"
			}
		} else if configured.KillSwitchNow() == "always" {
			// Closed now, not when the next attempt begins. Hold takes the place of an attempt that runs with the network open,
			// so that one begins again.
			if wasRunning {
				state.runAgain()
				state.runCancel = nil
			}
			if m.engine != nil {
				m.hold(state)
			}
			if wasRunning {
				state.connectAttempts--
				state.prefer = state.target.Prefer
				m.startAttempt(state, state.target)
				state.runCancel = both(before, state.runCancel)
			}
		}
		if configured.KillSwitchNow() == "off" && !state.holdReconnect && (state.status.State == "reconnecting" || wasHeld) {
			if wasRunning {
				state.runAgain()
				state.runCancel = nil
			}
			if m.engine != nil {
				m.engine.Stop()
			}
			if wasRunning {
				m.startAttempt(state, state.target)
				state.runCancel = both(before, state.runCancel)
			}
		}
	case "off", "error":
		// The bypass is not wanted any more: that it did not start must not stand where it is said that the network is closed, or
		// cannot be.
		over := configured.KillSwitchNow() == "always" && state.status.State == "error" && state.status.Route == "bypass"
		if over {
			state.status = Status{State: "off"}
			state.target, state.up = engine.Target{}, MovePath{}
		}
		if configured.KillSwitchNow() == "always" && m.engine != nil && m.hold(state) {
			if subscriptionEnded(state.status.Error) || state.renewed {
				state.endedBy = state.status.Error
			}
			state.status = Status{State: "blocked", SinceUnix: time.Now().Unix(), Error: "kill_switch"}
			m.notePause(state)
			m.hub.Publish("status", state.status)
		} else if over {
			m.hub.Publish("status", state.status)
		} else if state.status.State == "error" && configured.KillSwitchNow() != "always" && state.routeSettings.KillSwitchNow() == "always" && m.engine != nil {
			m.engine.Stop() // a network that "always" held is "blocked", not "error": this only makes sure
		}
	case "blocked":
		if state.status.Error == "no_subscription" && configured.KillSwitchNow() != "always" ||
			state.status.Error != "kill_switch" && configured.KillSwitchNow() == "off" {
			// Only "always" holds the network for a session with nothing to connect to, and "off" holds it for none: not after
			// a change of the DNS or the MTU either, whose hold was for the attempt.
			if m.engine != nil {
				m.engine.Stop()
			}
			state.holdReconnect = false
			state.status.State = "error"
			m.hub.Publish("status", state.status)
		} else if state.status.Error == "kill_switch" && configured.KillSwitchNow() != "always" {
			if m.engine != nil {
				m.engine.Stop()
			}
			state.generation++
			if state.endedBy != "" { // the hold only covered the end of the session: the person has not switched the VPN off
				state.status, state.endedBy = Status{State: "error", SinceUnix: time.Now().Unix(), Error: state.endedBy}, ""
				m.notePause(state)
			} else {
				state.status = Status{State: "off"}
				state.target, state.up = engine.Target{}, MovePath{}
			}
			m.hub.Publish("status", state.status)
		} else if configured.KillSwitchNow() == "always" && m.engine != nil {
			m.engine.Reapply()
		}
	}
	if routeSettingsChanged && configured.RouteMode == "smart" && (configured.RouteRegion == "" || configured.RouteRegion == "auto") && m.routes.Refresh != nil {
		go m.routes.Refresh(m.SettingsChanged)
	}
	m.publishRoutes(state)
}

func (m *Manager) reconnectRoute(state *actorState, configured settings.Settings) {
	target := state.target
	hold := configured.Mode != "bypass" // the bypass never holds the network: there is no tunnel to leak around
	// An engine that cannot hold may restart openly only when the setting explicitly permits it.
	supportsHold := m.canHold()
	if !supportsHold && configured.KillSwitchNow() == "off" {
		hold = false
	}
	target.Hold = hold
	wasConnected := state.status.State == "connected"
	wasHeld := state.holdReconnect
	state.holdReconnect = hold
	state.routeSettings = configured
	if state.runCancel != nil {
		state.runCancel()
		state.runCancel = nil
	}
	if m.engine != nil && hold && (wasConnected || !wasHeld) {
		m.hold(state)
	}
	if state.probeCancel != nil {
		state.probeCancel()
		state.probeCancel = nil
	}
	m.endLive(state)
	if !hold && !supportsHold && m.engine != nil {
		m.engine.Stop()
	}
	if wasConnected {
		state.status.State = "reconnecting"
		state.status.SinceUnix = time.Now().Unix()
		state.status.Error = ""
		state.status.Step = ""
		state.status.Route = ""
		state.status.Auto, state.status.Reason = false, ""
		m.hub.Publish("status", state.status)
	}
	state.retryIndex = 0
	state.noFailures()
	m.startAttempt(state, target)
}

// serverDown counts a failed reconnect attempt. After two failures, "next" walks the round and "fastest" checks its
// other paths. The backoff goes on as it was. Auto does neither: it picks its path itself at every attempt, away from
// the paths that failed twice (Target.Avoid), so only the round is kept here. A tunnel that came up and carried nothing
// (verify_failed) is not tried again at once: one such failure is two.
func (m *Manager) serverDown(state *actorState, failedServer, code string) {
	if state.status.WhitelistByRule {
		return
	}
	if state.returned {
		// the return from the path for allowlists failed: back to it at once, not through a round of the ordinary paths
		state.returned = false
		m.chooseWhitelist(state)
		return
	}
	state.failures++
	configured := m.currentSettings()
	mode := configured.OnServerDown
	if !state.whitelistManual && failedServer != "" {
		for _, server := range state.selection.Order {
			if server == failedServer {
				state.roundFailures[server]++
				if code == "verify_failed" {
					state.roundFailures[server] = max(state.roundFailures[server], 2)
				}
				break
			}
		}
	}
	if m.roundFailed(state) {
		if !state.whitelistManual && state.selection.Whitelist != "" {
			if configured.WhitelistAuto {
				m.chooseWhitelist(state)
				return
			}
			state.status.WhitelistHint = true
		}
		state.roundFailures = make(map[string]int)
	}
	if isAuto(state.userServer) {
		return
	}
	if state.failures < 2 {
		return
	}
	if mode == "reconnect" && !configured.WhitelistAuto {
		// only this server is tried in this mode: its two failures are all there is to learn
		m.offerWhitelist(state)
	}
	if mode == "fastest" {
		state.fastest = true
		return
	}
	// "reconnect" keeps to its server; it walks the round only when the switch is on and the round has a marked path to
	// end at.
	if mode != "next" && !(configured.WhitelistAuto && mode == "reconnect" && state.selection.Whitelist != "") {
		return
	}
	chosen := state.target
	chosen.Server = state.userServer
	if next, ok := m.engine.Next(chosen, state.target.Server); ok {
		state.target.Server = next
		state.status.Server = next
		state.failures = 0
		m.setPurpose(state, state.target)
	}
}

func isAuto(server string) bool { return server == "" || server == "auto" }

// avoidedPaths are the paths that failed twice in this round, for Target.Avoid.
func avoidedPaths(failures map[string]int) []string {
	var avoid []string
	for server, n := range failures {
		if n >= 2 {
			avoid = append(avoid, server)
		}
	}
	slices.Sort(avoid)
	return avoid
}

// A first connect of Auto whose path fails for the path's own reasons goes on to another path at once (no backoff, no
// error shown) for a few attempts and a little while: a person who pressed Connect does not want to read an error
// because the first of several paths was blocked.
const (
	firstConnectAttempts = 4
	firstConnectWindow   = 40 * time.Second
)

// nextPath marks the failed path and starts the next attempt, which Auto will take elsewhere. It does nothing (false)
// unless this is such a connect with a path left to try; the usual handling of the failure follows then.
func (m *Manager) nextPath(state *actorState, code, failed string) bool {
	if state.status.State != "connecting" || !isAuto(state.userServer) || state.status.WhitelistByRule || failed == "" ||
		code != "server_not_found" && code != "no_server_answers" && code != "verify_failed" ||
		state.connectAttempts >= firstConnectAttempts || time.Since(state.connectStarted) >= firstConnectWindow ||
		!slices.ContainsFunc(state.selection.Order, func(server string) bool { return server != failed && state.roundFailures[server] < 2 }) {
		return false
	}
	state.roundFailures[failed] = 2
	m.startAttempt(state, state.target)
	return true
}

// offerWhitelist raises the hint "the ordinary servers do not answer": an ordinary server was asked for, it failed for
// a reason of the network (not a refused account), and the subscription has a path for allowlists.
// ponytail: a connect that fails outright only offers, also with the switch on: the switch acts on a session that was
// up and lost its servers. Starting the marked path from a failed first connect is the upgrade.
func (m *Manager) offerWhitelist(state *actorState) {
	if state.whitelistManual || state.status.WhitelistByRule || state.selection.Whitelist == "" || state.selection.Home.Purpose == profile.PurposeWhitelist {
		return
	}
	state.status.WhitelistHint = true
}

func (m *Manager) roundFailed(state *actorState) bool {
	if state.whitelistManual || len(state.selection.Order) == 0 {
		return false
	}
	for _, server := range state.selection.Order {
		if state.roundFailures[server] < 2 {
			return false
		}
	}
	return true
}

func (m *Manager) chooseWhitelist(state *actorState) {
	if state.selection.Whitelist == "" || state.whitelistManual {
		return
	}
	// The session stays here while an Auto with a memory has the background probes (watchWhitelist) to tell when an ordinary
	// path answers again, and then goes back (returnNow). Without a memory it stays until the person reconnects or picks
	// another server. ponytail: the probes prove a handshake, not data; the check of data after the return does the rest.
	state.whitelistSince, state.returned = m.auto.now(), false
	state.target.Server = state.selection.Whitelist
	state.status.Server = state.selection.Whitelist
	state.status.ServerID = ""
	state.status.Purpose = profile.PurposeWhitelist
	state.status.WhitelistByRule = true
	state.status.WhitelistHint = false
	state.failures, state.fastest = 0, false
	state.roundFailures = make(map[string]int)
}

// fastest is the quickest other server of the round, or Next's pick when none answers; "" when there is neither.
func (m *Manager) fastest(ctx context.Context, home engine.Target, except string) string {
	if server, ok := m.engine.Fastest(ctx, home, except); ok {
		return server
	}
	server, _ := m.engine.Next(home, except)
	return server
}

// settingsUsed: the engine reads the settings itself, moments after the session did, and the route it came up with tells
// the mode it found ("all", "selected", "smart", "smart:<region>", "bypass"). An engine that tells none has the session's.
func settingsUsed(configured settings.Settings, route string) settings.Settings {
	switch mode, _, _ := strings.Cut(route, ":"); mode {
	case "bypass":
		configured.Mode = "bypass"
	case "all", "selected", "smart":
		configured.Mode, configured.RouteMode = "vpn", mode
	}
	return configured
}

func (m *Manager) publishRoutes(state *actorState) {
	if m.routes.Snapshot == nil {
		return
	}
	routes := m.routes.Snapshot()
	objectChanged := !m.hasRoutes || !reflect.DeepEqual(m.lastRoutes, routes)
	m.lastRoutes, m.hasRoutes = routes, true
	if objectChanged {
		m.hub.Publish("routes", routes)
	}
}

func (m *Manager) routePath(configured settings.Settings, target engine.Target, protocol string) string {
	if m.routes.Path == nil {
		return ""
	}
	return m.routes.Path(configured, target, protocol)
}

func (m *Manager) currentSettings() settings.Settings {
	if m.getSettings == nil {
		return settings.Defaults()
	}
	return m.getSettings()
}

// retryHold: a retry holds the network as a reconnect does, except one of the service's own boot connect, which stays
// as open as that connect was.
func (m *Manager) retryHold(state *actorState, configured settings.Settings) bool {
	return state.holdReconnect || holdFor(configured, !state.bootConnect)
}

func holdFor(configured settings.Settings, reconnecting bool) bool {
	return configured.KillSwitchNow() == "always" || reconnecting && configured.KillSwitchNow() != "off"
}

func (m *Manager) backoffAt(index int) time.Duration {
	if index >= len(m.backoff) {
		return m.backoff[len(m.backoff)-1]
	}
	return m.backoff[index]
}

// stillPatient: a refused key during a reconnect is retried like any failure until the refusals have lasted
// refusalPatience without one success. Only the key's refusal: the other fatal codes do not pass with time.
func (m *Manager) stillPatient(state *actorState, code string) bool {
	if code != "auth_rejected" {
		return false
	}
	if state.refusedSince.IsZero() {
		state.refusedSince = time.Now()
	}
	return time.Since(state.refusedSince) < m.refusalPatience
}

// bootRetryCode: the failures a boot connect waits out; the network is not there (yet).
func bootRetryCode(code string) bool {
	return code == "offline" || code == "server_not_found" || code == "no_server_answers" || code == "no_ipv6"
}

func fatalReconnectCode(code string) bool {
	switch code {
	case "auth_rejected", "no_subscription", "unsupported_os", "kill_switch_unsupported":
		return true
	default:
		return false
	}
}

// DebugRoutes reads the optional engine's fixed diagnostic route list.
func (m *Manager) DebugRoutes() []engine.DebugRoute {
	if source, ok := m.engine.(interface{ DebugRoutes() []engine.DebugRoute }); ok {
		return source.DebugRoutes()
	}
	return nil
}
