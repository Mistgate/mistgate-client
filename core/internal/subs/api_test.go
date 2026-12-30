package subs

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// fakePanel plays a Mistgate panel: the plain subscription, enrol, sync and leave.
type fakePanel struct {
	mu     sync.Mutex
	t      *testing.T
	store  *Store
	server *httptest.Server

	discover bool   // announce the Client API on the plain answer
	plain    string // the plain subscription body
	announce string // its Announce header
	plainOut int    // the link gets this status instead

	enrolEntered chan struct{}
	enrolRelease chan struct{}
	enrolBase    string
	enrolFail    int    // enrol requests recorded and then answered with a broken page
	enrolCode    string // answer enrol with this error code
	enrolKeys    []string
	enrolAuth    []string
	enrolHwids   []string
	keyOnDisk    []bool // the key was in the store file when the request arrived
	plainHwids   []string

	syncStatus  int               // 0 = 200
	keyCodes    map[string]string // the code a sync with this key gets
	syncBody    string
	errBody     string // the body of a syncStatus answer
	syncRetry   string
	etag        string
	syncAuth    []string
	syncINM     []string
	syncDirect  []string // X-Mistgate-Direct of each sync
	syncASN     string   // the asn the panel gives to a sync that says it is direct
	leaves      int
	leaveStatus int
	leaveAuth   []string

	debugStatus int // 0 = 200 with an answer for the call
	debugBody   string
	debugRetry  string
	debugCalls  []debugCall

	probeStatus int // 0 = 200 {"accepted": 2}
	probeBody   string
	probeRetry  string
	probeCalls  []debugCall
}

type debugCall struct {
	path    string
	header  http.Header
	body    []byte
	hadBody bool
}

func newPanel(t *testing.T, discover bool) *fakePanel {
	p := &fakePanel{t: t, discover: discover, plain: "hy2://auth@plain.example:443#Plain", syncBody: syncDoc("active")}
	p.server = httptest.NewTLSServer(p)
	t.Cleanup(p.server.Close)
	return p
}

func (p *fakePanel) link(token string) string { return p.server.URL + "/sub/" + token }

func (p *fakePanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.Header.Get("X-Mistgate-Caps") != capsHeader {
		p.t.Errorf("caps header = %q", r.Header.Get("X-Mistgate-Caps"))
	}
	api := strings.Contains(r.URL.Path, "/client/")
	if api && r.UserAgent() != apiUserAgent {
		p.t.Errorf("API user agent = %q", r.UserAgent())
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/client/enrol"):
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req) != 5 || req["platform"] != "windows" || req["model"] != "" {
			p.t.Errorf("enrol body = %v, %v", req, err)
		}
		for _, key := range []string{"hwid", "platform", "model", "os_version", "device_key"} {
			if _, ok := req[key]; !ok {
				p.t.Errorf("enrol body lacks %q", key)
			}
		}
		if r.Header.Get("Content-Type") != "application/json" || r.Method != http.MethodPost {
			p.t.Errorf("enrol request: %s %q", r.Method, r.Header.Get("Content-Type"))
		}
		data, _ := os.ReadFile(p.store.path)
		p.enrolKeys = append(p.enrolKeys, req["device_key"])
		p.enrolHwids = append(p.enrolHwids, req["hwid"])
		p.enrolAuth = append(p.enrolAuth, r.Header.Get("Authorization"))
		p.keyOnDisk = append(p.keyOnDisk, bytes.Contains(data, []byte(req["device_key"])))
		if p.enrolEntered != nil {
			p.enrolEntered <- struct{}{}
			<-p.enrolRelease
		}
		switch {
		case p.enrolFail > 0:
			p.enrolFail--
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>bad gateway</html>"))
		case p.enrolCode != "":
			w.WriteHeader(http.StatusConflict)
			_, _ = fmt.Fprintf(w, `{"error":%q}`, p.enrolCode)
		default:
			base := p.enrolBase
			if base == "" {
				base = p.server.URL + "/client"
			}
			_, _ = fmt.Fprintf(w, `{"device_id":"dev_1","base":%q,"sync_every_s":3600}`, base)
		}
	case strings.HasSuffix(r.URL.Path, "/client/sync"):
		p.syncAuth = append(p.syncAuth, r.Header.Get("Authorization"))
		p.syncINM = append(p.syncINM, r.Header.Get("If-None-Match"))
		p.syncDirect = append(p.syncDirect, r.Header.Get("X-Mistgate-Direct"))
		if code := p.keyCodes[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]; code != "" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprintf(w, `{"error":%q}`, code)
			return
		}
		if p.syncStatus != 0 {
			if p.syncRetry != "" {
				w.Header().Set("Retry-After", p.syncRetry)
			}
			w.WriteHeader(p.syncStatus)
			_, _ = w.Write([]byte(p.errBody))
			return
		}
		if p.etag != "" {
			if r.Header.Get("If-None-Match") == p.etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", p.etag)
		}
		body := p.syncBody
		if p.syncASN != "" && r.Header.Get("X-Mistgate-Direct") == "1" {
			body = withProbe(body, `"asn":`+p.syncASN)
		}
		_, _ = w.Write([]byte(body))
	case strings.HasSuffix(r.URL.Path, "/client/debug"), strings.HasSuffix(r.URL.Path, "/client/debug/decline"):
		body, _ := io.ReadAll(r.Body)
		p.debugCalls = append(p.debugCalls, debugCall{r.URL.Path, r.Header.Clone(), body, len(body) > 0})
		if p.debugStatus != 0 {
			if p.debugRetry != "" {
				w.Header().Set("Retry-After", p.debugRetry)
			}
			w.WriteHeader(p.debugStatus)
			_, _ = w.Write([]byte(p.debugBody))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/decline") {
			_, _ = w.Write([]byte(`{"id":"dbr_abc","declined":true}`))
		} else {
			_, _ = w.Write([]byte(`{"id":"dbr_abc","lines":3,"dropped_kv":1}`))
		}
	case strings.HasSuffix(r.URL.Path, "/probe"):
		body, _ := io.ReadAll(r.Body)
		p.probeCalls = append(p.probeCalls, debugCall{r.URL.Path, r.Header.Clone(), body, len(body) > 0})
		if p.probeStatus != 0 {
			if p.probeRetry != "" {
				w.Header().Set("Retry-After", p.probeRetry)
			}
			w.WriteHeader(p.probeStatus)
			_, _ = w.Write([]byte(p.probeBody))
			return
		}
		_, _ = w.Write([]byte(`{"accepted":2}`))
	case strings.HasSuffix(r.URL.Path, "/client/leave"):
		p.leaves++
		p.leaveAuth = append(p.leaveAuth, r.Header.Get("Authorization"))
		if p.leaveStatus != 0 {
			w.WriteHeader(p.leaveStatus)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	default:
		p.plainHwids = append(p.plainHwids, r.Header.Get("X-HWID"))
		if p.plainOut != 0 {
			w.WriteHeader(p.plainOut)
			return
		}
		if p.discover {
			w.Header().Set("Mistgate-Client-Api", "1")
			w.Header().Set("Announce", p.announce)
		}
		_, _ = w.Write([]byte(p.plain))
	}
}

