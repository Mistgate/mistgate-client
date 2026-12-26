package engine

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-bypass/sets"
	"github.com/mistgate/mistgate-client/core/internal/geo"
)

// ErrBypassOff: the bypass is not on, so there is nothing to check. ErrBypassOffline: it is on, but there is no
// network to check on.
var (
	ErrBypassOff     = errors.New("bypass is off")
	ErrBypassOffline = &Failure{Code: "offline", Err: errors.New("no network")}
)

// Outcomes of a part or a site, as the window gets them. They are codes: they carry no name or address.
const (
	outSelf          = flow.OutSelf          // it opens as it is
	outBypass        = flow.OutBypass        // a strategy opens it
	outAddressClosed = flow.OutAddressClosed // no connection can be made to it
	outAllowlist     = flow.OutAllowlist     // everything is closed but the sites the network allows
	outExhausted     = flow.OutExhausted     // it connects, and no strategy of the list opened it
	outStalls        = flow.OutStalls        // the page begins and freezes, and no strategy of the list helped
	outNoAddress     = flow.OutNoAddress     // the name did not resolve
	outUnchecked     = "unchecked"
	outQUICOff       = "quic_off"    // QUIC to it is refused, so that the app falls to TCP
	outUnsupported   = "unsupported" // a part the library cannot act on yet
)

// bypassMaxSites is how many of the person's own sites one check takes.
const bypassMaxSites = 16

// BypassState is what the window shows of the bypass (bypass.get and the event bypass, docs/ipc.md).
type BypassState struct {
	Active    bool            `json:"active"`
	Set       BypassSet       `json:"set"`
	Network   BypassNetwork   `json:"network"`
	Allowlist bool            `json:"allowlist"`
	Check     BypassCheck     `json:"check"`
	Services  []BypassService `json:"services"`
	Sites     []BypassSite    `json:"sites"`
	Catalog   *sets.Catalog   `json:"catalog,omitempty"` // bypass.get only
}

type BypassSet struct {
	Seq      uint64 `json:"seq"`
	DateUnix int64  `json:"date_unix"`
}

type BypassNetwork struct {
	Kind        string `json:"kind"` // wifi, ethernet, mobile, other, or "" when not known
	Known       bool   `json:"known"`
	ChangedUnix int64  `json:"changed_unix"`
}

type BypassCheck struct {
	Running  bool  `json:"running"`
	First    bool  `json:"first"`
	Done     int   `json:"done"`
	Total    int   `json:"total"`
	LastUnix int64 `json:"last_unix"`
}

type BypassService struct {
	ID    string       `json:"id"`
	On    bool         `json:"on"`
	Parts []BypassPart `json:"parts"`
}

type BypassPart struct {
	ID string `json:"id"`
	BypassResult
}

type BypassSite struct {
	Site string `json:"site"`
	BypassResult
}

// BypassResult is what is known of a part or a site. Checking: a check is under way and has not reached it yet; the
// outcome is then still the previous one.
type BypassResult struct {
	Outcome  string `json:"outcome"`
	Strategy int    `json:"strategy,omitempty"`
	AtUnix   int64  `json:"at_unix,omitempty"`
	Checking bool   `json:"checking,omitempty"`
	Short    bool   `json:"short,omitempty"` // the last check read only the start of the page
}

// bypassRun is what a run of the bypass knows in RAM: the network it is on and the check made on it. The window's
// state is built from it and from the memory of the ladder.
//
// gen changes with every network and every check. What a check reports (record, finish) carries the gen it began with,
// and is dropped if the run has moved on: a check that is being cancelled cannot write into the state of the next.
// mu guards the fields and is held for nothing but them: no call goes out under it (the state is built from a copy).
type bypassRun struct {
	mu         sync.Mutex
	netGen     uint64
	tcp        map[flow.Target]tcpEvidence
	checkStart time.Time
	gen        uint64
	network    BypassNetwork
	allowlist  bool
	check      BypassCheck
	checking   map[flow.Target]struct{} // the targets of the check under way that are not ready
	found      map[flow.Target]flow.Found
	opened     map[flow.Target]time.Time // when the ladder last said a connection opened, for what the check found closed
}

