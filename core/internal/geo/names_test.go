package geo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// nameStore is a store with one collection per side cached on disk (so nothing is fetched).
func nameStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "geo", "site-adlist.list"), []byte("+.tracker.example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.SetRules(Rules{
		Direct: Selection{Sites: []string{"direct.example", "both.example"}},
		VPN:    Selection{Sites: []string{"vpn.example"}},
		Block:  Selection{Sites: []string{"ads.example", "both.example"}, Collections: []string{"geosite:adlist"}},
	}); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestDecideNameTable(t *testing.T) {
	rules := nameStore(t).ActiveSiteRules()
	tests := []struct {
		mode, region, name string
		route, by          string
	}{
		{"all", "ru", "ads.example", NameVPN, "mode"}, // block does nothing without a forwarder
		{"all", "ru", "yandex.ru", NameVPN, "mode"},
		{"smart", "ru", "ads.example", NameBlock, "rules"},
		{"smart", "ru", "x.ads.example", NameBlock, "rules"},
		{"smart", "", "ads.example", NameBlock, "rules"},
		{"smart", "ru", "tracker.example", NameBlock, "rules"}, // from a collection
		{"smart", "ru", "both.example", NameBlock, "rules"},    // block wins over direct
		{"smart", "ru", "direct.example", NameDirect, "rules"},
		{"smart", "ru", "a.direct.example", NameDirect, "rules"},
		{"smart", "ru", "yandex.ru", NameDirect, "region"},
		{"smart", "ru", "a.b.su", NameDirect, "region"},
		{"smart", "ru", "xn--80ak6aa92e.xn--p1ai", NameDirect, "region"},
		{"smart", "ru", "пример.рф", NameDirect, "region"},
		{"smart", "ru", "example.com", NameVPN, "default"},
		{"smart", "ru", "notru", NameVPN, "default"},
		{"smart", "ru", "ru.example.com", NameVPN, "default"}, // only the last label counts
		{"smart", "ru", "vpn.example", NameVPN, "default"},    // smart reads no VPN rules
		{"smart", "", "yandex.ru", NameVPN, "default"},        // no region
		{"smart", "kz", "mail.ru", NameVPN, "default"},        // a region the table does not know
		{"smart", "by", "tut.by", NameDirect, "region"},
		{"smart", "by", "yandex.ru", NameVPN, "default"},
		{"smart", "cn", "baidu.cn", NameDirect, "region"},
		{"smart", "cn", "x.xn--fiqs8s", NameDirect, "region"},
		{"smart", "cn", "yandex.ru", NameVPN, "default"},
		{"smart", "ir", "x.ir", NameDirect, "region"},
		{"selected", "", "example.com", NameDirect, "default"},
		{"selected", "", "vpn.example", NameVPN, "rules"},
		{"selected", "", "sub.vpn.example", NameVPN, "rules"},
		{"selected", "", "ads.example", NameBlock, "rules"},
		{"selected", "", "direct.example", NameDirect, "default"}, // selected reads no direct rules
		{"selected", "ru", "yandex.ru", NameDirect, "default"},
	}
	for _, test := range tests {
		route, by := DecideName(test.name, test.mode, test.region, rules, false)
		if route != test.route || by != test.by {
			t.Errorf("DecideName(%q, %s, %q) = %s, %s; want %s, %s", test.name, test.mode, test.region, route, by, test.route, test.by)
		}
	}
	if route, by := DecideName("anything.example", "smart", "ru", nil, false); route != NameVPN || by != "default" {
		t.Errorf("no rules at all: %s, %s", route, by)
	}
	if route, by := DecideName("anything.ru", "smart", "ru", nil, false); route != NameDirect || by != "region" {
		t.Errorf("region without rules: %s, %s", route, by)
	}
}

func TestByNameDoesNotAllocateForRegionAndEmptySets(t *testing.T) {
	rules := nameStore(t).ActiveSiteRules()
	if allocs := testing.AllocsPerRun(100, func() { _, _ = DecideName("www.example.com", "smart", "ru", rules, false) }); allocs != 0 {
		t.Fatalf("DecideName allocates %v times for a lower-case name", allocs)
	}
}

