package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/mistgate/mistgate-client/core/internal/aside"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

const fileName = "settings.json"

type Settings struct {
	KillSwitch  string `json:"kill_switch"`
	LAN         bool   `json:"lan"`
	Protocol    string `json:"protocol"`
	Game        bool   `json:"game"`
	RouteMode   string `json:"route_mode"`
	RouteRegion string `json:"route_region"`
	// Connect when the service starts, to the target of the last connect call.
	Autoconnect bool   `json:"autoconnect"`
	LastServer  string `json:"last_server"`
	LastSub     string `json:"last_sub"`
	// "next": a dead link moves to the next server of the subscription after two failed attempts.
	OnServerDown string `json:"on_server_down"`
	// Auto moves to another path by itself when the connection is poor; false: only when it has stopped working.
	AutoSwitch bool `json:"auto_switch"`
	// Bring the VPN back at service start if the user left it on (LastOn).
	Restore bool `json:"restore"`
	LastOn  bool `json:"last_on"`
	// The tunnel was up after the last connect and nobody disconnected: what a kill switch must not leave open after a
	// crash or a restart. LastOn alone would also be true after a connect that never succeeded.
	LastUp bool `json:"last_up"`
	// "auto" or one or two IP addresses joined with a comma, normalised.
	DNS string `json:"dns"`
	// 0 is automatic.
	MTU int `json:"mtu"`
	// The local SOCKS5/HTTP proxy through the tunnel; ProxyLAN (the home network may use it too) does nothing without Proxy.
	Proxy    bool `json:"proxy"`
	ProxyLAN bool `json:"proxy_lan"`
	// Programs on this machine need the proxy's login too, as the home network always does.
	ProxyLocalLogin bool `json:"proxy_local_login"`
	// Where it listens; the two differ.
	ProxySocksPort int `json:"proxy_socks_port"`
	ProxyHTTPPort  int `json:"proxy_http_port"`
	// Try the panel's marked whitelist path after every ordinary path in the failover round has failed.
	WhitelistAuto bool `json:"whitelist_auto"`
	// What connect does: "vpn" goes through a server, "bypass" needs none. BypassDirect: in "vpn" the direct flows of
	// smart and selected get the bypass too.
	Mode         string `json:"mode"`
	BypassDirect bool   `json:"bypass_direct"`
}

type Store struct {
	mu           sync.RWMutex
	path         string
	value        Settings
	changes      chan struct{}
	noKillSwitch bool
	off          bool // the person has disconnected, and nobody has connected since
	// What the file has and this version does not take: settings of a newer version, and values that it does not know. They
	// stay in the file until the setting is chosen anew, so that a return to that version finds them.
	kept    map[string]json.RawMessage
	damaged bool       // the file is still as it was: a copy of it is kept before it is written over
	loss    aside.Loss // what the person is still to be told of a damaged file
}

// Lost is "all" while the person has not been told that the settings file could not be read whole, else "". What stood
// before the damage is kept, the rest is the defaults.
func (s *Store) Lost() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loss.Word
}

// LossSeen notes that the person has been told. No setting changes, so Changes() is not signalled.
func (s *Store) LossSeen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loss.Seen()
}

var ErrBadParams = errors.New("bad settings parameters")
var ErrKillSwitchUnsupported = errors.New("kill switch is unavailable in this macOS build")

// The local proxy's ports until the person chooses others.
const (
	SocksPort = 1080
	HTTPPort  = 8080
)

func Defaults() Settings {
	return Settings{ProxySocksPort: SocksPort, ProxyHTTPPort: HTTPPort, KillSwitch: "while", LAN: true, Protocol: "auto", RouteMode: "all", RouteRegion: "auto", OnServerDown: "reconnect", AutoSwitch: true, DNS: "auto", Mode: "vpn", BypassDirect: true}
}

