//go:build windows

package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/netcfg"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/safe"
)

// startBypass is Start in the mode with no server: the adapter takes every flow, the bridge sends them all direct, TLS
// through the ladder, and DNS to the chain of resolvers. Nothing to resolve, shake hands with or verify.
// The rules read as in smart: the direct selection are the exceptions (sites and programs the ladder leaves alone),
// the block list blocks.
func (r *Real) startBypass(ctx context.Context, run *realRun, report func(Step)) (Info, error) {
	step(report, StepTunnel)
	if !hasDefaultRoute() {
		return Info{}, failure("offline", "bypass: no default route")
	}
	configured := r.settings()
	// the country of the set: the route settings' region, else the one the public address is in, found before the
	// adapter takes the machine's DNS
	r.setAutoRegion("")
	r.bypassRegion(ctx)
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	// No subscription is in use: what the last one's panel said does not outlive it. After the country is known, or the
	// change of the rules would have it looked for a second time.
	r.takePanelRules(profile.Profile{})
	country := func() string { return r.routeRegion(r.settings()) }

	mtu := 1500
	if configured.MTU != 0 {
		mtu = configured.MTU
	}
	adapter, err := netcfg.Create(mtu)
	if err != nil {
		return Info{}, failure("tunnel_failed", "bypass: create adapter")
	}
	if !run.tunnel.setAdapter(adapter) {
		return Info{}, context.Canceled
	}
	// DNS only, as with the kill switch off: Windows must not ask the network's resolvers around the chain
	dns := bypassAdapterDNS
	if err := r.setFirewall(run, true, adapter.LUID(), dns, configured.LAN); err != nil && !consoleFirewallUnavailable(err) {
		if ctx.Err() != nil {
			return Info{}, ctx.Err()
		}
		return Info{}, failure("tunnel_failed", "enable firewall rules")
	}
	if err := adapter.Configure(netcfg.Config{
		MTU:       mtu,
		Addresses: []netip.Prefix{netip.MustParsePrefix("198.18.0.1/30")},
		DNS:       dns,
	}); err != nil {
		if ctx.Err() != nil {
			return Info{}, ctx.Err()
		}
		return Info{}, failure("tunnel_failed", "bypass: adapter configuration")
	}

	rules := func() *geo.SiteRules {
		if r.geo == nil {
			return nil
		}
		return r.geo.ActiveSiteRules()
	}
	exception := func(name string) bool { return rules().ByName("smart", name) == geo.RuleDirect }
	set := bypassSet()
	chain := newDNSChain(ctx)
	mem := r.bypassMemory()
	// the network before the first flow: the memory is the service's, and still on the last run's network
	network := bypassNetwork{}
	_, known, kind := r.meetBypassNetwork(&network, mem, true)
	state := &bypassRun{}
	state.setNetwork(kind, known, time.Now())
	pub := newBypassPublisher()
	flows := flow.New(flow.Config{
		Memory:  mem,
		Country: country,
		Own:     func(name string) bool { return r.ownBypassSite(name) },
		Events: func(e flow.Event) { // what the ladder found is in the memory the state reads
			if changesBypassState(e) {
				state.confirm(r.withOwnEntry(e))
				pub.signal()
			}
		},
		NoFallback: func() bool { return true },
	})
	names := func(name string) (bool, dnsTarget) {
		return rules().ByName("smart", name) == geo.RuleBlock, dnsTarget{} // every question goes to the chain
	}
	hasSiteRules := func() bool {
		active := rules()
		return active != nil && (active.HasDirect || active.HasBlock)
	}
	apps := &appRouter{
		owners: processOwners,
		listed: func() bool { return appsListed("smart", rules()) },
		rule:   func(path string) appVerdict { return appRule("smart", rules(), path) },
		blocks: func() bool {
			active := rules()
			return active != nil && active.HasBlock
		},
	}
	direct := func(netip.Addr, string, []string) bool { return true }
	// no tracker: it learns which names to send through the VPN, and there is none
	if err := run.tunnel.createBridge(ctx, adapter.Device(), mtu, noTunnelOutbound{chain: chain, direct: directOutbound{}, run: ctx}, directOutbound{}, direct, hasSiteRules, nil, names, apps, nil); err != nil {
		chain.close()
		if ctx.Err() != nil {
			return Info{}, ctx.Err()
		}
		return Info{}, failure("tunnel_failed", "bypass: bridge")
	}
	// ponytail: a TLS flow in the microseconds before this goes plain (DNS flows read it at each question); a
	// constructor argument closes that
	run.tunnel.setBypass(
		&bypassDNS{always: func(name string) bool {
			_, known := set.Match(name)
			return (known || rules().ByName("smart", name) == geo.RuleBypass) && !exception(name)
		}},
		&bypassFlows{
			flows:   flows,
			state:   state,
			never:   exception,
			quicOff: func(name string) bool { return set.BlocksQUIC(country(), name) },
		},
	)

	r.mu.Lock()
	if r.current != run || ctx.Err() != nil {
		r.mu.Unlock()
		chain.close()
		return Info{}, context.Canceled
	}
	run.bypass = true
	r.bypassRun.Store(state)
	r.answerCheckRequests() // those that came before this run are not asking it
	r.bypassOn.Store(true)
	r.mu.Unlock()
	pub.signal()
	go r.keepBypass(ctx, mem, chain, network, state, pub, flows.Check)
	return Info{Route: "bypass"}, nil
}

