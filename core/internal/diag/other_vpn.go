package diag

import (
	"net/netip"
	"strings"
)

type OtherVPN struct {
	Adapters     []string
	DefaultRoute bool
}

type vpnAdapter struct {
	id                uint64
	name, description string
	ifType            uint32
	up                bool
}
type vpnRoute struct {
	id     uint64
	prefix netip.Prefix
	metric uint64
}

func vpnKind(a vpnAdapter) string {
	if !a.up || strings.EqualFold(a.name, "Mistgate") {
		return ""
	}
	text := strings.ToLower(a.name + " " + a.description)
	for _, p := range [][2]string{{"amnezia", "amnezia"}, {"happ", "happ"}, {"mihomo", "mihomo"}, {"clash", "mihomo"}, {"meta", "mihomo"}, {"wireguard", "wireguard"}, {"tap-windows", "tap"}, {"tap-", "tap"}, {"wintun", "wintun"}, {"openvpn", "openvpn"}, {"outline", "outline"}, {"v2ray", "v2ray"}, {"sing-box", "singbox"}, {"sing-tun", "singbox"}, {"hiddify", "hiddify"}} {
		if strings.Contains(text, p[0]) {
			return p[1]
		}
	}
	if a.ifType == 53 || a.ifType == 131 {
		return "other"
	}
	return ""
}

func classifyOtherVPN(adapters []vpnAdapter, routes []vpnRoute) OtherVPN {
	var result OtherVPN
	foreign := map[uint64]bool{}
	for _, a := range adapters {
		if kind := vpnKind(a); kind != "" {
			result.Adapters = append(result.Adapters, kind)
			foreign[a.id] = true
		}
	}
	// Find the winning route for each default or split prefix, including ties.
	best := map[netip.Prefix]uint64{}
	for _, r := range routes {
		p := r.prefix.Masked()
		if !p.IsValid() || !(p.Bits() == 0 || (p.Addr().Is4() && p.Bits() == 1)) {
			continue
		}
		if m, ok := best[p]; !ok || r.metric < m {
			best[p] = r.metric
		}
	}
	split := map[netip.Prefix]bool{}
	for _, r := range routes {
		p := r.prefix.Masked()
		m, ok := best[p]
		if !ok || r.metric != m || !foreign[r.id] {
			continue
		}
		if p.Bits() == 0 {
			result.DefaultRoute = true
		} else {
			split[p] = true
		}
	}
	if split[netip.MustParsePrefix("0.0.0.0/1")] && split[netip.MustParsePrefix("128.0.0.0/1")] {
		result.DefaultRoute = true
	}
	return result
}