// KillSwitchNow is the kill switch that is in force: without a server there is no tunnel whose loss could leak, so
// "bypass" never holds the network.
func (s Settings) KillSwitchNow() string {
	if s.Mode == "bypass" {
		return "off"
	}
	return s.KillSwitch
}

// DNSAddrs is nil for "auto".
func (s Settings) DNSAddrs() []netip.Addr {
	var out []netip.Addr
	for _, part := range strings.Split(s.DNS, ",") {
		if address, err := netip.ParseAddr(part); err == nil {
			out = append(out, address)
		}
	}
	return out
}

func Open(dir string) (*Store, error) {
	return OpenForPlatform(dir, "")
}

// OpenForPlatform applies daemon capability policy without rewriting explicit saved settings: where there is no kill switch
// it is always "off" for everyone who asks, whatever the file says.
func OpenForPlatform(dir, platform string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, errors.New("cannot create settings directory")
	}
	defaults := Defaults()
	noKillSwitch := platform == "darwin"
	if noKillSwitch {
		defaults.KillSwitch = "off" // The unsigned utun backend intentionally has no PF integration.
	}
	s := &Store{path: filepath.Join(dir, fileName), value: defaults, changes: make(chan struct{}, 1), noKillSwitch: noKillSwitch}
	data, err := aside.Read(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.loss = aside.Note(s.path, nil, "")
		return s, nil
	}
	if err != nil {
		return nil, errors.New("cannot read settings")
	}
	patch, whole := readWhole(data)
	lost := ""
	if !whole {
		s.damaged, lost = true, "all"
		slog.Warn("the settings file is damaged: what can be read of it is kept", "settings", len(patch))
	}
	s.loss = aside.Note(s.path, data, lost)
	// One value that is not known here says nothing about the others. For the kill switch that means "while": it holds the
	// network while a VPN that was up is coming back, and does not close the internet of a person who never asked for that.
	s.kept = make(map[string]json.RawMessage)
	for key, raw := range patch {
		if !apply(&s.value, key, raw) {
			s.kept[key] = raw
			if knownKey(key) {
				slog.Warn("a saved setting is not known to this version, its default is used", "setting", key)
			}
		}
	}
	if s.value.ProxySocksPort == s.value.ProxyHTTPPort { // written by hand, or one of the two was lost with a damaged file
		s.value.ProxySocksPort, s.value.ProxyHTTPPort = SocksPort, HTTPPort
	}
	if s.noKillSwitch && s.value.KillSwitch != "off" {
		s.value.KillSwitch = "off" // a protection that is not there must not be shown; the file keeps the person's word for later
		s.kept["kill_switch"] = patch["kill_switch"]
	}
	if _, unknown := s.kept["mode"]; unknown {
		s.value.LastUp = false // it was up in that mode: the network is not held for a VPN in its place. Restore and Auto-connect still start it
	}
	if !profile.MistAvailable && s.value.Protocol == "mist" {
		s.value.Protocol = "auto"
		s.kept["protocol"] = patch["protocol"]
	}
	return s, nil
}

// readWhole reads the settings one after another, so that a file that is cut or spoilt gives those before the damage. The
// kill switch is written first.
func readWhole(data []byte) (map[string]json.RawMessage, bool) {
	patch := make(map[string]json.RawMessage)
	d := json.NewDecoder(bytes.NewReader(data))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return patch, false
	}
	for d.More() {
		name, err := d.Token()
		key, ok := name.(string)
		var raw json.RawMessage
		if err != nil || !ok || d.Decode(&raw) != nil {
			return patch, false
		}
		if last := raw[len(raw)-1]; last >= '0' && last <= '9' && d.InputOffset() == int64(len(data)) {
			return patch, false // the rest of the number may be missing
		}
		patch[key] = raw
	}
	if _, err := d.Token(); err != nil {
		return patch, false
	}
	_, err := d.Token()
	return patch, errors.Is(err, io.EOF)
}

func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.value
}

