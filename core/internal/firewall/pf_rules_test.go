package firewall

import (
	"net/netip"
	"strings"
	"testing"
)

func addrs(s ...string) []netip.Addr {
	var out []netip.Addr
	for _, a := range s {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

func TestPFRulesHoldWithTunnel(t *testing.T) {
	got, err := PFRules(PFConfig{Tunnel: "utun5", GID: 4999, AllowLAN: true, DNS: addrs("10.0.0.1", "fd00::1")})
	if err != nil {
		t.Fatal(err)
	}
	const want = `pass quick on lo0 all no state
pass out quick proto tcp all group 4999 no state
pass out quick proto udp all group 4999 keep state
pass out quick on utun5 inet proto tcp to 10.0.0.1 port 53 no state
pass in quick on utun5 inet proto tcp from 10.0.0.1 port 53 flags A/A no state
pass out quick on utun5 inet proto udp to 10.0.0.1 port 53 keep state
pass out quick on utun5 inet6 proto tcp to fd00::1 port 53 no state
pass in quick on utun5 inet6 proto tcp from fd00::1 port 53 flags A/A no state
pass out quick on utun5 inet6 proto udp to fd00::1 port 53 keep state
block return out quick proto { tcp, udp } to any port 53
pass quick on utun5 all no state
pass out quick inet proto udp from any port 68 to 255.255.255.255 port 67 no state
pass in quick inet proto udp from any port 67 to any port 68 no state
pass out quick inet6 proto udp from fe80::/10 port 546 to { ff02::1:2, ff05::1:3 } port 547 no state
pass in quick inet6 proto udp from fe80::/10 port 547 to fe80::/10 port 546 no state
pass quick inet6 proto icmp6 all icmp6-type { routersol, routeradv, neighbrsol, neighbradv, redir } no state
pass in quick inet proto udp from 0.0.0.0 port 68 to 255.255.255.255 port 67 no state
pass out quick inet to 10.0.0.0/8 no state allow-opts
pass in quick inet from 10.0.0.0/8 no state allow-opts
pass out quick inet to 172.16.0.0/12 no state allow-opts
pass in quick inet from 172.16.0.0/12 no state allow-opts
pass out quick inet to 192.168.0.0/16 no state allow-opts
pass in quick inet from 192.168.0.0/16 no state allow-opts
pass out quick inet to 169.254.0.0/16 no state allow-opts
pass in quick inet from 169.254.0.0/16 no state allow-opts
pass out quick inet to 224.0.0.0/4 no state allow-opts
pass in quick inet from 224.0.0.0/4 no state allow-opts
pass out quick inet to 255.255.255.255/32 no state allow-opts
pass in quick inet from 255.255.255.255/32 no state allow-opts
pass out quick inet6 to fc00::/7 no state allow-opts
pass in quick inet6 from fc00::/7 no state allow-opts
pass out quick inet6 to fe80::/10 no state allow-opts
pass in quick inet6 from fe80::/10 no state allow-opts
pass out quick inet6 to ff02::/16 no state allow-opts
pass in quick inet6 from ff02::/16 no state allow-opts
pass in quick proto tcp all group 4999 flags A/A no state
pass in quick proto tcp all group 4999 flags R/SAR no state
pass in quick inet proto icmp all icmp-type unreach code needfrag no state
pass in quick inet6 proto icmp6 all icmp6-type toobig no state
block return out quick all
block drop in quick all
`
	if got != want {
		t.Errorf("rules differ:\n%s", got)
	}
}

func TestPFRulesHoldBeforeTunnel(t *testing.T) {
	got, err := PFRules(PFConfig{GID: 4999, DNS: addrs("10.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	const want = `pass quick on lo0 all no state
pass out quick proto tcp all group 4999 no state
pass out quick proto udp all group 4999 keep state
block return out quick proto { tcp, udp } to any port 53
pass out quick inet proto udp from any port 68 to 255.255.255.255 port 67 no state
pass in quick inet proto udp from any port 67 to any port 68 no state
pass out quick inet6 proto udp from fe80::/10 port 546 to { ff02::1:2, ff05::1:3 } port 547 no state
pass in quick inet6 proto udp from fe80::/10 port 547 to fe80::/10 port 546 no state
pass quick inet6 proto icmp6 all icmp6-type { routersol, routeradv, neighbrsol, neighbradv, redir } no state
pass in quick proto tcp all group 4999 flags A/A no state
pass in quick proto tcp all group 4999 flags R/SAR no state
pass in quick inet proto icmp all icmp-type unreach code needfrag no state
pass in quick inet6 proto icmp6 all icmp6-type toobig no state
block return out quick all
block drop in quick all
`
	if got != want {
		t.Errorf("rules differ:\n%s", got)
	}
}

func TestPFRulesDNSOnly(t *testing.T) {
	got, err := PFRules(PFConfig{Tunnel: "utun5", GID: 4999, DoNotRestrict: true, AllowLAN: true, DNS: addrs("10.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	const want = `pass quick on lo0 all no state
pass out quick proto tcp all group 4999 no state
pass out quick proto udp all group 4999 keep state
pass out quick on utun5 inet proto tcp to 10.0.0.1 port 53 no state
pass in quick on utun5 inet proto tcp from 10.0.0.1 port 53 flags A/A no state
pass out quick on utun5 inet proto udp to 10.0.0.1 port 53 keep state
block return out quick proto { tcp, udp } to any port 53
pass in quick proto tcp all group 4999 flags A/A no state
pass in quick proto tcp all group 4999 flags R/SAR no state
pass in quick inet proto icmp all icmp-type unreach code needfrag no state
pass in quick inet6 proto icmp6 all icmp6-type toobig no state
`
	if got != want {
		t.Errorf("rules differ:\n%s", got)
	}
	// nothing to enforce without resolvers: like Windows, no DNS rules at all
	got, err = PFRules(PFConfig{GID: 4999, DoNotRestrict: true})
	if err != nil || strings.Contains(got, "block") {
		t.Errorf("DNS-only without servers must not block: %q, %v", got, err)
	}
}

// The proxy that a person opened, and nothing else, is let in from the home network.
func TestPFRulesProxy(t *testing.T) {
	base := PFConfig{Tunnel: "utun5", GID: 4999, DNS: addrs("10.0.0.1")}
	without, err := PFRules(base)
	if err != nil {
		t.Fatal(err)
	}
	base.ProxyPorts = []int{1080, 8118}
	got, err := PFRules(base)
	if err != nil {
		t.Fatal(err)
	}
	const proxy = `pass in quick inet proto tcp from 10.0.0.0/8 to any port { 1080, 8118 } group 4999 no state
pass in quick inet proto tcp from 172.16.0.0/12 to any port { 1080, 8118 } group 4999 no state
pass in quick inet proto tcp from 192.168.0.0/16 to any port { 1080, 8118 } group 4999 no state
pass in quick inet proto tcp from 169.254.0.0/16 to any port { 1080, 8118 } group 4999 no state
pass in quick inet6 proto tcp from fc00::/7 to any port { 1080, 8118 } group 4999 no state
pass in quick inet6 proto tcp from fe80::/10 to any port { 1080, 8118 } group 4999 no state
block drop in quick proto tcp to any port { 1080, 8118 }
`
	const answers = "pass in quick proto tcp all group 4999 flags A/A no state"
	if want := strings.Replace(without, answers, proxy+answers, 1); got != want {
		t.Errorf("rules differ:\n%s", got)
	}
	base.DoNotRestrict = true // nothing is closed on the way in
	if got, err := PFRules(base); err != nil || strings.Contains(got, "1080") {
		t.Errorf("DNS-only: %v\n%s", err, got)
	}
}

func TestPFRulesDNSAboveLANAndTunnel(t *testing.T) {
	got, err := PFRules(PFConfig{Tunnel: "utun5", GID: 4999, AllowLAN: true, DNS: addrs("10.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	block := strings.Index(got, "block return out quick proto { tcp, udp } to any port 53")
	tunnel := strings.Index(got, "pass quick on utun5 all")
	lan := strings.Index(got, "to 192.168.0.0/16")
	if block < 0 || block > tunnel || tunnel > lan {
		t.Errorf("order wrong: dns block %d, tunnel %d, lan %d", block, tunnel, lan)
	}
}

func TestPFRulesValidation(t *testing.T) {
	for name, c := range map[string]PFConfig{
		"gid 0":       {GID: 0},
		"bad tunnel":  {GID: 1, Tunnel: "en0"},
		"tunnel junk": {GID: 1, Tunnel: "utun5; pass all"},
		"tunnel bare": {GID: 1, Tunnel: "utun"},
		"port 0":      {GID: 1, ProxyPorts: []int{0}},
		"port big":    {GID: 1, ProxyPorts: []int{1080, 65536}},
		"zero dns":    {GID: 1, DNS: []netip.Addr{{}}},
		"zoned dns":   {GID: 1, DNS: addrs("fe80::1%en0")},
	} {
		if _, err := PFRules(c); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
