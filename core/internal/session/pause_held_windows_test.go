package session

import (
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// An antivirus that holds the file while the service starts does not end the pause, nor keep the next one from being saved.
func TestThePauseWaitsForAFileThatIsHeld(t *testing.T) {
	p := Pauses{Dir: t.TempDir()}
	mark := pauseMark{Start: time.Now().Unix(), Until: time.Now().Add(time.Hour).Unix()}
	if err := p.save(mark); err != nil {
		t.Fatal(err)
	}
	hold := func() {
		name, err := windows.UTF16PtrFromString(filepath.Join(p.Dir, pauseFile))
		if err != nil {
			t.Fatal(err)
		}
		held, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(100*time.Millisecond, func() { _ = windows.CloseHandle(held) })
	}
	hold()
	if got, ok := p.load(); !ok || got.Ended || got.Until != mark.Until {
		t.Errorf("load: %+v, %v", got, ok)
	}
	hold()
	mark.Until += 60
	if err := p.save(mark); err != nil {
		t.Errorf("save: %v", err)
	}
	if got, _ := p.load(); got.Until != mark.Until {
		t.Errorf("after the save: %+v", got)
	}
}
