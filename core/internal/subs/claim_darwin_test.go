package subs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClaimedDirectoryIsForTheServiceAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Mistgate", "data")
	for range 2 { // made, then found open to others
		got, err := ClaimDirectory(path)
		if err != nil || got != path {
			t.Fatalf("ClaimDirectory = (%q, %v)", got, err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0700 {
			t.Fatalf("mode %v, %v, want 0700", info.Mode(), err)
		}
		if err := os.Chmod(path, 0777); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAPlantedDirectoryIsRefused(t *testing.T) {
	base := t.TempDir()
	link, file := filepath.Join(base, "link"), filepath.Join(base, "file")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// root's own, for a test that runs as anyone else; for root, a directory of the first person's account
	foreign := "/usr/share"
	if os.Geteuid() == 0 {
		foreign = filepath.Join(base, "foreign")
		if err := os.Mkdir(foreign, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(foreign, 501, 20); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{link, file, foreign} {
		if got, err := ClaimDirectory(path); err == nil {
			t.Errorf("%s was taken as %q", path, got)
		}
	}
}
