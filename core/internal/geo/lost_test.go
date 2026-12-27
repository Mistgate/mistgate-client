package geo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWhatADamagedRoutesFileCost(t *testing.T) {
	for content, want := range map[string]string{
		"":                                  "all",
		`{"direct":{"sites":["a.exam`:       "all",
		"\x00\x00\x00":                      "all",
		`{"direct":{"sites":["bad site"]}}`: "all",
		`{"direct":{"sites":["a.example","b d"]}}`:               "part",
		`{"vpn":{"collections":["geosite:youtube","future:x"]}}`: "part",
		`{"direct":{"apps":["c:\\a\\b.exe","b.exe"]}}`:           "part",
		`{"bypass":{"sites":["a.example"]},"block":"all"}`:       "part",
		`{}`: "",
		`{"direct":{"sites":["a.example"]},"later":1}`: "",
	} {
		dir, s := openedRules(t, content)
		if got := s.Lost(); got != want {
			t.Errorf("%q: %q, want %q", content, got, want)
		}
		if again, err := openRules(dir); err != nil || again.Lost() != want {
			t.Errorf("%q: at the next start: %v", content, err)
		}
	}
	if s, err := openRules(t.TempDir()); err != nil || s.Lost() != "" {
		t.Errorf("no file: %v", err)
	}
	dir, _ := openedRules(t, "") // not told yet, and the file is gone
	if err := os.Remove(filepath.Join(dir, "routes.json")); err != nil {
		t.Fatal(err)
	}
	if s, err := openRules(dir); err != nil || s.Lost() != "all" {
		t.Errorf("forgotten with the file: %v", err)
	}
}

func TestADamagedRoutesFileIsToldOfOnce(t *testing.T) {
	const bad = `{"direct":{"sites":["a.example","b d"]}}`
	dir, s := openedRules(t, bad)
	path := filepath.Join(dir, "routes.json")
	reopen := func(want string) {
		t.Helper()
		again, err := openRules(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := again.Lost(); got != want {
			t.Fatalf("%q, want %q", got, want)
		}
		s = again
	}
	seen := func() {
		t.Helper()
		if err := s.LossSeen(); err != nil || s.Lost() != "" {
			t.Fatalf("seen: %q, %v", s.Lost(), err)
		}
		select {
		case <-s.Changes():
			t.Fatal("seen is signalled as a change")
		default:
		}
	}
	changed(t, dir, s) // the service writes the file anew
	reopen("part")
	seen()
	reopen("")

	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	reopen("part")
	seen()
	if got, err := os.ReadFile(path); err != nil || string(got) != bad {
		t.Fatalf("seen changed the file: %q, %v", got, err)
	}
	reopen("")

	// written over in the same run, and damaged again before any start saw it whole
	if _, _, err := s.SetRules(emptyRules()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	reopen("part")
}