// SwitchedOff notes that the person has disconnected. It is called before the tunnel goes down: a service that dies on
// the way must find the VPN switched off when it is back.
func (s *Store) SwitchedOff() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.off = true
	_, _ = s.set(map[string]json.RawMessage{"last_on": json.RawMessage("false"), "last_up": json.RawMessage("false")})
}

// SetLastUp follows the session. The session's events come late: a "connected" from before the person's disconnect says
// nothing any more.
func (s *Store) SetLastUp(up bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.value.LastUp != up && !(up && s.off) {
		_, _ = s.set(map[string]json.RawMessage{"last_up": json.RawMessage(strconv.FormatBool(up))})
	}
}

func (s *Store) Set(patch map[string]json.RawMessage) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, err := s.set(patch)
	if _, connects := patch["last_on"]; connects && value.LastOn {
		s.off = false
	}
	return value, err
}

func (s *Store) set(patch map[string]json.RawMessage) (Settings, error) {
	value := s.value
	for key, raw := range patch {
		if !apply(&value, key, raw) || !profile.MistAvailable && value.Protocol == "mist" {
			return s.value, ErrBadParams
		}
	}
	if value.ProxySocksPort == value.ProxyHTTPPort {
		return s.value, ErrBadParams
	}
	if _, explicit := patch["kill_switch"]; explicit && s.noKillSwitch && value.KillSwitch != "off" {
		return s.value, ErrKillSwitchUnsupported
	}
	kept := maps.Clone(s.kept)
	for key := range patch {
		delete(kept, key)
	}
	if value == s.value && len(kept) == len(s.kept) {
		return s.value, nil
	}
	data, err := encode(value, kept)
	if err != nil {
		return s.value, errors.New("cannot encode settings")
	}
	if s.damaged {
		if err := aside.Keep(s.path); err != nil {
			slog.Warn("no copy of the damaged settings file", "error", err)
		}
	}
	if err := save(s.path, data); err != nil {
		return s.value, err
	}
	if s.damaged {
		s.loss.Rewritten()
	}
	s.value, s.kept, s.damaged = value, kept, false
	select {
	case s.changes <- struct{}{}:
	default:
	}
	return value, nil
}

// encode is the settings as the file has them: ours in their order, then what is kept of a newer version.
func encode(value Settings, kept map[string]json.RawMessage) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil || len(kept) == 0 {
		return data, err
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	first := file["kill_switch"]
	maps.Copy(file, kept)
	if raw, ok := kept["kill_switch"]; ok {
		first = raw
	}
	delete(file, "kill_switch")
	rest, err := json.Marshal(file)
	if err != nil {
		return nil, err
	}
	return slices.Concat([]byte(`{"kill_switch":`), first, []byte(","), rest[1:]), nil
}

func (s *Store) Changes() <-chan struct{} { return s.changes }

