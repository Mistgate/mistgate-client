package main

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/mistgate/mistgate-client/core/internal/subs"
	"github.com/mistgate/mistgate-client/core/internal/users"
	"github.com/mistgate/mistgate-client/core/internal/version"
)

// What the window learns from the exit code; 1 is any other failure. ui/src-tauri/src/elevate_mac.pl has 70 to 74.
const (
	codeListDamaged    = 10 // the list of accounts serves nobody but root: the service is there all the same, and nobody was added
	codeNobodyThere    = 11 // no person has the screen, or not the one who asked: nobody to give the service to
	codeNotAllRemoved  = 12 // with -erase: the data is whole
	codeDataLeft       = 13 // the service is gone, its data is not, or not all of it
	codeVersionUnknown = 14 // a service is there, and which one cannot be told
)

const (
	lockFile = "/Library/Mistgate/install.lock"
	// held by a service of root's for as long as its process lives: the lock of the socket goes earlier, while the tunnel is
	// still brought down and the data written
	serviceLockFile = "/Library/Mistgate/service.lock"
	consoleFile     = "/dev/console"
	// the copies that elevate_mac.pl makes and takes away itself, unless it was killed
	copiedPrograms = ".mistgate-new.*"
)

// lockWait is more than one operation takes: the stop of a service alone may take 20 s.
const lockWait = 90 * time.Second

// lockInstall has one operation at a time: two would compare versions, stop the service and erase its data across each
// other. The file stays: with a new one in its place two would each have a lock. The lock itself ends with the process.
func lockInstall() (*os.File, error) {
	if err := subs.ClaimFolder(filepath.Dir(lockFile)); err != nil {
		return nil, fmt.Errorf("the service's folder could not be secured: %w", err)
	}
	return takeLock(lockFile, lockWait)
}

func takeLock(path string, wait time.Duration) (*os.File, error) {
	lock, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(wait); ; time.Sleep(100 * time.Millisecond) {
		err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) || time.Now().After(end) {
			_ = lock.Close()
			return nil, fmt.Errorf("%s is held by another: %w", filepath.Base(path), err)
		}
	}
}

// sweep takes away what operations that were cut off have left, by our own names only. A copied program may be another
// operation's that waits for the lock: only an old one goes.
func sweep() (failed error) {
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(programFile), tempFiles))
	jobs, _ := filepath.Glob(filepath.Join(filepath.Dir(jobFile), tempFiles))
	copies, _ := filepath.Glob(filepath.Join(filepath.Dir(programFile), copiedPrograms))
	for _, copied := range copies {
		if info, err := os.Lstat(copied); err == nil && time.Since(info.ModTime()) > time.Hour {
			left = append(left, copied)
		}
	}
	return removeFiles(append(left, jobs...))
}

