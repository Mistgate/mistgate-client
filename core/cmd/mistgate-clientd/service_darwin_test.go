package main

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/users"
)

func TestACrashIsKnownOnlyWithinOneStartOfTheMac(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	run, last := beginRunIn(path, "boot-1")
	if last.crashed {
		t.Fatal("a first start was taken for a crash")
	}
	run.up(true)
	_, last = beginRunIn(path, "boot-1") // the run before was killed
	if !last.crashed || !last.bypass {
		t.Fatalf("a killed service left %+v, want a crash with the bypass up", last)
	}
	if _, last = beginRunIn(path, "boot-2"); last.crashed {
		t.Fatal("a restart of the Mac was taken for a crash")
	}
	run, _ = beginRunIn(path, "boot-2")
	run.stopped()
	if _, last = beginRunIn(path, "boot-2"); last.crashed {
		t.Fatal("a stopped service was taken for a crashed one")
	}
	if err := os.WriteFile(path, []byte(`{"boot":"boot-2","mark":{"ali`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, last = beginRunIn(path, "boot-2"); last.crashed {
		t.Fatal("a cut file was taken for a crash")
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Fatalf("%d files are left, want the mark alone", len(files))
	}
}

func TestTimeSinceTheStartOfTheMac(t *testing.T) {
	first := sinceBoot()
	time.Sleep(20 * time.Millisecond)
	if second := sinceBoot(); first <= 0 || second-first < 20*time.Millisecond || second-first > 10*time.Second {
		t.Fatalf("%v, then %v after 20 ms", first, second)
	}
}

func TestTheZoneIsReadFromTheSystemsLink(t *testing.T) {
	if zone := zoneOf("/var/db/timezone/zoneinfo/Asia/Tokyo"); zone.String() != "Asia/Tokyo" {
		t.Fatalf("got %v", zone)
	}
	for _, target := range []string{"", "/etc/other", "/var/db/timezone/zoneinfo/No/Such"} {
		if zone := zoneOf(target); zone != time.Local {
			t.Errorf("%q gave %v, want the zone Go has", target, zone)
		}
	}
}

func TestAllowAddsAnAccountOnce(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "data")
	for _, uid := range []uint32{501, 502, 501} {
		if err := allowIn(directory, uid); err != nil {
			t.Fatal(err)
		}
	}
	if uids, err := users.ReadUIDs(directory); err != nil || !slices.Equal(uids, []uint32{501, 502}) {
		t.Fatalf("the list is %v, %v", uids, err)
	}
	for _, account := range []string{"0", "me", "S-1-5-21-1-2-3-1000"} {
		if err := allowAccount(account); err == nil {
			t.Errorf("%q was allowed", account)
		}
	}
}

// The data directory is safe because only root can make a name beside it.
func TestOnlyRootCanMakeANameWhereTheDataIs(t *testing.T) {
	info, err := os.Lstat("/Library")
	if err != nil {
		t.Fatal(err)
	}
	if owner := info.Sys().(*syscall.Stat_t).Uid; !info.IsDir() || owner != 0 || info.Mode().Perm()&0022 != 0 {
		t.Fatalf("/Library is %v of account %d", info.Mode(), owner)
	}
}
