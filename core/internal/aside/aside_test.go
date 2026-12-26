package aside

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheFirstCopiesStayAndTheLastIsWrittenOver(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.json")
	if err := Keep(path); err != nil {
		t.Fatalf("no file: %v", err)
	}
	for _, content := range []string{"one", "one", "", "three", "one", "four", "five", ""} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Keep(path); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Fatalf("the file itself: %q, %v", got, err)
		}
	}
	for name, want := range map[string]string{"x.bad": "one", "x.bad2": "", "x.bad3": "five"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Errorf("%s has %q, %v, want %q", name, got, err, want)
		}
	}
	if files, _ := os.ReadDir(dir); len(files) != 4 {
		t.Errorf("%d files, want the file and three copies", len(files))
	}
}

func TestACopyThatCannotBeMadeIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(path, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.Mkdir(path[:len(path)-len(".json")]+name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if Keep(path) == nil {
		t.Error("no copy and no error")
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 4 {
		t.Errorf("%d files, want the file and three directories: a part of a copy is left", len(files))
	}
}
