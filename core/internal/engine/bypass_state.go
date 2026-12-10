package engine

import (
	"context"
	"errors"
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
	outSelf          = "self"           // it opens as it is
	outBypass        = "bypass"         // a strategy opens it
	outAddressClosed = "address_closed" // no connection can be made to it
	outAllowlist     = "allowlist"      // everything is closed but the sites the network allows
	outExhausted     = "exhausted"      // it connects, and no strategy of the list opened it
	outNoAddress     = "no_address"     // the name did not resolve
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
}

// bypassKey is a target of a check: a part of a service, or a site of the person's.
type bypassKey struct{ Service, Part, Site string }

// bypassFound is the result of a check for one target.
type bypassFound struct {
	Outcome  string
	Strategy int
	At       time.Time
}

// bypassRun is what a run of the bypass knows in RAM: the network it is on and the check made on it. The window's
// state is built from it and from the memory of the ladder.
type bypassRun struct {
	mu        sync.Mutex
	network   BypassNetwork
	allowlist bool
	check     BypassCheck
	checking  map[bypassKey]struct{} // the targets of the check under way that are not ready
	found     map[bypassKey]bypassFound
}

// setNetwork is a new network: what was found on the last one is not about this one.
func (r *bypassRun) setNetwork(kind string, known bool, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.network = BypassNetwork{Kind: kind, Known: known, ChangedUnix: unixOf(at)}
	r.allowlist, r.found, r.checking = false, nil, nil
	r.check = BypassCheck{}
}

// begin starts a check of the targets unless one is under way; it says whether it did. The results of the earlier
// check stay until each target is done again.
func (r *bypassRun) begin(first bool, targets []bypassKey) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.check.Running {
		return false
	}
	r.checking = make(map[bypassKey]struct{}, len(targets))
	for _, key := range targets {
		r.checking[key] = struct{}{}
	}
	r.check = BypassCheck{Running: true, First: first, Total: len(targets), LastUnix: r.check.LastUnix}
	return true
}

// record is the result of one target of the check under way.
func (r *bypassRun) record(key bypassKey, found bypassFound) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.found == nil {
		r.found = map[bypassKey]bypassFound{}
	}
	r.found[key] = found
	if _, waiting := r.checking[key]; waiting {
		delete(r.checking, key)
		r.check.Done++
	}
}

// finish ends the check under way.
func (r *bypassRun) finish(at time.Time, allowlist bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.check.Running, r.check.LastUnix, r.allowlist = false, unixOf(at), allowlist
	r.checking = nil
}

// bypassTargets are what a check looks at: the visible parts of the services that are on and have a check address,
// then the first bypassMaxSites of the person's own sites.
func bypassTargets(set *sets.Set, country string, rules geo.Rules) []bypassKey {
	on := bypassOn(rules)
	var out []bypassKey
	for i := range set.Services {
		sv := &set.Services[i]
		if !on[sv.ID] || !bypassHasWays(set, country, sv) {
			continue
		}
		for _, part := range sv.Parts {
			if part.Kind == sets.KindTLS && !part.Hidden && len(part.Checks) > 0 {
				out = append(out, bypassKey{Service: sv.ID, Part: part.ID})
			}
		}
	}
	for i, site := range rules.Bypass.Sites {
		if i == bypassMaxSites {
			break
		}
		out = append(out, bypassKey{Site: site})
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
// no part has a result: the window shows "not checked". Otherwise a part or a site has the newer of two answers, the
// last check of this run (run) and what the memory of the ladder holds for the network (parts, site); a target that
// has neither is unchecked.
func buildBypassState(active bool, set *sets.Set, country string, rules geo.Rules, parts []flow.PartResult, site func(string) (strategy int, at time.Time, ok bool), run *bypassRun) BypassState {
	state := BypassState{
		Active:   active,
		Set:      BypassSet{Seq: set.Seq, DateUnix: set.Date.Unix()},
		Services: []BypassService{},
		Sites:    []BypassSite{},
	}
	var found map[bypassKey]bypassFound
	var checking map[bypassKey]struct{}
	if active && run != nil {
		run.mu.Lock()
		defer run.mu.Unlock()
		state.Network, state.Allowlist, state.Check = run.network, run.allowlist, run.check
		found, checking = run.found, run.checking
	}
	remembered := map[bypassKey]flow.PartResult{}
	if active {
		for _, p := range parts {
			remembered[bypassKey{Service: p.Service, Part: p.Part}] = p
		}
	}
	// the newer of the check's answer and the memory's; a tie goes to the check, which was made on purpose
	result := func(key bypassKey, strategy int, at time.Time, known bool) BypassResult {
		var out BypassResult
		if known && strategy > 0 {
			out = BypassResult{Outcome: outSelf, Strategy: strategy, AtUnix: unixOf(at)}
			if strategy > 1 {
				out.Outcome = outBypass
			}
		}
		if f, ok := found[key]; ok && (out.Outcome == "" || !at.After(f.At)) {
			out = BypassResult{Outcome: f.Outcome, Strategy: f.Strategy, AtUnix: unixOf(f.At)}
		}
		if out.Outcome == "" {
			out.Outcome = outUnchecked
		}
		_, out.Checking = checking[key]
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
				key := bypassKey{Service: sv.ID, Part: part.ID}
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
		state.Sites = append(state.Sites, BypassSite{Site: geo.DisplaySite(name), BypassResult: result(bypassKey{Site: name}, strategy, at, known)})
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