func TestCheckNameSaysWhyAndWhere(t *testing.T) {
	store := nameStore(t)
	tests := []struct {
		mode, region, name string
		resolver           bool
		want               Check
	}{
		{"all", "ru", "ads.example", true, Check{"vpn", "mode", "", "vpn", "never"}},
		{"smart", "ru", "sub.ads.example", true, Check{"block", "site", "ads.example", "vpn", "never"}},
		{"smart", "ru", "a.tracker.example", true, Check{"block", "collection", "geosite:adlist", "vpn", "never"}},
		{"smart", "ru", "both.example", false, Check{"block", "site", "both.example", "vpn", "never"}},
		{"smart", "ru", "direct.example", true, Check{"direct", "site", "direct.example", "direct", "never"}},
		{"smart", "ru", "direct.example", false, Check{"direct", "site", "direct.example", "vpn", "never"}},
		{"smart", "ru", "yandex.ru", true, Check{"direct", "region", "", "direct", "never"}},
		{"smart", "ru", "yandex.ru", false, Check{"direct", "region", "", "vpn", "never"}},
		{"smart", "ru", "example.com", true, Check{"vpn", "default", "", "vpn", "never"}},
		{"selected", "", "vpn.example", true, Check{"vpn", "site", "vpn.example", "vpn", "never"}},
		{"selected", "ru", "example.com", true, Check{"direct", "default", "", "direct", "never"}},
		{"selected", "", "example.com", false, Check{"direct", "default", "", "vpn", "never"}},
	}
	for _, test := range tests {
		if got := store.CheckName(test.mode, test.region, test.name, test.resolver, false); got != test.want {
			t.Errorf("CheckName(%s, %q, %q, %t) = %+v; want %+v", test.mode, test.region, test.name, test.resolver, got, test.want)
		}
	}
	// a collection on the direct side is named too
	dir := t.TempDir()
	other, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "geo", "site-local.list"), []byte("+.local.example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := other.SetRules(Rules{Direct: Selection{Collections: []string{"geosite:local"}}}); err != nil {
		t.Fatal(err)
	}
	if got := other.CheckName("smart", "", "a.local.example", false, false); got != (Check{"direct", "collection", "geosite:local", "vpn", "never"}) {
		t.Errorf("direct collection: %+v", got)
	}
}

