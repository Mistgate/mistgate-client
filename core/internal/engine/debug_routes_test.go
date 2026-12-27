package engine

import (
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"net/netip"
	"testing"
)

func TestExplainRoute(t *testing.T) {
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = store.SetRules(geo.Rules{Direct: geo.Selection{Sites: []string{"direct.example"}}, VPN: geo.Selection{Sites: []string{"vpn.example"}}, Block: geo.Selection{Sites: []string{"block.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	rules := store.ActiveSiteRules()
	for _, mode := range []string{"smart", "selected", "all"} {
		for _, name := range []string{"direct.example", "vpn.example", "block.example", "www.youtube.com", "unlisted.example", "example.ru"} {
			for _, addr := range []netip.Addr{netip.MustParseAddr("203.0.113.10"), netip.MustParseAddr("10.0.0.1")} {
				got := ExplainRoute(addr, name, mode, "ru", nil, rules, nil, false, false, true, func() netip.Addr { return netip.Addr{} })
				want := "vpn"
				if rules.ByName(mode, name) == geo.RuleBlock {
					want = "block"
				} else if directByRulesNames(addr, name, nil, mode, nil, rules) {
					want = "direct"
				}
				if got.Route != want {
					t.Errorf("%s %s %s: got %+v want %s", mode, name, addr, got, want)
				}
			}
		}
	}
	own := func() netip.Addr { return netip.MustParseAddr("192.168.1.1") }
	split := []profile.DNSSplit{{Suffixes: []string{"direct.example"}, Servers: []netip.Addr{netip.MustParseAddr("192.0.2.2")}}}
	for _, tc := range []struct {
		name, mode, region string
		doh, direct        bool
		want               string
	}{
		{"direct.example", "smart", "ru", false, true, "panel"}, {"other.ru", "smart", "ru", false, true, "region"},
		{"other.example", "smart", "ru", true, true, "doh"}, {"direct.example", "smart", "ru", true, false, "doh"},
		{"other.example", "smart", "ru", false, true, "tunnel"},
	} {
		got := ExplainRoute(netip.Addr{}, tc.name, tc.mode, tc.region, nil, rules, split, false, tc.doh, tc.direct, own)
		if got.DNS != tc.want {
			t.Errorf("%s: DNS %s want %s", tc.name, got.DNS, tc.want)
		}
	}
}
