package profile

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
)

const maxDNSTunnelSettings = 4 * 1024

// DNSTunnel is the settings of a panel's "dnstunnel" path (experimental, no engine yet). Key is opaque: it is never
// parsed, checked, logged or put into an error.
type DNSTunnel struct {
	V        int
	Domain   string
	Key      string
	KbpsHint int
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
	}
	if json.Unmarshal(settings, &input) != nil {
		return nil, errors.New("invalid DNS tunnel settings")
	}
	switch {
	case input.V != 1:
		return nil, errors.New("unsupported DNS tunnel version")
	case !validDNSName(input.Domain):
		return nil, errors.New("invalid DNS tunnel domain")
	case input.Key == "" || len(input.Key) > 1024:
		return nil, errors.New("invalid DNS tunnel key")
	}
	return &DNSTunnel{V: 1, Domain: input.Domain, Key: input.Key, KbpsHint: max(input.KbpsHint, 0)}, nil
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
