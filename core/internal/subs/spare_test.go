package subs

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func spareStore(t *testing.T, dir string) *Store {
	t.Helper()
	flip := func(data []byte) ([]byte, error) { // what is on the disk is not plain text
		out := bytes.Clone(data)
		for i := range out {
			out[i] ^= 0x5a
		}
		return out, nil
	}
	store, err := openStore(dir, flip, flip, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func fileOf(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The store's file is damaged, gone or cannot be read at all: the subscriptions, this PC's number for the panel and the
// keys come from the spare, and both files are whole again.
func TestTheSpareTakesThePlaceOfALostStore(t *testing.T) {
	for name, spoil := range map[string]func(path string) error{
		"damaged": func(path string) error { return os.WriteFile(path, []byte("zeros after a power cut"), 0600) },
		"empty":   func(path string) error { return os.WriteFile(path, nil, 0600) },
		"gone":    os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			store := spareStore(t, dir)
			added, err := store.Add(context.Background(), "hy2://auth@one.example:443#one")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.enrolHwid("https://first.example"); err != nil { // the first panel gets the installation's number
				t.Fatal(err)
			}
			hwid, err := store.enrolHwid("https://panel.example")
			if err != nil {
				t.Fatal(err)
			}
			if err := spoil(store.path); err != nil {
				t.Fatal(err)
			}
			store = spareStore(t, dir)
			if list := store.List(); len(list) != 1 || list[0].ID != added.ID {
				t.Fatalf("subscriptions: %v", list)
			}
			if again, err := store.enrolHwid("https://panel.example"); err != nil || again != hwid {
				t.Fatalf("the panel would see another device: %q, was %q (%v)", again, hwid, err)
			}
			if !bytes.Equal(fileOf(t, dir, fileName), fileOf(t, dir, spareName)) {
				t.Fatal("the store and its spare differ")
			}
			if _, err := os.Stat(filepath.Join(dir, "subscriptions.bad")); (err == nil) != (name != "gone") {
				t.Fatalf("the damaged file beside the store: %v", err)
			}
		})
	}
}

func TestARemovedSubscriptionIsNotInTheSpare(t *testing.T) {
	dir := t.TempDir()
	store := spareStore(t, dir)
	added, err := store.Add(context.Background(), "hy2://auth@one.example:443#one")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(added.ID); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fileOf(t, dir, fileName), fileOf(t, dir, spareName)) {
		t.Fatal("the spare is older than the store")
	}
	if err := os.WriteFile(store.path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if list := spareStore(t, dir).List(); len(list) != 0 {
		t.Fatalf("it came back: %v", list)
	}
}

// A spare that cannot be made anew is removed: an old one would bring back what the person has removed. The store itself
// is written all the same.
func TestAnOldSpareDoesNotStay(t *testing.T) {
	dir := t.TempDir()
	store := spareStore(t, dir)
	spare := store.sparePath()
	if err := os.Remove(spare); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(spare, 0700); err != nil { // no file can be put over a directory
		t.Fatal(err)
	}
	if _, err := store.Add(context.Background(), "hy2://auth@one.example:443#one"); err != nil {
		t.Fatalf("the store was not written because of its spare: %v", err)
	}
	if _, err := os.Stat(spare); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the old spare is there: %v", err)
	}
	// a start makes it: also the first one of a version that has it
	store = spareStore(t, dir)
	if len(store.List()) != 1 || !bytes.Equal(fileOf(t, dir, fileName), fileOf(t, dir, spareName)) {
		t.Fatal("the start made no spare")
	}
	// an older version of the app writes the store alone
	if err := os.WriteFile(spare, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	spareStore(t, dir)
	if !bytes.Equal(fileOf(t, dir, fileName), fileOf(t, dir, spareName)) {
		t.Fatal("the start left an old spare")
	}
}

func TestBothCopiesDamaged(t *testing.T) {
	dir := t.TempDir()
	store := spareStore(t, dir)
	for name, data := range map[string]string{store.path: "one", store.sparePath(): "two"} {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if list := spareStore(t, dir).List(); len(list) != 0 {
		t.Fatalf("%v", list)
	}
	if string(fileOf(t, dir, "subscriptions.bad")) != "one" || string(fileOf(t, dir, "subscriptions.bad2")) != "two" {
		t.Fatal("a damaged copy was not kept")
	}
}

// A store that is there and cannot be read is no reason to start with nothing.
func TestAStoreThatCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, fileName), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := openStore(dir, identityProtection, identityProtection, func(string) error { return nil }); err == nil || err.Error() != "cannot read subscription store" {
		t.Fatalf("it tried to start with nothing: %v", err)
	}
}
