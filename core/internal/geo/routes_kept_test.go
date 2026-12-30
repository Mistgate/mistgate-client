package geo

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// noNetwork: a rule that names a list has the store download it in the background. From the real host the file would come
// while the test's folder is being removed, and Windows does not remove a folder that is not empty.
type noNetwork struct{}

func (noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no network in this test")
}

func openRules(dir string) (*Store, error) {
	return Open(dir, Options{HTTPClient: &http.Client{Transport: noNetwork{}}})
}

func openedRules(t *testing.T, content string) (string, *Store) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "routes.json"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := openRules(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, s
}

// changed makes two changes, as the window does, and returns the copy of the file before them ("" without one).
func changed(t *testing.T, dir string, s *Store) string {
	t.Helper()
	rules := s.GetRules()
	rules.VPN.Sites = append(rules.VPN.Sites, "added.example")
	if _, _, err := s.SetRules(rules); err != nil {
		t.Fatal(err)
	}
	rules.VPN.Sites = append(rules.VPN.Sites, "again.example")
	if _, _, err := s.SetRules(rules); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "routes.bad2")); err == nil {
		t.Error("the second change keeps a copy of a file that is whole")
	}
	reopened, err := openRules(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.GetRules(); !slices.Contains(got.VPN.Sites, "added.example") || reopened.damaged {
		t.Errorf("after the change: %+v, damaged %t", got, reopened.damaged)
	}
	data, err := os.ReadFile(filepath.Join(dir, "routes.bad"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func TestOneRuleThatCannotBeUsedDoesNotCostTheOthers(t *testing.T) {
	good := `"collections":["geosite:youtube"],"sites":["good.example"],"apps":["c:\\a\\b.exe"]`
	for name, bad := range map[string]string{
		"a site":              `{"direct":{` + good + `},"vpn":{"sites":["bad site"]}}`,
		"a collection":        `{"direct":{"collections":["future:x","geosite:youtube"],"sites":["good.example"],"apps":["c:\\a\\b.exe"]}}`,
		"a program":           `{"direct":{"collections":["geosite:youtube"],"sites":["good.example"],"apps":["b.exe","c:\\a\\b.exe"]}}`,
		"programs in block":   `{"direct":{` + good + `},"block":{"apps":["c:\\a\\c.exe"]}}`,
		"another kind":        `{"block":"all","direct":{` + good + `}}`,
		"another kind inside": `{"direct":{"collections":["geosite:youtube"],"sites":[7,"good.example"],"apps":["c:\\a\\b.exe"]}}`,
		"too many":            `{"direct":{` + good + `},"block":{"sites":["a.example"` + strings.Repeat(`,"a.example"`, maxSites) + `]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir, s := openedRules(t, bad)
			got := s.GetRules().Direct
			if !slices.Equal(got.Collections, []string{"geosite:youtube"}) || !slices.Equal(got.Sites, []string{"good.example"}) || !slices.Equal(got.Apps, []string{`c:\a\b.exe`}) {
				t.Errorf("the good ones: %+v", got)
			}
			if copied := changed(t, dir, s); copied != bad {
				t.Errorf("the copy: %q", copied)
			}
		})
	}
}

func TestRulesThatCannotBeReadAreKeptAside(t *testing.T) {
	for _, bad := range []string{``, `{"direct":{"sites":["a.exam`, "\x00\x00\x00", `{}x`} {
		dir, s := openedRules(t, bad)
		if _, err := os.Stat(filepath.Join(dir, "routes.bad")); err == nil {
			t.Errorf("%q: a copy before anything is written", bad)
		}
		if copied := changed(t, dir, s); copied != bad {
			t.Errorf("%q: the copy: %q", bad, copied)
		}
		if _, err := os.Stat(filepath.Join(dir, "routes.bad")); err != nil {
			t.Errorf("%q: no copy: %v", bad, err)
		}
	}
	for _, good := range []string{`{}`, `{"direct":{"sites":["a.example"]},"later":{"x":1}}`} {
		dir, s := openedRules(t, good)
		changed(t, dir, s)
		if _, err := os.Stat(filepath.Join(dir, "routes.bad")); err == nil {
			t.Errorf("%q: a copy of a file that is whole", good)
		}
	}
}

// A routes.json that is there and cannot be read may be whole: the store does not open over it. No file is no damage.
func TestRulesThatCannotBeOpenedAreNotTakenForDamaged(t *testing.T) {
	dir := t.TempDir()
	s, err := openRules(dir)
	if err != nil || s.damaged {
		t.Fatalf("no file: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "routes.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := openRules(dir); err == nil {
		t.Fatal("the store opened")
	}
}
