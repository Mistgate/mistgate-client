package engine

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/profile"
	"golang.org/x/net/dns/dnsmessage"
)

func dnsQuery(t *testing.T, id uint16, name string, qtype dnsmessage.Type, class dnsmessage.Class) []byte {
	t.Helper()
	n, err := dnsmessage.NewName(name + ".")
	if err != nil {
		t.Fatal(err)
	}
	builder := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, RecursionDesired: true})
	if err := builder.StartQuestions(); err != nil {
		t.Fatal(err)
	}
	if err := builder.Question(dnsmessage.Question{Name: n, Type: qtype, Class: class}); err != nil {
		t.Fatal(err)
	}
	message, err := builder.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return message
}

// rawQuery is a query with a hand-made question section.
func rawQuery(counts [4]byte, question ...byte) []byte {
	msg := []byte{0x12, 0x34, 0x01, 0x00, 0, counts[0], 0, counts[1], 0, counts[2], 0, counts[3]}
	return append(msg, question...)
}

func TestDNSQuestion(t *testing.T) {
	label := func(s string) []byte { return append([]byte{byte(len(s))}, s...) }
	join := func(parts ...[]byte) []byte {
		var out []byte
		for _, part := range parts {
			out = append(out, part...)
		}
		return out
	}
	tail := []byte{0, 0, 1, 0, 1} // root, A, IN
	good := func(name string, qtype dnsmessage.Type) []byte {
		return dnsQuery(t, 7, name, qtype, dnsmessage.ClassINET)
	}

	two := good("a.example", dnsmessage.TypeA)
	two[5] = 2
	two = append(two, 1, 'b', 0, 0, 1, 0, 1)
	withOPT := good("opt.example", dnsmessage.TypeAAAA)
	withOPT[11] = 1
	withOPT = append(withOPT, 0, 0, 41, 16, 0, 0, 0, 0, 0, 0, 0)
	response := good("a.example", dnsmessage.TypeA)
	response[2] |= 0x80
	opcode := good("a.example", dnsmessage.TypeA)
	opcode[2] |= 0x08
	answered := good("a.example", dnsmessage.TypeA)
	answered[7] = 1
	truncated := good("a.example", dnsmessage.TypeA)

	tests := []struct {
		name string
		msg  []byte
		want string // empty: not a question this code takes
	}{
		{"A mixed case", good("WwW.Example.COM", dnsmessage.TypeA), "www.example.com"},
		{"AAAA", good("v6.example.org", dnsmessage.TypeAAAA), "v6.example.org"},
		{"HTTPS", good("svc.example.org", dnsmessage.TypeHTTPS), "svc.example.org"},
		{"punycode and digits", good("xn--80ak6aa92e.xn--p1ai", dnsmessage.TypeA), "xn--80ak6aa92e.xn--p1ai"},
		{"additional OPT record", withOPT, "opt.example"},
		{"MX", good("a.example", dnsmessage.TypeMX), ""},
		{"TXT", good("a.example", dnsmessage.TypeTXT), ""},
		{"PTR", good("1.0.0.127.in-addr.arpa", dnsmessage.TypePTR), ""},
		{"class CH", dnsQuery(t, 7, "a.example", dnsmessage.TypeA, dnsmessage.ClassCHAOS), ""},
		{"two questions", two, ""},
		{"no questions", rawQuery([4]byte{0, 0, 0, 0}), ""},
		{"a response", response, ""},
		{"opcode STATUS", opcode, ""},
		{"an answer record", answered, ""},
		{"compression pointer", rawQuery([4]byte{1, 0, 0, 0}, 0xC0, 0x0C, 0, 1, 0, 1), ""},
		{"pointer after a label", rawQuery([4]byte{1, 0, 0, 0}, join(label("a"), []byte{0xC0, 0x0C}, []byte{0, 1, 0, 1})...), ""},
		{"label of 64", rawQuery([4]byte{1, 0, 0, 0}, join(label(string(make([]byte, 64))), tail)...), ""},
		{"underscore", rawQuery([4]byte{1, 0, 0, 0}, join(label("_dmarc"), label("example"), tail)...), ""},
		{"hyphen edge", rawQuery([4]byte{1, 0, 0, 0}, join(label("-a"), label("example"), tail)...), ""},
		{"non-ASCII", rawQuery([4]byte{1, 0, 0, 0}, join(label("\xd0\xbf"), label("example"), tail)...), ""},
		{"root only", rawQuery([4]byte{1, 0, 0, 0}, tail...), ""},
		{"name over 253", rawQuery([4]byte{1, 0, 0, 0}, join(label(string(repeat('a', 63))), label(string(repeat('b', 63))), label(string(repeat('c', 63))), label(string(repeat('d', 63))), tail)...), ""},
		{"cut inside the name", truncated[:16], ""},
		{"cut before the class", truncated[:len(truncated)-1], ""},
		{"empty", nil, ""},
		{"one byte", []byte{1}, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name, end, ok := dnsQuestion(test.msg)
			if test.want == "" {
				if ok || name != "" {
					t.Fatalf("dnsQuestion = %q, %d, %t; want none", name, end, ok)
				}
				return
			}
			if !ok || name != test.want {
				t.Fatalf("dnsQuestion = %q, %d, %t; want %q", name, end, ok, test.want)
			}
			if end > len(test.msg) || end < 12+1+4 {
				t.Fatalf("end = %d of %d", end, len(test.msg))
			}
		})
	}

	// The hot path: one allocation, the name.
	query := good("www.example.com", dnsmessage.TypeA)
	if allocs := testing.AllocsPerRun(100, func() { _, _, _ = dnsQuestion(query) }); allocs > 1 {
		t.Fatalf("dnsQuestion allocates %v times; want at most 1", allocs)
	}
}

