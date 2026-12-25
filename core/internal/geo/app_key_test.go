package geo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppKey(t *testing.T) {
	old := `c:\users\me\discord\app-1.0.9200\discord.exe`
	key := AppKey(old)
	for _, tc := range []struct {
		path  string
		equal bool
	}{
		{`c:\users\me\discord\app-1.0.9300\discord.exe`, true},
		{`c:\users\other\discord\app-1.0.9300\discord.exe`, false},
		{`d:\users\me\discord\app-1.0.9300\discord.exe`, false},
		{`c:\users\me\discord\discord.exe`, false},
		{`c:\users\me\discord\app-1.0.9300\other.exe`, false},
		{`c:\users\me\discord\app-evil\discord.exe`, false},
		{`c:\users\me\discord\app-\discord.exe`, false},
		{`c:\users\me\discord\app-2\discord.exe`, false},
		{`c:\users\me\discord\app-1.0-test\discord.exe`, false},
		{`c:\users\me\discord\app-1.0\sub\discord.exe`, false},
		{`c:\users\me\discord\myapp-1.0\discord.exe`, false},
	} {
		if got := AppKey(tc.path) == key; got != tc.equal {
			t.Errorf("AppKey(%q) equality = %v", tc.path, got)
		}
	}
	store := `c:\program files\windowsapps\name_1.2.3.0_x64__publisher\app.exe`
	for _, tc := range []struct {
		path  string
		equal bool
	}{
		{`c:\program files\windowsapps\name_2.0.0.0_x64__publisher\app.exe`, true},
		{`c:\program files\windowsapps\other_2.0.0.0_x64__publisher\app.exe`, false},
		{`c:\program files\windowsapps\name_2.0.0.0_x86__publisher\app.exe`, false},
		{`c:\program files\windowsapps\name_2.0.0.0_x64__other\app.exe`, false},
		{`c:\elsewhere\windowsapps\name_2.0.0.0_x64__publisher\app.exe`, false},
	} {
		if got := AppKey(tc.path) == AppKey(store); got != tc.equal {
			t.Errorf("AppKey(%q) equality = %v", tc.path, got)
		}
	}
	elsewhere := `c:\elsewhere\windowsapps\name_2.0.0.0_x64__publisher\app.exe`
	if AppKey(elsewhere) != elsewhere {
		t.Fatal("changed unrelated folder")
	}
}

func TestNormalizeSelectionAppVersions(t *testing.T) {
	old := `c:\discord\app-1.0\discord.exe`
	got, err := normalizeSelection(Selection{Apps: []string{old, `c:\discord\app-2.0\discord.exe`}}, true)
	if err != nil || len(got.Apps) != 1 || got.Apps[0] != old {
		t.Fatalf("selection = %+v, %v", got, err)
	}
}

func TestRulesAreComparedWithoutTheVersion(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := Selection{Apps: []string{`c:\discord\app-1.0\discord.exe`}}
	newer := Selection{Apps: []string{`c:\discord\app-1.5\discord.exe`}}
	rules, _, err := store.SetRules(Rules{Direct: app, VPN: newer})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.VPN.Apps) != 1 || rules.VPN.Apps[0] != app.Apps[0] {
		t.Errorf("one program has two paths: %v, %v", rules.Direct.Apps, rules.VPN.Apps)
	}
	active, updated := store.ActiveSiteRules(), AppKey(`c:\discord\app-2.0\discord.exe`)
	_, direct := active.DirectApps[updated]
	if _, vpn := active.VPNApps[updated]; !direct || !vpn {
		t.Fatalf("the rule did not outlive the update: %v %v", active.DirectApps, active.VPNApps)
	}
}

// A file from before the versions were left out: its lists may name two versions of one program.
func TestOldRulesDoNotTakeAProgramOutOfTheVPN(t *testing.T) {
	v1, v2 := `C:/Discord/app-1.0/Discord.exe`, `c:\\discord\\app-2.0\\discord.exe`
	for _, tc := range []struct {
		name, direct, vpn string
		stays             bool
	}{
		{"two versions", `"` + v1 + `"`, `"` + v2 + `"`, false},
		{"two versions, one of them in both", `"` + v1 + `"`, `"` + v1 + `","` + v2 + `"`, false},
		{"one version in both", `"` + v2 + `"`, `"` + v2 + `"`, true},
		{"only direct", `"` + v1 + `","` + v2 + `"`, ``, true},
	} {
		dir := t.TempDir()
		file := `{"direct":{"apps":["c:\\other\\other.exe",` + tc.direct + `]},"vpn":{"apps":[` + tc.vpn + `]},"block":{}}`
		if err := os.WriteFile(filepath.Join(dir, "routes.json"), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
		store, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		key, active := AppKey(`c:\discord\app-2.0\discord.exe`), store.ActiveSiteRules()
		_, direct := active.DirectApps[key]
		_, vpn := active.VPNApps[key]
		_, other := active.DirectApps[`c:\other\other.exe`]
		if direct != tc.stays || vpn != (tc.vpn != "") || !other {
			t.Errorf("%s: direct %v, vpn %v", tc.name, active.DirectApps, active.VPNApps)
		}
	}
}
