package profile

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"net/netip"
)

func TestParseHy2(t *testing.T) {
	pin := strings.Repeat("ab", 32)
	got, err := ParseHy2("hysteria2://user%3Asecret@10.77.0.11:4433/?sni=relay.example&obfs=gecko&obfs-password=obfs%2Bpw&pinSHA256=" + pin)
	if err != nil {
		t.Fatal(err)
	}
	if got.Auth != "user:secret" || got.Host != "10.77.0.11" || got.Port != 4433 || got.ServerName != "relay.example" {
		t.Fatalf("unexpected Hysteria2 identity")
	}
	if got.Obfs != "gecko" || got.ObfsPassword != "obfs+pw" || !got.HasPin || got.Insecure {
		t.Fatalf("unexpected Hysteria2 options")
	}
	if hex.EncodeToString(got.PinSHA256[:]) != pin {
		t.Fatal("certificate pin was not decoded")
	}
}

func TestParseHy2WithoutPinAndInsecure(t *testing.T) {
	plain, err := ParseHy2("hy2://token@example.test:443")
	if err != nil {
		t.Fatal(err)
	}
	if plain.HasPin || plain.Insecure || plain.ServerName != "example.test" {
		t.Fatalf("unexpected default TLS options")
	}
	insecure, err := ParseHy2("hy2://token@example.test:443?insecure=1")
	if err != nil || !insecure.Insecure || insecure.HasPin {
		t.Fatalf("insecure URI = %#v, %v", insecure, err)
	}
}

func TestParseHy2PortHopping(t *testing.T) {
	for _, test := range []struct {
		raw  string
		port uint16
	}{
		{"hy2://token@example.test:443?mport=20000-20100", 443},
		{"hy2://token@example.test:20000-20100", 20000},
		{"hy2://token@example.test:443,20000-20100", 443},
	} {
		got, err := ParseHy2(test.raw)
		if err != nil || got.Port != test.port || got.Ports != "20000-20100" {
			t.Errorf("ParseHy2(%q) = %#v, %v", test.raw, got, err)
		}
	}
	for _, raw := range []string{
		"hy2://token@example.test:443?mport=0-10",
		"hy2://token@example.test:443?mport=200-100",
		"hy2://token@example.test:20000-70000",
	} {
		if _, err := ParseHy2(raw); err == nil {
			t.Errorf("ParseHy2(%q) should reject an invalid port range", raw)
		}
	}
}

func TestParseAWG(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	conf := `[Interface]
Address = 10.66.4.3/32, fd66:66:0:1::3/128
DNS = 1.1.1.1, resolver.example, 2001:4860:4860::8888
MTU = 1280
PrivateKey = ` + key + `
Jc = 5
Jmin = 20
Jmax = 90
S1 = 13
S2 = 14
S3 = 15
S4 = 16
H1 = 1-2
H2 = 3
H3 = 4-5
H4 = 6
I1 = <b 0x4142><t>
HeaderProtectionKey = ` + key + `
ContentPaddingAddition = 20-63
RekeyAfterTime = 124-145
RekeyTimeout = 6-8
RejectAfterTime = 190-207
KeepaliveTimeout = 14-20
MaxHandshakeAttempts = 16-20
RandomTrailers = on
DisableCookies = off
[Peer]
PublicKey = ` + key + `
PresharedKey = ` + key + `
AllowedIPs = 0.0.0.0/0, ::/0
Endpoint = vpn.example:10796
PersistentKeepalive = 25-30
`
	got, err := ParseAWG(conf)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Addresses) != 2 || got.Addresses[0].String() != "10.66.4.3/32" || got.MTU != 1280 {
		t.Fatalf("unexpected interface settings: %#v", got)
	}
	if len(got.DNS) != 2 || got.DNS[0].String() != "1.1.1.1" || got.DNS[1].String() != "2001:4860:4860::8888" {
		t.Fatalf("unexpected DNS servers: %v", got.DNS)
	}
	if got.EndpointHost != "vpn.example" || got.EndpointPort != 10796 || len(got.AllowedIPs) != 2 {
		t.Fatalf("unexpected peer settings")
	}
	for _, line := range []string{
		"jc=5", "jmin=20", "jmax=90", "s1=13", "s2=14", "s3=15", "s4=16",
		"private_key=" + strings.Repeat("00", 32), "h1=1-2", "h2=3", "h3=4-5", "h4=6",
		"i1=<b 0x4142><t>", "header_protection_key=" + strings.Repeat("00", 32),
		"content_padding_addition=20-63", "rekey_after_time=124-145", "rekey_timeout=6-8",
		"reject_after_time=190-207", "keepalive_timeout=14-20", "max_handshake_attempts=16-20",
		"random_trailers=true", "disable_cookies=false", "preshared_key=" + strings.Repeat("00", 32),
		"persistent_keepalive_interval=25-30", "allowed_ip=0.0.0.0/0", "allowed_ip=::/0",
	} {
		if !strings.Contains(got.uapi, line+"\n") {
			t.Errorf("UAPI is missing field %q", line)
		}
	}
	if strings.Contains(got.uapi, "endpoint=") {
		t.Fatal("unresolved endpoint was included in UAPI")
	}
	endpoint := netip.MustParseAddrPort("198.51.100.4:10796")
	if !strings.HasSuffix(got.UAPI(endpoint), "endpoint=198.51.100.4:10796\n") {
		t.Fatal("resolved endpoint was not rendered in UAPI")
	}
}