func (p *fakePanel) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

func (p *fakePanel) openStore(t *testing.T) *Store {
	store := openTestStore(t, t.TempDir(), p.server)
	p.store = store
	return store
}

const apiTestKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" // 32 zero bytes

func syncDoc(status string, servers ...map[string]any) string {
	doc := map[string]any{
		"v": 1, "device_id": "dev_1", "status": status, "sync_every_s": 3600,
		"brand":   map[string]any{"parts": []string{"Mist", "gate"}},
		"plan":    map[string]any{"expires_unix": 1700000000, "quota_bytes": 100, "used_bytes": 7},
		"servers": append([]map[string]any{}, servers...),
	}
	data, _ := json.Marshal(doc)
	return string(data)
}

func apiServer(city, country string, paths ...map[string]any) map[string]any {
	return map[string]any{"id": "srv_" + city + country, "city": city, "country": country, "paths": paths}
}

func apiPath(id, protocol, via string, ipv6 bool, settings map[string]any) map[string]any {
	return map[string]any{"id": id, "protocol": protocol, "via": via, "ipv6": ipv6, "settings": settings}
}

func awgSettings(host string, port int, params map[string]any) map[string]any {
	return map[string]any{
		"version": "2.0", "endpoint": map[string]any{"host": host, "port": port},
		"public_key": apiTestKey, "private_key": apiTestKey, "preshared_key": apiTestKey,
		"address_v4": "10.66.4.2/32", "address_v6": "fd66:66::2/128", "allowed_ips": []string{"0.0.0.0/0", "::/0"},
		"dns": []string{"1.1.1.1"}, "mtu": 1280, "keepalive_s": 25, "params": params,
	}
}

func mappingDoc() string {
	pin := strings.Repeat("ab", 32)
	whitelist := apiPath("pth_gecko", "hysteria2", "direct", false, map[string]any{
		"server": "gecko.example.test", "port": 443, "ports": "20000-30000", "hop_interval_s": 30, "auth": "api-auth-gecko",
		"tls": "ca", "sni": "sni.example.test", "alpn": []string{"h3"}, "obfs": map[string]any{"type": "gecko", "password": "api-obfs-pass"},
	})
	whitelist["purpose"] = "whitelist"
	unknownPurpose := apiPath("pth_pin", "hysteria2", "relay", false, map[string]any{
		"server": "pin.example.test", "port": 8443, "auth": "api-auth-pin", "tls": "pin", "pin_sha256": pin,
	})
	unknownPurpose["purpose"] = "future-purpose"
	return syncDoc("active",
		apiServer("Frankfurt", "DE",
			whitelist,
			unknownPurpose,
			apiPath("pth_ca6", "hysteria2", "direct", true, map[string]any{
				"server": "2001:db8::9", "port": 443, "auth": "api-auth-ca6", "tls": "ca",
			}),
			apiPath("pth_broken", "hysteria2", "direct", false, map[string]any{
				"server": "x.example", "port": 443, "auth": "a", "tls": "insecure",
			}),
		),
		apiServer("", "NL", apiPath("pth_awg2", "awg", "warp", false, awgSettings("awg2.example", 51820, map[string]any{
			"jc": 5, "jmin": 10, "jmax": 20, "s1": 15, "s2": 18, "h1": "1-2", "h2": "3-4", "h3": "5", "h4": "6", "i1": "<b 0xdead>",
		}))),
		apiServer("Tokyo", "JP", apiPath("pth_awg31", "awg", "direct", false, awgSettings("2001:db8::7", 51821, map[string]any{
			"jc": 4, "header_protection_key": apiTestKey, "random_trailers": true, "disable_cookies": false,
			"content_padding_addition": "20-63", "rekey_after_time": "124-145", "rekey_timeout": "6-8",
			"reject_after_time": "190-207", "keepalive_timeout": "14-20", "max_handshake_attempts": "16-20",
		}))),
	)
}