// bypassAdapterDNS is the resolver Windows is given in the bypass: an address of the adapter's own /30, which the
// bridge answers through the chain. A well-known resolver (1.1.1.1, 8.8.8.8) would not do: browsers in their automatic
// secure-DNS mode upgrade it to DoH, and their questions would then pass as TLS, around the chain, the HTTPS record
// that is held back and the cache the QUIC refusal reads.
var bypassAdapterDNS = []netip.Addr{netip.MustParseAddr("198.18.0.2")}

// bypassMemory is opened once per service: it holds the installation's salt, and what was learnt stays across runs.
func (r *Real) bypassMemory() *flow.Memory {
	r.bypassMemOnce.Do(func() { r.bypassMem = flow.OpenMemory(r.BypassMemory, nil) })
	return r.bypassMem
}

// ownBypassSite: a site the person put in the bypass selection themself (not a service's collection).
func (r *Real) ownBypassSite(name string) bool { return r.ownBypassEntry(name) != "" }

// withOwnEntry names the person's site in an event by its entry in the rules: the ladder says the connection's name
// (www.example.com), the state knows the entry (example.com).
func (r *Real) withOwnEntry(e flow.Event) flow.Event {
	if e.Name != "" {
		e.Name = r.ownBypassEntry(e.Name)
	}
	return e
}

// ownBypassEntry is the entry of the person's bypass sites that name is, or a name under; "" if none.
func (r *Real) ownBypassEntry(name string) string {
	if r.geo == nil {
		return ""
	}
	for _, site := range r.geo.GetRules().Bypass.Sites {
		if name == site || strings.HasSuffix(name, "."+site) {
			return site
		}
	}
	return ""
}

// bypassRegion finds the country of the set when the route settings leave it to the public address. It asks the
// network: never on the packet path.
func (r *Real) bypassRegion(ctx context.Context) {
	if !autoRoute(r.settings().RouteRegion) {
		return
	}
	region := "none"
	if public, err := publicAddress(ctx); err == nil && r.geo != nil {
		if detected := r.geo.Detect(public, []string{"ru", "by", "kz", "cn", "ir", "tr"}); detected != "" {
			region = detected
		}
	}
	if ctx.Err() == nil {
		r.setAutoRegion(region)
	}
}

// bypassForget is how often the same network is told again: that is when the memory forgets the names it found down.
// The manager's health probes wake the run too, and must not wipe them every time.
const bypassForget = 10 * time.Minute

// bypassAutoEvery is how often a network is checked on its own; the person's own request is not held to it.
const bypassAutoEvery = 10 * time.Minute

// bypassNetworkKey is how the run tells which network it is on (a variable for the tests).
var bypassNetworkKey = diag.NetworkKey

// bypassMetered is how a check learns that the network is paid for by what it carries (a variable for the tests).
var bypassMetered = diag.Metered

