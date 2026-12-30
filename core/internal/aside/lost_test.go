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
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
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
	for _, content := range []string{"", "par", "\x00\x00\x00", "nothing 12", "seen"} {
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
	path := filepath.Join(t.TempDir(), "x.json")
	mark := filepath.Join(filepath.Dir(path), "x.lost")
	if err := os.WriteFile(path, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(mark, "in the way"), 0700); err != nil {
		t.Fatal(err)
	}
	l := Note(path, []byte("bad"), "all")
	if l.Word != "all" {
		t.Fatalf("%q", l.Word)
	}
	if err := l.Seen(); err == nil || l.Word != "all" {
		t.Fatalf("seen without a mark: %q, %v", l.Word, err)
	}
	if err := os.RemoveAll(mark); err != nil {
		t.Fatal(err)
	}
	if err := l.Seen(); err != nil {
		t.Fatal(err)
	}
	if got := Note(path, []byte("bad"), "all").Word; got != "" {
		t.Errorf("the file that was seen: %q", got)
	}
}

// The same damage twice with a good file in between, and no start that saw it: it is told of both times.
func TestTheSameDamageAfterAGoodFileIsToldOfAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	put := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, order := range map[string]func(*Loss){
		"seen, then written": func(l *Loss) { _ = l.Seen(); put("{}"); l.Rewritten() },
		"written, then seen": func(l *Loss) { put("{}"); l.Rewritten(); _ = l.Seen() },
	} {
		put("")
		loss := Note(path, nil, "all")
		if loss.Word != "all" {
			t.Fatalf("%s: %q", name, loss.Word)
		}
		order(&loss)
		put("")
		if again := Note(path, nil, "all"); again.Word != "all" {
			t.Errorf("%s: the next damage is not told of", name)
		} else if err := again.Seen(); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(path)
		Note(path, nil, "")
	}
}

// Written over before it was told: it is still to be told.
func TestAFileWrittenOverDoesNotEndTheWord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	loss := Note(path, []byte("{"), "all")
	loss.Rewritten()
	if again := Note(path, nil, ""); again.Word != "all" {
		t.Errorf("%q", again.Word)
	}
}
