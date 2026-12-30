package diag

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
)

func TestProductMatching(t *testing.T) {
	for exe, want := range map[string]string{
		"winws.exe": "zapret", "GoodbyeDPI.EXE": "GoodbyeDPI", "ciadpi.exe": "ByeDPI", "byedpi.exe": "ByeDPI",
		"mihomo.exe": "Mihomo", "clash-win64.exe": "Clash", "chrome.exe": "", "svchost.exe": "",
	} {
		if got := processProduct(exe); got != want {
			t.Errorf("process %q = %q, want %q", exe, got, want)
		}
	}
	for description, want := range map[string]string{
		"WireGuard Tunnel":                  "WireGuard",
		"Wintun Userspace Tunnel":           "Wintun",
		"TAP-Windows Adapter V9":            "TAP-Windows",
		"sing-tun Tunnel":                   "sing-box",
		"AmneziaWG Tunnel":                  "AmneziaVPN",
		"Mullvad Tunnel":                    "VPN adapter",
		"Teredo Tunneling Pseudo-Interface": "",
		"Intel(R) Ethernet Connection":      "",
	} {
		if got := adapterProduct(description); got != want {
			t.Errorf("adapter %q = %q, want %q", description, got, want)
		}
	}
}

func TestNeighboursDedupeByProductAndCap(t *testing.T) {
	got := neighbours(
		[]string{"explorer.exe", "wireguard.exe", "winws.exe", "WINWS.EXE"},
		[]string{"WinDivert"},
		[]string{"WireGuard Tunnel", "Intel(R) Ethernet", "Wintun Userspace Tunnel"},
	)
	want := []Neighbour{{"process", "WireGuard", true}, {"process", "zapret", false}, {"driver", "WinDivert", false}, {"adapter", "Wintun", false}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	var many []string
	for i := 0; i < 30; i++ {
		many = append(many, "WireGuard Tunnel #"+strconv.Itoa(i))
	}
	if got := neighbours(nil, nil, many); len(got) != 1 {
		t.Errorf("one product listed %d times", len(got))
	}
	exes := []string{"winws.exe", "goodbyedpi.exe", "ciadpi.exe", "wireguard.exe", "openvpn.exe", "amneziavpn.exe", "outline.exe",
		"sing-box.exe", "xray.exe", "v2rayn.exe", "nekoray.exe", "nekobox.exe", "hiddify.exe"}
	if got := neighbours(exes, nil, nil); len(got) != maxNeighbours {
		t.Errorf("cap: %d entries", len(got))
	}
	empty, _ := json.Marshal(neighbours(nil, nil, nil))
	if string(empty) != "[]" {
		t.Errorf("empty list serialises as %s", empty)
	}
}

// Up is said of a VPN whose tunnel is up, not of a program that only runs.
func TestNeighbourIsUpWithItsTunnel(t *testing.T) {
	if got := neighbours(nil, nil, []string{"Example Company Tunnel"}); len(got) != 1 || got[0].Up {
		t.Errorf("an adapter that nobody can name: %+v", got)
	}
	for name, c := range map[string]struct {
		processes, adapters []string
		up                  string
	}{
		"only the window is open":          {[]string{"wireguard.exe"}, nil, ""},
		"its own adapter":                  {[]string{"openvpn.exe", "wireguard.exe"}, []string{"WireGuard Tunnel"}, "WireGuard"},
		"an adapter without the program":   {nil, []string{"WireGuard Tunnel"}, "WireGuard"},
		"a shared driver, one VPN runs":    {[]string{"happ.exe", "winws.exe"}, []string{"Wintun Userspace Tunnel"}, "Happ"},
		"a shared driver, two of them run": {[]string{"happ.exe", "hiddify.exe"}, []string{"Wintun Userspace Tunnel"}, "Wintun"},
		"no name, one VPN runs":            {[]string{"happ.exe"}, []string{"Example Company Tunnel"}, ""},
		"lives beside another VPN":         {nil, []string{"Tailscale Tunnel"}, ""},
		"a shared driver, nobody's":        {[]string{"winws.exe"}, []string{"Wintun Userspace Tunnel"}, ""},
		"an ordinary adapter":              {[]string{"happ.exe"}, []string{"Intel(R) Ethernet"}, ""},
	} {
		up := ""
		for _, n := range neighbours(c.processes, []string{"WinDivert"}, c.adapters) {
			if n.Up {
				up += n.Name
			}
		}
		if up != c.up {
			t.Errorf("%s: up %q, want %q", name, up, c.up)
		}
	}
}
