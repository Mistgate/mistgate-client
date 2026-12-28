package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/aside"
	"golang.org/x/sys/windows"
)

// An antivirus that holds the file: the start of the service and the person's own pause wait for it before they give up, and
// what the session does after every command does not. That a file let go meanwhile is read is the test of package aside.
func TestThePauseWaitsForAFileThatIsHeld(t *testing.T) {
	const wait = 600 * time.Millisecond
	p := Pauses{Dir: t.TempDir()}
	mark := pauseMark{Start: time.Now().Unix(), Until: time.Now().Add(time.Hour).Unix()}
	if err := p.save(mark, aside.Replace); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(filepath.Join(p.Dir, pauseFile))
	if err != nil {
		t.Fatal(err)
	}
	held, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if got, ok := p.load(); !ok || !got.Ended || time.Since(start) < wait {
		t.Errorf("load: %+v, %v after %v", got, ok, time.Since(start))
	}
	next := mark
	next.Until += 60
	start = time.Now()
	if err := p.save(next, aside.Replace); err == nil || time.Since(start) < wait {
		t.Errorf("save: %v after %v", err, time.Since(start))
	}
	if err := windows.CloseHandle(held); err != nil {
		t.Fatal(err)
	}
	if got, ok := p.load(); !ok || got != mark {
		t.Errorf("let go: %+v, %v", got, ok)
	}
	if err := p.save(next, os.Rename); err != nil {
		t.Errorf("save: %v", err)
	}
	if got, _ := p.load(); got != next {
		t.Errorf("after the save: %+v", got)
	}
}

// A person who presses "pause" is told that it could not be kept only after a wait.
func TestAPauseByAPersonWaitsForTheFile(t *testing.T) {
	r := newPauseRig(t, "while")
	r.connected("p1")
	r.pause("15m")
	name, err := windows.UTF16PtrFromString(filepath.Join(r.dir, pauseFile))
	if err != nil {
		t.Fatal(err)
	}
	held, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(held)
	start := time.Now()
	if _, err := r.manager.Pause(t.Context(), "1h", false); err == nil || time.Since(start) < 600*time.Millisecond {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
}