func TestClientAPIEnrolSyncAndMapping(t *testing.T) {
	panel := newPanel(t, true)
	store := panel.openStore(t)
	ctx := context.Background()

	if _, err := store.Preview(ctx, panel.link("tok")); err != nil || len(panel.enrolKeys) != 0 {
		t.Fatalf("preview must not enrol: %v, %d enrols", err, len(panel.enrolKeys))
	}
	panel.set(func() { panel.enrolFail = 1 })
	added, err := store.Add(ctx, panel.link("tok"))
	if err != nil || added.Managed || added.Error != "server_error" || len(added.Servers) != 1 || added.Servers[0].Name != "Plain" {
		t.Fatalf("add with a lost enrol answer = %#v, %v", added, err)
	}
	if len(panel.enrolKeys) != 1 || !panel.keyOnDisk[0] || panel.enrolAuth[0] != "" {
		t.Fatalf("the key must be on disk before the request: %v %v %q", panel.enrolKeys, panel.keyOnDisk, panel.enrolAuth)
	}
	if panel.enrolHwids[0] != store.state.InstallID || panel.plainHwids[0] != store.state.InstallID {
		t.Fatalf("first enrol must take over the device the plain fetch made: %v %v", panel.enrolHwids, panel.plainHwids)
	}

	panel.set(func() { panel.syncBody = mappingDoc() })
	refreshed, err := store.Refresh(ctx, added.ID)
	if err != nil || !refreshed.Managed || refreshed.Error != "" || refreshed.Name != "Mistgate" {
		t.Fatalf("refresh after the lost answer = %#v, %v", refreshed, err)
	}
	if len(panel.enrolKeys) != 2 || panel.enrolKeys[1] != panel.enrolKeys[0] || panel.enrolAuth[1] != "" {
		t.Fatalf("a repeated enrol must send the same key: %v %v", panel.enrolKeys, panel.enrolAuth)
	}
	key := panel.enrolKeys[0]
	if raw, err := base64.RawURLEncoding.DecodeString(key); err != nil || len(raw) != 32 {
		t.Fatalf("device key is not 32 bytes of base64url: %q", key)
	}
	if panel.syncAuth[0] != "Bearer "+key || panel.syncINM[0] != "" {
		t.Fatalf("sync request: %v %v", panel.syncAuth, panel.syncINM)
	}
	if len(store.state.Pending) != 0 {
		t.Fatal("the pending key was not dropped after the first sync")
	}
	if refreshed.UsedBytes != 7 || refreshed.TotalBytes != 100 || refreshed.ExpireUnix != 1700000000 || refreshed.Unsupported != 1 {
		t.Fatalf("plan or unsupported not mapped: %#v", refreshed)
	}
	wantNames := []string{"Frankfurt", "Frankfurt · relay", "Frankfurt · IPv6", "NL · warp", "Tokyo"}
	wantIDs := []string{"pth_gecko", "pth_pin", "pth_ca6", "pth_awg2", "pth_awg31"}
	if len(refreshed.Servers) != 5 {
		t.Fatalf("servers = %#v", refreshed.Servers)
	}
	for i, server := range refreshed.Servers {
		if server.Name != wantNames[i] || server.ID != wantIDs[i] {
			t.Errorf("server %d = %#v, want %q %q", i, server, wantIDs[i], wantNames[i])
		}
	}
	if refreshed.Servers[0].Purpose != profile.PurposeWhitelist || refreshed.Servers[1].Purpose != "" {
		t.Fatalf("server purposes = %q, %q; want whitelist and ordinary", refreshed.Servers[0].Purpose, refreshed.Servers[1].Purpose)
	}
	windowList := store.List()
	if len(windowList) != 1 || windowList[0].Servers[0].Purpose != profile.PurposeWhitelist {
		t.Fatalf("subs.list servers = %#v", windowList)
	}
	listed, err := json.Marshal(windowList[0].Servers)
	if err != nil || !strings.Contains(string(listed), `"purpose":"whitelist"`) || strings.Contains(string(listed), "future-purpose") {
		t.Fatalf("subs.list server JSON = %s, %v", listed, err)
	}

	profiles, err := store.Profiles()
	if err != nil || len(profiles) != 5 {
		t.Fatalf("profiles = %d, %v", len(profiles), err)
	}
	gecko := profiles[0].Hy2
	if profiles[0].Purpose != profile.PurposeWhitelist || profiles[1].Purpose != "" {
		t.Fatalf("profile purposes = %q, %q; want whitelist and ordinary", profiles[0].Purpose, profiles[1].Purpose)
	}
	if got, ok := profile.PickForSettings(profiles, "auto", "hysteria2", added.ID, "auto", false); !ok || got.ID != "pth_pin" {
		t.Fatalf("automatic profile after unknown purpose = %#v, %v; want ordinary pth_pin", got, ok)
	}
	if gecko == nil || gecko.Host != "gecko.example.test" || gecko.Port != 443 || gecko.Auth != "api-auth-gecko" || gecko.Ports != "20000-30000" ||
		gecko.HopInterval != 30*time.Second || gecko.ServerName != "sni.example.test" || gecko.Obfs != "gecko" || gecko.ObfsPassword != "api-obfs-pass" ||
		gecko.HasPin || gecko.Insecure || len(gecko.ALPN) != 1 {
		t.Fatalf("gecko profile = %#v", gecko)
	}
	pin := profiles[1].Hy2
	if pin == nil || !pin.HasPin || pin.Insecure || pin.PinSHA256[0] != 0xab || pin.Port != 8443 || pin.Obfs != "none" || pin.ServerName != "pin.example.test" {
		t.Fatalf("pinned profile = %#v", pin)
	}
	ca := profiles[2].Hy2
	if ca == nil || ca.Host != "2001:db8::9" || ca.ServerName != "2001:db8::9" || ca.HasPin || ca.Insecure {
		t.Fatalf("CA profile without sni = %#v", ca)
	}
	awg2 := profiles[3].AWG.UAPI(netip.MustParseAddrPort("198.51.100.20:51820"))
	for _, line := range []string{"jc=5\n", "jmin=10\n", "jmax=20\n", "s1=15\n", "s2=18\n", "h1=1-2\n", "h2=3-4\n", "h3=5\n", "h4=6\n", "i1=<b 0xdead>\n",
		"persistent_keepalive_interval=25\n", "allowed_ip=::/0\n", "endpoint=198.51.100.20:51820\n"} {
		if !strings.Contains(awg2, line) {
			t.Errorf("AWG 2.0 UAPI lacks %q", line)
		}
	}
	if profiles[3].AWG.MTU != 1280 || len(profiles[3].AWG.Addresses) != 2 || len(profiles[3].AWG.DNS) != 1 {
		t.Errorf("AWG 2.0 interface = %#v", profiles[3].AWG)
	}
	awg31 := profiles[4].AWG
	if awg31.EndpointHost != "2001:db8::7" || awg31.EndpointPort != 51821 {
		t.Fatalf("bare IPv6 endpoint = %q %d", awg31.EndpointHost, awg31.EndpointPort)
	}
	uapi := awg31.UAPI(netip.MustParseAddrPort("[2001:db8::7]:51821"))
	for _, line := range []string{"jc=4\n", "header_protection_key=" + strings.Repeat("00", 32) + "\n", "content_padding_addition=20-63\n",
		"rekey_after_time=124-145\n", "rekey_timeout=6-8\n", "reject_after_time=190-207\n", "keepalive_timeout=14-20\n",
		"max_handshake_attempts=16-20\n", "random_trailers=true\n", "disable_cookies=false\n", "endpoint=[2001:db8::7]:51821\n"} {
		if !strings.Contains(uapi, line) {
			t.Errorf("AWG 3.1 UAPI lacks %q", line)
		}
	}

	encoded, _ := json.Marshal(store.List())
	for _, secret := range []string{key, "api-auth-gecko", "api-auth-pin", "api-obfs-pass", apiTestKey, "/tok", "pth_broken\"", "10.66.4.2"} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("List JSON leaked %q", secret)
		}
	}
	if len(store.due(time.Now().Unix())) != 0 || len(store.due(time.Now().Unix()+3600+400)) != 1 {
		t.Errorf("managed subscription is due at the wrong time: %v", store.state.Subscriptions[0].NextUnix-time.Now().Unix())
	}
}