func removeFiles(paths []string) (failed error) {
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

// forWhom takes "-for <uid>" off the beginning: the account that the window asks for. Without it, in a terminal, it is 0,
// and whoever has the screen is meant.
func forWhom(args []string) (uint32, []string, error) {
	if len(args) == 0 || args[0] != "-for" {
		return 0, args, nil
	}
	if len(args) > 1 {
		if uid, ok := users.ParseUID(args[1]); ok {
			return uid, args[2:], nil
		}
	}
	return 0, nil, errors.New("-for needs the number of a person's account")
}

// consoleUser is the person who has the screen. At the login window it is root's. The screen may have gone to another
// person since asked typed the password: that one gets nothing.
func consoleUser(console string, asked uint32) (uint32, error) {
	var stat syscall.Stat_t
	if err := syscall.Lstat(console, &stat); err != nil {
		return 0, codeError{err, codeNobodyThere}
	}
	if !users.ValidUID(stat.Uid) {
		return 0, codeError{errors.New("no person has the screen"), codeNobodyThere}
	}
	if asked != 0 && stat.Uid != asked {
		return 0, codeError{errors.New("another person has the screen now"), codeNobodyThere}
	}
	return stat.Uid, nil
}

// giveToConsole writes the person at the screen into the list: into an empty one, so that no other account of the Mac can
// be the first, or into any with add. Who that is, is asked under the list's lock, right before the write.
func giveToConsole(dataDir, console string, asked uint32, add bool) error {
	if _, err := users.ReadUIDs(dataDir); err != nil {
		return codeError{fmt.Errorf("the list of accounts: %w", err), codeListDamaged}
	}
	var nobody error
	_, err := users.ChangeUIDs(dataDir, func(uids []uint32) []uint32 {
		if len(uids) > 0 && !add {
			return uids
		}
		uid, err := consoleUser(console, asked)
		if nobody = err; err != nil || slices.Contains(uids, uid) {
			return uids
		}
		return append(uids, uid)
	})
	return errors.Join(nobody, err)
}

// allowConsole lets the person at the screen use the service, which reads its list when it starts.
func allowConsole(args []string) error {
	asked, rest, err := forWhom(args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return errors.New("usage: mistgate-clientd allow-console [-for <uid>]")
	}
	if os.Geteuid() != 0 {
		return errNotRoot
	}
	lock, err := lockInstall()
	if err != nil {
		return err
	}
	defer lock.Close()
	dataDir, err := subs.ClaimDirectoryForAdministrators(defaultDataDir())
	if err != nil {
		return err
	}
	if err := giveToConsole(dataDir, consoleFile, asked, true); err != nil {
		return err
	}
	return startJob()
}

type release struct{ major, minor, patch, dev int }

var releaseForm = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-dev\.(\d{1,6}))?$`)

func parseRelease(text string) (release, bool) {
	parts := releaseForm.FindStringSubmatch(text)
	if parts == nil {
		return release{}, false
	}
	number := func(i int) int { n, _ := strconv.Atoi(parts[i]); return n }
	parsed := release{number(1), number(2), number(3), math.MaxInt} // the release comes after its trial builds
	if parts[4] != "" {
		parsed.dev = number(4)
	}
	return parsed, true
}

func (a release) newerThan(b release) bool {
	return slices.Compare([]int{a.major, a.minor, a.patch, a.dev}, []int{b.major, b.minor, b.patch, b.dev}) > 0
}

// newerInstalled says whether the program at path is a later one than this. None there, and one from before the command
// "version", are not; when it cannot be told, nothing may be written over it.
func newerInstalled(path, own string) (bool, error) {
	unknown := func(err error) (bool, error) {
		return false, codeError{fmt.Errorf("the version of the installed service: %w", err), codeVersionUnknown}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return unknown(err)
	}
	if !info.Mode().IsRegular() {
		return unknown(errors.New("it is not a file"))
	}
	said, err := system(path, "version")
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 2 && strings.Contains(err.Error(), "usage: mistgate-clientd ") {
		return false, nil
	} else if err != nil {
		return unknown(err)
	}
	there, ok := parseRelease(strings.TrimSpace(said))
	this, okOwn := parseRelease(own)
	if !ok || !okOwn {
		return unknown(errors.New("it cannot be read"))
	}
	return there.newerThan(this), nil
}

func newerService() (bool, error) { return newerInstalled(programFile, version.Service) }

// held keeps locks until the process ends: a file that nothing points to is closed, and its lock goes.
var held []*os.File

// holdService is the service's word that it runs, for as long as it does.
func holdService() error {
	if err := subs.ClaimFolder(filepath.Dir(serviceLockFile)); err != nil {
		return err
	}
	lock, err := takeLock(serviceLockFile, 5*time.Second)
	held = append(held, lock)
	return err
}

// serviceGone asks past launchd: a service that runs holds this lock, whoever has started it. From here on none can start
// until this process ends.
func serviceGone(path string) error {
	lock, err := takeLock(path, 0)
	if err != nil {
		return fmt.Errorf("a service still runs: %w", err)
	}
	held = append(held, lock)
	return nil
}

// eraseData takes the directory away with all in it, and follows no link. One that another account could have put there is
// left alone.
func eraseData(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || owner.Uid != uint32(os.Geteuid()) {
		return errors.New("it is not the service's directory")
	}
	return os.RemoveAll(path)
}

// uninstall is the command: the removal of the service, and the data after it when the person has asked for that.
func uninstall(args []string) error {
	erase := slices.Equal(args, []string{"-erase"})
	if len(args) > 0 && !erase {
		return errors.New("usage: mistgate-clientd uninstall [-erase]")
	}
	if os.Geteuid() != 0 {
		return errNotRoot
	}
	lock, err := lockInstall()
	if err != nil {
		return err
	}
	defer lock.Close()
	return removeAll(erase, defaultDataDir(), removeService)
}

// removeAll erases the data only when the service has surely gone: a step that failed may have left it at work.
func removeAll(erase bool, dataDir string, remove func() error) error {
	if err := remove(); err != nil {
		return codeError{err, codeNotAllRemoved}
	}
	if !erase {
		return nil
	}
	if err := eraseData(dataDir); err != nil {
		return codeError{fmt.Errorf("the data: %w", err), codeDataLeft}
	}
	return nil
}
