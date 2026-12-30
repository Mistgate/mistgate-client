package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func written(t *testing.T, content string) (string, *Store) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return dir, opened(t, dir)
}

func opened(t *testing.T, dir string) *Store {
	t.Helper()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func set(t *testing.T, s *Store, key, value string) {
	t.Helper()
	if _, err := s.Set(map[string]json.RawMessage{key: json.RawMessage(value)}); err != nil {
		t.Fatal(err)
	}
}

func file(t *testing.T, dir string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("the file is no JSON any more: %s", data)
	}
	out := map[string]string{}
	for key, value := range raw {
		out[key] = string(value)
	}
	return out
}

// Back on an older version: each value that it does not know, alone.
func TestAnUnknownValueLeavesTheOthers(t *testing.T) {
	for key, bad := range map[string]string{
		"lan": `null`, "protocol": `"quantum"`, "route_mode": `"world"`, "route_region": `"Earth"`, "on_server_down": `"wait"`,
		"dns": `"system"`, "mtu": `9000`, "mode": `"mesh"`, "proxy": `"home"`, "last_server": `7`, "auto_switch": `"often"`,
	} {
		dir, s := written(t, `{"kill_switch":"always","restore":true,"last_sub":"mine","`+key+`":`+bad+`}`)
		want := Defaults()
		want.KillSwitch, want.Restore, want.LastSub = "always", true, "mine"
		if got := s.Get(); got != want {
			t.Errorf("%s = %s: the settings are %+v", key, bad, got)
		}
		if s.Lost() != "" {
			t.Errorf("%s = %s: the file is said to be damaged", key, bad)
		}
		set(t, s, "game", "true")
		if got := file(t, dir); got[key] != bad || got["game"] != "true" || got["kill_switch"] != `"always"` {
			t.Errorf("%s = %s: after a change the file has %v", key, bad, got)
		}
	}
}

func TestSettingsOfANewerVersionStayInTheFile(t *testing.T) {
	dir, s := written(t, `{"kill_switch":"always","future":{"a":[1,2]}}`)
	set(t, s, "lan", "false")
	set(t, opened(t, dir), "game", "true")
	if got := file(t, dir); got["future"] != `{"a":[1,2]}` || got["lan"] != "false" || got["game"] != "true" {
		t.Errorf("the file has %v", got)
	}
}

// A choice made here ends what was kept, also when it is the default that was in force already.
func TestAChoiceReplacesWhatWasKept(t *testing.T) {
	dir, s := written(t, `{"kill_switch":"strict"}`)
	set(t, s, "kill_switch", `"while"`)
	if got := file(t, dir); got["kill_switch"] != `"while"` {
		t.Errorf("the file has %v", got)
	}
}

func TestAnUnknownKillSwitchIsNeverOff(t *testing.T) {
	for _, bad := range []string{`"strict"`, `null`, `1`, `""`} {
		dir, s := written(t, `{"kill_switch":`+bad+`,"last_up":true,"last_server":"a"}`)
		if got := s.Get(); got.KillSwitch != "while" || !got.LastUp || got.LastServer != "a" {
			t.Errorf("%s: %+v", bad, got)
		}
		set(t, s, "game", "true")
		if got := file(t, dir); got["kill_switch"] != bad {
			t.Errorf("%s became %s", bad, got["kill_switch"])
		}
	}
}

// What was up in a mode that is not known here is not brought back as a VPN, with the network held for it.
func TestWhatWasUpInAnUnknownModeIsNotUp(t *testing.T) {
	const saved = `{"kill_switch":"while","last_server":"auto","last_up":true,"last_on":true`
	if _, s := written(t, saved+`,"mode":"mesh"}`); s.Get().LastUp || s.Get().LastServer != "auto" {
		t.Errorf("%+v", s.Get())
	}
	if _, s := written(t, saved+`}`); !s.Get().LastUp { // an older version wrote no mode
		t.Error("the VPN that was up is forgotten")
	}
}

func TestAProtocolOfAnotherBuildStaysInTheFile(t *testing.T) {
	dir, s := written(t, `{"protocol":"mist"}`)
	set(t, s, "game", "true")
	if got := file(t, dir); got["protocol"] != `"mist"` {
		t.Errorf("the file has %v", got)
	}
}

func TestACutNumberIsNotTaken(t *testing.T) {
	dir, s := written(t, `{"lan":false,"future":12`)
	set(t, s, "game", "true")
	if got := file(t, dir); got["future"] != "" || got["lan"] != "false" {
		t.Errorf("the file has %v", got)
	}
}

// Whatever the place where the file is cut, what stands before it is kept.
func TestACutFileKeepsWhatIsBeforeTheCut(t *testing.T) {
	dir := t.TempDir()
	s := opened(t, dir)
	set(t, s, "last_server", `"a"`)
	set(t, s, "kill_switch", `"always"`)
	set(t, s, "last_on", "true")
	whole, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, future := range []string{"", `"future":1,`} { // the kill switch is first with settings of a newer version too
		text := strings.Replace(string(whole), "{", "{"+future, 1)
		if future != "" {
			again, s := written(t, text)
			set(t, s, "game", "true")
			data, _ := os.ReadFile(filepath.Join(again, fileName))
			text = string(data)
		}
		first := strings.Index(text, `"always"`) + len(`"always"`)
		if first > 40 {
			t.Errorf("the kill switch is not written first: %s", text)
		}
		for cut := range len(text) {
			_, s := written(t, text[:cut])
			got := s.Get()
			if s.Lost() != "all" {
				t.Fatalf("cut at %d: not noticed", cut)
			}
			if want := map[bool]string{true: "always", false: "while"}[cut >= first]; got.KillSwitch != want {
				t.Fatalf("cut at %d of %q: the kill switch is %s", cut, text, got.KillSwitch)
			}
		}
	}
}

func TestADamagedFileIsPutAsideBeforeItIsWrittenOver(t *testing.T) {
	for _, damaged := range []string{``, `null`, `[]`, `{"lan":false,`, `{"lan":false}}`, "\x00\x00\x00\x00", `{"lan":false,"game":`} {
		dir, s := written(t, damaged)
		aside := filepath.Join(dir, "settings.bad")
		if _, err := os.Stat(aside); err == nil {
			t.Errorf("%q: a copy before anything is written", damaged)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, fileName)); string(got) != damaged {
			t.Errorf("%q: the file was changed by reading it", damaged)
		}
		set(t, s, "game", "true")
		set(t, s, "mtu", "1400")
		if got, err := os.ReadFile(aside); err != nil || string(got) != damaged {
			t.Errorf("%q: the copy has %q, %v", damaged, got, err)
		}
		if strings.Contains(damaged, "lan") && s.Get().LAN {
			t.Errorf("%q: what could be read is lost", damaged)
		}
		if opened(t, dir).damaged {
			t.Errorf("%q: still damaged", damaged)
		}
	}
	dir := t.TempDir()
	if s := opened(t, dir); s.Lost() != "" {
		t.Error("no file is no damage")
	}
}
