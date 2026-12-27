package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func seen(t *testing.T, s *Store) {
	t.Helper()
	if err := s.LossSeen(); err != nil || s.Lost() != "" {
		t.Fatalf("seen: %q, %v", s.Lost(), err)
	}
}

func TestADamagedFileIsToldOfOnce(t *testing.T) {
	for _, bad := range []string{"", `{"lan":false,`, "\x00\x00\x00\x00"} {
		dir, s := written(t, bad)
		path := filepath.Join(dir, fileName)
		if s.Lost() != "all" || opened(t, dir).Lost() != "all" {
			t.Fatalf("%q: not told, or not at the next start", bad)
		}
		set(t, s, "game", "true") // the service writes the file anew
		s = opened(t, dir)
		if s.Lost() != "all" {
			t.Fatalf("%q: forgotten when the file was written over", bad)
		}
		seen(t, s)
		if got := opened(t, dir).Lost(); got != "" {
			t.Fatalf("%q: told again after it was seen: %q", bad, got)
		}
		// the same damage to the file that was whole in between is news
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		s = opened(t, dir)
		if s.Lost() != "all" {
			t.Fatalf("%q: the next damage is not told", bad)
		}
		select {
		case <-s.Changes():
			t.Fatalf("%q: a change signalled by opening", bad)
		default:
		}
		seen(t, s)
		select {
		case <-s.Changes():
			t.Fatalf("%q: seen is signalled as a change", bad)
		default:
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != bad {
			t.Fatalf("%q: seen changed the file: %q, %v", bad, got, err)
		}
		if got := opened(t, dir).Lost(); got != "" {
			t.Fatalf("%q: the file that was seen is told again: %q", bad, got)
		}
		// written over in the same run, and damaged again before any start saw it whole
		set(t, s, "game", "true")
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if got := opened(t, dir).Lost(); got != "all" {
			t.Fatalf("%q: the third damage is not told", bad)
		}
	}
}

func TestALossNotSeenOutlivesTheFile(t *testing.T) {
	dir, _ := written(t, "")
	if err := os.Remove(filepath.Join(dir, fileName)); err != nil {
		t.Fatal(err)
	}
	if got := opened(t, dir).Lost(); got != "all" {
		t.Errorf("%q", got)
	}
}

func TestAMarkThatCannotBeWrittenDoesNotStopTheStore(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "settings.lost"), 0700); err != nil {
		t.Fatal(err)
	}
	s := opened(t, dir)
	if s.Lost() != "all" {
		t.Fatalf("%q", s.Lost())
	}
	if err := s.LossSeen(); err == nil || s.Lost() != "all" {
		t.Errorf("seen without a mark: %q, %v", s.Lost(), err)
	}
}
