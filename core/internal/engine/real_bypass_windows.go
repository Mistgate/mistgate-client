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
	if autoRoute(configured.RouteRegion) {
		r.setAutoRegion("none")
		if public, err := publicAddress(ctx); err == nil && r.geo != nil {
			if detected := r.geo.Detect(public, []string{"ru", "by", "kz", "cn", "ir", "tr"}); detected != "" {
				r.setAutoRegion(detected)
			}
		}
	}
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
	dns := defaultTunnelDNS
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
	flows := flow.New(flow.Config{
		Memory:     mem,
		Country:    country,
		Own:        func(name string) bool { return r.ownBypassSite(name) },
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
	if err := run.tunnel.createBridge(ctx, adapter.Device(), mtu, noTunnelOutbound{chain: chain}, directOutbound{}, direct, hasSiteRules, nil, names, apps, nil); err != nil {
		chain.close()
		if ctx.Err() != nil {
			return Info{}, ctx.Err()
		}
		return Info{}, failure("tunnel_failed", "bypass: bridge")
	}
	// ponytail: the first flows of the bridge may come before these two and go plain; a constructor argument closes it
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
	r.mu.Unlock()
	go r.keepBypass(ctx, mem, chain)
	return Info{Route: "bypass"}, nil
}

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

// keepBypass lives with the run: it tells the memory which network this is at the start and at every sign of a change,
// writes it once a minute and at the end, and closes the chain's resolvers.
func (r *Real) keepBypass(ctx context.Context, mem *flow.Memory, chain *dnsChain) {
	save := time.NewTicker(time.Minute)
	defer save.Stop()
	defer chain.close()
	defer func() {
		if err := mem.Save(); err != nil {
			slog.Warn("bypass: memory not saved: " + err.Error())
		}
	}()
	network := func() {
		salt := mem.Salt()
		key, _ := diag.NetworkKey(salt[:])
		mem.SetNetwork(key) // "": no network, nothing is learnt
	}
	network()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.bypassWake:
			network()
		case <-save.C:
			_ = mem.Save()
		}
	}
}

func (t *realTunnel) setBypass(dns *bypassDNS, flows *bypassFlows) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.bridge != nil {
		t.bridge.bypassDNS.Store(dns)
		t.bridge.setBypass(flows)
	}
}