// setNetwork is a new network: what was found on the last one is not about this one, and a check still reporting is
// of the last one.
func (r *bypassRun) setNetwork(kind string, known bool, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gen++
	r.netGen++
	r.tcp = nil
	r.network = BypassNetwork{Kind: kind, Known: known, ChangedUnix: unixOf(at)}
	r.allowlist, r.found, r.checking, r.opened = false, nil, nil, nil
	r.check = BypassCheck{}
}

// begin starts a check of the targets unless one is under way; it says whether it did, and the gen the check reports
// with. The results of the earlier check stay until each target is done again.
func (r *bypassRun) begin(first bool, targets []flow.Target) (gen uint64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.check.Running {
		return 0, false
	}
	r.gen++
	r.checkStart = time.Now()
	r.checking = make(map[flow.Target]struct{}, len(targets))
	for _, key := range targets {
		r.checking[key] = struct{}{}
	}
	r.check = BypassCheck{Running: true, First: first, Total: len(targets), LastUnix: r.check.LastUnix}
	return r.gen, true
}

// record is the result of one target of the check of generation gen.
func (r *bypassRun) record(gen uint64, found flow.Found) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.gen || !r.check.Running {
		return
	}
	if r.found == nil {
		r.found = map[flow.Target]flow.Found{}
	}
	// A short look sees the start of the page, which comes from a target that stalls too: it does not take that away.
	if opened := found.Outcome == flow.OutSelf || found.Outcome == flow.OutBypass; !opened || !found.Short || r.found[found.Target].Outcome != flow.OutStalls {
		r.found[found.Target] = found
		if found.Target.Service != "" {
			r.tcpResultLocked(found.Target, found.Outcome, r.checkStart, found.At)
		}
	}
	if _, waiting := r.checking[found.Target]; waiting {
		delete(r.checking, found.Target)
		r.check.Done++
	}
}

// finish ends the check of generation gen.
func (r *bypassRun) finish(gen uint64, at time.Time, allowlist bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.gen || !r.check.Running {
		return
	}
	r.check.Running, r.check.LastUnix, r.allowlist = false, unixOf(at), allowlist
	r.checking = nil
}

// confirm notes that the ladder opened a connection to a part or an own site, which is a better witness than a probe
// that found it closed before. e.Name is the entry of the person's sites the
// connection was for (the caller maps it). The ladder says it only when a result is new or a ladder was run, so a win that
// changes nothing is not heard, and a check's closed answer can stand for up to an hour (touchEach of the memory) after a
// connection opened the target; a limit of what the library tells.
func (r *bypassRun) confirm(e flow.Event) {
	if e.Kind != flow.EventOpened {
		return
	}
	key := openedKey(flow.Target{Service: e.Service, Part: e.Part, Site: e.Name})
	at := e.At
	if at.IsZero() {
		at = time.Now()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.opened == nil {
		r.opened = map[flow.Target]time.Time{}
	}
	r.opened[key] = at
}

// openedKey: an own site is told by the ladder in lower case.
func openedKey(t flow.Target) flow.Target {
	t.Site = strings.ToLower(strings.TrimSuffix(t.Site, "."))
	return t
}

// tcpEvidence keeps only timestamps for a service part, never a name.
type tcpEvidence struct{ failure, success time.Time }

func (r *bypassRun) tcpResultLocked(key flow.Target, outcome string, start, end time.Time) {
	if r.tcp == nil {
		r.tcp = make(map[flow.Target]tcpEvidence)
	}
	e := r.tcp[key]
	switch outcome {
	case flow.OutSelf, flow.OutBypass:
		if end.After(e.success) {
			e.success = end
		}
	case flow.OutAddressClosed, flow.OutExhausted, flow.OutStalls: // over TCP that freezes the app gets no further
		if start.After(e.failure) {
			e.failure = start
		}
	}
	r.tcp[key] = e
}

func (r *bypassRun) tcpResult(gen uint64, key flow.Target, outcome string, start, end time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.netGen == gen {
		r.tcpResultLocked(key, outcome, start, end)
	}
}

func (r *bypassRun) tcpGeneration() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.netGen
}

const tcpOpenHolds = 10 * time.Minute

