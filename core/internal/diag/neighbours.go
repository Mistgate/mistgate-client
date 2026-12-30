package diag

import "strings"

// Other software on this machine that fights with a VPN client for the same traffic: a packet-interception driver,
// another VPN's tunnel adapter that is up, a known DPI-bypass tool or VPN that is running.
type Neighbour struct {
	Kind string `json:"kind"` // process, driver or adapter
	Name string `json:"name"` // the product's name as a user knows it
	// Up: a VPN that may be in Mistgate's way now, for its tunnel adapter is up. Not a program that only runs, not an
	// adapter that nobody can name (a company's own, say), and not Tailscale, which lives beside another VPN.
	Up bool `json:"up,omitempty"`
}

const maxNeighbours = 10

// neighbourProcesses: executable name (lower case) to product.
var neighbourProcesses = map[string]string{
	"winws.exe": "zapret", "goodbyedpi.exe": "GoodbyeDPI", "ciadpi.exe": "ByeDPI", "byedpi.exe": "ByeDPI",
	"wireguard.exe": "WireGuard", "openvpn.exe": "OpenVPN", "amneziavpn.exe": "AmneziaVPN",
	// not amneziavpn-service.exe: AmneziaVPN keeps it running with the app closed; its tunnel shows as an adapter
	"outline.exe": "Outline", "sing-box.exe": "sing-box", "xray.exe": "Xray",
	"v2rayn.exe": "v2rayN", "nekoray.exe": "NekoRay", "nekobox.exe": "NekoBox", "hiddify.exe": "Hiddify",
	"clash-verge.exe": "Clash Verge", "happ.exe": "Happ", "mihomo.exe": "Mihomo",
}

// neighbourAdapters: a piece of the adapter description (lower case) to product, first match wins. "tunnel" is
// the catch-all for a VPN adapter whose product is not known.
var neighbourAdapters = []struct{ part, product string }{
	{"teredo", ""}, // Windows' own
	{"wireguard", "WireGuard"}, {"amnezia", "AmneziaVPN"}, {"openvpn", "OpenVPN"}, {"tap-windows", "TAP-Windows"},
	{"sing-tun", "sing-box"}, {"tailscale", "Tailscale"}, {"wiresock", "WireSock"}, {"wintun", "Wintun"}, {"tap-", "TAP-Windows"}, {"tunnel", "VPN adapter"},
}

// dpiTools are no VPN: they have no tunnel that could be up.
var dpiTools = map[string]bool{"zapret": true, "GoodbyeDPI": true, "ByeDPI": true}

// sharedDrivers: adapters of a driver that many VPNs use, which do not tell whose the tunnel is.
var sharedDrivers = map[string]bool{"Wintun": true, "TAP-Windows": true}

func processProduct(exe string) string {
	exe = strings.ToLower(exe)
	if product, ok := neighbourProcesses[exe]; ok {
		return product
	}
	if strings.HasPrefix(exe, "clash") { // clash.exe, clash-win64.exe, ...
		return "Clash"
	}
	return ""
}

func adapterProduct(description string) string {
	description = strings.ToLower(description)
	for _, a := range neighbourAdapters {
		if strings.Contains(description, a.part) {
			return a.product
		}
	}
	return ""
}

// neighbours turns what the machine has (executable names, products of running drivers, descriptions of tunnel
// adapters that are up and not ours) into the list: one entry per product, the first kind that found it, at most maxNeighbours.
func neighbours(processes, drivers, adapters []string) []Neighbour {
	found := []Neighbour{}
	add := func(kind, product string) {
		if product == "" || len(found) >= maxNeighbours {
			return
		}
		for _, n := range found {
			if n.Name == product {
				return
			}
		}
		found = append(found, Neighbour{Kind: kind, Name: product})
	}
	for _, exe := range processes {
		add("process", processProduct(exe))
	}
	for _, name := range drivers {
		add("driver", name)
	}
	// the VPNs that run, before the adapters are added
	vpns := []int{}
	for i, n := range found {
		if n.Kind == "process" && !dpiTools[n.Name] {
			vpns = append(vpns, i)
		}
	}
	for _, description := range adapters {
		product := adapterProduct(description)
		// an adapter nobody can name adds nothing once a product is known: it is most likely that product's own
		if product != "VPN adapter" || len(found) == 0 {
			add("adapter", product)
		}
		// Whose tunnel is up: the product the adapter names; for a shared driver the one VPN that runs, and with several of
		// them the driver's own entry says that it is one of these.
		switch {
		case product == "VPN adapter" || product == "Tailscale" || sharedDrivers[product] && len(vpns) == 0:
			continue
		case sharedDrivers[product] && len(vpns) == 1:
			found[vpns[0]].Up = true
			continue
		}
		for i := range found {
			if product != "" && found[i].Name == product {
				found[i].Up = true
			}
		}
	}
	return found
}
