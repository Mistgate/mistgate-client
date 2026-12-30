package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// plutil reads the job as launchd does.
func TestTheJobIsWhatLaunchdReads(t *testing.T) {
	const odd = `a <b> & "c" 'd'`
	job, err := jobOf("/Library/Mistgate/mistgate-clientd", []string{"-verify", odd})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "job.plist")
	if err := os.WriteFile(path, job, 0600); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"Label": "net.mistgate.clientd", "UserName": "root", "GroupName": "_mistgate", "RunAtLoad": "true",
		"KeepAlive.SuccessfulExit": "false", "ExitTimeOut": "10", "ProgramArguments.0": "/Library/Mistgate/mistgate-clientd",
		"ProgramArguments.1": "run", "ProgramArguments.2": "-verify", "ProgramArguments.3": odd,
	} {
		out, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", path).CombinedOutput()
		if got := strings.TrimSuffix(string(out), "\n"); err != nil || got != want {
			t.Errorf("%s is %q, %v, want %q", key, got, err, want)
		}
	}
}

func TestTheGroupTakesAFreeNumberOfItsOwn(t *testing.T) {
	if gid, err := freeGID("wheel  0\n_a   499\nwith space 498\n_b\t496\n\nodd\n"); err != nil || gid != 497 {
		t.Fatalf("got %d, %v, want 497", gid, err)
	}
	var full strings.Builder
	for gid := firstServiceGID; gid <= lastServiceGID; gid++ {
		full.WriteString("g " + string(rune('0'+gid/100)) + string(rune('0'+gid/10%10)) + string(rune('0'+gid%10)) + "\n")
	}
	if gid, err := freeGID(full.String()); err == nil {
		t.Fatalf("got %d where every number is taken", gid)
	}
}

func TestAGroupOfOthersIsNotOurs(t *testing.T) {
	for record, want := range map[string]string{
		"": "missing",
		"RecordName: _mistgate\nRecordType: dsRecTypeStandard:Groups\n": "missing", // an install was cut off
		"RecordName: _mistgate\nPrimaryGroupID: 499\n":                  "ours",
		"GroupMembership:\nPrimaryGroupID: 400\n":                       "ours",
		"PrimaryGroupID: 0\n":                                           "refused",
		"PrimaryGroupID: 20\n":                                          "refused", // staff: no account is written in it by name
		"PrimaryGroupID: 500\n":                                         "refused",
		"PrimaryGroupID: odd\n":                                         "refused",
		"GroupMembership: me\n":                                         "refused",
		"GroupMembership: me\nPrimaryGroupID: 499\n":                    "refused",
		"GroupMembership:\n me you\nPrimaryGroupID: 499\n":              "refused",
		"PrimaryGroupID: 499\nGroupMembers: ABCD-01\n":                  "refused",
		"PrimaryGroupID: 499\nNestedGroups: ABCDEFAB-CDEF-ABCD-00\n":    "refused",
	} {
		got := "missing"
		if made, err := ownGroup(record); err != nil {
			got = "refused"
		} else if made {
			got = "ours"
		}
		if got != want {
			t.Errorf("%q: %s, want %s", record, got, want)
		}
	}
}

func TestOnlyAnAnswerMeansThereIsNone(t *testing.T) {
	_, no := system("/usr/bin/false", "")
	_, missing := system("/usr/bin/no-such-program", "")
	_, killed := system("/bin/sh", "-c", "kill -9 $$") // as at the end of the wait
	if !saidNo(no) || saidNo(missing) || saidNo(killed) || saidNo(nil) {
		t.Fatalf("no: %v, missing: %v, killed: %v", saidNo(no), saidNo(missing), saidNo(killed))
	}
}

func TestInstallIsRootsToDo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("it would really install")
	}
	if in, out := install(nil), uninstall(); !errors.Is(in, errNotRoot) || !errors.Is(out, errNotRoot) {
		t.Fatalf("an ordinary account is not refused at once: %v, %v", in, out)
	}
}
