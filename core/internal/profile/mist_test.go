package profile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMistPath(t *testing.T) {
	first := "https://[2001:db8::1]:8443/mist/v1"
	second := "https://relay.example.test:443/mist/v1"
	key := strings.Repeat("ab", 32)
	parse := func(urls []string, token, serverName string) (*Mist, error) {
		b, _ := json.Marshal(map[string]any{"urls": urls, "credential": token, "server_name": serverName})
		return ParseMistPath(b)
	}
	m, err := parse([]string{first, second}, key, "node.example.test")
	if err != nil || len(m.Paths) != 2 || m.Paths[1].URL != second || m.ServerName != "node.example.test" || m.Credential != key {
		t.Fatal("valid Mist profile rejected")
	}
	p := Profile{Protocol: "mist", Mist: m}
	if h, port, e := p.Endpoint(); e != nil || h != "2001:db8::1" || port != 8443 || p.NeedsIPv6() || transportFamily(p) != "tcp" {
		t.Fatal("wrong Mist path metadata")
	}
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), key) {
		t.Fatal("credential serialized")
	}
	m.Paths = m.Paths[:1]
	if !p.NeedsIPv6() {
		t.Fatal("missed IPv6-only profile")
	}
	for _, bad := range []string{"http://node.example.test:443/mist/v1", "https://user:pass@node.example.test:443/mist/v1", second + "?p=1", second + "#x", second + "/", "https://[::1]:0/mist/v1", "https://a:70000/mist/v1", "https://a:443/other", "https://a..b:443/mist/v1", "https://:443/mist/v1"} {
		if _, err := parse([]string{bad}, key, ""); err == nil || strings.Contains(err.Error(), key) {
			t.Fatal("invalid endpoint accepted or secret leaked")
		}
	}
	for _, arr := range [][]string{nil, {second, second}, make([]string, 9)} {
		if _, err := parse(arr, key, ""); err == nil {
			t.Fatal("invalid path list accepted")
		}
	}
	for _, bad := range []string{"", key + "f", strings.ToUpper(key), strings.Repeat("z", 64)} {
		if _, err := parse([]string{second}, bad, ""); err == nil {
			t.Fatal("invalid credential accepted")
		}
	}
	for _, bad := range []string{"127.0.0.1", "bad host", "a\n.example.test", "*.example.test", "-bad.example.test"} {
		if _, err := parse([]string{second}, key, bad); err == nil {
			t.Fatal("bad TLS identity accepted")
		}
	}
}
