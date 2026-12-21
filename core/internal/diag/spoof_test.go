package diag

import (
	"slices"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

// response builds what a resolver sends back: the flags, the rcode, one A answer when ok, and an OPT record with an NSID.
func spoofResponse(t *testing.T, id uint16, rcode dnsmessage.RCode, aa bool, nsid string, answer bool) []byte {
	t.Helper()
	name := dnsmessage.MustNewName("www.youtube.com.")
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, Response: true, Authoritative: aa, RecursionDesired: true, RCode: rcode})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(b.StartQuestions())
	must(b.Question(dnsmessage.Question{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}))
	must(b.StartAnswers())
	if answer {
		must(b.AResource(dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.AResource{A: [4]byte{142, 250, 1, 1}}))
	}
	must(b.StartAdditionals())
	must(b.OPTResource(dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("."), Class: 1232},
		dnsmessage.OPTResource{Options: []dnsmessage.Option{{Code: 3, Data: []byte(nsid)}}}))
	out, err := b.Finish()
	must(err)
	return out
}

func TestSpoofSigns(t *testing.T) {
	cases := []struct {
		name    string
		message []byte
		want    []string
	}{
		{"forged NXDOMAIN", spoofResponse(t, 7, dnsmessage.RCodeNameError, true, "msk.ix.ru", false), []string{"nxdomain_vs_doh", "aa", "nsid_ix_ru"}},
		{"honest NXDOMAIN", spoofResponse(t, 7, dnsmessage.RCodeNameError, false, "gpdns-ams", false), nil},
		{"positive answer", spoofResponse(t, 7, dnsmessage.RCodeSuccess, true, "msk.ix.ru", true), nil},
	}
	for _, c := range cases {
		signs, err := parseDNSSigns(c.message, 7)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := spoofCodes([]dnsSigns{signs}); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if _, err := parseDNSSigns(spoofResponse(t, 7, dnsmessage.RCodeNameError, true, "", false), 8); err == nil {
		t.Error("a response with another id must be refused")
	}
}

func TestSpoofQueryAsksForNSID(t *testing.T) {
	query, id, err := buildDNSQuery("youtube.com", true)
	if err != nil {
		t.Fatal(err)
	}
	var parser dnsmessage.Parser
	header, err := parser.Start(query)
	if err != nil || header.ID != id {
		t.Fatalf("header %v err %v", header, err)
	}
	_ = parser.SkipAllQuestions()
	_ = parser.SkipAllAnswers()
	_ = parser.SkipAllAuthorities()
	extra, err := parser.AllAdditionals()
	if err != nil || len(extra) != 1 {
		t.Fatalf("additionals %v err %v", extra, err)
	}
	opt, ok := extra[0].Body.(*dnsmessage.OPTResource)
	if !ok || len(opt.Options) != 1 || opt.Options[0].Code != 3 || len(opt.Options[0].Data) != 0 {
		t.Fatalf("OPT %+v", extra[0].Body)
	}
}