// tcpClosed says whether TCP to a service part is known not to open on this network.
func (r *bypassRun) tcpClosed(key flow.Target) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.tcp[key]
	success := e.success
	if r.opened[key].After(success) {
		success = r.opened[key]
	}
	// One host of a part can fail while the others open (googlevideo's caches do): after a success the part counts as
	// closed only when nothing has opened for a while. A network where nothing opened yet has no such wait.
	return !e.failure.IsZero() && e.failure.After(success.Add(tcpOpenHolds))
}

// bypassSnap is what buildBypassState reads of a run: a copy, so that nothing is called under the run's lock.
type bypassSnap struct {
	network   BypassNetwork
	allowlist bool
	check     BypassCheck
	checking  map[flow.Target]struct{}
	found     map[flow.Target]flow.Found
	opened    map[flow.Target]time.Time
}

func (r *bypassRun) snapshot() bypassSnap {
	r.mu.Lock()
	defer r.mu.Unlock()
	return bypassSnap{r.network, r.allowlist, r.check, maps.Clone(r.checking), maps.Clone(r.found), maps.Clone(r.opened)}
}

// bypassTargets are what a check looks at: the visible parts of the services that are on and have a check address,
// then the first bypassMaxSites of the person's own sites.
func bypassTargets(set *sets.Set, country string, rules geo.Rules) []flow.Target {
	on := bypassOn(rules)
	var out []flow.Target
	for i := range set.Services {
		sv := &set.Services[i]
		if !on[sv.ID] || !bypassHasWays(set, country, sv) {
			continue
		}
		for _, part := range sv.Parts {
			if part.Kind == sets.KindTLS && !part.Hidden && len(part.Checks) > 0 {
				out = append(out, flow.Target{Service: sv.ID, Part: part.ID})
			}
		}
	}
	for i, site := range rules.Bypass.Sites {
		if i == bypassMaxSites {
			break
		}
		out = append(out, flow.Target{Site: site})
	}
	return out
}

// bypassOn is the services chosen in the rules.
func bypassOn(rules geo.Rules) map[string]bool {
	on := map[string]bool{}
	for _, collection := range rules.Bypass.Collections {
		if id, ok := strings.CutPrefix(collection, "service:"); ok {
			on[id] = true
		}
	}
	return on
}

// bypassHasWays: some part of the service has a strategy to try in the country (the window hides a service that has none).
func bypassHasWays(set *sets.Set, country string, sv *sets.Service) bool {
	for i := range sv.Parts {
		if len(set.Candidates(country, sets.Match{Service: sv, Part: &sv.Parts[i]})) > 0 {
			return true
		}
	}
	return false
}

