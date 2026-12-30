package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

func TestStoreRoundTripAndChanges(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got != Defaults() {
		t.Fatalf("initial settings = %#v, want defaults", got)
	}
	patch := map[string]json.RawMessage{
		"kill_switch":  json.RawMessage(`"always"`),
		"lan":          json.RawMessage(`false`),
		"protocol":     json.RawMessage(`"awg"`),
		"game":         json.RawMessage(`true`),
		"route_mode":   json.RawMessage(`"smart"`),
		"route_region": json.RawMessage(`"ru"`),
	}
	if got, err := store.Set(patch); err != nil || got != (Settings{KillSwitch: "always", LAN: false, Protocol: "awg", Game: true, RouteMode: "smart", RouteRegion: "ru", OnServerDown: "reconnect", AutoSwitch: true, DNS: "auto", ProxySocksPort: 1080, ProxyHTTPPort: 8080, Mode: "vpn", BypassDirect: true}) {
		t.Fatalf("Set() = %#v, %v", got, err)
	}
	select {
	case <-store.Changes():
	default:
		t.Fatal("Set() did not signal Changes")
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get(); got != store.Get() {
		t.Fatalf("reopened settings = %#v, want %#v", got, store.Get())
	}
	if got, err := reopened.Set(map[string]json.RawMessage{"route_mode": json.RawMessage(`"selected"`)}); err != nil || got.RouteMode != "selected" {
		t.Fatalf("selected route mode = %#v, %v", got, err)
	}
	if got, err := reopened.Set(map[string]json.RawMessage{"protocol": json.RawMessage(`"vless"`)}); err != nil || got.Protocol != "vless" {
		t.Fatalf("vless protocol = %#v, %v", got, err)
	}
	if got, err := reopened.Set(map[string]json.RawMessage{"protocol": json.RawMessage(`"trusttunnel"`)}); err != nil || got.Protocol != "trusttunnel" {
		t.Fatalf("trusttunnel protocol = %#v, %v", got, err)
	}
	got, mistErr := reopened.Set(map[string]json.RawMessage{"protocol": json.RawMessage(`"mist"`)})
	if profile.MistAvailable && (mistErr != nil || got.Protocol != "mist") || !profile.MistAvailable && mistErr != ErrBadParams {
		t.Fatalf("mist protocol = %#v, %v", got, mistErr)
	}
	if _, err := reopened.Set(map[string]json.RawMessage{"protocol": json.RawMessage(`"vmess"`)}); err != ErrBadParams {
		t.Fatalf("unknown protocol error = %v, want ErrBadParams", err)
	}
}

func TestMistStoredPreference(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"kill_switch":"always","protocol":"mist"}`)
	if err := os.WriteFile(filepath.Join(dir, fileName), data, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := "auto"
	if profile.MistAvailable {
		want = "mist"
	}
	if got := s.Get(); got.Protocol != want || got.KillSwitch != "always" {
		t.Fatalf("unexpected stored preferences: %+v", got)
	}
}

func TestStoreDefaultsOnBrokenFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(`{"kill_switch":`), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got != Defaults() {
		t.Fatalf("settings = %#v, want defaults", got)
	}
}

func TestStoreKeepsKnownValuesWithUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"kill_switch":"always","future_setting":true}`)
	if err := os.WriteFile(filepath.Join(dir, fileName), data, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.KillSwitch != "always" || got.Protocol != Defaults().Protocol {
		t.Fatalf("settings with an unknown key = %#v", got)
	}
}

func TestWhitelistAutoDefaultAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if store.Get().WhitelistAuto {
		t.Fatal("whitelist_auto defaulted to true")
	}
	got, err := store.Set(map[string]json.RawMessage{"whitelist_auto": json.RawMessage(`true`)})
	if err != nil || !got.WhitelistAuto {
		t.Fatalf("Set(whitelist_auto) = %#v, %v", got, err)
	}
	encoded, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(encoded), `"whitelist_auto":true`) {
		t.Fatalf("settings JSON = %s, %v", encoded, err)
	}
	reopened, err := Open(dir)
	if err != nil || !reopened.Get().WhitelistAuto {
		t.Fatalf("reopened whitelist_auto = %v, %v", reopened.Get().WhitelistAuto, err)
	}
}

