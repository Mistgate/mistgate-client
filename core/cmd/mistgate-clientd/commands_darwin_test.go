package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/users"
)

func write(t *testing.T, path, text string, mode os.FileMode) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestALaterServiceIsKnownByItsAnswer(t *testing.T) {
	dir := t.TempDir()
	for script, want := range map[string]string{
		"echo 0.1.15":       "same or earlier",
		"echo 0.1.14":       "same or earlier",
		"echo 0.1.9":        "same or earlier",
		"echo 0.1.15-dev.9": "same or earlier",
		"echo 0.1.16-dev.1": "later",
		"echo 0.1.16":       "later",
		"echo 0.10.0":       "later",
		"echo 1.0.0":        "later",
		"echo usage: mistgate-clientd run '|' install >&2; exit 2": "same or earlier", // from before the question
		"echo usage: mistgate-clientd run; exit 1":                 "unknown",
		"echo no such flag; exit 2":                                "unknown",
		"echo 9.9":                                                 "unknown",
		"echo 0.1.16-other":                                        "unknown",
		"echo 0.1.14; echo 0.1.16":                                 "unknown",
		"exit 0":                                                   "unknown",
		"kill -9 $$":                                               "unknown",
	} {
		newer, err := newerInstalled(write(t, filepath.Join(dir, "clientd"), "#!/bin/sh\n"+script+"\n", 0700), "0.1.15")
		got := "same or earlier"
		if err != nil {
			got = "unknown"
			if newer || codeOf(err) != codeVersionUnknown {
				t.Errorf("%q: %v with the code %d", script, newer, codeOf(err))
			}
		} else if newer {
			got = "later"
		}
		if got != want {
			t.Errorf("%q: %s, want %s (%v)", script, got, want, err)
		}
	}
	if newer, err := newerInstalled(filepath.Join(dir, "none"), "0.1.15"); newer || err != nil {
		t.Errorf("none there: %v, %v", newer, err)
	}
	if _, err := newerInstalled(dir, "0.1.15"); codeOf(err) != codeVersionUnknown {
		t.Errorf("a folder in its place: %v", err)
	}
}

func TestOneOperationAtATime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "install.lock")
	first, err := takeLock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := takeLock(path, 200*time.Millisecond); err == nil {
		t.Fatal("two have the lock")
	}
	time.AfterFunc(300*time.Millisecond, func() { first.Close() })
	second, err := takeLock(path, 10*time.Second)
	if err != nil {
		t.Fatalf("the next one did not get its turn: %v", err)
	}
	second.Close()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := takeLock(link, 0); err == nil {
		t.Fatal("a link was taken for the lock")
	}
}

func TestTheFirstAccountIsThePersonAtTheScreen(t *testing.T) {
	if os.Geteuid() < 500 {
		t.Skip("needs a person's account")
	}
	me, dir, screen := uint32(os.Geteuid()), t.TempDir(), filepath.Join(t.TempDir(), "console")
	const nobody = "/dev/null" // root's, as the screen is at the login window
	list := func() []uint32 {
		uids, err := users.ReadUIDs(dir)
		if err != nil {
			t.Fatal(err)
		}
		return uids
	}
	for _, console := range []string{nobody, filepath.Join(dir, "none")} {
		if err := giveToConsole(dir, console, 0, false); codeOf(err) != codeNobodyThere || len(list()) != 0 {
			t.Fatalf("%s: %v, the list is %v", console, err, list())
		}
	}
	write(t, screen, "", 0600)
	if err := giveToConsole(dir, screen, 0, false); err != nil || !slices.Equal(list(), []uint32{me}) {
		t.Fatalf("%v, the list is %v", err, list())
	}

	// a list with an account in it stays, whoever has the screen, until the person asks to be added
	write(t, filepath.Join(dir, "users"), "4242\n", 0600)
	for _, console := range []string{nobody, screen} {
		if err := giveToConsole(dir, console, 0, false); err != nil || !slices.Equal(list(), []uint32{4242}) {
			t.Fatalf("%s: %v, the list is %v", console, err, list())
		}
	}
	if err := giveToConsole(dir, nobody, 0, true); codeOf(err) != codeNobodyThere {
		t.Fatalf("nobody was added: %v", err)
	}
	for range 2 {
		if err := giveToConsole(dir, screen, 0, true); err != nil || !slices.Equal(list(), []uint32{4242, me}) {
			t.Fatalf("%v, the list is %v", err, list())
		}
	}

	// the screen went to another person after the one who asked typed the password
	for before, add := range map[string]bool{"": false, "4242\n": true} {
		write(t, filepath.Join(dir, "users"), before, 0600)
		if before == "" {
			if err := os.Remove(filepath.Join(dir, "users")); err != nil {
				t.Fatal(err)
			}
		}
		was := list()
		if err := giveToConsole(dir, screen, me+1, add); codeOf(err) != codeNobodyThere || !slices.Equal(list(), was) {
			t.Fatalf("another person got the service: %v, the list is %v", err, list())
		}
		if err := giveToConsole(dir, screen, me, add); err != nil || !slices.Equal(list(), append(was, me)) {
			t.Fatalf("the one who asked did not: %v, the list is %v", err, list())
		}
	}

	write(t, filepath.Join(dir, "users"), "damaged\n", 0600)
	for _, add := range []bool{false, true} {
		if err := giveToConsole(dir, screen, 0, add); codeOf(err) != codeListDamaged {
			t.Fatalf("a damaged list: %v", err)
		}
	}
	if kept, _ := os.ReadFile(filepath.Join(dir, "users")); string(kept) != "damaged\n" {
		t.Fatalf("a damaged list was written over: %q", kept)
	}
}

