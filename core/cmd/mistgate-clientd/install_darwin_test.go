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
		"AssociatedBundleIdentifiers.0": "net.mistgate.client",
		"ProgramArguments.1":            "run", "ProgramArguments.2": "-verify", "ProgramArguments.3": odd,
	} {
		out, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", path).CombinedOutput()
		if got := strings.TrimSuffix(string(out), "\n"); err != nil || got != want {
			t.Errorf("%s is %q, %v, want %q", key, got, err, want)
		}
	}
}

func TestTheGroupTakesAFreeNumberOfItsOwn(t *testing.T) {
	taken := gidsOf("wheel  0\n_a   499\nwith space 498\n_b\t496\n_mistgate 497\n\nodd\n", "_mistgate")
	if gid, err := freeGID(taken); err != nil || gid != 497 {
		t.Fatalf("got %d, %v, want 497", gid, err)
	}
	var full []int
	for gid := firstServiceGID; gid <= lastServiceGID; gid++ {
		full = append(full, gid)
	}
	if gid, err := freeGID(full); err == nil {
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
		"PrimaryGroupID: 498\n":                                         "refused", // another's too
		"PrimaryGroupID: 500\n":                                         "refused",
		"PrimaryGroupID: odd\n":                                         "refused",
		"GroupMembership: me\n":                                         "refused",
		"GroupMembership: me\nPrimaryGroupID: 499\n":                    "refused",
		"GroupMembership:\n me you\nPrimaryGroupID: 499\n":              "refused",
		"PrimaryGroupID: 499\nGroupMembers: ABCD-01\n":                  "refused",
		"PrimaryGroupID: 499\nNestedGroups: ABCDEFAB-CDEF-ABCD-00\n":    "refused",
	} {
		got := "missing"
		if made, err := ownGroup(record, []int{20, 498}); err != nil {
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
	run := func(script string) error { _, err := system("/bin/sh", "-c", script); return err }
	if !saidNo(run("exit 113"), 113, "no such") || !saidNo(run("echo no such thing; exit 3"), 113, "no such") {
		t.Error("an answer was not understood")
	}
	_, missing := system("/usr/bin/no-such-program", "")
	for name, err := range map[string]error{"another error": run("exit 5"), "killed at the end of the wait": run("echo no such; kill -9 $$"), "did not run": missing, "found": nil} {
		if saidNo(err, 113, "no such") {
			t.Errorf("%s was taken for an answer: %v", name, err)
		}
	}
}

// The real programs, on a machine that has no such service and no such group; both may be asked by anyone.
func TestTheSystemsOwnAnswers(t *testing.T) {
	if _, err := os.Stat(jobFile); err == nil {
		t.Skip("the service is installed here")
	}
	if loaded, err := jobLoaded(); err != nil || loaded {
		t.Errorf("launchctl: %v, %v", loaded, err)
	}
	if _, there, err := readGroup(); err != nil || there {
		t.Errorf("dscl: %v, %v", there, err)
	}
}

func TestInstallIsRootsToDo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("it would really install")
	}
	if in, out := install(nil), uninstall(nil); !errors.Is(in, errNotRoot) || !errors.Is(out, errNotRoot) {
		t.Fatalf("an ordinary account is not refused at once: %v, %v", in, out)
	}
}
