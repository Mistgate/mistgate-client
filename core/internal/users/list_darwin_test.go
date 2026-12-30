package users

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReadWriteUIDs(t *testing.T) {
	directory := t.TempDir()
	if got, err := ReadUIDs(directory); err != nil || len(got) != 0 {
		t.Fatalf("ReadUIDs without a file = (%v, %v), want an empty list", got, err)
	}
	want := []uint32{501, 502}
	if err := WriteUIDs(directory, want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadUIDs(directory); err != nil || !slices.Equal(got, want) {
		t.Fatalf("ReadUIDs after WriteUIDs = (%v, %v), want %v", got, err, want)
	}
	path := filepath.Join(directory, fileName)
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("the list is readable by others: %v, %v", info.Mode(), err)
	}
	if err := os.WriteFile(path, []byte("garbage\n0\nS-1-5-21-1-2-3-1000\n501\n501\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadUIDs(directory); err != nil || !slices.Equal(got, want[:1]) {
		t.Fatalf("ReadUIDs of a file with bad lines = (%v, %v), want %v", got, err, want[:1])
	}
	for _, damaged := range []string{"", "\n", "5O1\n"} {
		if err := os.WriteFile(path, []byte(damaged), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadUIDs(directory); err == nil {
			t.Fatalf("ReadUIDs of %q = %v, want an error: an empty list serves whoever comes first", damaged, got)
		}
	}
}

// A link put in the list's place must not lead the service to another file.
func TestUIDListIsNotReadThroughALink(t *testing.T) {
	directory, elsewhere := t.TempDir(), filepath.Join(t.TempDir(), "list")
	if err := os.WriteFile(elsewhere, []byte("501\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(directory, fileName)); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadUIDs(directory); err == nil {
		t.Fatalf("read %v through a link", got)
	}
	if err := WriteUIDs(directory, []uint32{502}); err == nil {
		t.Fatal("wrote over a link")
	}
}