func TestParseAWGErrorsDoNotLeakSecrets(t *testing.T) {
	secret := "conf-private-key-secret-marker"
	conf := `[Interface]
PrivateKey = ` + secret + `
[Peer]
PublicKey = also-not-a-key
AllowedIPs = 0.0.0.0/0
Endpoint = vpn.example:51820
`
	_, err := ParseAWG(conf)
	if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "also-not-a-key") {
		t.Fatalf("unexpected configuration error: %v", err)
	}
}

func TestLoadNamesServerIDOnProfileError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	data := `{"servers":[{"id":"de1-hy2","name":"Germany","protocol":"hysteria2","uri":"not a secret uri"}]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "de1-hy2") || strings.Contains(err.Error(), "not a secret uri") {
		t.Fatalf("Load() error = %v", err)
	}
}

func TestPick(t *testing.T) {
	profiles := []Profile{
		{ID: "hy2-first", Protocol: "hysteria2"},
		{ID: "awg-second", Protocol: "awg"},
		{ID: "hy2-third", Protocol: "hysteria2"},
	}
	for _, test := range []struct {
		server, protocol, want string
	}{
		{"auto", "awg", "awg-second"},
		{"", "auto", "hy2-first"},
		{"hy2-third", "hysteria2", "hy2-third"},
	} {
		got, ok := Pick(profiles, test.server, test.protocol, "")
		if !ok || got.ID != test.want {
			t.Errorf("Pick(%q, %q) = %#v, %v; want %q", test.server, test.protocol, got, ok, test.want)
		}
	}
	if _, ok := Pick(profiles, "awg-second", "hysteria2", ""); ok {
		t.Fatal("Pick matched an id with the wrong protocol")
	}
	profiles[0].Sub = "one"
	profiles[1].Sub = "two"
	if got, ok := Pick(profiles, "auto", "auto", "two"); !ok || got.ID != "awg-second" {
		t.Fatalf("Pick with subscription = %#v, %v", got, ok)
	}
}

func TestPickForSettingsGameModePrefersAWG(t *testing.T) {
	profiles := []Profile{
		{ID: "hy2", Protocol: "hysteria2", Sub: "one"},
		{ID: "awg", Protocol: "awg", Sub: "one"},
		{ID: "other-awg", Protocol: "awg", Sub: "two"},
		{ID: "only-hy2", Protocol: "hysteria2", Sub: "three"},
	}
	if got, ok := PickForSettings(profiles, "auto", "auto", "one", "auto", true); !ok || got.ID != "awg" {
		t.Fatalf("game selection = %#v, %v; want awg", got, ok)
	}
	if got, ok := PickForSettings(profiles, "auto", "auto", "one", "hysteria2", true); !ok || got.ID != "hy2" {
		t.Fatalf("configured protocol selection = %#v, %v; want hy2", got, ok)
	}
	if got, ok := PickForSettings(profiles, "awg", "hysteria2", "one", "hysteria2", true); !ok || got.ID != "awg" {
		t.Fatalf("concrete server selection = %#v, %v; want awg", got, ok)
	}
	if got, ok := PickForSettings(profiles, "auto", "auto", "one", "auto", true); !ok || got.ID == "other-awg" {
		t.Fatalf("subscription selection = %#v, %v; selected server from another subscription", got, ok)
	}
	if got, ok := PickForSettings(profiles, "auto", "auto", "three", "auto", true); !ok || got.ID != "only-hy2" {
		t.Fatalf("game fallback = %#v, %v; want the only available server", got, ok)
	}
}

func TestNext(t *testing.T) {
	profiles := []Profile{
		{ID: "a", Sub: "one", Protocol: "hysteria2"}, {ID: "b", Sub: "one", Protocol: "awg"},
		{ID: "x", Sub: "two", Protocol: "hysteria2"}, {ID: "c", Sub: "one", Protocol: "hysteria2"},
	}
	for _, test := range []struct {
		name                         string
		server, protocol, sub, after string
		configured, want             string
		ok                           bool
	}{
		{"explicit, stays in its subscription", "a", "auto", "", "a", "auto", "b", true},
		{"wraps around", "a", "auto", "", "c", "auto", "a", true},
		{"auto stands for the first server", "auto", "auto", "one", "auto", "auto", "b", true},
		{"auto with an empty after", "auto", "auto", "one", "", "auto", "b", true},
		{"configured protocol skips the others", "auto", "auto", "one", "a", "hysteria2", "c", true},
		{"the chosen server stays in the round", "b", "auto", "", "b", "hysteria2", "c", true},
		{"round back to the chosen server", "b", "auto", "", "c", "hysteria2", "a", true},
		{"after left the subscription", "a", "auto", "", "gone", "auto", "a", true},
		{"a single server has no next", "x", "auto", "", "x", "auto", "", false},
		{"unknown server", "nope", "auto", "", "nope", "auto", "", false},
	} {
		got, ok := Next(profiles, test.server, test.protocol, test.sub, test.configured, false, test.after)
		if got != test.want || ok != test.ok {
			t.Errorf("%s: Next = %q, %v; want %q, %v", test.name, got, ok, test.want, test.ok)
		}
	}
}

func TestOthers(t *testing.T) {
	profiles := []Profile{
		{ID: "a", Sub: "one", Protocol: "hysteria2"}, {ID: "b", Sub: "one", Protocol: "awg"},
		{ID: "x", Sub: "two", Protocol: "hysteria2"}, {ID: "c", Sub: "one", Protocol: "hysteria2"},
	}
	ids := func(list []Profile) (out string) {
		for _, p := range list {
			out += p.ID
		}
		return out
	}
	for _, test := range []struct {
		name                                  string
		server, sub, except, configured, want string
	}{
		{"every other server of the subscription", "a", "", "a", "auto", "bc"},
		{"auto stands for the picked server", "auto", "one", "auto", "auto", "bc"},
		{"moved away: the chosen one is in the round", "a", "", "c", "auto", "ab"},
		{"protocol skips the others, not the chosen", "b", "", "b", "hysteria2", "ac"},
		{"a single server has no other", "x", "", "x", "auto", ""},
		{"unknown server", "nope", "", "nope", "auto", ""},
	} {
		if got := ids(Others(profiles, test.server, "auto", test.sub, test.configured, false, test.except)); got != test.want {
			t.Errorf("%s: Others = %q; want %q", test.name, got, test.want)
		}
	}
}

func TestWhitelistPurposeSelectionAndFailover(t *testing.T) {
	profiles := []Profile{
		{ID: "marked-vless", Sub: "one", Protocol: "vless", Purpose: PurposeWhitelist},
		{ID: "hy2", Sub: "one", Protocol: "hysteria2"},
		{ID: "marked-awg", Sub: "one", Protocol: "awg", Purpose: PurposeWhitelist},
		{ID: "vless", Sub: "one", Protocol: "vless"},
		{ID: "only-marked", Sub: "two", Protocol: "hysteria2", Purpose: PurposeWhitelist},
	}
	for _, test := range []struct {
		name, requested, configured, want string
		game                              bool
	}{
		{"protocol preference skips marked paths", "vless", "auto", "vless", false},
		{"configured protocol skips marked paths", "auto", "hysteria2", "hy2", false},
		{"game mode skips marked AWG before choosing", "auto", "auto", "hy2", true},
	} {
		got, ok := PickForSettings(profiles, "auto", test.requested, "one", test.configured, test.game)
		if !ok || got.ID != test.want {
			t.Errorf("%s: picked %#v, %v; want %q", test.name, got, ok, test.want)
		}
	}
	if _, ok := PickForSettings(profiles, "auto", "auto", "two", "auto", false); ok {
		t.Fatal("automatic choice picked the only marked profile")
	}
	if got, ok := PickForSettings(profiles, "marked-vless", "hysteria2", "one", "hysteria2", false); !ok || got.ID != "marked-vless" {
		t.Fatalf("named marked path = %#v, %v; want marked-vless", got, ok)
	}
	_, ring, ok := Ring(profiles, "hy2", "auto", "one", "auto", false)
	if !ok || len(ring) != 2 || ring[0].ID != "hy2" || ring[1].ID != "vless" {
		t.Fatalf("ordinary failover ring = %#v, %v", ring, ok)
	}
	if got, ok := Next(profiles, "hy2", "auto", "one", "auto", false, "hy2"); !ok || got != "vless" {
		t.Fatalf("Next skipped marked path = %q, %v", got, ok)
	}
	if got := Others(profiles, "hy2", "auto", "one", "auto", false, "hy2"); len(got) != 1 || got[0].ID != "vless" {
		t.Fatalf("ordinary alternates = %#v", got)
	}
}

func TestParseUintRange(t *testing.T) {
	for input, expected := range map[string]string{"5": "5", "20-63": "20-63", "0003-0004": "3-4"} {
		got, err := parseUintRange(input, 16)
		if err != nil || got != expected {
			t.Errorf("parseUintRange(%q) = %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"", "8-2", "1-2-3", "65536", "x-y"} {
		if _, err := parseUintRange(input, 16); err == nil {
			t.Errorf("parseUintRange(%q) should fail", input)
		}
	}
}

func TestAutoWaves(t *testing.T) {
	path := func(id, protocol, host, via string) Profile {
		p := Profile{ID: id, Protocol: protocol, Via: via}
		switch protocol {
		case "hysteria2":
			p.Hy2 = &Hy2{Host: host, Port: 443}
		case "awg":
			p.AWG = &AWG{EndpointHost: host, EndpointPort: 51820}
		case "vless":
			p.VLESS = &VLESS{Host: host, Port: 443}
		case "trusttunnel":
			p.TT = &TrustTunnel{Addresses: []string{host + ":443"}}
		}
		return p
	}
	same := func(id, via string) Profile { return path(id, "hysteria2", "h"+id+".example", via) }
	var many []Profile
	for i := range 11 {
		many = append(many, same("d"+strconv.Itoa(i), ""))
	}
	tests := []struct {
		name       string
		candidates []Profile
		avoid      []string
		want       string
	}{
		{"direct first", []Profile{same("r1", "relay"), same("d1", ""), same("d2", "direct")}, nil, "d1,d2|r1"},
		{"relays follow in the second wave", []Profile{path("d1", "hysteria2", "a", ""), path("d2", "vless", "b", ""), path("d3", "awg", "c", ""), same("r1", "warp"), same("r2", "relay")}, nil, "d1,d2,d3|r1,r2"},
		{"UDP and TCP alternate", []Profile{path("u1", "hysteria2", "a", ""), path("u2", "awg", "b", ""), path("t1", "vless", "c", ""), path("t2", "trusttunnel", "d", "")}, nil, "u1,t1,u2|t2"},
		{"a host is not twice in a wave", []Profile{path("a1", "hysteria2", "x", ""), path("a2", "vless", "x", ""), path("a3", "vless", "y", "")}, nil, "a1,a3,a2"},
		{"avoided paths are left out", []Profile{same("d1", ""), same("d2", ""), same("d3", "")}, []string{"d1"}, "d2,d3"},
		{"all avoided: all of them", []Profile{same("d1", ""), same("d2", "")}, []string{"d1", "d2"}, "d1,d2"},
		{"one path", []Profile{same("d1", "")}, nil, "d1"},
		{"relays only", []Profile{same("r1", "relay"), same("r2", "warp"), same("r3", "relay"), same("r4", "relay")}, nil, "r1,r2,r3|r4"},
		{"three waves at most", many, nil, "d0,d1,d2|d3,d4,d5|d6,d7,d8"},
		{"nothing to try", nil, nil, ""},
	}
	for _, test := range tests {
		var waves []string
		for _, wave := range AutoWaves(test.candidates, test.avoid, true) {
			ids := make([]string, len(wave))
			for i, p := range wave {
				ids[i] = p.ID
			}
			waves = append(waves, strings.Join(ids, ","))
		}
		if got := strings.Join(waves, "|"); got != test.want {
			t.Errorf("%s: waves = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestIPv6Literal(t *testing.T) {
	for host, want := range map[string]bool{
		"192.0.2.1": false, "192.0.2.1:443": false, "node.example": false, "node.example:443": false, "": false,
		"2001:db8::1": true, "[2001:db8::1]": true, "[2001:db8::1]:443": true, "::ffff:192.0.2.1": false,
	} {
		if got := IPv6Literal(host); got != want {
			t.Errorf("IPv6Literal(%q) = %v, want %v", host, got, want)
		}
	}
}

// A path needs IPv6 when its entry address is an IPv6 literal, whatever the protocol (a relay's arm is just its address).
func TestNeedsIPv6(t *testing.T) {
	for name, test := range map[string]struct {
		p    Profile
		want bool
	}{
		"hysteria2":         {Profile{Protocol: "hysteria2", Hy2: &Hy2{Host: "2001:db8::1", Port: 443}}, true},
		"hysteria2 name":    {Profile{Protocol: "hysteria2", Hy2: &Hy2{Host: "node.example", Port: 443}}, false},
		"awg":               {Profile{Protocol: "awg", AWG: &AWG{EndpointHost: "[2001:db8::1]", EndpointPort: 51820}}, true},
		"awg ipv4":          {Profile{Protocol: "awg", AWG: &AWG{EndpointHost: "192.0.2.1", EndpointPort: 51820}}, false},
		"vless relay arm":   {Profile{Protocol: "vless", Via: "relay", VLESS: &VLESS{Host: "2001:db8::2", Port: 443}}, true},
		"trusttunnel":       {Profile{Protocol: "trusttunnel", TT: &TrustTunnel{Addresses: []string{"[2001:db8::1]:443"}}}, true},
		"trusttunnel mixed": {Profile{Protocol: "trusttunnel", TT: &TrustTunnel{Addresses: []string{"[2001:db8::1]:443", "192.0.2.1:443"}}}, false},
		"no endpoint":       {Profile{Protocol: "vless"}, false},
	} {
		if got := test.p.NeedsIPv6(); got != test.want {
			t.Errorf("%s: NeedsIPv6 = %v, want %v", name, got, test.want)
		}
	}
}

func TestAutoWavesLeavesIPv6PathsToDevicesWithIPv6(t *testing.T) {
	v4 := Profile{ID: "a", Protocol: "hysteria2", Hy2: &Hy2{Host: "192.0.2.1", Port: 443}}
	v6 := Profile{ID: "b", Protocol: "vless", VLESS: &VLESS{Host: "2001:db8::1", Port: 443}}
	count := func(waves [][]Profile) (n int) {
		for _, wave := range waves {
			n += len(wave)
		}
		return n
	}
	if n := count(AutoWaves([]Profile{v4, v6}, nil, true)); n != 2 {
		t.Errorf("with IPv6: %d paths, want 2", n)
	}
	waves := AutoWaves([]Profile{v4, v6}, []string{"a"}, false) // v4 avoided, v6 unusable: the avoided one is all there is
	if len(waves) != 1 || len(waves[0]) != 1 || waves[0][0].ID != "a" {
		t.Errorf("without IPv6: %v, want the IPv4 path only", waves)
	}
	if waves := AutoWaves([]Profile{v6}, nil, false); waves != nil {
		t.Errorf("only IPv6 paths without IPv6: %v, want none", waves)
	}
}
