//go:build windows

package main

import (
	"encoding/json"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
)

// The mark is in a volatile key: Windows itself forgets it when it restarts, so nothing has to tell one Windows session
// from another. Only administrators and the system may write there.
const runKey = `SOFTWARE\MistgateClientRun`

var regCreateKeyEx = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegCreateKeyExW")

func openRunKey(root registry.Key, path string) (registry.Key, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	const volatile = 1 // REG_OPTION_VOLATILE
	var key windows.Handle
	if code, _, _ := regCreateKeyEx.Call(uintptr(root), uintptr(unsafe.Pointer(name)), 0, 0, volatile,
		registry.QUERY_VALUE|registry.SET_VALUE, 0, uintptr(unsafe.Pointer(&key)), 0); code != 0 {
		return 0, windows.Errno(code)
	}
	return registry.Key(key), nil
}

func loadMark(key registry.Key) (mark runMark) {
	if text, _, err := key.GetStringValue("mark"); err == nil {
		_ = json.Unmarshal([]byte(text), &mark)
	}
	return mark
}

func saveMark(key registry.Key, mark runMark) {
	text, _ := json.Marshal(mark)
	_ = key.SetStringValue("mark", string(text))
}

// beginServiceRun: a program run from a console is not the service, and leaves the service's mark alone. Without the key
// every start is an ordinary one.
func beginServiceRun() (*lastRun, crash) {
	if is, err := svc.IsWindowsService(); err == nil && is {
		if key, err := openRunKey(registry.LOCAL_MACHINE, runKey); err == nil { // open until the process ends
			return beginRun(loadMark(key), sinceBoot(), func(mark runMark) { saveMark(key, mark) })
		}
	}
	return beginRun(runMark{}, 0, func(runMark) {})
}

func sinceBoot() time.Duration { return windows.DurationSinceBoot() }

// systemZone is the time zone of Windows now: Go's own is that of the start of the service.
// ponytail: one offset, so 6:00 is an hour off in the two nights a year when the clocks change.
func systemZone() *time.Location {
	var zone windows.Timezoneinformation
	id, err := windows.GetTimeZoneInformation(&zone)
	if err != nil {
		return time.Local
	}
	bias := zone.Bias
	switch id {
	case 1: // TIME_ZONE_ID_STANDARD
		bias += zone.StandardBias
	case 2: // TIME_ZONE_ID_DAYLIGHT
		bias += zone.DaylightBias
	}
	return time.FixedZone("", int(-bias)*60)
}