func apply(value *Settings, key string, raw json.RawMessage) bool {
	switch key {
	case "kill_switch":
		var v string
		if json.Unmarshal(raw, &v) != nil || v != "off" && v != "while" && v != "always" {
			return false
		}
		value.KillSwitch = v
	case "mode":
		var v string
		if json.Unmarshal(raw, &v) != nil || v != "vpn" && v != "bypass" {
			return false
		}
		value.Mode = v
	case "lan":
		var v bool
		if !strictBool(raw, &v) {
			return false
		}
		value.LAN = v
	case "protocol":
		var v string
		if json.Unmarshal(raw, &v) != nil || v != "auto" && v != "hysteria2" && v != "awg" && v != "vless" && v != "trusttunnel" && v != "mist" {
			return false
		}
		value.Protocol = v
	case "game":
		var v bool
		if !strictBool(raw, &v) {
			return false
		}
		value.Game = v
	case "route_mode":
		var v string
		if json.Unmarshal(raw, &v) != nil || v != "all" && v != "smart" && v != "selected" {
			return false
		}
		value.RouteMode = v
	case "route_region":
		var v string
		if json.Unmarshal(raw, &v) != nil || v != "auto" && v != "none" && !validCountry(v) {
			return false
		}
		value.RouteRegion = v
	case "autoconnect", "restore", "last_on", "last_up", "proxy", "proxy_lan", "proxy_local_login", "whitelist_auto", "auto_switch", "bypass_direct":
		var v bool
		if !strictBool(raw, &v) {
			return false
		}
		switch key {
		case "autoconnect":
			value.Autoconnect = v
		case "restore":
			value.Restore = v
		case "proxy":
			value.Proxy = v
		case "proxy_lan":
			value.ProxyLAN = v
		case "proxy_local_login":
			value.ProxyLocalLogin = v
		case "whitelist_auto":
			value.WhitelistAuto = v
		case "bypass_direct":
			value.BypassDirect = v
		case "auto_switch":
			value.AutoSwitch = v
		case "last_up":
			value.LastUp = v
		default:
			value.LastOn = v
		}
	case "on_server_down":
		var v string
		if json.Unmarshal(raw, &v) != nil || v != "reconnect" && v != "next" && v != "fastest" {
			return false
		}
		value.OnServerDown = v
	case "dns":
		var v string
		if json.Unmarshal(raw, &v) != nil {
			return false
		}
		normal, ok := normalizeDNS(v)
		if !ok {
			return false
		}
		value.DNS = normal
	case "mtu":
		var v int
		if json.Unmarshal(raw, &v) != nil || string(raw) == "null" || v != 0 && (v < 1280 || v > 1500) {
			return false
		}
		value.MTU = v
	case "proxy_socks_port", "proxy_http_port":
		var v int
		if json.Unmarshal(raw, &v) != nil || v < 1024 || v > 65535 {
			return false
		}
		if key == "proxy_socks_port" {
			value.ProxySocksPort = v
		} else {
			value.ProxyHTTPPort = v
		}
	case "last_server", "last_sub":
		var v string
		if json.Unmarshal(raw, &v) != nil || len(v) > 128 {
			return false
		}
		if key == "last_server" {
			value.LastServer = v
		} else {
			value.LastSub = v
		}
	default:
		return false
	}
	return true
}

func knownKey(key string) bool {
	switch key {
	case "kill_switch", "lan", "protocol", "game", "route_mode", "route_region", "autoconnect", "restore", "last_on", "last_up", "proxy", "proxy_lan", "proxy_local_login", "proxy_socks_port", "proxy_http_port", "whitelist_auto", "auto_switch", "on_server_down", "dns", "mtu", "last_server", "last_sub", "mode", "bypass_direct":
		return true
	default:
		return false
	}
}

func normalizeDNS(value string) (string, bool) {
	if value == "auto" {
		return value, true
	}
	parts := strings.Split(value, ",")
	if len(parts) > 2 {
		return "", false
	}
	for i, part := range parts {
		address, err := netip.ParseAddr(strings.TrimSpace(part))
		if err != nil || address.Zone() != "" || address.IsUnspecified() || address.IsLoopback() {
			return "", false
		}
		parts[i] = address.Unmap().String()
	}
	return strings.Join(parts, ","), true
}

func validCountry(value string) bool {
	return len(value) == 2 && value[0] >= 'a' && value[0] <= 'z' && value[1] >= 'a' && value[1] <= 'z'
}

func strictBool(raw json.RawMessage, value *bool) bool {
	text := strings.TrimSpace(string(raw))
	if text != "true" && text != "false" {
		return false
	}
	return json.Unmarshal(raw, value) == nil
}

func save(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return errors.New("cannot write settings")
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err = temp.Write(data); err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return errors.New("cannot write settings")
	}
	if err := aside.Replace(tempPath, path); err != nil {
		return errors.New("cannot replace settings")
	}
	return nil
}
