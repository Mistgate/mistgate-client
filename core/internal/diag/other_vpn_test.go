package diag

import (
	"net/netip"
	"testing"
)

func TestOtherVPN(t *testing.T) {
	adapters := []vpnAdapter{{id: 1, name: "Mistgate", description: "Wintun", up: true}, {id: 2, description: "WireGuard Tunnel", up: true}, {id: 3, description: "TAP-Windows", up: false}, {id: 4, ifType: 53, up: true}}
	routes := []vpnRoute{{id: 2, prefix: netip.MustParsePrefix("0.0.0.0/1"), metric: 1}, {id: 2, prefix: netip.MustParsePrefix("128.0.0.0/1"), metric: 1}}
	got := classifyOtherVPN(adapters, routes)
	if len(got.Adapters) != 2 || got.Adapters[0] != "wireguard" || got.Adapters[1] != "other" || !got.DefaultRoute {
		t.Fatalf("got %+v", got)
	}
	routes = append(routes, vpnRoute{id: 1, prefix: netip.MustParsePrefix("0.0.0.0/1"), metric: 0})
	if classifyOtherVPN(adapters, routes).DefaultRoute {
		t.Fatal("higher metric split route won")
	}
}
