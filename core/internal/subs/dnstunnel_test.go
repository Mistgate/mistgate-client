package subs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

func TestPanelDNSTunnelBlock(t *testing.T) {
	var many []map[string]any
	for i := 0; i < 65; i++ {
		many = append(many, map[string]any{"addr": fmt.Sprintf("192.0.2.%d", i+1)})
	}
	block := func(resolvers any) json.RawMessage {
		data, _ := json.Marshal(map[string]any{"ttl": 86400, "client_asn": 64496, "resolvers": resolvers})
		return data
	}
	if got := panelDNSTunnel(block(many)); len(got.Resolvers) != 64 || got.Resolvers[63].Addr != "192.0.2.64:53" || got.TTL != 86400 || got.ClientASN != 64496 {
		t.Fatalf("65 entries: %d kept, %#v", len(got.Resolvers), got)
	}
	got := panelDNSTunnel(block([]map[string]any{
		{"addr": "system"},
		{"addr": "192.0.2.53:5353", "proto": "udp", "asn": []int{64496}, "operator": "Example Net"},
		{"addr": "192.0.2.54", "proto": ""},
		{"addr": "[2001:db8::53]:53"},
		{"addr": "dns.example.com"},
		{"addr": "dns.example.com:53"},
		{"addr": "192.0.2.0/24"},
		{"addr": "192.0.2.55", "proto": "doh"},
		{"addr": "192.0.2.56", "proto": "tcp"},
		{"addr": "0.0.0.0"},
		{"addr": "192.0.2.57:0"},
		{"addr": "192.0.2.58", "asn": "bad"},
	}))
	want := []profile.DNSResolver{
		{Addr: "system"}, {Addr: "192.0.2.53:5353", ASN: []uint32{64496}, Operator: "Example Net"},
		{Addr: "192.0.2.54:53"}, {Addr: "[2001:db8::53]:53"},
	}
	if fmt.Sprint(got.Resolvers) != fmt.Sprint(want) {
		t.Fatalf("resolvers = %v, want %v", got.Resolvers, want)
	}
	if panelDNSTunnel(nil) != nil || panelDNSTunnel(json.RawMessage(`"x"`)) != nil {
		t.Fatal("an absent or malformed block is a block")
	}
}

func dnstDoc(t *testing.T, block map[string]any, paths ...map[string]any) string {
	var doc map[string]any
	if err := json.Unmarshal([]byte(syncDoc("active", apiServer("Berlin", "DE", paths...))), &doc); err != nil {
		t.Fatal(err)
	}
	if block != nil {
		doc["dns_tunnel"] = block
	}
	data, _ := json.Marshal(doc)
	return string(data)
}

func dnstPath(purpose string) map[string]any {
	path := apiPath("pth_dns", "dnstunnel", "direct", false, map[string]any{"v": 1, "server_public_key": "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8", "domain": "k3x9ab.t.example.com", "key": "kid.SECRET", "kbps_hint": 200})
	if purpose != "" {
		path["purpose"] = purpose
	}
	return path
}

func TestClientAPIDNSTunnel(t *testing.T) {
	block := map[string]any{"ttl": 1, "client_asn": 64496, "resolvers": []map[string]any{{"addr": "system"}, {"addr": "192.0.2.53:53", "asn": []int{64496}}}}
	ordinary := apiPath("pth_ok", "hysteria2", "direct", false, map[string]any{"server": "oslo.example", "port": 443, "auth": "a", "tls": "ca"})
	panel, store, sub := managedStore(t)
	stored := func() *profile.DNSTunnelResolvers { return store.state.Subscriptions[0].DNSTunnel }
	built := dnsTunnelEngine
	t.Cleanup(func() { dnsTunnelEngine = built })
	if built != strings.Contains(capsHeader, "dnstunnel=1") {
		t.Fatalf("caps %q; the DNS tunnel is announced exactly where there is an engine for it", capsHeader)
	}
	dnsTunnelEngine = false

	// The switch is off: the path is read, counted as unsupported and not offered; the block is kept.
	panel.set(func() { panel.syncBody = dnstDoc(t, block, dnstPath("whitelist"), ordinary) })
	got, err := store.Refresh(context.Background(), sub.ID)
	if err != nil || len(got.Servers) != 1 || got.Servers[0].ID != "pth_ok" || got.Unsupported != 1 {
		t.Fatalf("refresh = %#v, %v", got, err)
	}
	if profiles, _ := store.Profiles(); len(profiles) != 1 || profiles[0].DNST != nil {
		t.Fatalf("profiles = %d", len(profiles))
	}
	if l := stored(); l == nil || len(l.Resolvers) != 2 || l.TTL != 1 || l.ClientASN != 64496 {
		t.Fatalf("stored = %#v", l)
	}

	// The switch is on: the path is offered, as a whitelist path even when the panel says nothing of the purpose.
	dnsTunnelEngine = true
	panel.set(func() { panel.syncBody = dnstDoc(t, block, dnstPath(""), ordinary) })
	got, err = store.Refresh(context.Background(), sub.ID)
	if err != nil || len(got.Servers) != 2 || got.Servers[0].Purpose != profile.PurposeWhitelist || got.Unsupported != 0 {
		t.Fatalf("refresh = %#v, %v", got, err)
	}
	profiles, _ := store.Profiles()
	if len(profiles) != 2 || profiles[0].DNST == nil || profiles[0].DNST.Domain != "k3x9ab.t.example.com" || profiles[0].Purpose != profile.PurposeWhitelist ||
		profiles[0].PanelDNST == nil || profiles[1].DNST != nil || profiles[1].PanelDNST != nil {
		t.Fatalf("profiles = %#v", profiles)
	}
	if p, ok := profile.Pick(profiles, "auto", "", ""); !ok || p.ID != "pth_ok" {
		t.Fatalf("Auto's home = %q", p.ID)
	}
	if others := profile.Others(profiles, "auto", "", "", "", false, ""); len(others) != 0 {
		t.Fatalf("the DNS tunnel is in the round of ordinary paths: %d", len(others))
	}
	want := []netip.AddrPort{netip.MustParseAddrPort("192.0.2.53:53"), netip.MustParseAddrPort("192.0.2.9:53")}
	if got := profiles[0].PanelDNST.Endpoints(addrs("192.0.2.9")); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("endpoints = %v", got)
	}

	// A sync with the path and no block keeps the list; one with neither drops it.
	panel.set(func() { panel.syncBody = dnstDoc(t, nil, dnstPath(""), ordinary) })
	if _, err = store.Refresh(context.Background(), sub.ID); err != nil || stored() == nil || len(stored().Resolvers) != 2 {
		t.Fatalf("the list after a sync with no block: %#v, %v", stored(), err)
	}
	panel.set(func() { panel.syncBody = dnstDoc(t, nil, ordinary) })
	if _, err = store.Refresh(context.Background(), sub.ID); err != nil || stored() != nil {
		t.Fatalf("the list after a sync with no path: %#v, %v", stored(), err)
	}
}
