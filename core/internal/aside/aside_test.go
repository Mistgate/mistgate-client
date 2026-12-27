package aside

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// A file that another program holds for a moment is read, and written over, once it lets go; that there is none is said
// without the wait. The holder lets go inside the pauses, so that a slow machine changes nothing.
func TestAHeldFileIsWaitedFor(t *testing.T) {
	defer func(was func(time.Duration)) { pause = was }(pause)
	for _, frees := range []int{0, 1, 3, 4} { // the pause in which the file is let go; 0 is before the first try, 4 is too late
		for name, do := range map[string]func(path string) (string, error){
			"read": func(path string) (string, error) {
				data, err := Read(path)
				return string(data), err
			},
			"keep": func(path string) (string, error) {
				if err := Keep(path); err != nil {
					return "", err
				}
				data, err := os.ReadFile(strings.TrimSuffix(path, ".json") + ".bad")
				return string(data), err
			},
			"replace": func(path string) (string, error) {
				from := path + ".new"
				if err := os.WriteFile(from, []byte("whole"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := Replace(from, path); err != nil {
					return "", err
				}
				data, err := os.ReadFile(path)
				return string(data), err
			},
		} {
			path := filepath.Join(t.TempDir(), "x.json")
			free := func() {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("whole"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(path, 0700); err != nil { // stands for a file that is held: it is neither read nor written over
				t.Fatal(err)
			}
			pauses := 0
			pause = func(d time.Duration) {
				if pauses++; d != 200*time.Millisecond {
					t.Errorf("a pause of %v", d)
				}
				if pauses == frees {
					free()
				}
			}
			if frees == 0 {
				free()
			}
			got, err := do(path)
			if frees == 4 {
				if err == nil || pauses != 3 {
					t.Errorf("%s of a file that stays held: %q, %v after %d pauses", name, got, err, pauses)
				}
			} else if err != nil || got != "whole" || pauses != frees {
				t.Errorf("%s, let go in pause %d: %q, %v after %d pauses", name, frees, got, err, pauses)
			}
		}
	}
	pause = func(time.Duration) { t.Error("waits for a file that is not there") }
	path := filepath.Join(t.TempDir(), "x.json")
	if _, err := Read(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("read: %v", err)
	}
	if err := Replace(path, path+".to"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("replace: %v", err)
	}
}
