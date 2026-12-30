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
		if err := os.Chmod(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(path, 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := ClaimDirectory(path); err == nil {
		t.Fatal("a directory where others could have put links was taken")
	}
}

func TestAPlantedDirectoryIsRefused(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root's directory is not foreign to root")
	}
	base := t.TempDir()
	link, file := filepath.Join(base, "link"), filepath.Join(base, "file")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	const foreign = "/usr/share" // root's own
	for _, path := range []string{link, file, foreign} {
		if got, err := ClaimDirectory(path); err == nil {
			t.Errorf("%s was taken as %q", path, got)
		}
	}
}

// CI runs it with sudo.
func TestRootRefusesADataDirectoryOfOthers(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	parent, err := os.MkdirTemp("/private/tmp", "mg")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(parent)
	if _, err := ClaimDirectory(filepath.Join(parent, "new", "data")); err == nil {
		t.Fatal("root took a data directory below one that everyone may write to")
	}
	if made, _ := os.ReadDir(parent); len(made) != 0 {
		t.Fatal("root made a folder in a place it refused")
	}

	path := "/private/var/root/mistgate-test" // a place that is root's alone
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if err := os.Chown(path, 501, 20); err != nil {
		t.Fatal(err)
	}
	if _, err := ClaimDirectory(path); err == nil {
		t.Fatal("root took a data directory of another account")
	}
	if err := os.Chown(path, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := ClaimDirectory(path); err != nil {
		t.Fatalf("root's own directory was refused: %v", err)
	}
}

func TestRootTakesOnlyAWayThatIsClosedToOthers(t *testing.T) {
	for _, path := range []string{"/Library", "/usr/bin", "/", "/Library/no/such"} {
		if err := onlyRootsWay(path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	refused := []string{"/tmp", "/private/tmp", "/Applications", "/private/tmp/no/such"} // a link; open to everyone; to administrators
	if os.Geteuid() != 0 {
		own, err := filepath.EvalSymlinks(t.TempDir()) // only its owner is wrong: no link, closed to others
		if err != nil {
			t.Fatal(err)
		}
		refused = append(refused, own)
	}
	for _, path := range refused {
		if err := onlyRootsWay(path); err == nil {
			t.Errorf("%s was taken for a place where only root can make a name", path)
		}
	}
}
