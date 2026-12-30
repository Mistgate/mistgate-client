package main

import (
	"os"
	"path/filepath"
	"slices"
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

func TestTheListOfAccountsIsNeverGivenAway(t *testing.T) {
	dir := t.TempDir()
	access, failed := accessFrom(dir)
	if failed || !access.AdmitsUser(501) || !access.AdmitsUser(502) {
		t.Fatal("without a list the first person cannot come")
	}
	if err := allowIn(dir, 501); err != nil { // `allow 501` while the service runs
		t.Fatal(err)
	}
	if trusted, err := access.TrustsUser(502, true); trusted || err != nil {
		t.Fatalf("502 got (%v, %v) after 501 was allowed", trusted, err)
	}
	if uids, err := users.ReadUIDs(dir); err != nil || !slices.Equal(uids, []uint32{501}) {
		t.Fatalf("the list is %v, %v, want 501", uids, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "users"), []byte("5O1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	later, _ := accessFrom(t.TempDir())
	if trusted, _ := later.TrustsUser(502, true); !trusted {
		t.Fatal("the first person is not taken")
	}
	spoilt := t.TempDir()
	later, _ = accessFrom(spoilt)
	if err := os.WriteFile(filepath.Join(spoilt, "users"), []byte("5O1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if trusted, err := later.TrustsUser(502, true); trusted || err == nil || later.AdmitsUser(502) {
		t.Fatalf("a list damaged since the start was taken for an empty one: %v, %v", trusted, err)
	}
	if access, failed = accessFrom(dir); !failed || access.AdmitsUser(501) || !access.AdmitsUser(0) {
		t.Fatal("a damaged list serves whoever comes")
	}
}
