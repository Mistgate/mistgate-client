package aside

import (
	"os"
	"path/filepath"
	"testing"
)

func TestALossIsToldUntilItIsSeen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	mark := filepath.Join(filepath.Dir(path), "x.lost")
	bad := []byte("cu")
	note := func(step string, data []byte, lost, want string) Loss {
		t.Helper()
		l := Note(path, data, lost)
		if l.Word != want {
			t.Fatalf("%s: %q, want %q", step, l.Word, want)
		}
		return l
	}
	note("no damage", nil, "", "")
	note("damage", bad, "part", "part")
	note("the next start", bad, "part", "part")
	l := note("written over since", nil, "", "part")
	if err := l.Seen(); err != nil || l.Word != "" {
		t.Fatalf("seen: %q, %v", l.Word, err)
	}
	note("after seen", nil, "", "")
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatalf("the mark stayed: %v", err)
	}
	l = note("the same damage again", bad, "part", "part")
	if err := l.Seen(); err != nil {
		t.Fatal(err)
	}
	note("still the file that was seen", bad, "part", "")
	note("and once more", bad, "part", "")
	note("damaged otherwise", []byte("c"), "all", "all")
}

func TestWhatWasNotToldDoesNotGetSmaller(t *testing.T) {
	for _, c := range []struct{ first, then, want string }{{"all", "part", "all"}, {"part", "all", "all"}, {"part", "part", "part"}} {
		path := filepath.Join(t.TempDir(), "x.json")
		Note(path, []byte("one"), c.first)
		if got := Note(path, []byte("two"), c.then).Word; got != c.want {
			t.Errorf("%s then %s: %q", c.first, c.then, got)
		}
		if got := Note(path, nil, "").Word; got != c.want {
			t.Errorf("%s then %s, at the next start: %q", c.first, c.then, got)
		}
	}
}

// What was told has no say in what a later damage took.
func TestWhatWasSeenDoesNotCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	l := Note(path, []byte("one"), "all")
	if err := l.Seen(); err != nil {
		t.Fatal(err)
	}
	if got := Note(path, []byte("two"), "part").Word; got != "part" {
		t.Errorf("%q", got)
	}
}

func TestAMarkThatMakesNoSenseIsAll(t *testing.T) {
	for _, content := range []string{"", "par", "\x00\x00\x00", "nothing 12"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "x.json")
		for _, lost := range []string{"", "part"} {
			if err := os.WriteFile(filepath.Join(dir, "x.lost"), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if got := Note(path, []byte("bad"), lost).Word; got != "all" {
				t.Errorf("%q, damage %q: %q", content, lost, got)
			}
		}
	}
}

// The word lives in memory then, with the fingerprint of the damaged file.
func TestAMarkThatCannotBeWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not there yet")
	path := filepath.Join(dir, "x.json")
	l := Note(path, []byte("bad"), "part")
	if l.Word != "part" {
		t.Fatalf("%q", l.Word)
	}
	if err := l.Seen(); err == nil || l.Word != "part" {
		t.Fatalf("seen without a disk: %q, %v", l.Word, err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := l.Seen(); err != nil {
		t.Fatal(err)
	}
	if got := Note(path, []byte("bad"), "part").Word; got != "" {
		t.Errorf("the file that was seen: %q", got)
	}
}