// bypassNetwork is what the memory was last told.
type bypassNetwork struct {
	key string
	at  time.Time
}

// set tells the memory the network now, if it is another one or bypassForget has passed (or always); it says whether
// the network is another one, and what the memory made of it: kind is wifi, ethernet, mobile or other (or "" with no
// network), known says the memory had the network from before.
// ponytail: the key is the gateway's address and the interface's kind (diag.NetworkKey); two networks of one kind with
// the same gateway address share what was learnt.
func (n *bypassNetwork) set(mem *flow.Memory, always bool) (changed, known bool, kind string) {
	salt := mem.Salt()
	key, kind := bypassNetworkKey(salt[:])
	changed = key != n.key
	if !changed && !always && time.Since(n.at) < bypassForget {
		return false, true, kind
	}
	n.key, n.at = key, time.Now()
	known = mem.SetNetwork(key) // "": no network, nothing is learnt
	return changed, known, kind
}

// bypassAuto is the networks that were checked on their own lately, so that one is not checked again within
// bypassAutoEvery however often it comes back (a flapping link, the bypass turned off and on). The keys are the hashes
// the memory has; they stay in RAM and only for that long.
type bypassAuto struct {
	mu sync.Mutex
	at map[string]time.Time
	// familiar: a network not in it has not been met in this process; false: met, and not known from the file nor
	// checked to the end since; true: known from the file when first met, or a check of it ended here. The memory's
	// own "known" is no use for this: it holds a network from its first sight, checked or not.
	familiar map[string]bool
}

// bypassMaxNetworks bounds familiar: the memory keeps 32 networks, and a process meets few more.
const bypassMaxNetworks = 256

// meet records the first sight of a network in this process, and whether the memory had it from the file.
func (a *bypassAuto) meet(key string, known bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, met := a.familiar[key]; met || key == "" || len(a.familiar) >= bypassMaxNetworks {
		return
	}
	if a.familiar == nil {
		a.familiar = map[string]bool{}
	}
	a.familiar[key] = known
}

// checked records that a check of the network ended.
func (a *bypassAuto) checked(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, met := a.familiar[key]; met {
		a.familiar[key] = true
	}
}

func (a *bypassAuto) isFamiliar(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.familiar[key]
}

// due says whether the network may be checked now, and counts it as checked if so.
func (a *bypassAuto) due(key string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, at := range a.at {
		if now.Sub(at) >= bypassAutoEvery {
			delete(a.at, k)
		}
	}
	if _, lately := a.at[key]; lately {
		return false
	}
	if a.at == nil {
		a.at = map[string]time.Time{}
	}
	a.at[key] = now
	return true
}

// meetBypassNetwork is network.set with what the run knows of the network: known is whether it is familiar (see
// bypassAuto), not the memory's word.
func (r *Real) meetBypassNetwork(network *bypassNetwork, mem *flow.Memory, always bool) (changed, known bool, kind string) {
	changed, inMemory, kind := network.set(mem, always)
	r.bypassAuto.meet(network.key, inMemory)
	return changed, r.bypassAuto.isFamiliar(network.key), kind
}

// bypassChecker is Flows.Check (a variable of the run for the tests).
type bypassChecker func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found

