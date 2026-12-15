package engine

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"golang.org/x/net/dns/dnsmessage"
)

const (
	dnsTypeA     = 1
	dnsTypeAAAA  = 28
	dnsTypeHTTPS = 65
)

// dnsQuestion reads the name of the one question of a plain query for A, AAAA or HTTPS in class IN: lower case, no
// trailing dot, letters, digits and hyphens only. end is where the question section ends. Anything else is !ok and
// travels as it always did. The only allocation is the name; it never appears in an error or a log.
func dnsQuestion(msg []byte) (name string, end int, ok bool) {
	// QR and opcode zero; one question; no answer or authority records (an additional OPT record is fine)
	if len(msg) < 12+1+4 || msg[2]&0xF8 != 0 || msg[4] != 0 || msg[5] != 1 || msg[6]|msg[7]|msg[8]|msg[9] != 0 {
		return "", 0, false
	}
	var buf [253]byte
	n, i := 0, 12
	for {
		if i >= len(msg) {
			return "", 0, false
		}
		length := int(msg[i])
		i++
		if length == 0 {
			break
		}
		// 0x40 and above is a compression pointer or a reserved form: not in the first question of a query
		if length > 63 || i+length > len(msg) || n+length+1 > len(buf) || msg[i] == '-' || msg[i+length-1] == '-' {
			return "", 0, false
		}
		if n > 0 {
			buf[n] = '.'
			n++
		}
		for _, c := range msg[i : i+length] {
			switch {
			case c >= 'A' && c <= 'Z':
				c += 'a' - 'A'
			case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-':
			default:
				return "", 0, false
			}
			buf[n] = c
			n++
		}
		i += length
	}
	if n == 0 || i+4 > len(msg) {
		return "", 0, false
	}
	qtype, qclass := int(msg[i])<<8|int(msg[i+1]), int(msg[i+2])<<8|int(msg[i+3])
	if qclass != 1 || qtype != dnsTypeA && qtype != dnsTypeAAAA && qtype != dnsTypeHTTPS {
		return "", 0, false
	}
	return string(buf[:n]), i + 4, true
}

// noData turns a query into "the name exists, there is nothing of this type", in place: the id, the question and RD
// stay, QR and RA are set, there are no records.
func noData(msg []byte, end int) []byte {
	msg[2] = 0x80 | msg[2]&0x01
	msg[3] = 0x80
	clear(msg[6:12])
	return msg[:end]
}

// blockedAnswer answers a blocked name with the unspecified address (0.0.0.0 or ::) and other types with no data.
// Not NXDOMAIN: Windows then walks its suffix search list on every adapter and the app waits for seconds.
func blockedAnswer(msg []byte, end int) []byte {
	size := 0
	switch int(msg[end-4])<<8 | int(msg[end-3]) {
	case dnsTypeA:
		size = 4
	case dnsTypeAAAA:
		size = 16
	}
	answer := noData(msg, end)
	if size == 0 {
		return answer
	}
	answer[7] = 1 // one answer: a pointer to the question's name, its type and class, TTL 60 s, the zero address
	answer = append(answer, 0xC0, 12, msg[end-4], msg[end-3], 0, 1, 0, 0, 0, 60, 0, byte(size))
	return append(answer, make([]byte, size)...)
}

// regionResolver is where a question of the region goes directly: the panel's split entry for the region, else the
// table. The zero value says there is none, and the question goes through the VPN. ponytail: the first resolver only;
// when it is down the question falls back to the VPN, and a second one would save that detour.
func regionResolver(region string, split []profile.DNSSplit) netip.AddrPort {
	if region == "" {
		return netip.AddrPort{}
	}
	for _, entry := range split {
		if len(entry.Servers) != 0 && slices.Contains(entry.Geo, region) {
			return netip.AddrPortFrom(entry.Servers[0], 53)
		}
	}
	if table := geo.RegionResolvers(region); len(table) != 0 {
		return netip.AddrPortFrom(table[0], 53)
	}
	return netip.AddrPort{}
}

// nameResolver is where a direct question about a name goes: the first panel rule that names it (a suffix it ends in,
// or a list that has it: inList says so for a "geosite:<name>" id), else the region's resolver. The zero value says there
// is none, and the question goes through the VPN. The panel does not say whether a name goes direct, only where.
func nameResolver(name, region string, split []profile.DNSSplit, inList func(collection string) bool) netip.AddrPort {
	address, _ := nameResolverKind(name, region, split, inList)
	return address
}

func nameResolverKind(name, region string, split []profile.DNSSplit, inList func(collection string) bool) (netip.AddrPort, string) {
	for _, entry := range split {
		if len(entry.Servers) == 0 {
			continue
		}
		for _, suffix := range entry.Suffixes {
			if name == suffix || strings.HasSuffix(name, "."+suffix) {
				return netip.AddrPortFrom(entry.Servers[0], 53), "panel"
			}
		}
		for _, collection := range entry.Sites {
			if inList(collection) {
				return netip.AddrPortFrom(entry.Servers[0], 53), "panel"
			}
		}
	}
	if region != "" {
		for _, entry := range split {
			if len(entry.Servers) != 0 && slices.Contains(entry.Geo, region) {
				return netip.AddrPortFrom(entry.Servers[0], 53), "panel"
			}
		}
	}
	return regionResolver(region, nil), "region"
}

// panelSites are the geosite lists a split names, for the geo store to load.
func panelSites(split []profile.DNSSplit) []string {
	var out []string
	for _, entry := range split {
		out = append(out, entry.Sites...)
	}
	return out
}

var defaultTunnelDNS = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("1.0.0.1")}

// tunnelDNS is a copy of the first non-empty list, in the order of authority: the user's, the profile's own, the
// panel's, the default.
func tunnelDNS(lists ...[]netip.Addr) []netip.Addr {
	for _, list := range lists {
		if len(list) != 0 {
			return slices.Clone(list)
		}
	}
	return nil
}

// stubAnswer says whether an answer gives an address no public service has: unspecified, loopback, private, shared or
// reserved space. Resolvers that block a name answer with such addresses, so the answer is no answer.
func stubAnswer(message []byte) bool {
	var parser dnsmessage.Parser
	if _, err := parser.Start(message); err != nil || parser.SkipAllQuestions() != nil {
		return false
	}
	answers, err := parser.AllAnswers()
	if err != nil {
		return false
	}
	for _, answer := range answers {
		var address netip.Addr
		switch body := answer.Body.(type) {
		case *dnsmessage.AResource:
			address = netip.AddrFrom4(body.A)
		case *dnsmessage.AAAAResource:
			address = netip.AddrFrom16(body.AAAA).Unmap()
		default:
			continue
		}
		if stubAddr(address) {
			return true
		}
	}
	return false
}

var stubNets = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func stubAddr(a netip.Addr) bool {
	if a.IsUnspecified() || a.IsLoopback() || a.IsPrivate() || !a.IsGlobalUnicast() {
		return true
	}
	for _, p := range stubNets {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
