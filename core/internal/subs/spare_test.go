package subs

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// flip stands for the encryption: what is on the disk is not plain text.
func flip(data []byte) ([]byte, error) {
	out := bytes.Clone(data)
	for i := range out {
		out[i] ^= 0x5a
	}
	return out, nil
}

func spareStore(t *testing.T, dir string) *Store {
	t.Helper()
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

// The store's file is damaged, empty or gone: the subscriptions, this PC's number for the panel and the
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
	if files, _ := filepath.Glob(filepath.Join(dir, "*.old")); len(files) != 0 {
		t.Fatalf("the old spare is still on the disk: %v", files)
	}
	if err := os.WriteFile(store.path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if list := spareStore(t, dir).List(); len(list) != 0 {
		t.Fatalf("it came back: %v", list)
	}
}

// crash copies the files as they are now: what a start finds when the service was stopped at this moment.
func crash(t *testing.T, dir string) string {
	t.Helper()
	copied := t.TempDir()
	for _, name := range []string{fileName, spareName, spareName + ".old"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			if err := os.WriteFile(filepath.Join(copied, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return copied
}

// Stopped between any two of the three writes of a removal, and with the store damaged besides: what was removed does not
// come back, and with a store that is whole nothing else is lost.
func TestAStopWhileASubscriptionIsRemoved(t *testing.T) {
	dir := t.TempDir()
	store := spareStore(t, dir)
	gone, err := store.Add(context.Background(), "hy2://auth@one.example:443#one")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Add(context.Background(), "hy2://auth@two.example:443#two")
	if err != nil {
		t.Fatal(err)
	}
	var beforeStore string
	store.protect = func(data []byte) ([]byte, error) {
		beforeStore = crash(t, dir)
		// no file can be put over a directory with something in it, nor can it be deleted: the spare is not written
		if err := os.MkdirAll(filepath.Join(store.sparePath(), "x"), 0700); err != nil {
			t.Fatal(err)
		}
		return flip(data)
	}
	if err := store.Remove(gone.ID); err != nil {
		t.Fatal(err)
	}
	beforeSpare := crash(t, dir)
	ids := func(dir string) (ids []string) {
		for _, sub := range spareStore(t, dir).List() {
			ids = append(ids, sub.ID)
		}
		if _, err := os.Stat(filepath.Join(dir, spareName+".old")); !errors.Is(err, os.ErrNotExist) {
			t.Error("the start left what was removed on the disk")
		}
		if !bytes.Equal(fileOf(t, dir, fileName), fileOf(t, dir, spareName)) {
			t.Error("the start left no spare, or an old one")
		}
		return ids
	}
	for name, at := range map[string]struct {
		dir  string
		want []string
	}{"before the store is written": {beforeStore, []string{gone.ID, other.ID}}, "before the new spare": {beforeSpare, []string{other.ID}}} {
		damaged := crash(t, at.dir)
		if got := ids(at.dir); !slices.Equal(got, at.want) {
			t.Errorf("%s: %v, want %v", name, got, at.want)
		}
		if err := os.WriteFile(filepath.Join(damaged, fileName), []byte("damaged"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := ids(damaged); slices.Contains(got, gone.ID) {
			t.Errorf("%s, and the store is damaged: it came back", name)
		}
	}
}

// The store cannot be written: nothing is removed, and the spare is there again.
func TestARemovalThatFailedKeepsTheSpare(t *testing.T) {
	dir := t.TempDir()
	store := spareStore(t, dir)
	added, err := store.Add(context.Background(), "hy2://auth@one.example:443#one")
	if err != nil {
		t.Fatal(err)
	}
	store.protect = func([]byte) ([]byte, error) { return nil, errors.New("no") }
	if err := store.Remove(added.ID); err == nil || len(store.List()) != 1 {
		t.Fatalf("removed: %v", err)
	}
	if !bytes.Equal(fileOf(t, dir, fileName), fileOf(t, dir, spareName)) {
		t.Fatal("the spare is not the store")
	}
	// the store was damaged while the service ran: the spare is the one good copy
	if err := os.WriteFile(store.path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(store.sparePath())
	if err != nil {
		t.Fatal(err)
	}
	os.SameFile(before, before) // Windows asks for the file's number only now, and by its name
	if err := store.Remove(added.ID); err == nil {
		t.Fatal("removed")
	}
	// the same file, not a new one: on a full disk none could be written
	if after, err := os.Stat(store.sparePath()); err != nil || !os.SameFile(before, after) {
		t.Fatalf("the spare is not the one of before: %v", err)
	}
	if list := spareStore(t, dir).List(); len(list) != 1 || list[0].ID != added.ID {
		t.Fatalf("the failed removal lost the spare: %v", list)
	}
}

// Another program lets nobody rename or replace the spare: the subscription is removed, and the next start makes the spare
// right.
func TestASpareThatIsHeldDoesNotStopARemoval(t *testing.T) {
	dir := t.TempDir()
	store := spareStore(t, dir)
	added, err := store.Add(context.Background(), "hy2://auth@one.example:443#one")
	if err != nil {
		t.Fatal(err)
	}
	old := fileOf(t, dir, spareName)
	if err := os.Remove(store.sparePath()); err != nil {
		t.Fatal(err)
	}
	held := filepath.Join(store.sparePath(), "x")
	for _, held := range []string{held, filepath.Join(store.asidePath(), "x")} { // nor can it be renamed
		if err := os.MkdirAll(held, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Remove(added.ID); err != nil || len(store.List()) != 0 {
		t.Fatalf("not removed: %v", err)
	}
	if err := os.RemoveAll(store.sparePath()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.sparePath(), old, 0600); err != nil {
		t.Fatal(err)
	}
	if list := spareStore(t, dir).List(); len(list) != 0 || !bytes.Equal(fileOf(t, dir, fileName), fileOf(t, dir, spareName)) {
		t.Fatalf("after a start: %v", list)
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
	if string(fileOf(t, dir, "subscriptions.bad")) != "one" || string(fileOf(t, dir, "subscriptions-spare.bad")) != "two" {
		t.Fatal("a damaged copy was not kept")
	}
}

// A store that is there and cannot be read may be whole: the start fails and touches neither file, though the spare is good.
func TestAStoreThatCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	spareStore(t, dir)
	spare := fileOf(t, dir, spareName)
	if err := os.Remove(filepath.Join(dir, fileName)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, fileName), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := openStore(dir, flip, flip, func(string) error { return nil }); err == nil || err.Error() != "cannot read subscription store" {
		t.Fatalf("it went on without the store: %v", err)
	}
	if !bytes.Equal(fileOf(t, dir, spareName), spare) {
		t.Fatal("the spare was written over")
	}
}

// The store is damaged and the spare cannot be read now: starting empty would write over the one good copy.
func TestASpareThatCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, spareName), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := openStore(dir, flip, flip, func(string) error { return nil }); err == nil {
		t.Fatal("it started empty")
	}
	if info, err := os.Stat(filepath.Join(dir, spareName)); err != nil || !info.IsDir() {
		t.Fatalf("the spare is not as it was: %v", err)
	}
	if string(fileOf(t, dir, fileName)) != "damaged" {
		t.Fatal("the store was written over")
	}
}