func TestStoreConnectionSettings(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	good := []struct{ key, in, want string }{
		{"dns", `"1.1.1.1"`, "1.1.1.1"},
		{"dns", `" 9.9.9.9 , 2001:4860:4860:0:0:0:0:8888 "`, "9.9.9.9,2001:4860:4860::8888"},
		{"dns", `"::ffff:8.8.8.8"`, "8.8.8.8"},
		{"dns", `"auto"`, "auto"},
	}
	for _, c := range good {
		got, err := store.Set(map[string]json.RawMessage{c.key: json.RawMessage(c.in)})
		if err != nil || got.DNS != c.want {
			t.Fatalf("dns %s = %q, %v; want %q", c.in, got.DNS, err, c.want)
		}
	}
	got, err := store.Set(map[string]json.RawMessage{
		"on_server_down": json.RawMessage(`"next"`), "restore": json.RawMessage(`true`),
		"last_on": json.RawMessage(`true`), "mtu": json.RawMessage(`1400`),
	})
	if err != nil || got.OnServerDown != "next" || !got.Restore || !got.LastOn || got.MTU != 1400 {
		t.Fatalf("Set() = %#v, %v", got, err)
	}
	if got, err = store.Set(map[string]json.RawMessage{"mtu": json.RawMessage(`0`)}); err != nil || got.MTU != 0 {
		t.Fatalf("mtu 0 = %#v, %v", got, err)
	}
	if got, err = store.Set(map[string]json.RawMessage{"on_server_down": json.RawMessage(`"fastest"`)}); err != nil || got.OnServerDown != "fastest" {
		t.Fatalf("on_server_down fastest = %#v, %v", got, err)
	}
	for _, patch := range []map[string]json.RawMessage{
		{"on_server_down": json.RawMessage(`"slowest"`)},
		{"restore": json.RawMessage(`null`)},
		{"mtu": json.RawMessage(`1279`)},
		{"mtu": json.RawMessage(`1501`)},
		{"mtu": json.RawMessage(`null`)},
		{"mtu": json.RawMessage(`1400.5`)},
		{"mtu": json.RawMessage(`"1400"`)},
		{"dns": json.RawMessage(`""`)},
		{"dns": json.RawMessage(`null`)},
		{"dns": json.RawMessage(`"1.1.1.1,"`)},
		{"dns": json.RawMessage(`"1.1.1.1,8.8.8.8,9.9.9.9"`)},
		{"dns": json.RawMessage(`"1.1.1.1:53"`)},
		{"dns": json.RawMessage(`"dns.example"`)},
		{"dns": json.RawMessage(`"0.0.0.0"`)},
		{"dns": json.RawMessage(`"::"`)},
		{"dns": json.RawMessage(`"127.0.0.1"`)},
		{"dns": json.RawMessage(`"::1"`)},
		{"dns": json.RawMessage(`"fe80::1%eth0"`)},
	} {
		if _, err := store.Set(patch); err != ErrBadParams {
			t.Fatalf("Set(%s) error = %v, want ErrBadParams", patch, err)
		}
	}
	if addrs := (Settings{DNS: "9.9.9.9,2001:db8::1"}).DNSAddrs(); len(addrs) != 2 || addrs[1].String() != "2001:db8::1" {
		t.Fatalf("DNSAddrs = %v", addrs)
	}
	if addrs := Defaults().DNSAddrs(); addrs != nil {
		t.Fatalf("auto DNSAddrs = %v, want nil", addrs)
	}
}

func TestStoreRejectsUnknownAndBadValues(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, patch := range []map[string]json.RawMessage{
		{"unknown": json.RawMessage(`true`)},
		{"lan": json.RawMessage(`null`)},
		{"kill_switch": json.RawMessage(`"sometimes"`)},
		{"route_mode": json.RawMessage(`"regional"`)},
		{"route_region": json.RawMessage(`"RU"`)},
		{"route_region": json.RawMessage(`"usa"`)},
		{"route_region": json.RawMessage(`"u1"`)},
	} {
		if _, err := store.Set(patch); err != ErrBadParams {
			t.Fatalf("Set(%v) error = %v, want ErrBadParams", patch, err)
		}
	}
	if got := store.Get(); got != Defaults() {
		t.Fatalf("invalid patch changed settings: %#v", got)
	}
}

