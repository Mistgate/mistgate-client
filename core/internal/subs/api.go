package subs

// The client side of the Mistgate Client API (docs/client-api.md): enrol, sync, leave.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mistgate/mistgate-client/core/internal/mirrors"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/version"
)

// dnsTunnelEngine says that this build has an engine for dnstunnel paths: the Windows one does (engine/dnstunnel_windows.go).
// Where it is false, a path of that kind is read and counted as unsupported, not offered, and capsHeader leaves
// "dnstunnel=1" out so that the panel does not send it. A variable only for the tests.
var dnsTunnelEngine = runtime.GOOS == "windows"

const (
	baseCapsHeader     = "v=1; hysteria2=2; gecko=1; awg=2.0,3.1; vless=1; trusttunnel=1; mirrors=2"
	minSyncSeconds     = 600
	maxSyncSeconds     = 7 * 24 * 3600
	defaultSyncSeconds = 3600
	maxRetryAfter      = 24 * 3600
)

// What the panel is told of the system: platform in enrol, systemName in x-device-os and the User-Agent. Variables only for
// the tests.
var (
	platform, systemName = systemOf(runtime.GOOS)
	apiUserAgent         = userAgentOf(systemName)
)

// systemOf: a build for any other system says Windows, as all of them did. The router's program sets its own.
func systemOf(goos string) (platform, name string) {
	if goos == "darwin" {
		return "macos", "macOS"
	}
	return "windows", "Windows"
}

func userAgentOf(system string) string { return "Mistgate/" + version.Service + " (" + system + ")" }

var capsHeader = func() string {
	caps := baseCapsHeader
	if profile.MistAvailable {
		caps += "; mist=1"
	}
	if dnsTunnelEngine {
		caps += "; dnstunnel=1"
	}
	return caps
}()

func plainUserAgent() string { return "mihomo/1.19.33 " + apiUserAgent }

// Enrol answers that a retry does not fix: the user has to act, or refresh by hand.
var noRetryCodes = map[string]bool{
	"device_exists": true, "device_limit": true, "device_blocked": true,
	"user_inactive": true, "app_disabled": true, "client_api_off": true,
}

// Of those, the ones that may pass without the person doing anything: the owner can switch the subscription or the app
// back on, or unblock the device. They are asked once a day (retryAfterRefusal) while the ordinary refresh stays stopped;
// the other refusals wait for a refresh by hand, since asking again changes nothing (a device over the limit) or costs a
// device slot.
var retryCodes = map[string]bool{"user_inactive": true, "app_disabled": true, "client_api_off": true, "device_blocked": true}

const (
	retryAfterRefusal = 24 * time.Hour
	// A blocked device that has a key asks with it whether it is unblocked: 70 to 130 % of this, by chance.
	retryAfterBlock = 6 * time.Hour
	// A dead link without a key: the first wait, twice as long after each such answer, up to deadLinkMost. It may be dead for
	// a moment only, so it is asked again soon, and a day apart after about a day and a half of nothing else.
	deadLinkFirst = 30 * time.Minute
	deadLinkMost  = 24 * time.Hour
)

// syncReads goes up when this build reads something of a sync answer that the one before did not: see fillVersions.
const syncReads = 2 // 1: dns.block_max, 2: all of a notice of 1000 characters, and its lines

// apiState is what a subscription keeps once the panel has enrolled this device (Key set).
type apiState struct {
	// Mirrors contains secret paths; it is never shown or logged and is replaced, not mutated.
	Mirrors   *mirrors.List `json:"mirrors,omitempty"`
	Base      string        `json:"base,omitempty"`
	Key       string        `json:"key,omitempty"`
	ETag      string        `json:"etag,omitempty"`
	Reads     int           `json:"reads,omitempty"` // syncReads of the build that took the answer of ETag
	SyncEvery int64         `json:"sync_every_s,omitempty"`
	NextUnix  int64         `json:"next_unix,omitempty"` // no automatic sync before this; without a key, see Dead
	Halt      bool          `json:"halt,omitempty"`      // no automatic refresh at all

	// With Halt: the one automatic attempt that is still made, after a refusal the owner can undo (retryCodes).
	RetryUnix int64 `json:"retry_unix,omitempty"`
	// In memory only, on its way from manage: the panel took this device, and the first sync brought no servers yet.
	taken bool
	// Without a key: how many times in a row the link was dead, each asked after the wait of the one before (until NextUnix).
	Dead int `json:"dead,omitempty"`
	// The panel's plain resolvers: the tunnel's DNS, and per region the ones its own people use. Not secret.
	DNS      []netip.Addr       `json:"dns,omitempty"`
	DNSSplit []profile.DNSSplit `json:"dns_split,omitempty"`
	// The panel's preset is IPv4 only: the profiles of the subscription carry no IPv6.
	DNSIPv4Only bool `json:"dns_ipv4_only,omitempty"`
	// The preset blocks the names of geosite:category-ads-all, before any other rule and in every route mode.
	DNSBlockAds bool `json:"dns_block_ads,omitempty"`
	// The preset blocks the messenger Max (geo.MaxDomains), as early and in every route mode.
	DNSBlockMax bool `json:"dns_block_max,omitempty"`
	// The preset's DoH resolver (its URL, and the addresses the panel gave for its host), for the tunnel's questions.
	DNSDoH    string       `json:"dns_doh,omitempty"`
	DNSDoHIPs []netip.Addr `json:"dns_doh_ips,omitempty"`
	// The panel's resolvers for the experimental DNS tunnel. Kept past its ttl (under an allowlist the panel cannot be reached),
	// and kept by a sync that has a dnstunnel path but no block.
	DNSTunnel *profile.DNSTunnelResolvers `json:"dns_tunnel,omitempty"`
	// The ASN of this device's network as the panel saw it; only a block report uses it, the window never gets it.
	ASN uint32 `json:"asn,omitempty"`
}

