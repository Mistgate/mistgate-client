package engine

import (
	"context"
	"sync"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-bypass/sets"
	"github.com/mistgate/mistgate-client/core/internal/geo"
)

// fakeBypassStep is how long the fake takes over one target of a check.
const fakeBypassStep = 600 * time.Millisecond

// fakeCountry: the fake knows no network's country, so it takes the set's general section.
const fakeCountry = "*"

// fakeBypass is the fake's bypass: a run that lives from Start to Stop, and the checks made in it.
type fakeBypass struct {
	mu     sync.Mutex
	active bool
	run    *bypassRun
	pub    *bypassPublisher
	ctx    context.Context // the run's
	cancel context.CancelFunc
}

// startBypass is Start in the bypass mode: it makes the run, tells the window and starts the first check, as the real
// engine does on a network it does not know.
func (f *Fake) startBypass(ctx context.Context) {
	b := &f.bypass
	runCtx, cancel := context.WithCancel(ctx)
	run := &bypassRun{network: BypassNetwork{Kind: "wifi", ChangedUnix: time.Now().Unix()}}
	pub := newBypassPublisher()
	b.mu.Lock()
	if b.cancel != nil {
		b.cancel()
	}
	b.active, b.run, b.pub, b.ctx, b.cancel = true, run, pub, runCtx, cancel
	b.mu.Unlock()
	go func() {
		if f.config.OnBypass != nil {
			pub.run(runCtx, func() { f.config.OnBypass(f.BypassState(false)) })
		} else {
			<-runCtx.Done()
		}
		b.mu.Lock()
		if b.run == run { // ended by its context and not by Stop
			b.active = false
		}
		b.mu.Unlock()
		if f.config.OnBypass != nil {
			f.config.OnBypass(f.BypassState(false))
		}
	}()
	f.startCheck(true)
}

// stopBypass is Stop for the bypass.
func (f *Fake) stopBypass() {
	b := &f.bypass
	b.mu.Lock()
	b.active = false
	if b.cancel != nil {
		b.cancel()
	}
	b.mu.Unlock()
}

func (f *Fake) bypassRules() geo.Rules {
	if f.config.Rules == nil {
		return geo.Rules{}
	}
	return f.config.Rules()
}

// startCheck begins a check of the targets the rules name now, unless one is under way. Each target is ready after a step.
func (f *Fake) startCheck(first bool) {
	b := &f.bypass
	b.mu.Lock()
	run, pub, ctx := b.run, b.pub, b.ctx
	b.mu.Unlock()
	targets := bypassTargets(sets.Embedded(), fakeCountry, f.bypassRules())
	if run == nil {
		return
	}
	gen, ok := run.begin(first, targets)
	if !ok {
		return
	}
	pub.signal()
	step := f.config.BypassStep
	if step == 0 {
		step = fakeBypassStep
	}
	go func() {
		for _, key := range targets {
			timer := time.NewTimer(step)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			run.record(gen, f.bypassFound(key))
			pub.signal()
		}
		run.finish(gen, time.Now(), f.config.Bypass == "allowlist" && len(targets) > 0)
		pub.signal()
	}()
}

// bypassFound is what the scenario (MG_FAKE_BYPASS) says of a target: by default YouTube needs strategy 6 and the rest
// opens as it is.
func (f *Fake) bypassFound(key flow.Target) flow.Found {
	found := flow.Found{Target: key, Outcome: outSelf, Strategy: 1, At: time.Now()}
	switch f.config.Bypass {
	case "allowlist":
		found.Outcome, found.Strategy = outAllowlist, 0
	case "closed":
		found.Outcome, found.Strategy = outAddressClosed, 0
	case "exhausted":
		found.Outcome, found.Strategy = outExhausted, 0
	case "stalls":
		found.Outcome, found.Strategy = outStalls, 0
	default:
		if key.Service == "yt" {
			found.Outcome, found.Strategy = outBypass, 6
		}
	}
	return found
}

// BypassState is the state of the bypass for the window; catalog says whether the set's catalogue goes with it.
func (f *Fake) BypassState(catalog bool) BypassState {
	b := &f.bypass
	b.mu.Lock()
	active, run := b.active, b.run
	b.mu.Unlock()
	set := sets.Embedded()
	state := buildBypassState(active, set, fakeCountry, f.bypassRules(), nil, nil, run)
	if catalog {
		state = state.withCatalog(set, fakeCountry)
	}
	return state
}

// BypassCheck is bypass.check: it starts a check (there is none under way) and answers with the state.
func (f *Fake) BypassCheck() (BypassState, error) {
	b := &f.bypass
	b.mu.Lock()
	active := b.active
	b.mu.Unlock()
	if !active {
		return BypassState{}, ErrBypassOff
	}
	f.startCheck(false)
	return f.BypassState(false), nil
}
