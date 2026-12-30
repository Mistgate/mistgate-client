package main

import (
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
		"KeepAlive.SuccessfulExit": "false", "ProgramArguments.0": "/Library/Mistgate/mistgate-clientd",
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

func TestAGroupWithMembersIsNotOurs(t *testing.T) {
	for record, want := range map[string]bool{
		"RecordName: _mistgate\nPrimaryGroupID: 499\n":               false,
		"GroupMembership:\nPrimaryGroupID: 499\n":                    false,
		"GroupMembership: me\nPrimaryGroupID: 499\n":                 true,
		"GroupMembership:\n me you\nPrimaryGroupID: 499\n":           true,
		"PrimaryGroupID: 499\nGroupMembers: ABCD-01\n":               true,
		"PrimaryGroupID: 499\nNestedGroups: ABCDEFAB-CDEF-ABCD-00\n": true,
	} {
		if got := groupHasMembers(record); got != want {
			t.Errorf("%q: %v, want %v", record, got, want)
		}
	}
}

func TestInstallIsRootsToDo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("it would really install")
	}
	if install(nil) == nil || uninstall() == nil {
		t.Fatal("an ordinary account may install or remove the service")
	}
}
