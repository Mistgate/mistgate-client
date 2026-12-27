package aside

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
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

// A file that another program holds for a moment is read once it lets go; that there is none is said without the wait.
func TestReadWaitsForAFileThatIsHeld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	start := time.Now()
	if _, err := Read(path); !errors.Is(err, os.ErrNotExist) || time.Since(start) >= 200*time.Millisecond {
		t.Fatalf("no file: %v after %v", err, time.Since(start))
	}
	if err := os.Mkdir(path, 0700); err != nil { // stands for a file that cannot be read now
		t.Fatal(err)
	}
	freed := make(chan error, 1)
	go func() {
		time.Sleep(100 * time.Millisecond)
		err := os.Remove(path)
		if err == nil {
			err = os.WriteFile(path, []byte("whole"), 0600)
		}
		freed <- err
	}()
	data, err := Read(path)
	if freeErr := <-freed; freeErr != nil {
		t.Fatal(freeErr)
	}
	if err != nil || string(data) != "whole" {
		t.Errorf("%q, %v", data, err)
	}
}
