package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// An antivirus that reads the file while the person changes a setting: the change is saved all the same.
func TestASettingIsSavedWhileTheFileIsHeldForAMoment(t *testing.T) {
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
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = windows.CloseHandle(held)
	}()
	if _, err := s.Set(map[string]json.RawMessage{"proxy": json.RawMessage("false")}); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(dir); err != nil || again.Get().Proxy {
		t.Errorf("after a restart: %v, %v", again.Get().Proxy, err)
	}
}
