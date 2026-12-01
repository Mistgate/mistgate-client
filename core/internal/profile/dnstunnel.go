package profile

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
)

const maxDNSTunnelSettings = 4 * 1024

// DNSTunnelVersion is the format version of the path settings this client reads (the panel's FormatVersion); a path
// says its own in "v".
const DNSTunnelVersion = 1

// DNSTunnel is the settings of a panel's "dnstunnel" path (experimental, no engine yet). Key is opaque: it is never
// parsed, checked, logged or put into an error. ServerKey is the node's static public key (not a secret), as sent.
type DNSTunnel struct {
	V         int
	Domain    string
	Key       string
	ServerKey string
	KbpsHint  int
}

// ParseDNSTunnelPath reads the settings object of a dnstunnel path. Unknown fields and "udp" are ignored.
func ParseDNSTunnelPath(settings json.RawMessage) (*DNSTunnel, error) {
	if len(settings) == 0 || len(settings) > maxDNSTunnelSettings {
		return nil, errors.New("invalid DNS tunnel settings")
	}
	var input struct {
		V        int    `json:"v"`
		Domain   string `json:"domain"`
		Key      string `json:"key"`
		KbpsHint int    `json:"kbps_hint"`
		// The node's key, in the path's own settings (the panel's render_mistgate).
		ServerKey string `json:"server_public_key"`
	}
	if json.Unmarshal(settings, &input) != nil {
		return nil, errors.New("invalid DNS tunnel settings")
	}
	switch {
	case input.V != DNSTunnelVersion:
		return nil, errors.New("unsupported DNS tunnel version")
	case !validDNSName(input.Domain):
		return nil, errors.New("invalid DNS tunnel domain")
	case input.Key == "" || len(input.Key) > 1024:
		return nil, errors.New("invalid DNS tunnel key")
	case !validX25519Public(input.ServerKey):
		return nil, errors.New("invalid DNS tunnel server key")
	}
	return &DNSTunnel{V: input.V, Domain: input.Domain, Key: input.Key, ServerKey: input.ServerKey, KbpsHint: max(input.KbpsHint, 0)}, nil
}

// validX25519Public: 32 bytes as 43 characters of unpadded base64url or as 64 of hex. The library refuses the weak points.
func validX25519Public(key string) bool {
	switch len(key) {
	case 43:
		raw, err := base64.RawURLEncoding.Strict().DecodeString(key)
		return err == nil && len(raw) == 32
	case 64:
		_, err := hex.DecodeString(key)
		return err == nil
	}
	return false
}

// validDNSName is a name of at least two labels of letters, digits and inner hyphens.
func validDNSName(name string) bool {
	if len(name) == 0 || len(name) > 253 || strings.Count(name, ".") == 0 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range []byte(label) {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// DNSResolver is one entry of the panel's dns_tunnel resolver list: "system" (the physical interface's DNS) or an
// address as IP:port.
type DNSResolver struct {
	Addr     string   `json:"addr"`
	ASN      []uint32 `json:"asn,omitempty"`
	Operator string   `json:"operator,omitempty"`
}

// DNSTunnelResolvers is the panel's dns_tunnel block as kept. TTL is the panel's word on freshness (seconds); an
// expired list is still used, since under an allowlist the panel cannot be reached for a new one.
type DNSTunnelResolvers struct {
	TTL       int64         `json:"ttl,omitempty"`
	ClientASN uint32        `json:"client_asn,omitempty"`
	Resolvers []DNSResolver `json:"resolvers,omitempty"`
}

// Endpoints is the list as addresses for the engine: "system" is replaced by `system` (the physical interface's IPv4
// DNS servers, port 53), duplicates go, the entries whose ASN holds ClientASN come first, the rest keep their order.
func (d *DNSTunnelResolvers) Endpoints(system []netip.Addr) []netip.AddrPort {
	if d == nil {
		return nil
	}
	var near, rest []netip.AddrPort
	for _, r := range d.Resolvers {
		var found []netip.AddrPort
		if r.Addr == "system" {
			for _, a := range system {
				if a = a.Unmap(); a.Is4() {
					found = append(found, netip.AddrPortFrom(a, 53))
				}
			}
		} else if ap, err := netip.ParseAddrPort(r.Addr); err == nil {
			found = append(found, ap)
		}
		if d.ClientASN != 0 && slices.Contains(r.ASN, d.ClientASN) {
			near = append(near, found...)
		} else {
			rest = append(rest, found...)
		}
	}
	out := make([]netip.AddrPort, 0, len(near)+len(rest))
	for _, ap := range append(near, rest...) {
		if !slices.Contains(out, ap) {
			out = append(out, ap)
		}
	}
	return out
}