func TestDataGoesOnlyAfterTheService(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may erase what is held")
	}
	outside := write(t, filepath.Join(t.TempDir(), "outside"), "", 0600)
	made := func() string {
		data := filepath.Join(t.TempDir(), "data")
		if err := errors.Join(os.MkdirAll(filepath.Join(data, "deep"), 0700), os.Symlink(filepath.Dir(outside), filepath.Join(data, "deep", "link"))); err != nil {
			t.Fatal(err)
		}
		return data
	}
	there := func(path string) bool { _, err := os.Lstat(path); return err == nil }
	gone, stays := func() error { return nil }, func() error { return codeError{errors.New("it runs"), 99} }

	data := made()
	if err := removeAll(true, data, stays); codeOf(err) != codeNotAllRemoved || !there(filepath.Join(data, "deep", "link")) {
		t.Fatalf("the service may still run: %v", err)
	}
	if err := removeAll(false, data, gone); err != nil || !there(data) {
		t.Fatalf("nobody asked to erase: %v", err)
	}
	if err := removeAll(true, data, gone); err != nil || there(data) {
		t.Fatalf("it was asked to erase: %v", err)
	}
	if err := removeAll(true, data, gone); err != nil || !there(outside) {
		t.Fatalf("again: %v, what a link leads to is there: %v", err, there(outside))
	}

	link := filepath.Join(t.TempDir(), "data")
	if err := os.Symlink(made(), link); err != nil {
		t.Fatal(err)
	}
	if err := removeAll(true, link, gone); codeOf(err) != codeDataLeft || !there(filepath.Join(link, "deep")) {
		t.Fatalf("a link in the data's place: %v", err)
	}
	held := made()
	if err := os.Chmod(filepath.Join(held, "deep"), 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Join(held, "deep"), 0700)
	if err := removeAll(true, held, gone); codeOf(err) != codeDataLeft {
		t.Fatalf("data that cannot be erased: %v", err)
	}
}

func TestAServiceThatHoldsItsLockRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "service.lock")
	letGo := func() {
		for _, lock := range held {
			lock.Close()
		}
		held = nil
	}
	defer letGo()
	if err := serviceGone(path); err != nil {
		t.Fatalf("no lock at all: %v", err)
	}
	letGo()
	lock, err := takeLock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := serviceGone(path); err == nil {
		t.Fatal("a service that runs was taken for gone")
	}
	lock.Close()
	if err := serviceGone(path); err != nil {
		t.Fatalf("a lock that nobody holds: %v", err)
	}
	runtime.GC()
	if _, err := takeLock(path, 0); err == nil {
		t.Fatal("a service could start while its data is erased")
	}
}

func TestTheCodeIsOurOwnOnly(t *testing.T) {
	_, other := system("/bin/sh", "-c", "exit 13") // a program of macOS that ended so says nothing about the data
	for want, err := range map[int]error{
		1:               fmt.Errorf("x: %w", other),
		codeListDamaged: errors.Join(other, codeError{other, codeListDamaged}),
		codeDataLeft:    fmt.Errorf("x: %w", codeError{other, codeDataLeft}),
	} {
		if got := codeOf(err); got != want {
			t.Errorf("%v: %d, want %d", err, got, want)
		}
	}
}

func TestWhomTheServiceIsFor(t *testing.T) {
	for _, c := range []struct {
		args, rest []string
		uid        uint32
	}{
		{nil, nil, 0},
		{[]string{"-fake"}, []string{"-fake"}, 0},
		{[]string{"-for", "501"}, []string{}, 501},
		{[]string{"-for", "501", "-fake"}, []string{"-fake"}, 501},
	} {
		if uid, rest, err := forWhom(c.args); err != nil || uid != c.uid || !slices.Equal(rest, c.rest) {
			t.Errorf("%q: %d, %q, %v", c.args, uid, rest, err)
		}
	}
	for _, args := range [][]string{{"-for"}, {"-for", ""}, {"-for", "0"}, {"-for", "499"}, {"-for", "+501"}, {"-for", "501;id"}} {
		if _, _, err := forWhom(args); err == nil {
			t.Errorf("%q was taken", args)
		}
	}
}