func TestProxyKeys(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.Proxy || got.ProxyLAN || got.ProxyLocalLogin {
		t.Fatalf("defaults = %#v, the proxy must be off", got)
	}
	for _, bad := range []string{`"true"`, `1`, `null`, `[]`} {
		for _, key := range []string{"proxy", "proxy_lan", "proxy_local_login"} {
			if _, err := store.Set(map[string]json.RawMessage{key: json.RawMessage(bad)}); err != ErrBadParams {
				t.Fatalf("%s=%s: err = %v, want ErrBadParams", key, bad, err)
			}
		}
	}
	got, err := store.Set(map[string]json.RawMessage{"proxy": json.RawMessage(`true`), "proxy_lan": json.RawMessage(`true`), "proxy_local_login": json.RawMessage(`true`)})
	if err != nil || !got.Proxy || !got.ProxyLAN || !got.ProxyLocalLogin {
		t.Fatalf("Set() = %#v, %v", got, err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get(); !got.Proxy || !got.ProxyLAN || !got.ProxyLocalLogin {
		t.Fatalf("reopened = %#v, the keys were not saved", got)
	}
	data, _ := json.Marshal(reopened.Get())
	if !strings.Contains(string(data), `"proxy":true`) || !strings.Contains(string(data), `"proxy_lan":true`) {
		t.Fatalf("encoded = %s", data)
	}
}

func TestProxyPorts(t *testing.T) {
	open := func(file string) Settings {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, fileName), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		store, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return store.Get()
	}
	for file, want := range map[string][2]int{
		`{"proxy":true,"proxy_lan":true}`:                                    {1080, 8080}, // of a version without the ports
		`{"proxy":true,"proxy_socks_port":1090}`:                             {1090, 8080},
		`{"proxy":true,"proxy_socks_port":8080,"proxy_http_port":1080}`:      {8080, 1080},
		`{"proxy":true,"proxy_socks_port":80,"proxy_http_port":9000}`:        {1080, 9000},
		`{"proxy":true,"proxy_socks_port":9000,"proxy_http_port":9000}`:      {1080, 8080},
		`{"proxy":true,"proxy_socks_port":8080}`:                             {1080, 8080}, // both would be 8080
		`{"proxy":true,"proxy_socks_port":"9000","proxy_http_port":70000.5}`: {1080, 8080},
	} {
		if got := open(file); !got.Proxy || got.ProxySocksPort != want[0] || got.ProxyHTTPPort != want[1] {
			t.Errorf("%s: %v, %d and %d, want %v", file, got.Proxy, got.ProxySocksPort, got.ProxyHTTPPort, want)
		}
	}

	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	set := func(patch string) error {
		t.Helper()
		var values map[string]json.RawMessage
		if err := json.Unmarshal([]byte(patch), &values); err != nil {
			t.Fatal(err)
		}
		_, err := store.Set(values)
		return err
	}
	for _, bad := range []string{`{"proxy_http_port":1023}`, `{"proxy_http_port":65536}`, `{"proxy_http_port":"9000"}`, `{"proxy_http_port":null}`, `{"proxy_http_port":9000.5}`,
		`{"proxy_http_port":1080}`, `{"proxy_socks_port":9000,"proxy_http_port":9000}`} {
		if err := set(bad); err != ErrBadParams {
			t.Errorf("%s: err = %v, want ErrBadParams", bad, err)
		}
	}
	for _, good := range []string{`{"proxy_socks_port":1024,"proxy_http_port":65535}`, `{"proxy_socks_port":65535,"proxy_http_port":1024}`, `{"proxy_http_port":9000}`} {
		if err := set(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get(); got.ProxySocksPort != 65535 || got.ProxyHTTPPort != 9000 {
		t.Fatalf("after a restart: %d and %d", got.ProxySocksPort, got.ProxyHTTPPort)
	}
}

func TestAutoSwitchKey(t *testing.T) {
	dir := t.TempDir()
	// a file from before the key existed turns it on
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(`{"lan":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !store.Get().AutoSwitch || store.Get().LAN {
		t.Fatalf("defaults = %#v, want auto_switch on and the file's lan", store.Get())
	}
	for _, bad := range []string{`"false"`, `0`, `null`, `[]`} {
		if _, err := store.Set(map[string]json.RawMessage{"auto_switch": json.RawMessage(bad)}); err != ErrBadParams {
			t.Fatalf("auto_switch=%s: err = %v, want ErrBadParams", bad, err)
		}
	}
	if got, err := store.Set(map[string]json.RawMessage{"auto_switch": json.RawMessage(`false`)}); err != nil || got.AutoSwitch {
		t.Fatalf("Set(false) = %#v, %v", got, err)
	}
	reopened, err := Open(dir)
	if err != nil || reopened.Get().AutoSwitch {
		t.Fatalf("reopened = %#v, %v: the key was not saved", reopened.Get(), err)
	}
}

func TestMode(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.Mode != "vpn" || !got.BypassDirect || got.KillSwitchNow() != "while" {
		t.Fatalf("defaults: %#v", got)
	}
	if _, err := store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"proxy"`)}); err != ErrBadParams {
		t.Fatalf("an unknown mode: %v", err)
	}
	got, err := store.Set(map[string]json.RawMessage{"mode": json.RawMessage(`"bypass"`), "kill_switch": json.RawMessage(`"always"`), "bypass_direct": json.RawMessage(`false`)})
	if err != nil || got.KillSwitch != "always" || got.KillSwitchNow() != "off" || got.BypassDirect {
		t.Fatalf("bypass: %#v, %v", got, err)
	}
}