type syncBody struct {
	Mirrors   json.RawMessage `json:"mirrors"`
	V         int             `json:"v"`
	Status    string          `json:"status"`
	Reason    string          `json:"reason"`
	SyncEvery int64           `json:"sync_every_s"`
	Brand     struct {
		Parts []string `json:"parts"`
	} `json:"brand"`
	Notice struct {
		Text string `json:"text"`
	} `json:"notice"`
	Plan struct {
		ExpiresUnix int64 `json:"expires_unix"`
		QuotaBytes  int64 `json:"quota_bytes"`
		UsedBytes   int64 `json:"used_bytes"`
	} `json:"plan"`
	DNS       *syncDNS        `json:"dns"`
	DNSTunnel json.RawMessage `json:"dns_tunnel"`
	Probe     *struct {
		Intake bool `json:"intake"`
		V      int  `json:"v"`
	} `json:"probe"`
	ASN     json.RawMessage `json:"asn"`
	Servers []struct {
		ID      string     `json:"id"`
		Country string     `json:"country"`
		City    string     `json:"city"`
		Load    string     `json:"load"`
		Label   string     `json:"label"`
		Paths   []syncPath `json:"paths"`
	} `json:"servers"`
	Telegram []struct {
		ServerID   string `json:"server_id"`
		Country    string `json:"country"`
		City       string `json:"city"`
		Via        string `json:"via"`
		ViaCountry string `json:"via_country"`
		IPv6       bool   `json:"ipv6"`
		Link       string `json:"link"`
	} `json:"telegram"`
	Devices *struct {
		Used  int `json:"used"`
		Limit int `json:"limit"`
	} `json:"devices"`
	Debug *struct {
		Intake  bool `json:"intake"`
		Unasked bool `json:"unasked"`
		Request *struct {
			ID          string `json:"id"`
			Level       string `json:"level"`
			Note        string `json:"note"`
			ExpiresUnix int64  `json:"expires_unix"`
		} `json:"request"`
	} `json:"debug"`
}

const maxTelegram = 64

// The window reads a line of at most 1 MiB, and a subscription list longer than that would cut it off from the service
// for good: what a panel or a link names is cut to size, and so is the number of servers.
const (
	maxServers = 500
	maxNotice  = 1000 // the panel takes no longer one
	maxRefusal = 500  // the sheet that adds a link has room for no more
)

// capServers is that limit for a list read from links or a profile.
func capServers(servers []Server, entries []storedEntry, unsupported int, kinds kindCounts) ([]Server, []storedEntry, int, kindCounts) {
	if len(servers) > maxServers {
		unsupported += len(servers) - maxServers
		kinds.add("other", len(servers)-maxServers)
		servers = servers[:maxServers]
	}
	entries = entries[:min(len(entries), maxServers)]
	for i := range servers {
		servers[i].Name = shortText(servers[i].Name)
	}
	for i := range entries {
		entries[i].Server.Name = shortText(entries[i].Server.Name)
	}
	return servers, entries, unsupported, kinds
}

// shortText keeps a name the panel's owner typed: one line, no control characters, at most 64 characters.
func shortText(text string) string { return shortTextN(text, 64) }

// shortTextN is shortText with another limit.
func shortTextN(text string, limit int) string {
	text = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)), " ")
	if runes := []rune(text); len(runes) > limit {
		text = string(runes[:limit])
	}
	return text
}

// shortNotice keeps what the panel's owner announces, with the owner's paragraphs: lines of their own and at most one empty
// line in a row. One that is cut says so.
func shortNotice(text string) string {
	var lines []string
	for line := range strings.Lines(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)) {
		line = shortTextN(line, maxNotice+1)
		if line != "" || len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, line)
		}
	}
	text = strings.TrimSpace(strings.Join(lines, "\n"))
	if runes := []rune(text); len(runes) > maxNotice {
		text = strings.TrimSpace(string(runes[:maxNotice-1])) + "…"
	}
	return text
}

// countryCode is a two-letter country code in upper case, or empty.
func countryCode(text string) string {
	text = strings.ToUpper(text)
	if len(text) != 2 || text[0] < 'A' || text[0] > 'Z' || text[1] < 'A' || text[1] > 'Z' {
		return ""
	}
	return text
}

// telegramLink says whether a link is one Telegram opens as a proxy, and nothing else: the window hands it to Windows.
func telegramLink(link string) bool {
	if len(link) > 2048 || strings.ContainsFunc(link, func(r rune) bool { return r <= 0x20 || r == 0x7f || r == '"' }) {
		return false
	}
	return strings.HasPrefix(link, "tg://proxy?") || strings.HasPrefix(link, "https://t.me/proxy?")
}

type syncDNS struct {
	Transport string         `json:"transport"` // of a server that names none
	Servers   []syncResolver `json:"servers"`
	Split     []struct {
		Suffixes []string       `json:"suffixes"`
		Geo      []string       `json:"geo"`
		Servers  []syncResolver `json:"servers"`
	} `json:"split"`
	SplitDirect bool `json:"split_direct"`
	BlockAds    bool `json:"block_ads"`
	BlockMax    bool `json:"block_max"`
	IPv4Only    bool `json:"ipv4_only"`
}

type syncResolver struct {
	Transport string   `json:"transport"`
	Address   string   `json:"address"`
	IPs       []string `json:"ips"`
}

// plainResolvers are the addresses of the plain entries (at most two): the address when it is an IP, or an IP with
// port 53, else the entry's ips. ponytail: plain only; DoT and DoH need a resolver client, and a port other than 53
// cannot be given to the direct path.
func plainResolvers(entries []syncResolver) []netip.Addr {
	var out []netip.Addr
	add := func(text string) {
		if address, err := netip.ParseAddr(text); err == nil && !address.IsUnspecified() && !address.IsLoopback() && !address.IsMulticast() && len(out) < 2 && !slices.Contains(out, address) {
			out = append(out, address)
		}
	}
	for _, entry := range entries {
		if entry.Transport == "plain" {
			for _, text := range entry.addresses() {
				add(text)
			}
		}
	}
	return out
}