func repeat(c byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = c
	}
	return out
}

func TestBlockedAnswer(t *testing.T) {
	for _, c := range []struct {
		qtype dnsmessage.Type
		size  int
	}{{dnsmessage.TypeA, 4}, {dnsmessage.TypeAAAA, 16}, {dnsmessage.TypeHTTPS, 0}} {
		query := dnsQuery(t, 0xBEEF, "ads.example.com", c.qtype, dnsmessage.ClassINET)
		// an EDNS record after the question must not survive into the answer
		query[11] = 1
		query = append(query, 0, 0, 41, 16, 0, 0, 0, 0, 0, 0, 0)
		_, end, ok := dnsQuestion(query)
		if !ok {
			t.Fatal("query not read")
		}
		answer := blockedAnswer(query, end)
		if want := end + min(c.size, 1)*12 + c.size; len(answer) != want || answer[10]|answer[11] != 0 {
			t.Fatalf("%v: answer is %d bytes, want %d, and no additional records", c.qtype, len(answer), want)
		}
		var parser dnsmessage.Parser
		header, err := parser.Start(answer)
		if err != nil {
			t.Fatal(err)
		}
		if header.ID != 0xBEEF || !header.Response || header.RCode != dnsmessage.RCodeSuccess || !header.RecursionAvailable || !header.RecursionDesired {
			t.Fatalf("header = %+v", header)
		}
		q, err := parser.Question()
		if err != nil || q.Name.String() != "ads.example.com." || q.Type != c.qtype {
			t.Fatalf("question = %+v, %v", q, err)
		}
		if err := parser.SkipAllQuestions(); err != nil {
			t.Fatal(err)
		}
		answers, err := parser.AllAnswers()
		if err != nil || len(answers) != min(c.size, 1) {
			t.Fatalf("%v: answers = %+v, %v", c.qtype, answers, err)
		}
		for _, answer := range answers {
			switch body := answer.Body.(type) {
			case *dnsmessage.AResource:
				if body.A != [4]byte{} {
					t.Fatalf("A = %v", body.A)
				}
			case *dnsmessage.AAAAResource:
				if body.AAAA != [16]byte{} {
					t.Fatalf("AAAA = %v", body.AAAA)
				}
			default:
				t.Fatalf("answer = %+v", answer)
			}
		}
	}
}

func TestRegionResolver(t *testing.T) {
	panel := []profile.DNSSplit{
		{Geo: []string{"tr"}, Servers: nil},
		{Geo: []string{"cn", "ir"}, Servers: []netip.Addr{netip.MustParseAddr("9.9.9.9"), netip.MustParseAddr("9.9.9.10")}},
	}
	router := netip.MustParseAddr("192.168.1.1")
	tests := []struct {
		region string
		split  []profile.DNSSplit
		own    netip.Addr
		want   string // empty: none
	}{
		{"ru", nil, router, "192.168.1.1:53"},
		{"by", nil, router, "192.168.1.1:53"},
		{"cn", nil, router, "192.168.1.1:53"},
		{"ru", nil, netip.Addr{}, ""}, // the network has none that can be asked
		{"ir", nil, router, ""},
		{"tr", nil, router, ""},
		{"kz", nil, router, ""},
		{"", nil, router, ""},
		{"ru", panel, router, "192.168.1.1:53"},
		{"cn", panel, router, "9.9.9.9:53"}, // the panel's entry wins over the network's own
		{"ir", panel, router, "9.9.9.9:53"}, // and gives a region that asks nobody
		{"tr", panel, router, ""},           // an entry with no resolver gives nothing
		{"", panel, router, ""},
	}
	for _, test := range tests {
		got := nameResolver("any.example", test.region, test.split, func(string) bool { return false }, func() netip.Addr { return test.own })
		if test.want == "" && got.IsValid() || test.want != "" && got.AddrPort != netip.MustParseAddrPort(test.want) || got.own != (test.want == "192.168.1.1:53") {
			t.Errorf("nameResolver(%q, own %v) = %v; want %q", test.region, test.own, got, test.want)
		}
	}
}

