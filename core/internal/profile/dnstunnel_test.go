package profile

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func TestParseDNSTunnelPath(t *testing.T) {
	const secret = "kid1.SECRETsecret_-"
	const serverKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8" // 32 bytes, not a real key
	settings := func(change map[string]any) json.RawMessage {
		m := map[string]any{"v": 1, "server_public_key": serverKey, "domain": "k3x9ab.t.example.com", "key": secret, "udp": true, "kbps_hint": 200, "later": []int{1}}
		for k, v := range change {
			m[k] = v
		}
		data, _ := json.Marshal(m)
		return data
	}
	got, err := ParseDNSTunnelPath(settings(nil))
	if err != nil || *got != (DNSTunnel{V: 1, Domain: "k3x9ab.t.example.com", Key: secret, ServerKey: serverKey, KbpsHint: 200}) {
		t.Fatalf("good = %#v, %v (udp and unknown fields are ignored)", got, err)
	}
	if got, err = ParseDNSTunnelPath(settings(map[string]any{"kbps_hint": nil})); err != nil || got.KbpsHint != 0 {
		t.Fatalf("no kbps_hint = %#v, %v", got, err)
	}
	for name, change := range map[string]map[string]any{
		"v2":                    {"v": 2},
		"v3":                    {"v": 3},
		"no server key":         {"server_public_key": nil},
		"short server key":      {"server_public_key": "AAEC"},
		"padded server key":     {"server_public_key": serverKey + "="},
		"std base64 server key": {"server_public_key": strings.Repeat("+", 43)},
		"bad hex server key":    {"server_public_key": strings.Repeat("zz", 32)},
		"no v":                  {"v": nil},
		"empty key":             {"key": ""},
		"no key":                {"key": nil},
		"bad domain":            {"domain": "bad_name.example.com"},
		"one label":             {"domain": "example"},
		"empty label":           {"domain": "a..example.com"},
		"hyphen start":          {"domain": "-a.example.com"},
		"empty domain":          {"domain": ""},
		"key a number":          {"key": 5},
	} {
		if _, err := ParseDNSTunnelPath(settings(change)); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: the key is in the error %q", name, err)
		}
	}
	// A key that is not a string fails inside the decoder: its text must not come back in the error either.
	if _, err := ParseDNSTunnelPath(json.RawMessage(`{"v":1,"domain":"a.example.com","key":{"SECRETsecret":1}}`)); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("object key: %v", err)
	}
	if _, err := ParseDNSTunnelPath(nil); err == nil {
		t.Error("empty settings accepted")
	}
}

func TestDNSTunnelEndpoints(t *testing.T) {
	list := &DNSTunnelResolvers{ClientASN: 64496, Resolvers: []DNSResolver{
		{Addr: "192.0.2.1:53"},
		{Addr: "system"},
		{Addr: "192.0.2.53:53", ASN: []uint32{64497, 64496}},
		{Addr: "192.0.2.1:53", ASN: []uint32{64496}}, // a duplicate that sorts first: it wins, the later one goes
		{Addr: "[2001:db8::53]:5353"},
	}}
	system := []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.77"), netip.MustParseAddr("2001:db8::1")}
	want := []netip.AddrPort{
		netip.MustParseAddrPort("192.0.2.53:53"), netip.MustParseAddrPort("192.0.2.1:53"),
		netip.MustParseAddrPort("192.0.2.77:53"), netip.MustParseAddrPort("[2001:db8::53]:5353"),
	}
	if got := list.Endpoints(system); !reflect.DeepEqual(got, want) {
		t.Fatalf("endpoints = %v, want %v", got, want)
	}
	if got := list.Endpoints(nil); len(got) != 3 {
		t.Fatalf("without system DNS: %v", got)
	}
	if (*DNSTunnelResolvers)(nil).Endpoints(system) != nil {
		t.Fatal("a nil list has endpoints")
	}
}

func TestDNSTunnelServerKeyAsHex(t *testing.T) {
	settings := `{"v":1,"domain":"a.example.com","key":"kid.k","server_public_key":"` + strings.Repeat("0a", 32) + `"}`
	if got, err := ParseDNSTunnelPath(json.RawMessage(settings)); err != nil || len(got.ServerKey) != 64 {
		t.Fatalf("hex key = %#v, %v", got, err)
	}
}
