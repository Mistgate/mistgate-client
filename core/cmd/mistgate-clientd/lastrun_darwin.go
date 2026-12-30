package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The mark of the last run. The system empties /var/run when it starts; the id of the start is in the file all the same,
// so that a mark of an earlier one is never taken for a crash.
const markFile = "/var/run/mistgate-clientd.json"

type bootMark struct {
	Boot string  `json:"boot"`
	Mark runMark `json:"mark"`
}

// beginServiceRun: a program run from a terminal is not the service, and leaves the service's mark alone. Without the id
// of the start every start of the service is an ordinary one.
func beginServiceRun() (*lastRun, crash) {
	if boot, err := unix.Sysctl("kern.bootsessionuuid"); err == nil && boot != "" && underLaunchd() {
		return beginRunIn(markFile, boot)
	}
	return beginRun(runMark{}, 0, func(runMark) {})
}

func beginRunIn(path, boot string) (*lastRun, crash) {
	return beginRun(loadMark(path, boot), sinceBoot(), func(mark runMark) { saveMark(path, boot, mark) })
}

func loadMark(path, boot string) runMark {
	var saved bootMark
	if data, err := os.ReadFile(path); err != nil || json.Unmarshal(data, &saved) != nil || saved.Boot != boot {
		return runMark{}
	}
	return saved.Mark
}

// saveMark replaces the file whole: the service may be killed at any moment.
func saveMark(path, boot string, mark runMark) {
	data, _ := json.Marshal(bootMark{Boot: boot, Mark: mark})
	temp, err := os.CreateTemp(filepath.Dir(path), ".mistgate-*.tmp")
	if err != nil {
		return
	}
	_, err = temp.Write(data)
	if closeErr := temp.Close(); err != nil || closeErr != nil || os.Rename(temp.Name(), path) != nil {
		_ = os.Remove(temp.Name())
	}
}

// sinceBoot goes on while the Mac sleeps, as on Windows.
func sinceBoot() time.Duration {
	var now unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC_RAW, &now); err != nil {
		return 0
	}
	return time.Duration(now.Nano())
}

// systemZone is the time zone of the Mac now: Go's own is that of the start of the service.
func systemZone() *time.Location {
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return time.Local
	}
	return zoneOf(target)
}

func zoneOf(target string) *time.Location {
	if _, name, ok := strings.Cut(target, "/zoneinfo/"); ok {
		if zone, err := time.LoadLocation(name); err == nil {
			return zone
		}
	}
	return time.Local
}
