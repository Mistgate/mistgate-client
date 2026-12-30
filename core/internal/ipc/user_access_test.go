package ipc

import (
	"errors"
	"slices"
	"testing"
)

func TestTheWindowOnMacOSIsKnownByItsPlace(t *testing.T) {
	const service = "/Library/Mistgate/mistgate-clientd"
	for _, c := range []struct {
		name, caller, service, development string
		want                               bool
	}{
		{"the installed app", macApp, service, "", true},
		{"beside the service", "/opt/build/mistgate", "/opt/build/mistgate-clientd", "", true},
		{"named by a developer", "/opt/ui/target/debug/mistgate", "/opt/build/mistgate-clientd", "/opt/ui/target/debug/mistgate", true},
		{"the same name elsewhere", "/Users/me/mistgate", service, "", false},
		{"below the service's folder", "/opt/build/x/mistgate", "/opt/build/mistgate-clientd", "", false},
		{"another program of the bundle", "/Applications/Mistgate.app/Contents/MacOS/other", service, "", false},
		{"another program beside the service", "/opt/build/sh", "/opt/build/mistgate-clientd", "", false},
		{"a path that climbs", "/Applications/x/../Mistgate.app/Contents/MacOS/mistgate", service, "", false},
		{"no path", "", service, "", false},
		{"a relative path", "mistgate", "mistgate-clientd", "", false},
	} {
		if got := isMacApp(c.caller, c.service, c.development); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTheFirstAccountWithTheWindowIsRecorded(t *testing.T) {
	var saved []uint32
	access := NewUserAccess(nil, func(uid uint32) ([]uint32, error) { saved = append(saved, uid); return nil, errors.New("disk full") })
	for _, c := range []struct {
		name string
		uid  uint32
		app  bool
	}{{"another program", 501, false}, {"root", 0, true}, {"a system account", 65, true}, {"nobody", 4294967294, true}} {
		if trusted, err := access.TrustsUser(c.uid, c.app); trusted || err != nil {
			t.Fatalf("%s came first and got (%v, %v)", c.name, trusted, err)
		}
	}
	if len(saved) != 0 {
		t.Fatalf("a refused caller was recorded: %v", saved)
	}
	if trusted, err := access.TrustsUser(501, true); !trusted || err == nil {
		t.Fatalf("the first account got (%v, %v), want it trusted and the failed write told", trusted, err)
	}
	if trusted, _ := access.TrustsUser(502, true); trusted {
		t.Fatal("a second account was taken after a failed write")
	}
	if trusted, err := access.TrustsUser(501, true); !trusted || err != nil {
		t.Fatalf("the recorded account got (%v, %v) the second time", trusted, err)
	}
	if !slices.Equal(saved, []uint32{501}) {
		t.Fatalf("saved %v, want 501 once", saved)
	}
}

func TestAnAccountAllowedSinceTheStartIsNotPushedOut(t *testing.T) {
	access := NewUserAccess(nil, func(uint32) ([]uint32, error) { return []uint32{501}, nil }) // `allow 501` came first
	if trusted, err := access.TrustsUser(502, true); trusted || err != nil || access.AdmitsUser(502) {
		t.Fatalf("502 got (%v, %v), want it refused: the list has 501", trusted, err)
	}
	if trusted, _ := access.TrustsUser(501, true); !trusted {
		t.Fatal("the allowed account is not served")
	}
}

func TestAnAccountThatIsNotListedMayNotConnect(t *testing.T) {
	empty, listed := NewUserAccess(nil, nil), NewUserAccess([]uint32{501}, nil)
	for uid, want := range map[uint32][2]bool{0: {true, true}, 65: {false, false}, 501: {true, true}, 502: {true, false}, 4294967294: {false, false}} {
		if got := [2]bool{empty.AdmitsUser(uid), listed.AdmitsUser(uid)}; got != want {
			t.Errorf("account %d: %v with an empty list and with 501 on it, want %v", uid, got, want)
		}
	}
	if _, err := empty.TrustsUser(501, true); err != nil || empty.AdmitsUser(502) {
		t.Error("the second account may connect after the first was recorded")
	}
}

func TestOnlyListedAccountsAreServed(t *testing.T) {
	access := NewUserAccess([]uint32{0, 502, 503}, func(uint32) ([]uint32, error) {
		t.Fatal("a list that is there was written over")
		return nil, nil
	})
	for uid, want := range map[uint32]bool{0: false, 501: false, 502: true, 503: true} {
		if trusted, _ := access.TrustsUser(uid, true); trusted != want {
			t.Errorf("account %d: %v, want %v", uid, trusted, want)
		}
	}
	if trusted, _ := access.TrustsUser(502, false); trusted {
		t.Error("another program of a listed account was trusted")
	}
}