func TestPanelSitesAreLoadedFromTheCacheAndLetGo(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"site-media.list": "+.tube.example\n", "site-news.list": "daily.example\n"} {
		if err := os.WriteFile(filepath.Join(dir, "geo", name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// only geosite lists with a good name count; the rest is dropped without a word
	store.SetPanelSites([]string{"geosite:media", "geosite:media", "list:https://lists.example/x", "geosite:Bad Name", "geosite:news"}, false, false)
	rules := store.ActiveSiteRules()
	if !rules.InPanelSite("geosite:media", "a.tube.example") || rules.InPanelSite("geosite:news", "a.tube.example") || rules.InPanelSite("geosite:other", "a.tube.example") {
		t.Error("a name is not matched by its own list alone")
	}
	if !rules.InPanelSite("geosite:news", "daily.example") || rules.InPanelSite("geosite:news", "daily.example.org") {
		t.Error("geosite:news does not match as a suffix list")
	}
	if len(rules.Panel) != 2 || rules.Direct.Match("tube.example") || len(store.Lists().Lists) != 0 {
		t.Error("panel lists reached the user's rules or the window's lists")
	}
	// a list the rules name too stays when the panel lets it go
	if _, _, err := store.SetRules(Rules{Direct: Selection{Collections: []string{"geosite:news"}}}); err != nil {
		t.Fatal(err)
	}
	store.SetPanelSites(nil, false, false)
	rules = store.ActiveSiteRules()
	if rules.InPanelSite("geosite:media", "tube.example") || !rules.Direct.Match("daily.example") {
		t.Error("lists not let go as they should")
	}
	if _, ok := store.siteSet("geosite:media"); ok {
		t.Error("an unnamed list stayed in memory")
	}
	var none *SiteRules
	if none.InPanelSite("geosite:media", "tube.example") {
		t.Error("nil rules matched")
	}
}

func TestPanelAdListBlocksInEveryModeAndIsLetGo(t *testing.T) {
	store := nameStore(t)
	if err := os.WriteFile(filepath.Join(store.dir, "site-category-ads-all.list"), []byte("+.adnet.example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := store.CheckName("all", "", "x.adnet.example", false, false); got.Route != NameVPN {
		t.Fatalf("blocked before the preset asked for it: %+v", got)
	}
	store.SetPanelSites(nil, true, false)
	rules := store.ActiveSiteRules()
	tests := []struct {
		mode, name string
		route, by  string
	}{
		{"all", "adnet.example", NameBlock, "rules"},
		{"all", "x.adnet.example", NameBlock, "rules"},
		{"smart", "x.adnet.example", NameBlock, "rules"},
		{"selected", "x.adnet.example", NameBlock, "rules"},
		{"all", "example.com", NameVPN, "mode"},
		{"all", "ads.example", NameVPN, "mode"}, // the user's own block still needs a forwarder
		{"smart", "ads.example", NameBlock, "rules"},
	}
	for _, test := range tests {
		if route, by := DecideName(test.name, test.mode, "", rules, false); route != test.route || by != test.by {
			t.Errorf("DecideName(%q, %s) = %s, %s; want %s, %s", test.name, test.mode, route, by, test.route, test.by)
		}
	}
	if rules.ByName("all", "adnet.example") != RuleBlock || rules.ByName("all", "direct.example") != NoRule || !rules.HasBlock {
		t.Error("ByName or HasBlock ignore the ad list")
	}
	if got, want := store.CheckName("all", "", "a.adnet.example", true, false), (Check{"block", "collection", "geosite:category-ads-all", "vpn", "never"}); got != want {
		t.Errorf("CheckName = %+v; want %+v", got, want)
	}
	if got := store.CheckName("smart", "", "a.tracker.example", false, false); got.Rule != "geosite:adlist" {
		t.Errorf("the user's own list is no longer named: %+v", got)
	}

	// the preset stops asking: the list goes, and the names with it
	store.SetPanelSites(nil, false, false)
	rules = store.ActiveSiteRules()
	if rules.Ads != nil || rules.ByName("all", "adnet.example") != NoRule || store.CheckName("all", "", "adnet.example", false, false).Route != NameVPN {
		t.Error("the ad list stayed after the preset dropped it")
	}
	if _, ok := store.siteSet("geosite:category-ads-all"); ok {
		t.Error("the ad list stayed in memory")
	}
	var none *SiteRules
	if none.ByName("all", "adnet.example") != NoRule {
		t.Error("nil rules blocked")
	}
}

// The panel's block of the messenger Max: its own two names with what is under them, in every mode and before the person's own rules.
func TestPanelBlocksMaxInEveryModeBeforeEveryRule(t *testing.T) {
	store := nameStore(t)
	mine := Selection{Sites: []string{"max.ru", "oneme.ru", "plain.example"}}
	if _, _, err := store.SetRules(Rules{Direct: mine, VPN: mine}); err != nil {
		t.Fatal(err)
	}
	if store.ActiveSiteRules().HasBlock || store.CheckName("smart", "ru", "max.ru", true, false).Route != NameDirect {
		t.Fatal("blocked before the preset asked for it")
	}
	store.SetPanelSites(nil, false, true)
	if !store.ActiveSiteRules().HasBlock {
		t.Error("the names of the flows are not read")
	}
	for _, mode := range []string{"all", "smart", "selected"} {
		for name, rule := range map[string]string{"max.ru": "max.ru", "web.max.ru": "max.ru", "API.OneMe.ru.": "oneme.ru"} {
			if got, want := store.CheckName(mode, "ru", name, true, true), (Check{NameBlock, "site", rule, NameVPN, "never"}); got != want {
				t.Errorf("%s in %s = %+v; want %+v", name, mode, got, want)
			}
		}
		for _, name := range []string{"notmax.ru", "max.ru.example", "ru", "vk.com", "mail.ru", "ok.ru", "sferum.ru", "plain.example"} {
			if got := store.CheckName(mode, "ru", name, true, true); got.Route == NameBlock {
				t.Errorf("%s in %s = %+v", name, mode, got)
			}
		}
	}
	store.SetPanelSites(nil, false, false)
	if store.ActiveSiteRules().HasBlock || store.CheckName("all", "ru", "max.ru", true, false).Route != NameVPN {
		t.Error("still blocked after the preset dropped it")
	}
	if _, _, err := store.SetRules(Rules{Block: Selection{Sites: []string{"api.max.ru"}}}); err != nil {
		t.Fatal(err)
	}
	if got := store.CheckName("smart", "ru", "api.max.ru", true, false); got.Rule != "api.max.ru" {
		t.Errorf("the person's own block is shown as the panel's: %+v", got)
	}
}

func TestBlockRulesAreStoredValidatedAndReported(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "geo", "site-adlist.list"), []byte("tracker.example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rules, changed, err := store.SetRules(Rules{
		Direct: emptySelection(), VPN: emptySelection(),
		Block: Selection{Sites: []string{"https://Ads.Example/x", "ads.example"}, Collections: []string{"geosite:adlist"}},
	})
	if err != nil || !changed || len(rules.Block.Sites) != 1 || rules.Block.Sites[0] != "ads.example" || len(rules.Block.Collections) != 1 {
		t.Fatalf("SetRules = %+v, %t, %v", rules, changed, err)
	}
	for _, bad := range []Selection{{Sites: []string{"a b"}}, {Collections: []string{"geosite:Bad"}}, {Sites: make([]string, 501)}, {Collections: make([]string, 201)}} {
		if _, _, err := store.SetRules(Rules{Block: bad}); err != ErrBadRules {
			t.Errorf("block %+v: err = %v; want ErrBadRules", bad, err)
		}
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.GetRules().Block; len(got.Sites) != 1 || got.Sites[0] != "ads.example" || len(got.Collections) != 1 {
		t.Fatalf("reopened block = %+v", got)
	}
	if !reopened.ActiveSiteRules().HasBlock || reopened.ActiveSiteRules().ByName("smart", "x.tracker.example") != RuleBlock {
		t.Fatal("reopened store does not block")
	}

	smart, all := reopened.Routes("smart", "", ""), reopened.Routes("all", "", "")
	if !smart.BlockActive || all.BlockActive || !reopened.Routes("selected", "", "").BlockActive {
		t.Fatalf("block_active: smart %t, all %t", smart.BlockActive, all.BlockActive)
	}
	if len(smart.Rules.Block.Sites) != 1 || len(smart.Collections) != 1 || smart.Collections[0].ID != "geosite:adlist" || !smart.Collections[0].Available {
		t.Fatalf("routes: block %+v, collections %+v", smart.Rules.Block, smart.Collections)
	}
}

func TestRoutesFileWithoutBlockStillLoads(t *testing.T) {
	dir := t.TempDir()
	old := `{"direct":{"collections":[],"sites":["a.example"]},"vpn":{"collections":[],"sites":[]}}`
	if err := os.WriteFile(filepath.Join(dir, "routes.json"), []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rules := store.GetRules()
	if len(rules.Direct.Sites) != 1 || rules.Block.Sites == nil || rules.Block.Collections == nil || len(rules.Block.Sites) != 0 {
		t.Fatalf("rules = %+v", rules)
	}
}

func TestNormalizeSiteDomain(t *testing.T) {
	for value, want := range map[string]string{
		"example.com": "example.com", "Example.COM": "example.com", "example.com.": "example.com", "a.": "a", "a.b.": "a.b",
		"a-b.com": "a-b.com", "пример.рф": "xn--e1afmkfd.xn--p1ai", "ПРИМЕР.РФ.": "xn--e1afmkfd.xn--p1ai", "XN--E1AFMKFD.xn--p1ai": "xn--e1afmkfd.xn--p1ai",
		"a‍b.рф": "", "aא.example": "", "-пример.рф": "", "xn--p1ai": "xn--p1ai", "1.2.3.4": "1.2.3.4",
		strings.Repeat("a", 63) + ".com": strings.Repeat("a", 63) + ".com", strings.Repeat("a.", 126) + "a": strings.Repeat("a.", 126) + "a",
		// refused: empty labels, a hyphen at an edge, a character a host name cannot hold, a label or a name too long
		"example.com..": "", ".": "", "..": "", ".a": "", "a..b": "", "-a.com": "", "a-.com": "", "a_b.com": "", "exa mple.com": "",
		"a/b": "", "a:80": "", "a@b": "", "": "", strings.Repeat("a", 64) + ".com": "", strings.Repeat("a.", 127) + "a": "",
	} {
		got, ok := normalizeSiteDomain(value)
		if got != want || ok != (want != "") {
			t.Errorf("normalizeSiteDomain(%q) = %q, %t; want %q", value, got, ok, want)
		}
	}
}

func TestBypassRules(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// a file written before the bypass selection existed
	if got := store.GetRules().Bypass; got.Sites == nil || len(got.Sites)+len(got.Collections)+len(got.Apps) != 0 {
		t.Fatalf("no file: %#v", got)
	}
	for _, bad := range []Rules{
		{Bypass: Selection{Apps: []string{`c:\a\a.exe`}}},
		{Bypass: Selection{Collections: []string{"service:"}}},
		{Bypass: Selection{Collections: []string{"service:Video"}}},
		{Bypass: Selection{Collections: []string{"service:a b"}}},
	} {
		if _, _, err := store.SetRules(bad); err != ErrBadRules {
			t.Errorf("SetRules(%+v) = %v", bad, err)
		}
	}
	rules := Rules{
		Direct: Selection{Sites: []string{"plain.example", "both.example"}},
		VPN:    Selection{Sites: []string{"vpn.example"}},
		Block:  Selection{Sites: []string{"ads.example"}},
		Bypass: Selection{Sites: []string{"slow.example", "both.example", "vpn.example", "ads.example"}, Collections: []string{"service:video", "service:gone"}},
	}
	if _, changed, err := store.SetRules(rules); err != nil || !changed {
		t.Fatal(changed, err)
	}
	// no catalogue yet: a service has no names
	if got := store.ActiveSiteRules().ByName("selected", "video.example"); got != NoRule {
		t.Fatalf("no catalogue: %v", got)
	}
	store.SetServices(func(id string) []string {
		if id == "video" {
			return []string{"video.example", "Bad Name", "cdn.video.example"}
		}
		return nil
	})
	active := store.ActiveSiteRules()
	if !active.HasBypass {
		t.Fatal("HasBypass is false")
	}
	for _, test := range []struct {
		mode, name string
		want       RuleVerdict
	}{
		{"all", "slow.example", NoRule},
		{"smart", "slow.example", RuleBypass},
		{"selected", "a.slow.example", RuleBypass},
		{"selected", "a.video.example", RuleBypass}, // a service of the catalogue
		{"smart", "both.example", RuleDirect},       // an exception wins
		{"selected", "vpn.example", RuleVPN},
		{"smart", "ads.example", RuleBlock},
		{"selected", "other.example", NoRule},
	} {
		if got := active.ByName(test.mode, test.name); got != test.want {
			t.Errorf("ByName(%s, %s) = %v; want %v", test.mode, test.name, got, test.want)
		}
	}
	// today's callers read a bypass name as one without a rule
	if route, by := DecideName("slow.example", "smart", "", active, false); route != NameVPN || by != byDefault {
		t.Errorf("DecideName = %s, %s", route, by)
	}
	// with the bypass in force, smart sends a bypass name direct, and routes.check names the rule
	if route, by := DecideName("slow.example", "smart", "", active, true); route != NameDirect || by != byRules {
		t.Errorf("DecideName with the bypass = %s, %s", route, by)
	}
	if route, _ := DecideName("vpn.example", "smart", "", active, true); route != NameVPN {
		t.Errorf("a VPN site with the bypass = %s", route)
	}
	for name, want := range map[string]Check{
		"a.slow.example":  {"direct", "site", "slow.example", "vpn", "always"},
		"a.video.example": {"direct", "collection", "service:video", "vpn", "always"},
		"both.example":    {"direct", "site", "both.example", "vpn", "never"},
	} {
		if got := store.CheckName("smart", "", name, false, true); got != want {
			t.Errorf("CheckName(smart, %s) = %+v; want %+v", name, got, want)
		}
	}
	for _, test := range []struct {
		mode, name string
		bypass     bool
		want       string
	}{
		{"selected", "slow.example", true, "always"},
		{"selected", "video.example", true, "always"},
		{"selected", "other.example", true, "auto"},
		{"selected", "other.example", false, "never"},
		{"selected", "vpn.example", true, "never"},  // through the VPN
		{"smart", "both.example", true, "never"},    // direct, but an exception
		{"selected", "both.example", true, "never"}, // an exception in every mode
		{"smart", "ads.example", true, "never"},
		{"all", "slow.example", true, "never"},
	} {
		if got := store.CheckName(test.mode, "", test.name, false, test.bypass).Bypass; got != test.want {
			t.Errorf("CheckName(%s, %s, %t).Bypass = %s; want %s", test.mode, test.name, test.bypass, got, test.want)
		}
	}
	// the mode with no server: everything direct but the block list, rules as in smart
	for name, want := range map[string]Check{
		"a.slow.example":  {"direct", "site", "slow.example", "direct", "always"},
		"a.video.example": {"direct", "collection", "service:video", "direct", "always"},
		"both.example":    {"direct", "site", "both.example", "direct", "never"},
		"other.example":   {"direct", "mode", "", "direct", "auto"},
		"ads.example":     {"block", "site", "ads.example", "vpn", "never"},
	} {
		if got := store.CheckBypassName(name); got != want {
			t.Errorf("CheckBypassName(%s) = %+v; want %+v", name, got, want)
		}
	}
	routes := store.Routes("selected", "none", "")
	var seen int
	for _, c := range routes.Collections {
		if c.ID == "service:video" && c.Available && c.Entries == 2 || c.ID == "service:gone" && !c.Available {
			seen++
		}
	}
	if seen != 2 {
		t.Errorf("collections: %+v", routes.Collections)
	}
	again, err := Open(dir) // a restart
	if err != nil || !sameRules(again.GetRules(), store.GetRules()) {
		t.Fatalf("after a restart: %+v, %v", again.GetRules(), err)
	}
}

// IDN entries are stored as punycode and match the ASCII names flows carry.
func TestIDNSitesMatchPunycode(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rules, _, err := store.SetRules(Rules{Direct: Selection{Sites: []string{"пример.рф", "https://Пример.РФ/x", "xn--e1afmkfd.xn--p1ai"}}})
	if err != nil || !slices.Equal(rules.Direct.Sites, []string{"xn--e1afmkfd.xn--p1ai"}) {
		t.Fatalf("SetRules = %v, %v", rules.Direct.Sites, err)
	}
	for _, name := range []string{"xn--e1afmkfd.xn--p1ai", "www.xn--e1afmkfd.xn--p1ai", "www.пример.рф"} {
		if got := store.ActiveSiteRules().ByName("smart", name); got != RuleDirect {
			t.Errorf("ByName(%q) = %v", name, got)
		}
	}
	// stored as punycode, answered in UTF-8: the rules, the rule of a check and a suggestion alike
	if check := store.CheckName("smart", "none", "www.xn--e1afmkfd.xn--p1ai", true, false); check.By != "site" || check.Rule != "пример.рф" {
		t.Errorf("CheckName = %+v", check)
	}
	failing, _ := normalizeSiteDomain("www.испытание.example") // a flow carries the punycode
	now := time.Now()
	store.Failures().OK(ViaDirect, "other.example", now)
	for i := range 3 {
		store.Failures().Fail(ViaDirect, failing, now.Add(time.Duration(i)*time.Second))
	}
	routes := store.Routes("smart", "none", "")
	if !slices.Equal(routes.Rules.Direct.Sites, []string{"пример.рф"}) {
		t.Errorf("Routes sites = %v", routes.Rules.Direct.Sites)
	}
	if len(routes.Suggest.VPN) != 1 || routes.Suggest.VPN[0].Site != "испытание.example" {
		t.Errorf("Routes suggest = %+v", routes.Suggest)
	}
	if got := DisplaySite("xn--zz.example"); got != "xn--zz.example" { // IDNA cannot read it back: as stored
		t.Errorf("DisplaySite = %q", got)
	}
}

// A routes.json of an older version keeps its UTF-8 entries: they load as punycode, and one IDNA refuses (a mixed Latin and Hebrew label) costs only itself.
func TestRoutesFileWithUnicodeSitesLoads(t *testing.T) {
	dir := t.TempDir()
	old := `{"direct":{"collections":[],"sites":["Пример.РФ","a.example"]},"vpn":{"collections":[],"sites":[]},"bypass":{"collections":[],"sites":["aא.example","sub.пример.рф"]}}`
	if err := os.WriteFile(filepath.Join(dir, "routes.json"), []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rules := store.GetRules()
	if !slices.Equal(rules.Direct.Sites, []string{"xn--e1afmkfd.xn--p1ai", "a.example"}) || !slices.Equal(rules.Bypass.Sites, []string{"sub.xn--e1afmkfd.xn--p1ai"}) {
		t.Fatalf("rules = %+v", rules)
	}
	if got := store.ActiveSiteRules().ByName("smart", "www.xn--e1afmkfd.xn--p1ai"); got != RuleDirect {
		t.Errorf("ByName = %v", got)
	}
}
