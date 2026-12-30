//go:build !windows

package engine

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

type Real struct {
	geo          *geo.Store
	AllowDest    func(netip.Addr) bool
	BypassMemory string
	OnBypass     func(BypassState) // never called: there is no bypass off Windows
}

func NewReal(_ func() ([]profile.Profile, error), _ func() settings.Settings, geoStore *geo.Store, _ ...string) *Real {
	return &Real{geo: geoStore}
}

func (*Real) Start(context.Context, Target, func(Step)) (Info, error) {
	return Info{}, &Failure{Code: "unsupported_os", Err: errors.New("real engine requires Windows")}
}

func (*Real) Stop()                                   {}
func (*Real) Hold() bool                              { return false }
func (*Real) SupportsHold() bool                      { return false }
func (*Real) Reapply()                                {}
func (*Real) Stats() Traffic                          { return Traffic{} }
func (*Real) Received() uint64                        { return 0 }
func (*Real) Sent() uint64                            { return 0 }
func (*Real) Probe(context.Context) error             { return errors.New("real engine requires Windows") }
func (*Real) Proof(context.Context) string            { return "" }
func (*Real) Changed() <-chan struct{}                { return nil }
func (*Real) Next(Target, string) (string, bool)      { return "", false }
func (*Real) Select(Target) (Selection, bool)         { return Selection{}, false }
func (*Real) Stale() bool                             { return false }
func (*Real) EffectiveRoute(settings.Settings) string { return "all" }

func (*Real) RoutePath(settings.Settings, Target, string) string { return "" }

// BypassState: off Windows the bypass is never on, the window still gets the catalogue.
func (r *Real) BypassState(catalog bool) BypassState {
	set := bypassSet()
	state := buildBypassState(false, set, "", r.geo.GetRules(), nil, nil, nil)
	if catalog {
		state = state.withCatalog(set, "")
	}
	return state
}

func (*Real) BypassCheck() (BypassState, error) { return BypassState{}, ErrBypassOff }

func (r *Real) Routes(configured settings.Settings) geo.Routes {
	return r.geo.Routes(configured.RouteMode, configured.RouteRegion, "")
}
func (r *Real) CheckSite(configured settings.Settings, name string) geo.Check {
	return r.geo.CheckName(configured.RouteMode, "", name, false, false)
}
func (*Real) RefreshAutoRegion(onChange func()) {
	if onChange != nil {
		onChange()
	}
}

func (*Real) Fastest(context.Context, Target, string) (string, bool) { return "", false }

func (*Real) Measure(context.Context, []string) (map[string]time.Duration, []string) { return nil, nil }

// LiveFlows: off Windows nothing is counted.
func (*Real) LiveFlows(string) LiveResult { return LiveResult{Source: "none", Apps: []LiveApp{}} }

func (*Real) DialVPN(context.Context, string, uint16) (net.Conn, error) { return nil, ErrNoTunnel }
func (*Real) HomeAddr() string                                          { return "" }
