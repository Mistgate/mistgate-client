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
	// The local proxy's, while the person has opened it to the home network; no others get in. They are here before the
	// proxy listens and until it does not: a stranger's ACK to a socket of the service that listens is answered otherwise.
	ProxyPorts []int
	DNS        []netip.Addr // the only resolvers DNS may reach, and only through the tunnel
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

// pfBlockOut closes the network. pfctl prints it back in the same words, and PFGuard.Closes looks for it.
const pfBlockOut = "block return out quick all"

// pfAhead says nothing about any real packet: 203.0.113.0/24 is for examples and belongs to nobody. It is there to be a rule.
const (
	pfNowhere = "203.0.113.1"
	pfAhead   = "pass out quick proto udp from any to " + pfNowhere + " no state\n"
)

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
	for _, port := range c.ProxyPorts {
		if port < 1 || port > 65535 {
			return "", fmt.Errorf("pf: bad proxy port %d", port)
		}
	}

	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	line("pass quick on lo0 all no state")
	// The daemon dials the VPN servers, direct flows and resolvers itself. Its rules sit above the DNS block, so
	// its own direct DNS questions pass, as permitWireGuardService does on Windows.
	//
	// Its TCP has no states, only UDP does. A state that PF makes in the middle of a connection lets nothing in until this
	// side sends, and may take the server's numbers for wrong ones and reset it.
	line("pass out quick proto tcp all group %d no state", c.GID)
	line("pass out quick proto udp all group %d keep state", c.GID)
	// What comes back is let in by the socket it is for. Never a bare SYN: nobody opens a connection to the service here.
	answers := func() {
		line("pass in quick proto tcp all group %d flags A/A no state", c.GID)
		line("pass in quick proto tcp all group %d flags R/SAR no state", c.GID) // a server that knows of no connection any more
		// large uploads stop without these. They are let in for every program: PF does not look at whose packet was too big,
		// the system does what it does without a firewall
		line("pass in quick inet proto icmp all icmp-type unreach code needfrag no state")
		line("pass in quick inet6 proto icmp6 all icmp6-type toobig no state")
	}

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
				// a state from the first packet on, or none: a question that was under way is cut
				line("pass out quick on %s %s proto tcp to %s port 53 flags S/SA keep state", c.Tunnel, family, a)
				line("pass out quick on %s %s proto udp to %s port 53 keep state", c.Tunnel, family, a)
			}
		}
		line("block return out quick proto { tcp, udp } to any port 53")
	}
	if c.DoNotRestrict {
		answers() // past what others' rules close
		return b.String(), nil
	}

	if c.Tunnel != "" {
		// stateless: connections that were open before the rules go on, and none has a state that would let it out elsewhere
		line("pass quick on %s all no state", c.Tunnel)
	}
	// so Wi-Fi switches and sleep/wake can get an address again: as on Windows, only what cannot reach a server of the internet
	line("pass out quick inet proto udp from any port 68 to 255.255.255.255 port 67 no state")
	line("pass in quick inet proto udp from any port 67 to any port 68 no state")
	line("pass out quick inet6 proto udp from fe80::/10 port 546 to { ff02::1:2, ff05::1:3 } port 547 no state")
	line("pass in quick inet6 proto udp from fe80::/10 port 547 to fe80::/10 port 546 no state")
	line("pass quick inet6 proto icmp6 all icmp6-type { routersol, routeradv, neighbrsol, neighbradv, redir } no state")
	if c.AllowLAN { // a machine that this Mac shares its network with asks for an address before it has one
		line("pass in quick inet proto udp from 0.0.0.0 port 68 to 255.255.255.255 port 67 no state")
	}
	ports := strings.Trim(strings.Join(strings.Fields(fmt.Sprint(c.ProxyPorts)), ", "), "[]")
	for _, p := range pfLANPrefixes {
		family := "inet"
		if p.Addr().Is6() {
			family = "inet6"
		}
		// As on Windows, the proxy a person has opened is reached with the rest of the local network closed. `group` is that
		// of the listening socket: another program on the port does not get in. The answers go out as all of the service's do.
		if len(c.ProxyPorts) > 0 && !p.Addr().IsMulticast() && p.Bits() < 32 {
			line("pass in quick %s proto tcp from %s to any port { %s } group %d no state", family, p, ports, c.GID)
		}
		if c.AllowLAN {
			// stateless: ICMP, TCP and UDP all pass, whether or not the flow began before the anchor loaded. PF drops packets
			// with IP options unless told otherwise, and those that join a multicast group have one
			line("pass out quick %s to %s no state allow-opts", family, p)
			line("pass in quick %s from %s no state allow-opts", family, p)
		}
	}
	// From elsewhere but the tunnel the proxy does not even say that it is there: an ACK to a listening socket is answered. The service has no
	// other socket that listens on more than loopback; one that comes needs its port here.
	if ports != "" {
		line("block drop in quick proto tcp to any port { %s }", ports)
	}
	answers()
	// `return` answers at once instead of leaving apps to time out; inbound is dropped silently
	line(pfBlockOut)
	line("block drop in quick all")
	return b.String(), nil
}
