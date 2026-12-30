package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// An antivirus that holds the file while the person changes a setting: the service waits for it before it gives up, and the
// file stays whole. That a file let go meanwhile is written is the test of package aside.
func TestASettingWaitsForAFileThatIsHeld(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(map[string]json.RawMessage{"proxy": json.RawMessage("true")}); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	// without FILE_SHARE_DELETE nobody may put another file in its place
	held, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if os.Rename(filepath.Join(dir, fileName), filepath.Join(dir, "other")) == nil {
		t.Fatal("the file is not held")
	}
	start := time.Now()
	_, err = s.Set(map[string]json.RawMessage{"proxy": json.RawMessage("false")})
	if took := time.Since(start); err == nil || took < 600*time.Millisecond || !s.Get().Proxy {
		t.Errorf("held: %v after %v", err, took)
	}
	if err := windows.CloseHandle(held); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(dir); err != nil || !again.Get().Proxy {
		t.Errorf("the old file: %v", err)
	}
	if _, err := s.Set(map[string]json.RawMessage{"proxy": json.RawMessage("false")}); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(dir); err != nil || again.Get().Proxy {
		t.Errorf("after a restart: %v", err)
	}
}
