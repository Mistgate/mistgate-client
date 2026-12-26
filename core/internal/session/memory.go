package session

import (
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/auto"
	"github.com/mistgate/mistgate-client/core/internal/engine"
)

// AutoMemory is what Auto remembers from one connection to the next (package auto). The zero value remembers nothing.
type AutoMemory struct {
	Paths *auto.Memory
	// NetworkKey names the network the machine is on (diag.NetworkKey with the memory's salt); "" when there is none.
	// It reads the routing table and asks the network for nothing, but it still runs in an attempt's goroutine, not in
	// the actor.
	NetworkKey func() (key, kind string)
	// PathIDs are the ids of every path of every subscription: what Keep leaves in the memory.
	PathIDs func() []string
	Now     func() time.Time // time.Now when nil
}

func (a AutoMemory) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// consult adds what the memory knows of this network to an attempt of Auto: the paths in quarantine to avoid, and the
// known good path to go to at once (candidates is nil when the round has already failed once: then it is a race).
// It returns the key and kind of the network. Runs in the attempt's goroutine.
func (a AutoMemory) consult(target *engine.Target, candidates []auto.Path) (key, kind string) {
	if a.Paths == nil || a.NetworkKey == nil {
		return "", ""
	}
	key, kind = a.NetworkKey()
	if !isAuto(target.Server) {
		return key, kind
	}
	now := a.now()
	avoid := slices.Concat(target.Avoid, a.Paths.Avoid(key, now))
	slices.Sort(avoid)
	target.Avoid = slices.Compact(avoid)
	if len(candidates) != 0 {
		target.Prefer, _ = a.Paths.Known(key, candidates, now)
	}
	return key, kind
}

// pathUp notes a connection that came up: the path worked in this network, and the status says how Auto came to it. The
// actor calls it; the memory only takes its own lock, and the file is written from another goroutine.
func (m *Manager) pathUp(state *actorState, r attemptResult) {
	path := r.info.ServerID
	m.beginLive(state, r.net)
	var rtt int64
	if r.net != "" && path != "" && m.engine != nil {
		// ponytail: the engine knows the round trip of a path only for AmneziaWG at this point; the others are noted
		// at the first good health probe (see noteRTT). Unknown is 0.
		rtt = m.engine.Stats().RTTMS
		m.auto.Paths.Success(r.net, path, int(rtt), m.auto.now())
		state.autoNet, state.autoPath = r.net, path
	}
	state.status.Auto, state.status.Reason = false, ""
	if state.up.ID != path {
		state.status.Switched = nil // it tells of the move to the path before this one; this move has its own note, or none
	}
	if isAuto(state.target.Server) && r.info.Route != "bypass" {
		// back on the path the connection died on (the network went and came back) is no failover, whatever failed meanwhile
		back := state.deadPath != "" && state.deadPath == path
		failover := !back && (len(state.roundFailures) > 0 || state.deadPath != "")
		state.status.Auto = true
		state.status.Reason = autoReason(r.prefer, path, len(state.selection.Order), failover)
		switch {
		case back:
			state.status.Reason = "known"
		case state.deadPath != "":
			state.status.Reason = "failover" // the memory may have named the new path, but it is there because the old one died
		}
		if state.nextReason != "" {
			state.status.Reason = state.nextReason
		}
		logPick(path, state.status.Reason, rtt, r.kind)
		// A move by choice left nothing that had failed. Where it did not come up and the session is back, the older note stands.
		if l := state.left; state.nextReason != "upgrade" && l.ID != "" && l.ID != path && state.pausing.mark.Up != path {
			state.status.Switched = &Switched{FromProtocol: l.Protocol, FromServer: l.Name, Reason: l.reason, Unix: time.Now().Unix()}
		}
	}
	m.noteMove(state, r.info)
	m.dropPause(state) // what was promised is kept
	state.nextReason, state.deadPath, state.left = "", "", leftPath{}
}

// noteMove puts the move to the path that is up now into the history: from the path that was up before, with why that one
// was left. Where the service went on from a named server that the person has just picked, it is from that server; else,
// where nothing was up, from the path that failed first. A first connect that nothing went wrong with is no move,
// nor is a pause that ends on the path it began on.
func (m *Manager) noteMove(state *actorState, info engine.Info) {
	if info.Route == "bypass" || info.ServerID == "" { // no server
		state.up = MovePath{}
		return
	}
	from, reason, by, left := state.up, "", "service", state.left
	// the service has gone on from what the person chose: on_server_down, or the rule for allowlists
	moved := state.target.Server != state.userServer
	if home := state.selection.Home; state.person && moved && !isAuto(state.userServer) && home.ServerID != "" {
		from = m.movePath(state, home)
	} else if from.ID == "" {
		from = left.MovePath
	}
	switch {
	case state.nextReason == "upgrade" && state.returned:
		reason = "return" // to an ordinary path: it answers again, nobody says that it is quicker
	case state.nextReason == "upgrade":
		reason = "upgrade"
	case left.ID == from.ID:
		reason = left.reason
	}
	if state.person && state.up.ID != "" && !moved {
		by = "person"
	}
	state.up, state.person = m.movePath(state, info), false
	if from.ID != "" && from.ID != info.ServerID && state.pausing.mark.Up != info.ServerID {
		m.history.add(from, state.up, reason, by, state.status.Auto)
	}
}

// movePath names a path for the history. One that a refresh has just taken out of the list is of the session's subscription.
func (m *Manager) movePath(state *actorState, info engine.Info) MovePath {
	path := m.history.pathOf(info.ServerID, info.Server, info.Protocol)
	if path.Sub == "" {
		path.Sub = state.target.Sub
	}
	return path
}

// noteRTT: the first good probe of a connection that came up, by when the engine has measured the path's round trip.
func (m *Manager) noteRTT(state *actorState) {
	if state.autoPath == "" {
		return
	}
	if rtt := m.engine.Stats().RTTMS; rtt > 0 {
		m.auto.Paths.Success(state.autoNet, state.autoPath, int(rtt), m.auto.now())
	}
	state.autoNet, state.autoPath = "", ""
}

// autoReason says why Auto took the path (the session's own moves say it themselves, see nextReason): "known" (the memory named it), "only" (the one candidate), "failover" (another
// path failed in this round, or the connection died on another path), else "fastest" (the race).
func autoReason(prefer, path string, candidates int, failover bool) string {
	switch {
	case prefer != "" && prefer == path:
		return "known"
	case candidates == 1:
		return "only"
	case failover:
		return "failover"
	}
	return "fastest"
}

// logPick is the one line of a connection that Auto made. The ring of the log keeps the message only, so the facts
// are in it; they are the path's id, the reason, the round trip in ms (0 when not known) and the kind of network.
func logPick(path, reason string, rttMS int64, kind string) {
	if kind == "" {
		kind = "other"
	}
	slog.Info("auto: pick path=" + path + " reason=" + reason + " ms=" + strconv.FormatInt(rttMS, 10) + " net=" + kind)
}