// buildBypassState is the one place the state is made, for the real engine and the fake. When the bypass is not active
// no part has a result: the window shows "not checked". Otherwise a part or a site has one answer out of two: the last
// check of this run (run) and what the memory of the ladder holds for the network (parts, site); a target that has
// neither is unchecked. The run is copied first and nothing is called under its lock: site goes to the memory, which
// has a lock of its own.
//
// A check that opened a target (self, bypass) has written it to the memory itself, unless a real connection had written
// it since the check began, or the memory kept a fresher strategy than "as it is": the memory is the final word then,
// and the check's answer is only for a target the memory holds nothing of. A check that found a target closed writes
// nothing, so it is shown when it is newer than the memory's result, and than the last time the ladder opened the
// target (the memory's time moves at most once an hour, and on disk it is a day); a tie goes to the check.
//
// A target that stalls is the exception: the ladder calls a connection open at its first bytes, and those come here too,
// so neither the memory nor the ladder is a witness against it. It stands until a check has another result for the
// target, or until setNetwork or the end of the run forgets it with the rest.
func buildBypassState(active bool, set *sets.Set, country string, rules geo.Rules, parts []flow.PartResult, site func(string) (strategy int, at time.Time, ok bool), run *bypassRun) BypassState {
	state := BypassState{
		Active:   active,
		Set:      BypassSet{Seq: set.Seq, DateUnix: set.Date.Unix()},
		Services: []BypassService{},
		Sites:    []BypassSite{},
	}
	var snap bypassSnap
	if active && run != nil {
		snap = run.snapshot()
		state.Network, state.Allowlist, state.Check = snap.network, snap.allowlist, snap.check
	}
	remembered := map[flow.Target]flow.PartResult{}
	if active {
		for _, p := range parts {
			remembered[flow.Target{Service: p.Service, Part: p.Part}] = p
		}
	}
	result := func(key flow.Target, strategy int, at time.Time, known bool) BypassResult {
		var out BypassResult
		if known && strategy > 0 {
			out = BypassResult{Outcome: outSelf, Strategy: strategy, AtUnix: unixOf(at)}
			if strategy > 1 {
				out.Outcome = outBypass
			}
		}
		if f, ok := snap.found[key]; ok {
			opened := f.Outcome == flow.OutSelf || f.Outcome == flow.OutBypass
			if out.Outcome == "" || f.Outcome == flow.OutStalls || (!opened && !at.After(f.At) && !snap.opened[openedKey(key)].After(f.At)) {
				out = BypassResult{Outcome: f.Outcome, Strategy: f.Strategy, AtUnix: unixOf(f.At)}
			}
			out.Short = f.Short
		}
		if out.Outcome == "" {
			out.Outcome = outUnchecked
		}
		_, out.Checking = snap.checking[key]
		return out
	}

	on := bypassOn(rules)
	for i := range set.Services {
		sv := &set.Services[i]
		if !bypassHasWays(set, country, sv) {
			continue
		}
		service := BypassService{ID: sv.ID, On: on[sv.ID], Parts: []BypassPart{}}
		for _, part := range sv.Parts {
			if part.Hidden {
				continue
			}
			switch {
			case part.Kind == sets.KindTLS:
				key := flow.Target{Service: sv.ID, Part: part.ID}
				p := remembered[key]
				service.Parts = append(service.Parts, BypassPart{ID: part.ID, BypassResult: result(key, p.Strategy, p.At, p.Strategy != 0)})
			case part.Kind == sets.KindQUICOff:
				if len(part.Domains) > 0 && set.BlocksQUIC(country, part.Domains[0]) {
					service.Parts = append(service.Parts, BypassPart{ID: part.ID, BypassResult: BypassResult{Outcome: outQUICOff}})
				}
			default:
				service.Parts = append(service.Parts, BypassPart{ID: part.ID, BypassResult: BypassResult{Outcome: outUnsupported}})
			}
		}
		state.Services = append(state.Services, service)
	}
	for _, name := range rules.Bypass.Sites {
		var strategy int
		var at time.Time
		var known bool
		if active && site != nil {
			strategy, at, known = site(name)
		}
		state.Sites = append(state.Sites, BypassSite{Site: geo.DisplaySite(name), BypassResult: result(flow.Target{Site: name}, strategy, at, known)})
	}
	return state
}

// bypassPublishEvery is the least time between two events of the bypass: the hub drops a window whose queue fills up,
// and the status would go with it.
const bypassPublishEvery = 500 * time.Millisecond

// bypassPublisher turns signals of change into events, at most two a second. A signal never blocks; signals that
// come while one is waiting are one publication.
type bypassPublisher struct {
	sig   chan struct{}
	every time.Duration
}

func newBypassPublisher() *bypassPublisher {
	return &bypassPublisher{sig: make(chan struct{}, 1), every: bypassPublishEvery}
}

func (p *bypassPublisher) signal() {
	if p == nil {
		return
	}
	select {
	case p.sig <- struct{}{}:
	default:
	}
}

// run publishes until ctx ends. After a signal it waits a moment, so that what follows in that moment goes in the
// same event, and then calls publish once. It does not publish when it ends: the owner says that, once, itself.
func (p *bypassPublisher) run(ctx context.Context, publish func()) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.sig:
		}
		timer := time.NewTimer(p.every)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		select { // what was signalled during the wait is in the state about to be read
		case <-p.sig:
		default:
		}
		publish()
	}
}

// unixOf is t in Unix seconds, 0 for no time.
func unixOf(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// withCatalog adds the set's catalogue (bypass.get; the events go without it).
func (s BypassState) withCatalog(set *sets.Set, country string) BypassState {
	c := set.Catalog(country)
	s.Catalog = &c
	return s
}