// bypassJob is the check under way: its owner is keepBypass.
type bypassJob struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// keepBypass lives with the run, and is the only one that starts or stops a check. At every sign of a change it tells
// the memory the network and, on a new one, finds the country again; it writes the memory once a minute and at the end,
// and closes the chain's resolvers. It also publishes the state for the window (OnBypass): each signal of pub is, a
// moment later, one event; the last one says it is off.
//
// A check starts by itself when the run begins on a network the memory does not know, and when the network changes to
// one it does not know (each network at most once in bypassAutoEvery), and when the person asks (bypassCheckReq). It
// ends when the network changes (the new one has its own check, if it needs one), when the run ends and when the bypass
// is turned off, which is the run ending.
// ponytail: nothing waits for the last Save when the service stops; at most a minute of learning is lost.
func (r *Real) keepBypass(ctx context.Context, mem *flow.Memory, chain *dnsChain, network bypassNetwork, state *bypassRun, pub *bypassPublisher, check bypassChecker) {
	save := time.NewTicker(time.Minute)
	defer save.Stop()
	defer chain.close()
	defer func() {
		if err := mem.Save(); err != nil {
			slog.Warn("bypass: memory not saved: " + err.Error())
		}
	}()
	if r.OnBypass != nil {
		published := make(chan struct{})
		go func() {
			defer close(published)
			pub.run(ctx, func() { r.OnBypass(r.BypassState(false)) })
		}()
		defer func() {
			<-published // an event still on its way must not come after the last one
			// A newer run has its own state by now and says what is true itself: "off" from this one could come after
			// the new run's first event (that is sent half a second after the run starts, so it cannot come before).
			if r.bypassRun.Load() == state {
				r.OnBypass(r.bypassState(false, false))
			}
		}()
	}
	var job *bypassJob
	start := func(first bool) {
		if job != nil || network.key == "" {
			return
		}
		targets := bypassTargets(bypassSet(), r.routeRegion(r.settings()), r.geo.GetRules())
		if len(targets) == 0 {
			return
		}
		gen, ok := state.begin(first, targets)
		if !ok {
			return
		}
		cctx, cancel := context.WithCancel(ctx)
		job = &bypassJob{cancel: cancel, done: make(chan struct{})}
		probe := bypassProbe(chain)
		probe.Short = bypassMetered()
		probe.Progress = func(found flow.Found) {
			state.record(gen, found)
			pub.signal()
		}
		sites := 0
		for _, target := range targets {
			if target.Site != "" {
				sites++
			}
		}
		slog.Info(fmt.Sprintf("bypass: check started (%d parts, %d sites)", len(targets)-sites, sites))
		pub.signal()
		key := network.key
		go runBypassCheck(cctx, cancel, job.done, check, targets, probe, state, gen, pub, func() { r.bypassAuto.checked(key) })
	}
	stop := func() {
		if job != nil {
			job.cancel()
			<-job.done // it uses the chain, which is closed after this
			job = nil
		}
	}
	// a network the memory does not know, and has not been checked of late
	auto := func(first bool) {
		if network.key != "" && !r.bypassAuto.isFamiliar(network.key) && r.bypassAuto.due(network.key, time.Now()) {
			start(first)
		}
	}
	auto(true)
	for {
		var jobDone <-chan struct{}
		if job != nil {
			jobDone = job.done
		}
		select {
		case <-ctx.Done():
			stop()
			return
		case <-jobDone:
			job = nil
		case ack := <-r.bypassCheckReq:
			if ctx.Err() == nil {
				start(false)
			}
			close(ack)
		case <-r.bypassWake:
			if changed, known, kind := r.meetBypassNetwork(&network, mem, false); changed {
				stop() // what it finds is of the last network
				chain.newNetwork()
				announceBypassNetwork(state, pub, kind, known)
				r.bypassRegion(ctx)
				pub.signal() // the country may have changed what the window lists
				auto(false)
			}
		case <-save.C:
			_ = mem.Save()
			auto(false) // a network that came back within bypassAutoEvery and was not checked to the end
		}
	}
}

// answerCheckRequests lets go of those who asked for a check while no run could take it.
func (r *Real) answerCheckRequests() {
	for {
		select {
		case ack := <-r.bypassCheckReq:
			close(ack)
		default:
			return
		}
	}
}

// runBypassCheck is the check of one generation: it ends the generation in the state unless it was cut short. Only
// counts and codes go to the log.
func runBypassCheck(ctx context.Context, cancel context.CancelFunc, done chan<- struct{}, check bypassChecker, targets []flow.Target, probe flow.Probe, state *bypassRun, gen uint64, pub *bypassPublisher, checked func()) {
	defer close(done)
	defer cancel()
	defer pub.signal()
	defer func() {
		if p := recover(); p != nil {
			safe.Report("bypass check", p)
			state.finish(gen, time.Now(), false)
		}
	}()
	found := check(ctx, targets, probe)
	if ctx.Err() != nil {
		slog.Info("bypass: check canceled")
		return
	}
	opened, allowlist := 0, len(found) > 0
	for _, f := range found {
		if f.Outcome == flow.OutSelf || f.Outcome == flow.OutBypass {
			opened++
		}
		allowlist = allowlist && f.Outcome == flow.OutAllowlist
	}
	state.finish(gen, time.Now(), allowlist)
	checked() // also a check the person asked for
	slog.Info(fmt.Sprintf("bypass: check done: %d of %d open", opened, len(targets)))
}