func TestNameResolver(t *testing.T) {
	ip := func(text string) []netip.Addr { return []netip.Addr{netip.MustParseAddr(text)} }
	split := []profile.DNSSplit{
		{Suffixes: []string{"nores.example"}}, // no resolver: skipped
		{Suffixes: []string{"first.example"}, Sites: []string{"geosite:media"}, Servers: ip("9.9.9.1")},
		{Suffixes: []string{"first.example", "second.example"}, Sites: []string{"geosite:news"}, Servers: ip("9.9.9.2")},
		{Geo: []string{"cn"}, Servers: ip("9.9.9.3")},
	}
	lists := map[string][]string{"geosite:media": {"tube.example"}, "geosite:news": {"tube.example", "daily.example"}}
	tests := []struct {
		name, region string
		want         string // empty: none
	}{
		{"first.example", "", "9.9.9.1:53"},     // the suffix itself
		{"a.b.first.example", "", "9.9.9.1:53"}, // a subdomain; the first rule wins over the second
		{"second.example", "", "9.9.9.2:53"},
		{"notfirst.example", "", ""},       // a longer label is not the suffix
		{"first.example.com", "", ""},      // the suffix must end the name
		{"nores.example", "", ""},          // a rule with no resolver gives nothing
		{"tube.example", "", "9.9.9.1:53"}, // in a list; the first rule that has it wins
		{"daily.example", "", "9.9.9.2:53"},
		{"other.example", "", ""},
		{"other.example", "cn", "9.9.9.3:53"},     // the region is the fallback
		{"other.example", "ru", "192.168.1.1:53"}, // and so is the network
		{"first.example", "cn", "9.9.9.1:53"},     // a name rule beats the region
	}
	for _, test := range tests {
		inList := func(collection string) bool { return slices.Contains(lists[collection], test.name) }
		got := nameResolver(test.name, test.region, split, inList, func() netip.Addr { return netip.MustParseAddr("192.168.1.1") })
		if test.want == "" && got.IsValid() || test.want != "" && got.AddrPort != netip.MustParseAddrPort(test.want) || got.own != (test.want == "192.168.1.1:53") {
			t.Errorf("nameResolver(%q, %q) = %v; want %q", test.name, test.region, got, test.want)
		}
	}
	if got := panelSites(split); !slices.Equal(got, []string{"geosite:media", "geosite:news"}) {
		t.Errorf("panelSites = %v", got)
	}
}

func TestTunnelDNSOrder(t *testing.T) {
	list := func(s ...string) []netip.Addr {
		var out []netip.Addr
		for _, a := range s {
			out = append(out, netip.MustParseAddr(a))
		}
		return out
	}
	user, own, panel := list("9.9.9.9"), list("10.0.0.1"), list("8.8.8.8", "8.8.4.4")
	tests := []struct {
		name  string
		lists [][]netip.Addr
		want  []netip.Addr
	}{
		{"user over all", [][]netip.Addr{user, own, panel, defaultTunnelDNS}, user},
		{"profile's own over the panel (AmneziaWG)", [][]netip.Addr{nil, own, panel, defaultTunnelDNS}, own},
		{"panel over the default", [][]netip.Addr{nil, nil, panel, defaultTunnelDNS}, panel},
		{"Hysteria2: user over the panel", [][]netip.Addr{user, panel, defaultTunnelDNS}, user},
		{"Hysteria2: panel over the default", [][]netip.Addr{nil, panel, defaultTunnelDNS}, panel},
		{"the default", [][]netip.Addr{nil, nil, defaultTunnelDNS}, defaultTunnelDNS},
		{"nothing", [][]netip.Addr{nil, nil}, nil},
	}
	for _, test := range tests {
		got := tunnelDNS(test.lists...)
		if len(got) != len(test.want) {
			t.Errorf("%s: got %v; want %v", test.name, got, test.want)
			continue
		}
		for i := range got {
			if got[i] != test.want[i] {
				t.Errorf("%s: got %v; want %v", test.name, got, test.want)
			}
		}
	}
	// the caller may keep or change the result
	got := tunnelDNS(nil, nil, defaultTunnelDNS)
	got[0] = netip.MustParseAddr("2.2.2.2")
	if defaultTunnelDNS[0].String() != "1.1.1.1" {
		t.Fatal("tunnelDNS returned the default list itself")
	}
}
