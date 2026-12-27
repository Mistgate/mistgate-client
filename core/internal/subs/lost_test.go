package subs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func lostSeen(t *testing.T, s *Store) {
	t.Helper()
	if err := s.LossSeen(); err != nil || s.Lost() != "" {
		t.Fatalf("seen: %q, %v", s.Lost(), err)
	}
}

func put(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAListStartedEmptyIsToldOfOnce(t *testing.T) {
	for _, bad := range [][]byte{{}, flipped(`{"install_id":"0123`), {0, 0, 0, 0}} {
		for _, name := range []string{fileName, spareName} { // the other one is gone
			dir := t.TempDir()
			put(t, dir, name, bad)
			if got := spareStore(t, dir).Lost(); got != "all" {
				t.Fatalf("%s %q: %q", name, bad, got)
			}
			// the start has written both files anew
			s := spareStore(t, dir)
			if s.Lost() != "all" {
				t.Fatalf("%s %q: forgotten at the next start", name, bad)
			}
			before := fileOf(t, dir, fileName)
			lostSeen(t, s)
			select {
			case <-s.Changes():
				t.Fatalf("%s %q: seen is signalled as a change", name, bad)
			default:
			}
			if !bytes.Equal(fileOf(t, dir, fileName), before) {
				t.Fatalf("%s %q: seen changed the file", name, bad)
			}
			if got := spareStore(t, dir).Lost(); got != "" {
				t.Fatalf("%s %q: told again: %q", name, bad, got)
			}
			put(t, dir, fileName, bad)
			if err := os.Remove(filepath.Join(dir, spareName)); err != nil {
				t.Fatal(err)
			}
			if got := spareStore(t, dir).Lost(); got != "all" {
				t.Fatalf("%s %q: the next damage is not told: %q", name, bad, got)
			}
		}
	}
}

func flipped(text string) []byte {
	out, _ := flip([]byte(text))
	return out
}

func TestNothingIsLostWithoutADamagedFileOrWithAGoodSpare(t *testing.T) {
	dir := t.TempDir()
	if got := spareStore(t, dir).Lost(); got != "" {
		t.Fatalf("first start: %q", got)
	}
	for _, bad := range [][]byte{{}, flipped(`{"install_id":"0123`), {0, 0, 0, 0}} {
		put(t, dir, fileName, bad)
		if got := spareStore(t, dir).Lost(); got != "" {
			t.Errorf("%q with a good spare: %q", bad, got)
		}
	}
}

// The mark is on the disk before the empty list: a start cut short in between would leave a whole file and no word of it.
func TestTheLossIsNotedBeforeTheEmptyListIsSaved(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, fileName, nil)
	saved, marked := false, false
	protect := func(data []byte) ([]byte, error) {
		_, err := os.Stat(filepath.Join(dir, "subscriptions.lost"))
		saved, marked = true, err == nil
		return flip(data)
	}
	if _, err := openStore(dir, protect, flip, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !saved || !marked {
		t.Errorf("saved %t, the mark was there %t", saved, marked)
	}
}

func TestAnAddedSubscriptionEndsTheWordOfALoss(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, fileName, nil)
	s := spareStore(t, dir)
	if _, err := s.Add(context.Background(), "not a subscription"); err == nil {
		t.Fatal("added")
	}
	if s.Lost() != "all" || spareStore(t, dir).Lost() != "all" {
		t.Fatal("an add that failed ended it")
	}
	if _, err := s.Add(context.Background(), "hy2://auth@one.example:443#one"); err != nil {
		t.Fatal(err)
	}
	if s.Lost() != "" || spareStore(t, dir).Lost() != "" {
		t.Error("it is still told")
	}
}

// Not told yet when the empty list is damaged too, and the spare helps: it is still to be told.
func TestTheSpareDoesNotEndTheWordOfAnEarlierLoss(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, fileName, nil)
	spareStore(t, dir)
	put(t, dir, fileName, nil)
	if got := spareStore(t, dir).Lost(); got != "all" {
		t.Errorf("%q", got)
	}
}

// The mark is still there, but the list has a subscription: the word would be false once the person removes it.
func TestAListWithASubscriptionHasLostNothing(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, fileName, nil)
	s := spareStore(t, dir)
	mark := filepath.Join(dir, "subscriptions.lost")
	left := fileOf(t, dir, "subscriptions.lost")
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(mark, "in the way"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(context.Background(), "hy2://auth@one.example:443#one"); err != nil {
		t.Fatal(err)
	}
	if got := s.Lost(); got != "" {
		t.Errorf("the mark could not be removed: %q", got)
	}
	if err := os.RemoveAll(mark); err != nil {
		t.Fatal(err)
	}
	for _, damaged := range []bool{false, true} { // the second time the spare has the list
		put(t, dir, "subscriptions.lost", left)
		if damaged {
			put(t, dir, fileName, nil)
		}
		if got := spareStore(t, dir).Lost(); got != "" {
			t.Errorf("at the next start, damaged %t: %q", damaged, got)
		}
		if _, err := os.Stat(mark); err == nil {
			t.Errorf("damaged %t: the mark stayed", damaged)
		}
	}
}

// Seen in the same run that found the damage: the list was written anew by then, so the same damage is news again.
func TestTheSameDamageOfTheListIsToldOfAgain(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, fileName, nil)
	lostSeen(t, spareStore(t, dir))
	put(t, dir, fileName, nil)
	if err := os.Remove(filepath.Join(dir, spareName)); err != nil {
		t.Fatal(err)
	}
	if got := spareStore(t, dir).Lost(); got != "all" {
		t.Errorf("%q", got)
	}
}
