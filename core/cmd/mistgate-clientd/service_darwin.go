package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/ipc"
	"github.com/mistgate/mistgate-client/core/internal/safe"
	"github.com/mistgate/mistgate-client/core/internal/subs"
	"github.com/mistgate/mistgate-client/core/internal/users"
)

const accountWord = "uid"

// The folder is root's alone, as /Library itself is. Not in "/Library/Application Support": other installers open that one
// to administrators, and one of them could then put a folder there before the service does.
func defaultDataDir() string { return "/Library/Mistgate/data" }

// underLaunchd: the process is the installed service, not a program run from a terminal.
func underLaunchd() bool { return os.Geteuid() == 0 && os.Getppid() == 1 }

var nobodyButRoot = []uint32{0}

// openCallerAccess: a service that is not root is a developer's, and has no list. failed: there is a list, and it cannot
// be read. Then nobody but root is served: an empty list would give the service to whoever comes first.
func openCallerAccess(dataDir string) (access *ipc.CallerAccess, failed bool) {
	if os.Geteuid() != 0 {
		return nil, false
	}
	return accessFrom(dataDir)
}

func accessFrom(dataDir string) (access *ipc.CallerAccess, failed bool) {
	uids, err := users.ReadUIDs(dataDir)
	if err != nil {
		return ipc.NewUserAccess(nobodyButRoot, nil), true
	}
	return ipc.NewUserAccess(uids, func(uid uint32) ([]uint32, error) { return recordFirst(dataDir, uid) }), false
}

// recordFirst writes the account into a list that is still empty: an account that was allowed since is not written over,
// and a list that cannot be read any more is not an empty one.
func recordFirst(dataDir string, uid uint32) ([]uint32, error) {
	uids, err := users.ReadUIDs(dataDir)
	if err != nil {
		return nobodyButRoot, err
	}
	if len(uids) > 0 {
		return uids, nil
	}
	return users.ChangeUIDs(dataDir, func(uids []uint32) []uint32 {
		if len(uids) > 0 {
			return uids
		}
		return []uint32{uid}
	})
}

func allowAccount(account string) error {
	uid, valid := users.ParseUID(account)
	if !valid {
		return errors.New("invalid account uid")
	}
	if os.Geteuid() != 0 {
		return errNotRoot
	}
	lock, err := lockInstall()
	if err != nil {
		return err
	}
	defer lock.Close()
	return allowIn(defaultDataDir(), uid)
}

func allowIn(dataDir string, uid uint32) error {
	dataDir, err := subs.ClaimDirectoryForAdministrators(dataDir)
	if err != nil {
		return errors.New("the data directory could not be secured")
	}
	if _, err := users.ReadUIDs(dataDir); err != nil {
		return errors.New("cannot read allowed users")
	}
	if _, err := users.ChangeUIDs(dataDir, func(uids []uint32) []uint32 {
		if slices.Contains(uids, uid) {
			return uids
		}
		return append(uids, uid)
	}); err != nil {
		return errors.New("cannot write allowed users")
	}
	return nil
}

// runAsService: launchd runs a service as any program, in the foreground, and stops it with SIGTERM. True ends the
// program here: another service of root's is at work.
func runAsService(func(context.Context, <-chan time.Duration) error) (bool, error) {
	if os.Geteuid() != 0 {
		return false, nil
	}
	err := holdService()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	return err != nil, err
}

// serviceStderrTo: launchd leads the standard error nowhere unless told otherwise, so a caught panic's stack goes to the
// file. What the runtime says when it dies is there already (debug.SetCrashOutput).
func serviceStderrTo(file *os.File) {
	if underLaunchd() {
		safe.Out = file
	}
}
