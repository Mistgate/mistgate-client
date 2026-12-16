/* SPDX-License-Identifier: MIT
 *
 * Mistgate's macOS kill switch: the rules of the PF anchor (see README.md here). Pure text, no build tag, so it is
 * tested everywhere. Windows counterpart: blocker.go and lan.go.
 */

package firewall

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// PFConfig is what the anchor enforces. It mirrors EnableFirewall(luid, doNotRestrict, allowLAN, restrictToDNSServers).
type PFConfig struct {
	Tunnel        string // utunN; empty while the tunnel does not exist yet (hold before connect)
	GID           uint32 // the daemon's group: launchd GroupName makes it the egid, which PF's `group` matches
	DoNotRestrict bool   // DNS-only mode: only the DNS rules, everything else passes
	AllowLAN      bool
	DNS           []netip.Addr // the only resolvers DNS may reach, and only through the tunnel
}

var utunName = regexp.MustCompile(`^utun[0-9]+$`)

// The same ranges as lanPrefixes in lan.go (windows only).
var pfLANPrefixes = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff02::/16"),
}

// PFRules returns the anchor's rules. PF's `quick` makes the first match win, so the order is the policy.
func PFRules(c PFConfig) (string, error) {
	// group 0 is wheel: the exemption would let every root process out
	if c.GID == 0 {
		return "", errors.New("pf: the daemon group must not be 0 (wheel)")
	}
	if c.Tunnel != "" && !utunName.MatchString(c.Tunnel) {
		return "", fmt.Errorf("pf: bad tunnel interface name %q", c.Tunnel)
	}
	for _, a := range c.DNS {
		if !a.IsValid() || a.Zone() != "" {
			return "", fmt.Errorf("pf: bad DNS server address %q", a)
		}
	}

	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	line("pass quick on lo0 all no state")
	// The daemon dials the VPN servers, direct flows and resolvers itself. Its rules sit above the DNS block, so
	// its own direct DNS questions pass, as permitWireGuardService does on Windows.
	line("pass out quick proto tcp all group %d flags any keep state", c.GID)
	line("pass out quick proto udp all group %d keep state", c.GID)

	// DNS goes only to the nominated servers through the tunnel. These rules stay above the LAN ones, so a
	// router on the local network cannot get DNS. DNS-only mode with no servers has nothing to enforce.
	if !c.DoNotRestrict || len(c.DNS) > 0 {
		if c.Tunnel != "" {
			for _, a := range c.DNS {
				a = a.Unmap()
				family := "inet"
				if a.Is6() {
					family = "inet6"
				}
				line("pass out quick on %s %s proto tcp to %s port 53 flags any keep state", c.Tunnel, family, a)
				line("pass out quick on %s %s proto udp to %s port 53 keep state", c.Tunnel, family, a)
			}
		}
		line("block return out quick proto { tcp, udp } to any port 53")
	}
	if c.DoNotRestrict {
		return b.String(), nil
	}

	if c.Tunnel != "" {
		line("pass quick on %s all", c.Tunnel)
	}
	// so Wi-Fi switches and sleep/wake can get an address again
	line("pass quick proto udp from any port { 67, 68 } to any port { 67, 68 } no state")
	line("pass quick inet6 proto udp from any port { 546, 547 } to any port { 546, 547 } no state")
	line("pass quick inet6 proto icmp6 all icmp6-type { routersol, routeradv, neighbrsol, neighbradv, redirect } no state")
	if c.AllowLAN {
		for _, p := range pfLANPrefixes {
			family := "inet"
			if p.Addr().Is6() {
				family = "inet6"
			}
			// stateless: ICMP, TCP and UDP all pass, whether or not the flow began before the anchor loaded
			line("pass out quick %s to %s no state", family, p)
			line("pass in quick %s from %s no state", family, p)
		}
	}
	// `return` answers at once instead of leaving apps to time out; inbound is dropped silently
	line("block return out quick all")
	line("block drop in quick all")
	return b.String(), nil
}
