package ipc

import (
	"path"
	"slices"
	"strings"

	"github.com/mistgate/mistgate-client/core/internal/users"
)

// The window on macOS: its program in the bundle, and where the bundle has to be for an installed service to know it.
const (
	macApp        = "/Applications/Mistgate.app/Contents/MacOS/mistgate"
	macAppProgram = "mistgate"
)

// isMacApp says whether the caller's program is the window: the installed app, a program of that name beside the service,
// or the one a developer named (the service reads that name only when it does not run as root).
func isMacApp(callerPath, servicePath, developmentPath string) bool {
	if callerPath == macApp || developmentPath != "" && callerPath == developmentPath {
		return true
	}
	return strings.EqualFold(path.Base(callerPath), macAppProgram) && path.IsAbs(callerPath) && path.Dir(callerPath) == path.Dir(servicePath)
}

// NewUserAccess is the account list of the service on macOS, where an account is its user id. record writes the first
// account down and returns the list as it is then: it may have got others since the service started, or have been damaged.
func NewUserAccess(uids []uint32, record func(uid uint32) ([]uint32, error)) *CallerAccess {
	return &CallerAccess{allowedUIDs: slices.Clone(uids), recordUID: record}
}

// AdmitsUser says whether an account may connect at all, as the pipe's DACL does on Windows: root, and the listed accounts
// (every person's while none is listed). Another account does not even learn the status.
func (a *CallerAccess) AdmitsUser(uid uint32) bool {
	if uid == 0 {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.allowedUIDs) == 0 {
		return users.ValidUID(uid)
	}
	return slices.Contains(a.allowedUIDs, uid)
}

// TrustsUser is IsTrusted for macOS: app says that the caller's program is the window. An empty list takes the first
// account that comes with the window; from then on only the listed accounts are served.
func (a *CallerAccess) TrustsUser(uid uint32, app bool) (bool, error) {
	if !app || !users.ValidUID(uid) {
		return false, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var err error
	if len(a.allowedUIDs) == 0 {
		// It counts even when the write fails: the running service must not take a second account.
		a.allowedUIDs = []uint32{uid}
		if a.recordUID != nil {
			var list []uint32
			if list, err = a.recordUID(uid); len(list) > 0 {
				a.allowedUIDs = slices.Clone(list)
			}
		}
	}
	return slices.Contains(a.allowedUIDs, uid), err
}