// bypassProbe is how a check reaches the network: names go to the chain the bypass answers with, connections leave by
// the physical interface (not by the adapter, which would hand them to the bypass), and the certificates are checked
// against the system's roots.
func bypassProbe(chain *dnsChain) flow.Probe {
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		// The resolver talks to a connection that is not a packet one in frames of TCP (RFC 1035 4.2.2), which is what
		// serveTCP answers; the address it was given is the system's and is not used.
		app, ours := net.Pipe()
		go noTunnelOutbound{chain: chain}.serveTCP(ctx, ours)
		return app, nil
	}}
	return flow.Probe{
		Resolve: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return resolver.LookupNetIP(ctx, "ip", host+".") // rooted: no search suffix of the machine's is added
		},
		Dial: func(ctx context.Context, to netip.AddrPort) (*net.TCPConn, error) {
			conn, err := directOutbound{}.DialTCP(ctx, to)
			if err != nil {
				return nil, err
			}
			tcp, ok := conn.(*net.TCPConn)
			if !ok {
				_ = conn.Close()
				return nil, errors.New("not a TCP connection")
			}
			return tcp, nil
		},
	}
}

// changesBypassState: whether a ladder's event changes what the state shows. A name outside the set that is not the
// person's own is only counted, and a failure changes no result (Parts and Site stay as they were).
func changesBypassState(e flow.Event) bool {
	return e.Kind != flow.EventFailed && (e.Service != "" || e.Name != "")
}

// announceBypassNetwork: the run is on another network. The log says whether the memory knew it, and not what kind it is.
func announceBypassNetwork(state *bypassRun, pub *bypassPublisher, kind string, known bool) {
	state.setNetwork(kind, known, time.Now())
	if known {
		slog.Info("bypass: network changed (known)")
	} else {
		slog.Info("bypass: network changed (new)")
	}
	pub.signal()
}

// BypassState is the state of the bypass for the window; catalog says whether the set's catalogue goes with it.
func (r *Real) BypassState(catalog bool) BypassState {
	return r.bypassState(r.bypassOn.Load(), catalog)
}

func (r *Real) bypassState(active, catalog bool) BypassState {
	set := bypassSet()
	country := r.routeRegion(r.settings())
	var parts []flow.PartResult
	var site func(string) (int, time.Time, bool)
	if active { // the memory is opened by a run of the bypass, not by asking about one that is not on
		mem := r.bypassMemory()
		parts, site = mem.Parts(), mem.Site
	}
	state := buildBypassState(active, set, country, r.geo.GetRules(), parts, site, r.bypassRun.Load())
	if catalog {
		state = state.withCatalog(set, country)
	}
	return state
}

// BypassCheck is bypass.check: it asks the run to check, unless a check is under way, and answers with the state, in
// which the check is running by then. It does not wait for the check.
func (r *Real) BypassCheck() (BypassState, error) {
	if !r.bypassOn.Load() {
		return BypassState{}, ErrBypassOff
	}
	salt := r.bypassMemory().Salt()
	if key, _ := bypassNetworkKey(salt[:]); key == "" {
		return BypassState{}, ErrBypassOffline
	}
	ack := make(chan struct{})
	select {
	case r.bypassCheckReq <- ack:
		select {
		case <-ack:
		case <-time.After(2 * time.Second): // the run is busy or going: the state says what is true
		}
	default: // a request is waiting already
	}
	return r.BypassState(false), nil
}

func (t *realTunnel) setBypass(dns *bypassDNS, flows *bypassFlows) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.bridge != nil {
		t.bridge.bypassDNS.Store(dns)
		t.bridge.setBypass(flows)
	}
}
