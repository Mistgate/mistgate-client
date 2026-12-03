//go:build windows

package engine

import (
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/settings"
)

func TestBypassModeRoute(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	configured := settings.Defaults()
	configured.Mode = "bypass"
	if route := r.EffectiveRoute(configured); route != "bypass" {
		t.Fatalf("EffectiveRoute = %q", route)
	}
	if path := r.RoutePath(configured, Target{Server: "auto"}, ""); path != "bypass" {
		t.Fatalf("RoutePath = %q", path)
	}
	configured.Mode = "vpn"
	if path := r.RoutePath(configured, Target{Server: "auto"}, ""); path == "bypass" {
		t.Fatal("a VPN mode took the bypass path")
	}
}

func TestServiceDomains(t *testing.T) {
	domains := ServiceDomains("yt")
	if len(domains) == 0 {
		t.Fatal("the built-in set has no domains for yt")
	}
	if ServiceDomains("no-such-service") != nil {
		t.Fatal("an unknown service has domains")
	}
}
