//go:build windows

package engine

import (
	"context"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/netcfg"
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
	_, known, kind := network.set(mem, true)
	state := &bypassRun{}
	state.setNetwork(kind, known, time.Now())
	pub := newBypassPublisher()
	flows := flow.New(flow.Config{
		Memory:  mem,
		Country: country,
		Own:     func(name string) bool { return r.ownBypassSite(name) },
		Events: func(e flow.Event) { // what the ladder found is in the memory the state reads
			if changesBypassState(e) {
				pub.signal()
			}
		},
		NoFallback: func() bool { return true },
	})
	names := func(name string) (bool, netip.AddrPort) {
		return rules().ByName("smart", name) == geo.RuleBlock, netip.AddrPort{} // every question goes to the chain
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
	if err := run.tunnel.createBridge(ctx, adapter.Device(), mtu, noTunnelOutbound{chain: chain, direct: directOutbound{}}, directOutbound{}, direct, hasSiteRules, nil, names, apps, nil); err != nil {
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
	r.bypassOn.Store(true)
	r.mu.Unlock()
	pub.signal()
	go r.keepBypass(ctx, mem, chain, network, state, pub)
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
func (r *Real) ownBypassSite(name string) bool {
	if r.geo == nil {
		return false
	}
	for _, site := range r.geo.GetRules().Bypass.Sites {
		if name == site || strings.HasSuffix(name, "."+site) {
			return true
		}
	}
	return false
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
	key, kind := diag.NetworkKey(salt[:])
	changed = key != n.key
	if !changed && !always && time.Since(n.at) < bypassForget {
		return false, true, kind
	}
	n.key, n.at = key, time.Now()
	known = mem.SetNetwork(key) // "": no network, nothing is learnt
	return changed, known, kind
}

// keepBypass lives with the run: at every sign of a change it tells the memory the network and, on a new one, finds the
// country again; it writes the memory once a minute and at the end, and closes the chain's resolvers. It also publishes
// the state for the window (OnBypass): each signal of pub is, a moment later, one event; the last one says it is off.
// ponytail: nothing waits for the last Save when the service stops; at most a minute of learning is lost.
func (r *Real) keepBypass(ctx context.Context, mem *flow.Memory, chain *dnsChain, network bypassNetwork, state *bypassRun, pub *bypassPublisher) {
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
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.bypassWake:
			if changed, known, kind := network.set(mem, false); changed {
				announceBypassNetwork(state, pub, kind, known)
				r.bypassRegion(ctx)
				pub.signal() // the country may have changed what the window lists
			}
		case <-save.C:
			_ = mem.Save()
		}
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

// BypassCheck is bypass.check. ponytail: PR S2 has keepBypass start the check here; until then it only answers with
// the state.
func (r *Real) BypassCheck() (BypassState, error) {
	if !r.bypassOn.Load() {
		return BypassState{}, ErrBypassOff
	}
	salt := r.bypassMemory().Salt()
	if key, _ := diag.NetworkKey(salt[:]); key == "" {
		return BypassState{}, ErrBypassOffline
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