// addresses are the IPs a plain entry names: its address when that is an IP (or an IP with port 53), else its ips.
func (r syncResolver) addresses() []string {
	if _, err := netip.ParseAddr(r.Address); err == nil {
		return []string{r.Address}
	}
	host, port, err := net.SplitHostPort(r.Address)
	if err != nil {
		return r.IPs // a host name
	}
	if port != "53" {
		return nil
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return []string{host}
	}
	return r.IPs
}

// What a panel's split can name: rules, and per rule suffixes and geosite lists (each list is a download).
const (
	maxSplitRules    = 64
	maxSplitSuffixes = 256
	maxSplitSites    = 16
)

// panelDNS keeps what the engine can use: the resolvers for the tunnel and, when the panel splits direct, those of
// each region, domain suffix and geosite list it names; and whether the preset is IPv4 only. Anything malformed in a
// rule is dropped; a rule with no plain resolver or nothing it names goes whole.
func panelDNS(dns *syncDNS) ([]netip.Addr, []profile.DNSSplit, bool) {
	if dns == nil {
		return nil, nil, false
	}
	var split []profile.DNSSplit
	if dns.SplitDirect {
		for _, entry := range dns.Split {
			rule := profile.DNSSplit{Servers: plainResolvers(entry.Servers)}
			for _, code := range entry.Geo {
				if name, ok := strings.CutPrefix(code, "geosite:"); ok {
					if validGeositeName(name) && len(rule.Sites) < maxSplitSites && !slices.Contains(rule.Sites, code) {
						rule.Sites = append(rule.Sites, code)
					}
				} else if code = strings.ToLower(code); len(code) == 2 && code[0] >= 'a' && code[0] <= 'z' && code[1] >= 'a' && code[1] <= 'z' {
					rule.Geo = append(rule.Geo, code)
				}
			}
			for _, suffix := range entry.Suffixes {
				if validSuffix(suffix) && len(rule.Suffixes) < maxSplitSuffixes && !slices.Contains(rule.Suffixes, suffix) {
					rule.Suffixes = append(rule.Suffixes, suffix)
				}
			}
			if len(rule.Servers) != 0 && len(rule.Geo)+len(rule.Suffixes)+len(rule.Sites) != 0 && len(split) < maxSplitRules {
				split = append(split, rule)
			}
		}
	}
	return plainResolvers(dns.Servers), split, dns.IPv4Only
}

// panelDoH is the first usable DoH server of the preset (a server's own transport, else the preset's) and the addresses
// the panel gave for its host: at most 4 valid ones, bad ones dropped. DoT is not used. ponytail: the first only; the
// tunnel has no second resolver to fall to, the plain path is the fallback.
func panelDoH(dns *syncDNS) (string, []netip.Addr) {
	if dns == nil {
		return "", nil
	}
	for _, server := range dns.Servers {
		transport := server.Transport
		if transport == "" {
			transport = dns.Transport
		}
		if transport != "doh" || !validDoHURL(server.Address) {
			continue
		}
		var ips []netip.Addr
		for _, text := range server.IPs {
			if address, err := netip.ParseAddr(text); err == nil && address.Zone() == "" {
				if address = address.Unmap(); len(ips) < 4 && !slices.Contains(ips, address) {
					ips = append(ips, address)
				}
			}
		}
		return server.Address, ips
	}
	return "", nil
}

// validDoHURL is the trust boundary of a DoH address from the panel: https, no credentials or fragment, a host of DNS
// characters or an IP literal, a port that is a number or none, up to 255 characters.
func validDoHURL(text string) bool {
	if len(text) > 255 || strings.ContainsFunc(text, func(r rune) bool { return r <= 0x20 || r == 0x7f || r == '#' }) {
		return false
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Fragment != "" || u.Host == "" {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	host := u.Hostname()
	if address, err := netip.ParseAddr(host); err == nil {
		return address.Zone() == ""
	}
	return validSuffix(strings.ToLower(host))
}

// validGeositeName is the form of a list name the panel sends: lower-case letters, digits and "-", and "!" or "@" after
// the first character; up to 48, the longest the geo store takes.
func validGeositeName(name string) bool {
	if name == "" || len(name) > 48 {
		return false
	}
	for i, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || i > 0 && (r == '-' || r == '!' || r == '@')) {
			return false
		}
	}
	return true
}

// validSuffix is a domain suffix body as the panel sends it: lower-case ASCII labels (punycode) of letters, digits and
// hyphens, no leading dot.
func validSuffix(text string) bool {
	if text == "" || len(text) > 253 {
		return false
	}
	for _, label := range strings.Split(text, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range []byte(label) {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

type syncPath struct {
	ID       string `json:"id"`
	Protocol string `json:"protocol"`
	Via      string `json:"via"`
	// Only the whitelist marker is retained; other purpose values are ordinary paths.
	Purpose  string          `json:"purpose,omitempty"`
	IPv6     bool            `json:"ipv6"`
	Settings json.RawMessage `json:"settings"`
	// What the owner called the profile, where a relay path enters, and whether IPv6 leaves through the path.
	Label      string `json:"label,omitempty"`
	ViaCountry string `json:"via_country,omitempty"`
	IPv6Egress *bool  `json:"ipv6_egress,omitempty"`
}

// pathVersion is the AmneziaWG generation in a path's settings ("2.0", "3.1"): two AmneziaWG paths of one node differ
// by it. Empty for other protocols and when the panel does not say.
func pathVersion(path syncPath) string {
	if path.Protocol != "awg" {
		return ""
	}
	var settings struct {
		Version json.RawMessage `json:"version"`
	}
	if json.Unmarshal(path.Settings, &settings) != nil {
		return ""
	}
	version := strings.Trim(string(settings.Version), `"`)
	if len(version) == 0 || len(version) > 8 || version == "null" {
		return ""
	}
	return version
}

type reply struct {
	status int
	header http.Header
	body   []byte
}

// call makes one API request. A redirect is never followed: it would carry the device key elsewhere.
func (s *Store) call(ctx context.Context, method, target, bearer string, body []byte, timeout time.Duration, etag string, headers ...string) (reply, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return reply{}, err
	}
	request.Header.Set("User-Agent", apiUserAgent)
	request.Header.Set("X-Mistgate-Caps", capsHeader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		request.Header.Set("Authorization", "Bearer "+bearer)
	}
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}
	for i := 0; i+1 < len(headers); i += 2 { // name, value pairs
		request.Header.Set(headers[i], headers[i+1])
	}
	client := *s.client
	client.Timeout = timeout
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return reply{}, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBodyBytes+1))
	if err != nil || len(data) > maxBodyBytes {
		if response.StatusCode == http.StatusOK || ctx.Err() != nil {
			return reply{}, errors.New("unreadable answer")
		}
		data = nil // the status says enough: the server has answered with an error
	}
	return reply{response.StatusCode, response.Header, data}, nil
}

