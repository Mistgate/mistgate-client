package profile

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// Mist is one device credential with multiple paths to the same exit.
type Mist struct {
	Paths      []MistPath
	Credential string `json:"-"`
	ServerName string
}

type MistPath struct {
	URL, Host string
	Port      uint16
}

func ParseMistPath(settings json.RawMessage) (*Mist, error) {
	var input struct {
		URLs       []string `json:"urls"`
		Credential string   `json:"credential"`
		ServerName string   `json:"server_name"`
	}
	if len(settings) > 8192 || json.Unmarshal(settings, &input) != nil || len(input.URLs) == 0 || len(input.URLs) > 8 {
		return nil, errors.New("invalid Mist settings")
	}
	if _, err := hex.DecodeString(input.Credential); err != nil || len(input.Credential) != 64 || strings.ToLower(input.Credential) != input.Credential {
		return nil, errors.New("invalid Mist credential")
	}
	if input.ServerName != "" && !mistDNSName(input.ServerName) {
		return nil, errors.New("invalid Mist server name")
	}
	out := &Mist{Credential: input.Credential, ServerName: input.ServerName}
	seen := map[string]bool{}
	for _, raw := range input.URLs {
		u, err := url.Parse(raw)
		if err != nil || len(raw) > 512 || (net.ParseIP(u.Hostname()) == nil && !mistDNSName(u.Hostname())) {
			return nil, errors.New("invalid Mist endpoint")
		}
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		authority := net.JoinHostPort(u.Hostname(), strconv.FormatUint(port, 10))
		key := strings.ToLower(authority)
		// Exact form excludes user info, queries, alternate paths and fragments.
		if err != nil || port == 0 || raw != "https://"+authority+"/mist/v1" || seen[key] {
			return nil, errors.New("invalid or duplicate Mist endpoint")
		}
		seen[key] = true
		out.Paths = append(out.Paths, MistPath{URL: raw, Host: u.Hostname(), Port: uint16(port)})
	}
	return out, nil
}

func mistDNSName(host string) bool {
	if !validName(host) || net.ParseIP(host) != nil || strings.Contains(host, "_") {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
	}
	return true
}