func TestClientAPIPlainWithoutHeaderAndHwidPerOrigin(t *testing.T) {
	ctx := context.Background()
	plain := newPanel(t, false)
	store := plain.openStore(t)
	added, err := store.Add(ctx, plain.link("tok"))
	if err != nil || added.Managed || added.Error != "" || len(plain.enrolKeys) != 0 || plain.plainHwids[0] != store.state.InstallID {
		t.Fatalf("panel without the header: %#v, %v, %d enrols", added, err, len(plain.enrolKeys))
	}
	if len(store.state.Hwids) != 1 || len(store.state.Pending) != 0 {
		t.Fatalf("only the origin's hwid should be remembered: %#v %#v", store.state.Hwids, store.state.Pending)
	}

	one, two := newPanel(t, true), newPanel(t, true)
	one.store, two.store = store, store
	store.client = one.server.Client()
	two.set(func() { two.enrolFail = 1 })
	if _, err := store.Add(ctx, one.link("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(ctx, one.link("b")); err != nil {
		t.Fatal(err)
	}
	second, err := store.Add(ctx, two.link("a"))
	if err != nil || second.Managed {
		t.Fatalf("second panel = %#v, %v", second, err)
	}
	if one.enrolHwids[0] != one.enrolHwids[1] || one.enrolHwids[0] == two.enrolHwids[0] || two.enrolHwids[0] == "" {
		t.Fatalf("hwid per origin: %v %v", one.enrolHwids, two.enrolHwids)
	}
	if _, err := store.Refresh(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if two.plainHwids[0] == store.state.InstallID || two.plainHwids[0] != two.enrolHwids[0] || two.plainHwids[1] != two.enrolHwids[0] || two.enrolHwids[1] != two.enrolHwids[0] {
		t.Fatalf("the plain fetch and enrol must send the origin's own hwid from the first contact: %v %v", two.plainHwids, two.enrolHwids)
	}
}

func managedStore(t *testing.T) (*fakePanel, *Store, Subscription) {
	panel := newPanel(t, true)
	store := panel.openStore(t)
	panel.set(func() {
		panel.syncBody = syncDoc("active", apiServer("Oslo", "NO", apiPath("pth_1", "hysteria2", "direct", false, map[string]any{
			"server": "oslo.example", "port": 443, "auth": "api-auth-oslo", "tls": "ca",
		})))
	})
	added, err := store.Add(context.Background(), panel.link("tok"))
	if err != nil || !added.Managed || len(added.Servers) != 1 {
		t.Fatalf("managed add = %#v, %v", added, err)
	}
	return panel, store, added
}

func TestClientAPISyncAnswers(t *testing.T) {
	ctx := context.Background()

	t.Run("decoy and retry-after keep everything", func(t *testing.T) {
		panel, store, sub := managedStore(t)
		key := store.state.Subscriptions[0].Key
		panel.set(func() { panel.syncStatus, panel.errBody = 404, "<html>not found</html>" })
		got, err := store.Refresh(ctx, sub.ID)
		if errorCode(err) != "server_error" || got.Error != "server_error" || !got.Managed || len(got.Servers) != 1 || store.state.Subscriptions[0].Key != key {
			t.Fatalf("decoy = %#v, %v", got, err)
		}
		panel.set(func() { panel.syncStatus, panel.errBody, panel.syncRetry = 429, `{"error":"too_many_requests"}`, "120" })
		if _, err = store.Refresh(ctx, sub.ID); errorCode(err) != "server_error" {
			t.Fatal(err)
		}
		if wait := store.state.Subscriptions[0].NextUnix - time.Now().Unix(); wait < 118 || wait > 121 {
			t.Fatalf("Retry-After not honoured: next sync in %d s", wait)
		}
		panel.set(func() { panel.syncStatus = 0 })
		if got, err = store.Refresh(ctx, sub.ID); err != nil || got.Error != "" || len(got.Servers) != 1 {
			t.Fatalf("recovery = %#v, %v", got, err)
		}
	})

	t.Run("etag, not modified, unsupported version, expired", func(t *testing.T) {
		panel, store, sub := managedStore(t)
		panel.set(func() { panel.etag = `"v1"` })
		if _, err := store.Refresh(ctx, sub.ID); err != nil {
			t.Fatal(err)
		}
		got, err := store.Refresh(ctx, sub.ID)
		if err != nil || len(got.Servers) != 1 || panel.syncINM[len(panel.syncINM)-1] != `"v1"` {
			t.Fatalf("304 = %#v, %v, %v", got, err, panel.syncINM)
		}
		panel.set(func() { panel.etag, panel.syncBody = "", strings.Replace(panel.syncBody, `"v":1`, `"v":2`, 1) })
		got, err = store.Refresh(ctx, sub.ID)
		if errorCode(err) != "unsupported_format" || got.Error != "unsupported_format" || len(got.Servers) != 1 {
			t.Fatalf("v 2 = %#v, %v", got, err)
		}
		key := store.state.Subscriptions[0].Key
		panel.set(func() {
			panel.syncBody = strings.Replace(syncDoc("active"), `"v":1`, `"v":1,"reason":"app_disabled"`, 1)
		})
		got, err = store.Refresh(ctx, sub.ID)
		if st := store.state.Subscriptions[0]; err != nil || got.Error != "app_disabled" || len(got.Servers) != 0 || !got.Managed || st.Key != key || st.Halt {
			t.Fatalf("app off = %#v, %v", got, err)
		}
		panel.set(func() { panel.syncBody = syncDoc("expired") })
		got, err = store.Refresh(ctx, sub.ID)
		if err != nil || got.Error != "inactive" || got.Notice != "expired" || len(got.Servers) != 0 || !got.Managed {
			t.Fatalf("expired = %#v, %v", got, err)
		}
		// the owner's announcement stands beside the reason, not in its place; and the reason goes with the stop
		for status, stopped := range map[string]string{"expired": "expired", "disabled": "disabled", "limited": "limited", "active": ""} {
			panel.set(func() {
				panel.syncBody = strings.Replace(syncDoc(status), `"v":1`, `"v":1,"notice":{"id":"n","text":"Pay\nby Friday"}`, 1)
			})
			got, err = store.Refresh(ctx, sub.ID)
			if err != nil || got.Stopped != stopped || got.Notice != "Pay\nby Friday" || (got.Error == "inactive") != (stopped != "") {
				t.Fatalf("%s with an announcement = %#v, %v", status, got, err)
			}
		}
		// a status that is too long for us is the same in both places: the window knows by that that it is no announcement
		panel.set(func() { panel.syncBody = syncDoc(strings.Repeat("hold", 50)) })
		if got, err = store.Refresh(ctx, sub.ID); err != nil || got.Stopped == "" || got.Notice != got.Stopped {
			t.Fatalf("a long status = %#v, %v", got, err)
		}
		if got := publicCopy(Subscription{Error: "device_removed", Stopped: "expired"}); got.Stopped != "" {
			t.Fatalf("the reason of an earlier stop is still told: %#v", got)
		}
	})

	t.Run("telegram, devices, labels, relay country, ipv6 egress", func(t *testing.T) {
		panel, store, sub := managedStore(t)
		var doc map[string]any
		if err := json.Unmarshal([]byte(panel.syncBody), &doc); err != nil {
			t.Fatal(err)
		}
		server := doc["servers"].([]any)[0].(map[string]any)
		server["label"] = "Fast	one"
		path := server["paths"].([]any)[0].(map[string]any)
		path["label"], path["via_country"], path["ipv6_egress"] = "Home profile", "fi", false
		doc["devices"] = map[string]any{"used": 2, "limit": 5}
		doc["telegram"] = []any{
			map[string]any{"server_id": "srv_1", "country": "de", "via": "relay", "via_country": "FI", "link": "tg://proxy?server=h&port=443&secret=s"},
			map[string]any{"server_id": "srv_1", "link": "https://evil.example/proxy"},
			map[string]any{"server_id": "srv_1", "link": "tg://proxy?a b"},
		}
		body, _ := json.Marshal(doc)
		panel.set(func() { panel.syncBody = string(body) })
		got, err := store.Refresh(ctx, sub.ID)
		if err != nil || len(got.Servers) != 1 || got.DevicesUsed != 2 || got.DevicesLimit != 5 || len(got.Telegram) != 1 {
			t.Fatalf("sync = %#v, %v", got, err)
		}
		entry, proxy := got.Servers[0], got.Telegram[0]
		if entry.Label != "Home profile" || entry.NodeLabel != "Fast one" || entry.ViaCountry != "FI" || entry.IPv6Egress == nil || *entry.IPv6Egress {
			t.Fatalf("server = %#v", entry)
		}
		if proxy.Node != "srv_1" || proxy.Country != "DE" || proxy.ViaCountry != "FI" || proxy.Via != "relay" || !strings.HasPrefix(proxy.Link, "tg://proxy?") {
			t.Fatalf("telegram = %#v", proxy)
		}
		panel.set(func() { panel.syncBody = syncDoc("expired") })
		if got, err = store.Refresh(ctx, sub.ID); err != nil || len(got.Telegram) != 0 || got.DevicesLimit != 0 {
			t.Fatalf("expired keeps = %#v, %v", got, err)
		}
	})

	t.Run("device removed", func(t *testing.T) {
		panel, store, sub := managedStore(t)
		oldKey := store.state.Subscriptions[0].Key
		panel.set(func() { panel.syncStatus, panel.errBody = 401, `{"error":"device_removed"}` })
		got, err := store.Refresh(ctx, sub.ID)
		if errorCode(err) != "device_removed" || got.Error != "device_removed" || got.Managed || len(got.Servers) != 0 || len(store.List()) != 1 {
			t.Fatalf("device_removed = %#v, %v", got, err)
		}
		if stored := store.state.Subscriptions[0]; stored.Key != "" || stored.Base != "" || len(stored.Entries) != 0 || len(store.due(1<<40)) != 0 {
			t.Fatalf("key and servers must go and automatic refresh must stop: %#v", stored)
		}
		panel.set(func() { panel.syncStatus = 0 })
		got, err = store.Refresh(ctx, sub.ID) // by hand: the panel serves the plain subscription and enrols again
		if err != nil || !got.Managed || got.Error != "" || store.state.Subscriptions[0].Key == oldKey {
			t.Fatalf("refresh by hand after removal = %#v, %v", got, err)
		}
	})

	t.Run("device blocked", func(t *testing.T) {
		panel, store, sub := managedStore(t)
		key := store.state.Subscriptions[0].Key
		panel.set(func() { panel.syncStatus, panel.errBody = 401, `{"error":"device_blocked"}` })
		got, err := store.Refresh(ctx, sub.ID)
		if errorCode(err) != "device_blocked" || got.Error != "device_blocked" || !got.Managed || len(got.Servers) != 0 || store.state.Subscriptions[0].Key != key || len(store.due(time.Now().Unix())) != 0 {
			t.Fatalf("device_blocked = %#v, %v", got, err)
		}
	})

	t.Run("link changed then add the new link", func(t *testing.T) {
		panel, store, sub := managedStore(t)
		oldKey := store.state.Subscriptions[0].Key
		panel.set(func() { panel.syncStatus, panel.errBody = 401, `{"error":"link_changed"}` })
		got, err := store.Refresh(ctx, sub.ID)
		if errorCode(err) != "link_changed" || got.Error != "link_changed" || !got.Managed || len(got.Servers) != 1 || len(store.due(1<<40)) != 0 {
			t.Fatalf("link_changed = %#v, %v", got, err)
		}
		if _, err = store.Refresh(ctx, sub.ID); errorCode(err) != "link_changed" { // still stopped after another try
			t.Fatal(err)
		}
		panel.set(func() { panel.syncStatus = 0 })
		moved, err := store.Add(ctx, panel.link("new-token"))
		list := store.List()
		if err != nil || moved.ID != sub.ID || len(list) != 1 || !list[0].Managed || list[0].Error != "" || len(list[0].Servers) != 1 {
			t.Fatalf("re-enrol to the new link = %#v, %v, %d subscriptions", moved, err, len(list))
		}
		newKey := store.state.Subscriptions[0].Key
		if n := len(panel.enrolKeys); n != 2 || panel.enrolAuth[1] != "Bearer "+oldKey || panel.enrolKeys[1] == oldKey || newKey != panel.enrolKeys[1] {
			t.Fatalf("re-enrol: keys %v auth %v", panel.enrolKeys, panel.enrolAuth)
		}
		if panel.syncAuth[len(panel.syncAuth)-1] != "Bearer "+newKey || store.state.Subscriptions[0].URL != panel.link("new-token") || store.state.Subscriptions[0].Halt {
			t.Fatalf("sync after re-enrol: %v", panel.syncAuth)
		}
		// the same link added again is a refresh of the managed subscription, not a second enrolment
		if _, err = store.Add(ctx, panel.link("new-token")); err != nil || len(store.List()) != 1 || len(panel.enrolKeys) != 2 {
			t.Fatalf("re-add of a managed link: %v, %d enrols", err, len(panel.enrolKeys))
		}
	})
}

// Only a key the panel has just taken moves the time of the enrolment: no refresh does, and no refusal.
func TestEnrolledIsWhenTheKeyWasNew(t *testing.T) {
	ctx := context.Background()
	panel, store, sub := managedStore(t)
	last := store.Enrolled("", sub.ID)
	if !strings.Contains(last.String(), " m=") { // the PC's time may be changed meanwhile
		t.Fatalf("the time has no monotonic reading: %v", last)
	}
	if last.IsZero() || !store.Enrolled(sub.Servers[0].ID, "another").Equal(last) || !store.Enrolled("", "another").IsZero() {
		t.Fatalf("after the first enrolment: %v", last)
	}
	step := func(what string, moved bool, do func() error) {
		t.Helper()
		time.Sleep(2 * time.Millisecond)
		err, now := do(), store.Enrolled("", sub.ID)
		if now.After(last) != moved {
			t.Fatalf("%s: moved %v, want %v (%v)", what, !moved, moved, err)
		}
		last = now
	}
	refresh := func() error { _, err := store.Refresh(ctx, sub.ID); return err }
	answer := func(code string) {
		panel.set(func() {
			if panel.syncStatus, panel.errBody = 0, ""; code != "" {
				panel.syncStatus, panel.errBody = 401, `{"error":"`+code+`"}`
			}
		})
	}
	step("a refresh", false, refresh)
	answer("device_removed")
	step("the device was removed", false, refresh)
	step("the app by itself", false, func() error { _, err := store.RefreshInBackground(ctx, sub.ID); return err })
	answer("")
	step("the person returned it", true, refresh)
	answer("link_changed")
	step("the link was changed", false, refresh)
	answer("")
	step("the new link was added", true, func() error { _, err := store.Add(ctx, panel.link("new-token")); return err })

	// the mark is of a key that is saved: the panel's answer is not enough
	answer("device_removed")
	step("removed again", false, refresh)
	answer("")
	protect, saves := store.protect, 0
	store.protect = func(data []byte) ([]byte, error) {
		if saves++; saves > 1 { // the first keeps the key before it is sent
			return nil, &Error{Code: "the disk is full"}
		}
		return protect(data)
	}
	enrols := len(panel.enrolKeys)
	step("a key that was not saved", false, refresh)
	if len(panel.enrolKeys) != enrols+1 || saves < 2 {
		t.Fatalf("the panel was asked %d times, %d saves", len(panel.enrolKeys)-enrols, saves)
	}
	store.protect = protect
	step("and then was", true, refresh)
	if err := store.Remove(sub.ID); err != nil || !store.Enrolled("", sub.ID).IsZero() {
		t.Fatalf("a subscription that is gone keeps its mark: %v", err)
	}
}

func TestClientAPIRemoveLeaves(t *testing.T) {
	panel, store, sub := managedStore(t)
	key := store.state.Subscriptions[0].Key
	panel.set(func() { panel.leaveStatus = 500 })
	if err := store.Remove(sub.ID); err != nil {
		t.Fatal(err)
	}
	if panel.leaves != 1 || panel.leaveAuth[0] != "Bearer "+key || len(store.List()) != 0 {
		t.Fatalf("leave: %d calls %v, %d subscriptions left", panel.leaves, panel.leaveAuth, len(store.List()))
	}

	plain := newPanel(t, false)
	other := plain.openStore(t)
	added, err := other.Add(context.Background(), plain.link("tok"))
	if err != nil || other.Remove(added.ID) != nil || plain.leaves != 0 {
		t.Fatalf("an unmanaged subscription must not call leave: %v, %d", err, plain.leaves)
	}
}

func TestClientAPIEnrolDoNotRetry(t *testing.T) {
	ctx := context.Background()
	panel := newPanel(t, true)
	store := panel.openStore(t)
	panel.set(func() { panel.enrolCode = "device_limit" })
	added, err := store.Add(ctx, panel.link("tok"))
	if err != nil || added.Managed || added.Error != "device_limit" || len(added.Servers) != 1 || added.Servers[0].Name != "Plain" {
		t.Fatalf("device_limit = %#v, %v", added, err)
	}
	if len(store.state.Pending) != 0 || !store.state.Subscriptions[0].Halt || len(store.due(1<<40)) != 0 {
		t.Fatalf("the pending key must be dropped and the automatic refresh stopped: %#v", store.state)
	}
	panel.set(func() { panel.enrolCode = "" })
	got, err := store.Refresh(ctx, added.ID)
	if err != nil || !got.Managed || got.Error != "" || len(panel.enrolKeys) != 2 || panel.enrolKeys[1] == panel.enrolKeys[0] {
		t.Fatalf("refresh by hand = %#v, %v, keys %v", got, err, panel.enrolKeys)
	}
}

// The window has words of its own for the refusal: what the placeholder is called is no announcement of the owner.
func TestThePlaceholderOfARefusalIsNoNotice(t *testing.T) {
	ctx := context.Background()
	panel := newPanel(t, true)
	store := panel.openStore(t)
	panel.set(func() { panel.enrolCode, panel.announce = "device_limit", "Pay by Friday" })
	added, err := store.Add(ctx, panel.link("tok"))
	if err != nil {
		t.Fatal(err)
	}
	panel.set(func() {
		panel.announce = "Pay by Monday"
		panel.plain = "proxies:\n- name: \"Device limit reached\"\n  type: hysteria2\n  server: \"0.0.0.0\"\n  port: 1\n  password: \"off\"\n"
	})
	_, _ = store.Refresh(ctx, added.ID)
	if got := store.List()[0]; got.Error != "device_limit" || got.Notice != "Pay by Monday" || len(got.Servers) != 1 {
		t.Errorf("after the refusal: %q, notice %q, %d servers", got.Error, got.Notice, len(got.Servers))
	}
}

// A panel's plain answer is often a placeholder nobody can read: the refusal is then what the person is told, not the
// reading error of the placeholder.
func TestClientAPIRefusalBeatsUnreadablePlainAnswer(t *testing.T) {
	ctx := context.Background()
	for _, plain := range []string{"just a placeholder", "{}", "# empty\nproxies: []"} {
		for code := range noRetryCodes {
			panel := newPanel(t, true)
			panel.set(func() { panel.plain, panel.enrolCode = plain, code })
			store := panel.openStore(t)
			if _, err := store.Add(ctx, panel.link("tok")); errorCode(err) != code || len(store.List()) != 0 {
				t.Fatalf("add with %q and %s = %v, %d saved", plain, code, err, len(store.List()))
			}
		}
	}
	// a subscription that is already there says it on refresh, and stops until the person asks again
	panel := newPanel(t, true)
	store := panel.openStore(t)
	added, err := store.Add(ctx, panel.link("tok"))
	if err != nil || !added.Managed {
		t.Fatalf("add = %#v, %v", added, err)
	}
	store.state.Subscriptions[0].Key = "" // basic mode again, as a refusal leaves it
	panel.set(func() { panel.plain, panel.enrolCode = "just a placeholder", "user_inactive" })
	got, err := store.Refresh(ctx, added.ID)
	if st := store.state.Subscriptions[0]; errorCode(err) != "user_inactive" || got.Error != "user_inactive" || !st.Halt || st.RetryUnix == 0 {
		t.Fatalf("refresh = %#v, %v, halt %v retry %d", got, err, st.Halt, st.RetryUnix)
	}
}

// A refusal the owner can undo (the user or the app switched off) is asked again once a day, and only then; the others
// wait for the person.
func TestClientAPIRefusalIsAskedOnceADay(t *testing.T) {
	ctx := context.Background()
	panel := newPanel(t, true)
	store := panel.openStore(t)
	start := time.Unix(1_800_000_000, 0)
	now := start
	store.clock = func() time.Time { return now }
	day := int64(24 * 3600)
	for _, code := range []string{"user_inactive", "app_disabled", "client_api_off"} {
		panel.set(func() { panel.enrolCode = code })
		added, err := store.Add(ctx, panel.link(code))
		if err != nil || added.Error != code || !store.state.Subscriptions[len(store.state.Subscriptions)-1].Halt {
			t.Fatalf("%s = %#v, %v", code, added, err)
		}
		if err = store.Remove(added.ID); err != nil {
			t.Fatal(err)
		}
	}

	panel.set(func() { panel.enrolCode = "user_inactive" })
	added, err := store.Add(ctx, panel.link("tok"))
	if err != nil || added.Error != "user_inactive" {
		t.Fatalf("add = %#v, %v", added, err)
	}
	if st := store.state.Subscriptions[0]; !st.Halt || st.RetryUnix != start.Unix()+day {
		t.Fatalf("retry at %d, want %d (halt %v)", st.RetryUnix, start.Unix()+day, st.Halt)
	}
	enrols := len(panel.enrolKeys)
	if len(store.due(start.Unix()+day-1)) != 0 || len(store.due(start.Unix()+day)) != 1 {
		t.Fatalf("due before and at the day: %v %v", store.due(start.Unix()+day-1), store.due(start.Unix()+day))
	}

	// still refused: the next attempt is a day after this one, not at the next tick
	now = start.Add(25 * time.Hour)
	if _, err = store.RefreshInBackground(ctx, added.ID); err != nil || len(panel.enrolKeys) != enrols+1 {
		t.Fatalf("retry = %v, enrols %d -> %d", err, enrols, len(panel.enrolKeys))
	}
	if st := store.state.Subscriptions[0]; !st.Halt || st.Error != "user_inactive" || st.RetryUnix != now.Unix()+day || len(store.due(now.Unix()+day-1)) != 0 {
		t.Fatalf("after a second refusal: halt %v, error %q, retry %d", st.Halt, st.Error, st.RetryUnix)
	}

	// switched on again: the next attempt takes the subscription and lifts the stop
	panel.set(func() { panel.enrolCode = "" })
	now = now.Add(time.Duration(day) * time.Second)
	for _, id := range store.due(now.Unix()) {
		if _, err = store.RefreshInBackground(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if st := store.state.Subscriptions[0]; !st.Managed || st.Halt || st.RetryUnix != 0 || st.Error != "" || st.Key == "" {
		t.Fatalf("after the owner switched it on: %#v", st.Subscription)
	}
	if len(store.due(time.Now().Unix())) != 0 || len(store.due(time.Now().Unix()+3600+400)) != 1 { // a sync is stamped by the real clock
		t.Errorf("the usual schedule must be back")
	}

	// a refusal nothing but the person can undo gets no attempt of its own
	panel.set(func() { panel.enrolCode = "device_limit" })
	other, err := store.Add(ctx, panel.link("other"))
	if err != nil || other.Error != "device_limit" {
		t.Fatalf("device_limit = %#v, %v", other, err)
	}
	if st := store.state.Subscriptions[1]; !st.Halt || st.RetryUnix != 0 || slices.Contains(store.due(now.Unix()+365*day), other.ID) {
		t.Errorf("device_limit must wait for a refresh by hand: %#v", st.apiState)
	}
}

func TestClientAPIStoreSurvivesReopen(t *testing.T) {
	panel, store, sub := managedStore(t)
	reopened, err := openStore(store.dir, identityProtection, identityProtection, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	reopened.client = panel.server.Client()
	panel.store = reopened
	if list := reopened.List(); len(list) != 1 || !list[0].Managed || len(reopened.state.Hwids) != 1 {
		t.Fatalf("reopened store = %#v", list)
	}
	if got, err := reopened.Refresh(context.Background(), sub.ID); err != nil || !got.Managed || len(panel.enrolKeys) != 1 {
		t.Fatalf("managed refresh after reopen = %#v, %v", got, err)
	}
}

func vlessPathSettings(change map[string]any) map[string]any {
	settings := map[string]any{
		"server": "vless.example", "port": 443, "uuid": "5783a3e7-e373-51cd-8642-c83782b807c5", "flow": "xtls-rprx-vision", "transport": "raw",
		"security": "reality", "sni": "www.example.com", "fingerprint": "chrome", "spider_x": "/",
		"public_key": "E59WjnvZcQMu7tR7_BgyhycuEdBS-CtKxfImRCdAvFM", "short_id": "0123456789abcdef",
	}
	for k, v := range change {
		if v == nil {
			delete(settings, k)
		} else {
			settings[k] = v
		}
	}
	return settings
}

func TestClientAPIVLESSPaths(t *testing.T) {
	if !strings.Contains(capsHeader, "vless=1") {
		t.Fatalf("caps %q do not announce vless", capsHeader)
	}
	panel, store, sub := managedStore(t)
	panel.set(func() {
		panel.syncBody = syncDoc("active",
			apiServer("Berlin", "DE",
				apiPath("pth_vless_raw", "vless", "direct", false, vlessPathSettings(nil)),
				apiPath("pth_vless_xhttp", "vless", "relay", false, vlessPathSettings(map[string]any{"flow": nil, "transport": "xhttp", "path": "/xh", "mode": "packet-up", "x_padding_bytes": "100-1000"})),
				apiPath("pth_vless_kcp", "vless", "direct", false, vlessPathSettings(map[string]any{"flow": nil, "transport": "kcp"})),
				apiPath("pth_vless_flow", "vless", "direct", false, vlessPathSettings(map[string]any{"flow": "xtls-rprx-direct"})),
				apiPath("pth_vless_sec", "vless", "direct", false, vlessPathSettings(map[string]any{"security": "none"})),
				apiPath("pth_vless_port", "vless", "direct", false, vlessPathSettings(map[string]any{"port": 70000})),
				apiPath("pth_other", "shadowsocks", "direct", false, map[string]any{"server": "x"}),
			))
	})
	got, err := store.Refresh(context.Background(), sub.ID)
	if err != nil || got.Error != "" || len(got.Servers) != 2 || got.Unsupported != 5 {
		t.Fatalf("refresh = %#v, %v (unknown transport, flow, security, port and protocol are unsupported paths, not errors)", got, err)
	}
	if got.UnsupportedKinds != nil {
		t.Errorf("a managed subscription has no unsupported kinds: %v", got.UnsupportedKinds)
	}
	if got.Servers[0].ID != "pth_vless_raw" || got.Servers[0].Protocol != "vless" || got.Servers[1].Name != "Berlin · relay" {
		t.Fatalf("servers = %#v", got.Servers)
	}
	profiles, err := store.Profiles()
	if err != nil || len(profiles) != 2 {
		t.Fatalf("profiles = %d, %v", len(profiles), err)
	}
	raw, xhttp := profiles[0], profiles[1]
	if raw.Protocol != "vless" || raw.VLESS == nil || raw.Hy2 != nil || raw.AWG != nil || raw.VLESS.Host != "vless.example" ||
		raw.VLESS.Flow != "xtls-rprx-vision" || raw.VLESS.Security != "reality" {
		t.Fatalf("raw profile = %#v", raw)
	}
	if xhttp.VLESS == nil || xhttp.VLESS.Transport != "xhttp" || xhttp.VLESS.Mode != "packet-up" || xhttp.Via != "relay" {
		t.Fatalf("xhttp profile = %#v", xhttp)
	}
	// nothing the window or a log could show carries the user, the key or the server
	encoded, _ := json.Marshal(store.List())
	for _, secret := range []string{"5783a3e7", "E59Wjnv", "0123456789abcdef", "vless.example", "www.example.com"} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("List JSON leaked %q", secret)
		}
	}
}

func trustTunnelPathSettings(change map[string]any) map[string]any {
	settings := map[string]any{
		"server": "relay.example.test", "port": 443, "sni": "node.example.test", "username": "device", "password": "secret",
		"transport": "h2", "tls": "ca",
	}
	for key, value := range change {
		if value == nil {
			delete(settings, key)
		} else {
			settings[key] = value
		}
	}
	return settings
}

func trustTunnelPath(id, via string, ipv6Egress bool, settings map[string]any) map[string]any {
	path := apiPath(id, "trusttunnel", via, false, settings)
	path["label"] = "TrustTunnel"
	path["ipv6_egress"] = ipv6Egress
	return path
}

func TestClientAPITrustTunnelPaths(t *testing.T) {
	if !strings.Contains(capsHeader, "trusttunnel=1") {
		t.Fatalf("caps %q do not announce TrustTunnel", capsHeader)
	}
	panel, store, sub := managedStore(t)
	panel.set(func() {
		panel.syncBody = syncDoc("active",
			apiServer("Berlin", "DE",
				apiPath("pth_vless", "vless", "direct", false, vlessPathSettings(nil)),
				trustTunnelPath("pth_tt_pin", "relay", false, trustTunnelPathSettings(map[string]any{"transport": "auto", "tls": "pin", "pin_sha256": strings.Repeat("aB", 32)})),
				trustTunnelPath("pth_tt_ca", "direct", true, trustTunnelPathSettings(nil)),
				trustTunnelPath("pth_tt_transport", "direct", true, trustTunnelPathSettings(map[string]any{"transport": "h3"})),
				trustTunnelPath("pth_tt_tls", "direct", true, trustTunnelPathSettings(map[string]any{"tls": "skip"})),
				trustTunnelPath("pth_tt_sni", "direct", true, trustTunnelPathSettings(map[string]any{"sni": nil})),
				trustTunnelPath("pth_tt_port", "direct", true, trustTunnelPathSettings(map[string]any{"port": 70000})),
				trustTunnelPath("pth_tt_username_control", "direct", true, trustTunnelPathSettings(map[string]any{"username": "bad\nuser"})),
				trustTunnelPath("pth_tt_password_control", "direct", true, trustTunnelPathSettings(map[string]any{"password": "bad\x7fpass"})),
				trustTunnelPath("pth_tt_username_colon", "direct", true, trustTunnelPathSettings(map[string]any{"username": "bad:user"})),
				trustTunnelPath("pth_tt_pin_missing", "direct", true, trustTunnelPathSettings(map[string]any{"tls": "pin"})),
				trustTunnelPath("pth_tt_pin_bad", "direct", true, trustTunnelPathSettings(map[string]any{"tls": "pin", "pin_sha256": strings.Repeat("g", 64)})),
			))
	})
	got, err := store.Refresh(context.Background(), sub.ID)
	if err != nil || got.Error != "" || len(got.Servers) != 3 || got.Unsupported != 9 {
		t.Fatalf("refresh = %#v, %v (invalid TrustTunnel paths should be counted unsupported)", got, err)
	}
	if got.UnsupportedKinds != nil {
		t.Fatalf("managed sync unexpectedly recorded unsupported kinds: %v", got.UnsupportedKinds)
	}
	if got.Servers[1].ID != "pth_tt_pin" || got.Servers[1].Protocol != "trusttunnel" || got.Servers[2].Protocol != "trusttunnel" {
		t.Fatalf("servers = %#v", got.Servers)
	}
	profiles, err := store.Profiles()
	if err != nil || len(profiles) != 3 {
		t.Fatalf("profiles = %d, %v", len(profiles), err)
	}
	pin, ca := profiles[1], profiles[2]
	if pin.Protocol != "trusttunnel" || pin.TT == nil || pin.Hy2 != nil || pin.AWG != nil || pin.VLESS != nil ||
		pin.TT.Host != "node.example.test" || pin.TT.SNI != "node.example.test" || pin.TT.Addresses[0] != "relay.example.test:443" ||
		pin.TT.Username != "device" || pin.TT.Password != "secret" || !pin.TT.HasPin || pin.TT.PinSHA256[0] != 0xab ||
		!pin.TT.HasIPv6 || !pin.NoIPv6 || pin.Via != "relay" {
		t.Fatal("pinned TrustTunnel path profile has incorrect fields")
	}
	if ca.TT == nil || ca.TT.HasPin || ca.TT.Insecure || ca.NoIPv6 {
		t.Fatal("CA TrustTunnel path profile has incorrect fields")
	}
	if !pin.TT.H3 || ca.TT.H3 {
		t.Fatal("the panel's transport (auto, h2) did not reach the profile as H3 (true, false)")
	}
	for _, entry := range store.state.Subscriptions[0].Entries {
		if entry.Server.ID == "pth_tt_pin" {
			var path syncPath
			if !strings.HasPrefix(entry.Raw, "{") || json.Unmarshal([]byte(entry.Raw), &path) != nil || path.Protocol != "trusttunnel" {
				t.Fatal("stored TrustTunnel path is not raw path JSON")
			}
			return
		}
	}
	t.Fatal("stored TrustTunnel path not found")
}

func TestResyncSaysHowItEnded(t *testing.T) {
	ctx := context.Background()
	panel, store, sub := managedStore(t)
	other := syncDoc("active", apiServer("Rome", "IT", apiPath("pth_2", "hysteria2", "direct", false, map[string]any{
		"server": "rome.example", "port": 443, "auth": "api-auth-rome", "tls": "ca",
	})))
	panel.set(func() { panel.etag = `"v1"` })
	if got := store.Resync(ctx, sub.ID); got != "same" { // a new tag over the same paths is not a change
		t.Fatalf("new etag, same paths = %q, want same", got)
	}
	if got := store.Resync(ctx, sub.ID); got != "same" { // 304
		t.Fatalf("304 = %q, want same", got)
	}
	panel.set(func() { panel.etag, panel.syncBody = `"v2"`, other })
	if got := store.Resync(ctx, sub.ID); got != "changed" {
		t.Fatalf("other etag = %q, want changed", got)
	}
	panel.set(func() { panel.etag, panel.syncBody = "", syncDoc("active") })
	store.Resync(ctx, sub.ID) // the tag is gone: from here on the paths tell
	if got := store.Resync(ctx, sub.ID); got != "same" {
		t.Fatalf("same paths without a tag = %q, want same", got)
	}
	panel.set(func() { panel.syncBody = other })
	if got := store.Resync(ctx, sub.ID); got != "changed" {
		t.Fatalf("other paths without a tag = %q, want changed", got)
	}
	panel.set(func() { panel.syncStatus, panel.errBody = 503, "<html>down</html>" })
	if got := store.Resync(ctx, sub.ID); got != "failed" {
		t.Fatalf("panel down = %q, want failed", got)
	}
}