// replyCode is the "error" of a JSON error answer; empty for anything else (a decoy, HTML, a proxy's page).
func replyCode(body []byte) string {
	var answer struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return ""
	}
	return shortText(answer.Error)
}

func originOf(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// enrol makes (or, with the old key as bearer, moves) this device and returns the panel's base URL.
func (s *Store) enrol(ctx context.Context, link, hwid, key, bearer string) (string, error) {
	body, _ := json.Marshal(struct {
		HWID      string `json:"hwid"`
		Platform  string `json:"platform"`
		Model     string `json:"model"`
		OSVersion string `json:"os_version"`
		DeviceKey string `json:"device_key"`
	}{hwid, platform, "", "", key})
	target, err := url.JoinPath(link, "client", "enrol")
	if err != nil {
		return "", &Error{Code: "bad_link"}
	}
	r, err := s.call(ctx, http.MethodPost, target, bearer, body, 15*time.Second, "")
	if err != nil {
		return "", &Error{Code: s.fetchCode(err)}
	}
	if r.status == http.StatusOK {
		var answer struct {
			Base string `json:"base"`
		}
		if json.Unmarshal(r.body, &answer) == nil && strings.HasPrefix(answer.Base, "https://") && originOf(answer.Base) == originOf(link) {
			return answer.Base, nil
		}
		return "", &Error{Code: "fetch_failed"}
	}
	if code := replyCode(r.body); noRetryCodes[code] || code == "device_removed" {
		return "", &Error{Code: code}
	}
	return "", &Error{Code: "server_error"} // no silence, though it tells as little of the subscription: unanswered
}

// manage enrols this device on a panel that announced the Client API and takes the first sync. If anything fails the
// plain result stays (unmanaged, Error says why) and the pending key stays for the next refresh.
func (s *Store) manage(ctx context.Context, plain storedSubscription) storedSubscription {
	link := plain.URL
	hwid, err := s.enrolHwid(originOf(link))
	var key string
	var sent bool
	if err == nil {
		key, sent, err = s.pendingKey(link)
	}
	if err != nil {
		plain.Error = "service_error"
		return plain
	}
	base, err := s.enrol(ctx, link, hwid, key, "")
	if err != nil {
		plain.Error = errorCode(err)
		if noRetryCodes[plain.Error] {
			plain.Halt = true
			if retryCodes[plain.Error] {
				plain.RetryUnix = s.now().Add(retryAfterRefusal).Unix()
			}
			// With a new key another one's device has the place. A key that was sent before had taken it, its answer or its first
			// sync was lost, and the owner has removed the device since: the panel keeps the keys of removed devices.
			// It stays through the other refusals, which say nothing of it: the panel gives them before it looks at the key.
			if plain.Removed = plain.Error == "device_exists" && sent; plain.Removed {
				s.dropPending(link)
			} else if !sent || plain.Error == "device_blocked" { // an unblocked device is to come with a new key
				_ = s.remember(func(d *diskState) { delete(d.Pending, link) })
			}
		}
		return plain
	}
	managed := plain
	managed.Key, managed.Base, managed.Managed = key, base, true
	if managed, err = s.syncNow(ctx, managed); err != nil {
		plain.Error = errorCode(err)
		plain.taken = plain.Error != "device_removed"
		return plain
	}
	return managed
}

// reenrol moves a managed subscription to a rotated link: the old key authorises, a new key replaces it.
func (s *Store) reenrol(ctx context.Context, link string, st storedSubscription) (storedSubscription, error) {
	hwid, err := s.enrolHwid(originOf(link))
	var key string
	if err == nil {
		key, _, err = s.pendingKey(link)
	}
	if err != nil {
		return st, &Error{Code: "service_error"}
	}
	base, err := s.enrol(ctx, link, hwid, key, st.Key)
	if err != nil {
		if code := errorCode(err); code == "device_removed" || code == "device_blocked" {
			applyDeviceCode(&st, code)
		}
		return st, err
	}
	if st.Base != base {
		st.Mirrors = nil
	}
	st.URL, st.Base, st.Key, st.ETag, st.Halt, st.Error = link, base, key, "", false, ""
	return s.syncNow(ctx, st)
}

// applyDeviceCode records an answer that says what became of this device.
func applyDeviceCode(st *storedSubscription, code string) {
	st.Error, st.Stopped, st.Halt, st.RetryUnix = code, "", true, 0
	if code == "device_removed" || code == "device_blocked" {
		st.Probe, st.ASN = nil, 0 // no panel to report to any more; the person's switch stays
	}
	switch code {
	case "device_removed":
		st.Removed = true
		st.Mirrors = nil
		st.Key, st.Base, st.ETag, st.Managed, st.Notice = "", "", "", false, ""
		st.Servers, st.Entries, st.Unsupported, st.UnsupportedKinds, st.Telegram = []Server{}, nil, 0, nil, nil
	case "device_blocked":
		st.ETag, st.Servers, st.Entries, st.Unsupported, st.UnsupportedKinds, st.Telegram = "", []Server{}, nil, 0, nil, nil
	}
	// link_changed keeps the servers: the tunnel works, only the sync is cut off.
}

// afterBlock is what to keep of a subscription whose device is or was blocked, after a sync with its key that brought err:
// next, with the time to ask again while the block stands. An unblocked device stays revoked on the panel, which waits for
// it to enrol again: its old key now says device_removed, and what a person's refresh does about that is done here, once.
// The block in the store is the mark, so a restart loses nothing and any other device_removed stays for a person. The mark
// goes when the panel has taken the new key or refused it; until then the key stays pending, and the same one is sent.
func (s *Store) afterBlock(ctx context.Context, blocked, next storedSubscription, err error) (storedSubscription, error) {
	if next.Error == "device_removed" {
		joined, joinErr := s.loadURL(ctx, blocked.URL, blocked.ID)
		if joinErr == context.Canceled && ctx.Value(askerKey{}) != beforeConnect { // a connect cut short is one without the time, below
			return blocked, joinErr
		}
		code := joined.Error
		if code == "" && joinErr != nil {
			code = errorCode(joinErr)
		}
		switch {
		case unanswered(code):
			next, err = blocked, &Error{Code: code}
			if ctx.Value(askerKey{}) == beforeConnect { // it waits a few seconds only: the background has the time
				next.RetryUnix = s.now().Unix()
			}
		case code == "device_removed": // the new key as well: for a person
			s.dropPending(blocked.URL)
			return next, err
		case joinErr == nil:
			return joined, nil
		case noRetryCodes[code]: // refused anew; without a key the next request is by the link
			next.Error, next.RetryUnix, next.Removed = code, joined.RetryUnix, joined.Removed
			return next, joinErr
		default: // the link is no good any more: for a person
			return next, err
		}
	}
	if next.Error == "device_blocked" && (errorCode(err) == "device_blocked" || s.askedInEarnest(ctx)) {
		next.RetryUnix = s.now().Add(retryAfterBlock * time.Duration(70+mrand.N(61)) / 100).Unix()
	}
	return next, err
}

// loadAgain is loadURL for a subscription without a key. Of a blocked device, an enrolment without an answer is no answer,
// though the link gave something; and one that is removed at once is not made again, it is for a person.
func (s *Store) loadAgain(ctx context.Context, current storedSubscription) (storedSubscription, error) {
	next, err := s.loadURL(ctx, current.URL, current.ID)
	if current.Error == "device_blocked" && next.Error == "device_removed" {
		applyDeviceCode(&next, next.Error)
		s.dropPending(current.URL)
		err = nil
	} else if err == nil && current.Error == "device_blocked" && next.Key == "" && unanswered(next.Error) {
		err = &Error{Code: next.Error}
	}
	return next, err
}

// dropPending forgets the key of a device that is removed already: the panel would answer it with device_exists, and the
// person's refresh is to enrol a new one. Only for a subscription that is stopped (Halt), or a connect would do that too.
// The mark is kept with the same write: the key was a sign of the removal, and what asked may be called off or keep nothing.
func (s *Store) dropPending(link string) {
	_ = s.remember(func(d *diskState) {
		delete(d.Pending, link)
		for i := range d.Subscriptions {
			if d.Subscriptions[i].URL == link {
				d.Subscriptions[i].Removed = true
			}
		}
	})
}

// unanswered says whether a code means that the panel has said nothing of the subscription.
func unanswered(code string) bool {
	return code == "fetch_failed" || code == "server_error" || code == "offline" || code == "service_error"
}

func (sub *storedSubscription) removed() bool { return sub.Removed || sub.Error == "device_removed" } // the latter alone: of an older build

// keepRemoved carries the mark over to what a person's request made of the subscription, unless the panel took the device:
// with a key, or, where it has no Client API, by giving servers and no refusal to a request that names the device.
func (sub *storedSubscription) keepRemoved(was storedSubscription) {
	took := sub.Key != "" || sub.taken || sub.Error == "" && len(sub.Servers) > 0
	sub.Removed = !took && (sub.Removed || was.removed() || sub.Error == "device_removed")
}

// askedInEarnest says whether a request that got no answer counts as the one that was due: not the short one of a connect,
// nor one made with no network, or they would put off the one that can be answered.
func (s *Store) askedInEarnest(ctx context.Context) bool {
	return ctx.Value(askerKey{}) != beforeConnect && (s.Online == nil || s.Online())
}

// syncNow takes the subscription from the panel. The returned subscription is what to keep, error or not.
func (s *Store) syncNow(ctx context.Context, st storedSubscription) (storedSubscription, error) {
	fail := func(code string) (storedSubscription, error) {
		if !st.Halt { // a stopped subscription keeps saying why it stopped
			if st.Stopped == "" { // an older build has the reason in the code, or in the notice when the owner has announced nothing
				switch {
				case st.Error == "app_disabled":
					st.Stopped = st.Error
				case st.Error == "inactive" && (st.Notice == "disabled" || st.Notice == "expired" || st.Notice == "limited"):
					st.Stopped = st.Notice
				}
			}
			st.Error = code
		}
		return st, &Error{Code: code}
	}
	target, err := url.JoinPath(st.Base, "sync")
	if err != nil {
		return fail("fetch_failed")
	}
	etag := ""
	if st.Error == "" {
		etag = st.ETag
	}
	// The header says the request leaves outside the tunnel; only then does the panel see the person's own network and
	// give its `asn`.
	var headers []string
	direct := s.Direct != nil && s.Direct()
	if direct {
		headers = []string{"X-Mistgate-Direct", "1"}
	}
	route := s.mirrorRoute(st.ID)
	wait := mirrors.BaseWait
	if st.Mirrors != nil { // the short wait after a mirror's answer is for one who can go on to a mirror
		wait = route.BaseWait()
	}
	r, err := s.call(ctx, http.MethodGet, target, st.Key, nil, wait, etag, headers...)
	baseCode := "fetch_failed" // what the person sees when the answer is no answer: how the panel's own address failed
	if err != nil {
		baseCode = s.fetchCode(err)
	} else if r.status != http.StatusOK {
		baseCode = "server_error"
	}
	verdict := mirrors.Verdict{}
	if err == nil {
		verdict = mirrors.JudgeBase(mirrors.Answer{Status: r.status, Header: r.header, Body: r.body})
	}
	fromMirror := false
	if verdict.Panel {
		route.BaseAnswered()
	} else {
		a, v, ok := s.askMirrors(ctx, route, st, etag)
		if !ok {
			if ctx.Value(askerKey{}) == beforeConnect && st.Mirrors != nil {
				return st, &Error{Code: baseCode} // the mirrors are not asked now and may well answer: no trouble to show yet
			}
			return fail(baseCode)
		}
		r, verdict, fromMirror, direct = reply{a.Status, a.Header, a.Body}, v, true, false
	}
	if r.status == http.StatusOK && verdict.Code == "unsupported_format" {
		return fail("unsupported_format")
	}
	if r.status == http.StatusOK && !verdict.Accept {
		return fail(baseCode)
	}
	if r.status == 0 { // a mirror brought an answer too large to read: no error of the server's
		return fail(baseCode)
	}
	now := time.Now()
	switch {
	case r.status == http.StatusNotModified:
		st.Halt, st.Error, st.UpdatedUnix = false, "", now.Unix()
		st.schedule(now, st.SyncEvery)
		return st, nil
	case r.status != http.StatusOK:
		switch code := verdict.Code; code {
		case "device_removed", "device_blocked", "link_changed":
			if !fromMirror || r.status == http.StatusUnauthorized {
				applyDeviceCode(&st, code)
				return st, &Error{Code: code}
			}
		}
		if d := mirrors.RetryAfter(r.header); !fromMirror && d > 0 && (r.status == 429 || r.status >= 500) {
			st.NextUnix = now.Unix() + int64(d/time.Second)
		}
		return fail("server_error") // also through a mirror: its own address may have been silent, and the panel was not
	}
	var b syncBody
	if json.Unmarshal(r.body, &b) != nil {
		return fail(baseCode)
	}
	if list, ok := mirrors.ParseList(b.Mirrors); ok {
		st.Mirrors = list
	}
	st.Halt, st.Error, st.ETag, st.UpdatedUnix = false, "", r.header.Get("ETag"), now.Unix()
	st.Reads = syncReads
	st.schedule(now, b.SyncEvery)
	if name := shortText(strings.Join(b.Brand.Parts, "")); name != "" {
		st.Name = name
	}
	st.ExpireUnix, st.TotalBytes, st.UsedBytes = b.Plan.ExpiresUnix, b.Plan.QuotaBytes, b.Plan.UsedBytes
	st.Notice, st.Stopped = shortNotice(b.Notice.Text), ""
	st.DNS, st.DNSSplit, st.DNSIPv4Only = panelDNS(b.DNS) // absent unless active: the old resolvers go with the old answer
	st.DNSBlockAds = b.DNS != nil && b.DNS.BlockAds
	st.DNSBlockMax = b.DNS != nil && b.DNS.BlockMax
	st.DNSDoH, st.DNSDoHIPs = panelDoH(b.DNS)
	oldDNSTunnel := st.DNSTunnel
	st.DNSTunnel = panelDNSTunnel(b.DNSTunnel)
	sawDNSTunnel := false
	st.Servers, st.Entries, st.Unsupported, st.UnsupportedKinds = []Server{}, nil, 0, nil
	st.Telegram, st.DevicesUsed, st.DevicesLimit = nil, 0, 0
	st.Debug = panelDebug(b.Debug)
	st.Probe = panelProbe(b.Probe)
	// ponytail: a sync through the tunnel cannot carry the ASN, so it keeps the one of the last direct sync; it is stale
	// when the person has moved to another network since. Drop it by the network's change when that is known here.
	if direct || len(b.ASN) != 0 {
		st.ASN = panelASN(b.ASN)
		if direct && st.ASN != 0 && s.ASNSeen != nil {
			s.ASNSeen(st.ID) // the ASN is the network's: the caller notes which network that is
		}
	}
	if b.Devices != nil && b.Devices.Used >= 0 && b.Devices.Limit >= 1 && b.Devices.Limit <= 1000 {
		st.DevicesUsed, st.DevicesLimit = min(b.Devices.Used, 1000), b.Devices.Limit
	}
	if b.Status != "active" {
		st.Error, st.Stopped = "inactive", shortText(b.Status)
		if st.Notice == "" {
			st.Notice = st.Stopped // the same, letter for letter: the window knows it by that
		}
		return st, nil
	}
	if b.Reason == "app_disabled" { // the owner switched the app off for this person: no servers, the device and its
		st.Error, st.Stopped = b.Reason, b.Reason // key stay, and the usual sync brings the servers back when it is switched on again
		return st, nil
	}
	seen := make(map[string]bool)
	for number, server := range b.Servers {
		server.ID, server.City, server.Country, server.Load = shortText(server.ID), shortText(server.City), shortText(server.Country), shortText(server.Load)
		for _, path := range server.Paths {
			if len(st.Servers) >= maxServers {
				st.Unsupported++
				continue
			}
			path.Via = shortText(path.Via)
			if path.Protocol == "dnstunnel" {
				sawDNSTunnel = true
				path.Purpose = profile.PurposeWhitelist // never an ordinary path, whatever the panel says
			} else if path.Purpose != profile.PurposeWhitelist {
				path.Purpose = ""
			}
			raw, err := json.Marshal(path)
			if err != nil || pathProfile(string(raw), &profile.Profile{}) != nil || path.ID == "" || len(path.ID) > 128 {
				st.Unsupported++
				continue
			}
			if seen[path.ID] {
				continue
			}
			seen[path.ID] = true
			name := server.City
			if name == "" {
				name = server.Country
			}
			if name == "" { // a node the operator gave no place
				name = "Server " + strconv.Itoa(number+1)
			}
			if path.Via != "" && path.Via != "direct" {
				name += " · " + path.Via
			}
			if path.IPv6 {
				name += " · IPv6"
			}
			node := server.ID
			if node == "" {
				node = "n" + strconv.Itoa(number+1)
			}
			entry := Server{ID: path.ID, Name: name, Protocol: path.Protocol, Version: pathVersion(path), Node: node, Country: server.Country, City: server.City, Via: path.Via, Purpose: path.Purpose, IPv6: path.IPv6, Load: server.Load,
				Label: shortText(path.Label), NodeLabel: shortText(server.Label), ViaCountry: countryCode(path.ViaCountry), IPv6Egress: path.IPv6Egress}
			st.Servers = append(st.Servers, entry)
			st.Entries = append(st.Entries, storedEntry{Server: entry, Raw: string(raw)})
		}
	}
	if st.DNSTunnel == nil && sawDNSTunnel {
		st.DNSTunnel = oldDNSTunnel // a sync with the path but no block keeps the list it had
	}
	for _, proxy := range b.Telegram {
		if len(st.Telegram) < maxTelegram && telegramLink(proxy.Link) {
			st.Telegram = append(st.Telegram, Telegram{Node: shortText(proxy.ServerID), Country: countryCode(proxy.Country), City: shortText(proxy.City),
				Via: shortText(proxy.Via), ViaCountry: countryCode(proxy.ViaCountry), IPv6: proxy.IPv6, Link: proxy.Link})
		}
	}
	return st, nil
}

// schedule sets the next automatic sync: the panel's interval (at least 10 minutes) plus up to 10% of random wait,
// so clients behind one exit address do not come together.
func (st *storedSubscription) schedule(now time.Time, every int64) {
	if every <= 0 {
		every = defaultSyncSeconds
	}
	st.SyncEvery = min(max(every, minSyncSeconds), maxSyncSeconds) // a huge number would overflow the next time
	st.NextUnix = now.Unix() + st.SyncEvery + mrand.Int64N(st.SyncEvery/10+1)
}

// leave removes this device from the panel. Whatever it answers, the caller removes the subscription.
// ponytail: a failed leave leaves the device in the panel's list until it goes silent; a retry queue if owners complain.
func (s *Store) leave(base, key string) {
	if target, err := url.JoinPath(base, "leave"); err == nil {
		_, _ = s.call(context.Background(), http.MethodPost, target, key, nil, 5*time.Second, "")
	}
}

// remember saves a change to the state's small maps before the request that depends on it.
func (s *Store) remember(change func(*diskState)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate := cloneState(s.state)
	if candidate.Hwids == nil {
		candidate.Hwids = map[string]string{}
	}
	if candidate.Pending == nil {
		candidate.Pending = map[string]string{}
	}
	change(&candidate)
	if err := s.save(candidate); err != nil {
		return err
	}
	s.state = candidate
	return nil
}

// enrolHwid is the hwid of an origin (one operator's panel), made at the first contact and kept forever: the plain
// fetch and enrol send the same one, so enrol takes over the device the fetch made. The first origin gets the install
// id, every other an id of its own, so two operators cannot tell that it is one machine.
func (s *Store) enrolHwid(origin string) (string, error) {
	s.mu.RLock()
	id, known := s.state.Hwids[origin]
	if !known {
		id = s.state.InstallID
		for _, used := range s.state.Hwids {
			if used == id {
				id = ""
			}
		}
	}
	s.mu.RUnlock()
	if known {
		return id, nil
	}
	fresh := ""
	if id == "" {
		var err error
		if fresh, err = installID(); err != nil {
			return "", err
		}
	}
	// Decided again under the writer's lock: two origins asked at once must not both get the install id, or two
	// operators could tell that it is one machine.
	err := s.remember(func(d *diskState) {
		if had, ok := d.Hwids[origin]; ok {
			id = had
			return
		}
		id = d.InstallID
		for _, used := range d.Hwids {
			if used == id {
				id = ""
			}
		}
		if id == "" {
			if fresh == "" {
				fresh, _ = installID()
			}
			id = fresh
		}
		d.Hwids[origin] = id
	})
	if err == nil && id == "" {
		err = errors.New("cannot create device id")
	}
	return id, err
}

// pendingKey is the device key to send for a link: made and saved before the first request, so that a lost answer is
// repaired by repeating the same request. sent: it was made for an earlier one.
func (s *Store) pendingKey(link string) (key string, sent bool, err error) {
	s.mu.RLock()
	key = s.state.Pending[link]
	s.mu.RUnlock()
	if key != "" {
		return key, true, nil
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", false, err
	}
	key = base64.RawURLEncoding.EncodeToString(raw)
	return key, false, s.remember(func(d *diskState) { d.Pending[link] = key })
}

// pathProfile turns stored panel JSON into a protocol profile using that protocol's settings parser.
func pathProfile(raw string, p *profile.Profile) error {
	var path syncPath
	if json.Unmarshal([]byte(raw), &path) != nil || p.Protocol != "" && path.Protocol != p.Protocol {
		return errors.New("invalid stored path")
	}
	var proxy map[string]any
	var err error
	switch path.Protocol {
	case "mist":
		if !profile.MistAvailable {
			return errors.New("unsupported path protocol")
		}
		p.Mist, err = profile.ParseMistPath(path.Settings)
		return err
	case "vless":
		p.VLESS, err = profile.ParseVLESS(path.Settings)
		return err
	case "trusttunnel":
		p.TT, err = profile.ParseTrustTunnelPath(path.Settings)
		return err
	case "dnstunnel":
		p.DNST, err = profile.ParseDNSTunnelPath(path.Settings)
		if err == nil && !dnsTunnelEngine {
			err = errors.New("DNS tunnel is not supported by this client") // read and counted, but not offered
		}
		return err
	case "hysteria2":
		proxy, err = hy2Proxy(path.Settings)
	case "awg":
		proxy, err = awgProxy(path.Settings)
	default:
		err = errors.New("unsupported path protocol")
	}
	if err != nil {
		return err
	}
	_, p.Hy2, p.AWG, err = parseProxyProfile(proxy)
	return err
}

func hy2Proxy(settings json.RawMessage) (map[string]any, error) {
	var s struct {
		Server       string   `json:"server"`
		Port         int      `json:"port"`
		Ports        string   `json:"ports"`
		HopIntervalS int      `json:"hop_interval_s"`
		Auth         string   `json:"auth"`
		TLS          string   `json:"tls"`
		PinSHA256    string   `json:"pin_sha256"`
		SNI          string   `json:"sni"`
		ALPN         []string `json:"alpn"`
		Obfs         struct {
			Type     string `json:"type"`
			Password string `json:"password"`
		} `json:"obfs"`
	}
	if json.Unmarshal(settings, &s) != nil {
		return nil, errors.New("invalid Hysteria2 settings")
	}
	// There is no insecure mode in the API: skip-cert-verify is never set.
	proxy := map[string]any{"type": "hysteria2", "server": s.Server, "port": s.Port, "password": s.Auth, "sni": s.SNI}
	switch s.TLS {
	case "ca":
	case "pin":
		if s.PinSHA256 == "" {
			return nil, errors.New("missing Hysteria2 certificate pin")
		}
		proxy["pinsha256"] = s.PinSHA256
	default:
		return nil, errors.New("unknown Hysteria2 TLS mode")
	}
	if s.Ports != "" {
		proxy["ports"] = s.Ports
	}
	if s.HopIntervalS > 0 {
		proxy["hop-interval"] = s.HopIntervalS
	}
	if len(s.ALPN) > 0 {
		proxy["alpn"] = s.ALPN
	}
	if s.Obfs.Type != "" {
		proxy["obfs"], proxy["obfs-password"] = s.Obfs.Type, s.Obfs.Password
	}
	return proxy, nil
}

func awgProxy(settings json.RawMessage) (map[string]any, error) {
	var s struct {
		Endpoint struct {
			Host string `json:"host"`
			Port int    `json:"port"`
		} `json:"endpoint"`
		PublicKey    string         `json:"public_key"`
		PrivateKey   string         `json:"private_key"`
		PresharedKey string         `json:"preshared_key"`
		AddressV4    string         `json:"address_v4"`
		AddressV6    string         `json:"address_v6"`
		AllowedIPs   []string       `json:"allowed_ips"`
		DNS          []string       `json:"dns"`
		MTU          int            `json:"mtu"`
		KeepaliveS   int            `json:"keepalive_s"`
		Params       map[string]any `json:"params"`
	}
	if json.Unmarshal(settings, &s) != nil {
		return nil, errors.New("invalid AmneziaWG settings")
	}
	// The endpoint host is bare; the Mihomo parser joins it with the port (brackets for IPv6).
	proxy := map[string]any{
		"type": "wireguard", "server": s.Endpoint.Host, "port": s.Endpoint.Port,
		"public-key": s.PublicKey, "private-key": s.PrivateKey, "pre-shared-key": s.PresharedKey,
		"ip": s.AddressV4, "ipv6": s.AddressV6, "allowed-ips": s.AllowedIPs,
	}
	if len(s.DNS) > 0 {
		proxy["dns"] = s.DNS
	}
	if s.MTU > 0 {
		proxy["mtu"] = s.MTU
	}
	if s.KeepaliveS > 0 {
		proxy["persistent-keepalive"] = s.KeepaliveS
	}
	if len(s.Params) > 0 {
		proxy["amnezia-wg-option"] = s.Params
	}
	return proxy, nil
}

// maxDNSTunnelResolvers is what is kept of the panel's dns_tunnel list.
const maxDNSTunnelResolvers = 64

// panelDNSTunnel reads the sync's dns_tunnel block: nil when it is absent or not an object. A resolver that is not
// "system" or an IP (or IP:port, port 53 by default), or whose proto is not udp, is dropped on its own; so are those
// past the 64th. The ttl is kept but does not expire the list.
func panelDNSTunnel(raw json.RawMessage) *profile.DNSTunnelResolvers {
	var block struct {
		TTL       int64             `json:"ttl"`
		ClientASN uint32            `json:"client_asn"`
		Resolvers []json.RawMessage `json:"resolvers"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &block) != nil {
		return nil
	}
	out := &profile.DNSTunnelResolvers{TTL: max(block.TTL, 0), ClientASN: block.ClientASN}
	for _, item := range block.Resolvers {
		var r struct {
			Addr     string   `json:"addr"`
			Proto    string   `json:"proto"`
			ASN      []uint32 `json:"asn"`
			Operator string   `json:"operator"`
		}
		if len(out.Resolvers) >= maxDNSTunnelResolvers {
			break
		}
		if json.Unmarshal(item, &r) != nil || r.Proto != "" && strings.ToLower(r.Proto) != "udp" {
			continue
		}
		addr := r.Addr
		if addr != "system" {
			ap, err := netip.ParseAddrPort(addr)
			if ip, ipErr := netip.ParseAddr(addr); ipErr == nil {
				ap, err = netip.AddrPortFrom(ip, 53), nil
			}
			if err != nil || ap.Port() == 0 || ap.Addr().Zone() != "" || ap.Addr().IsUnspecified() || ap.Addr().IsMulticast() {
				continue
			}
			addr = ap.String()
		}
		out.Resolvers = append(out.Resolvers, profile.DNSResolver{Addr: addr, ASN: r.ASN[:min(len(r.ASN), 16)], Operator: shortText(r.Operator)})
	}
	return out
}
