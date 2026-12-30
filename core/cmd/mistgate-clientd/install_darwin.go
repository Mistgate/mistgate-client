package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/ipc"
	"github.com/mistgate/mistgate-client/core/internal/subs"
)

// The service does not run from the app: whoever may replace the app would get root with it. Its program is a copy in a
// folder where only root can make a name.
const (
	serviceLabel = "net.mistgate.clientd"
	serviceGroup = "_mistgate" // the service's sockets are known to the packet filter by it
	programFile  = "/Library/Mistgate/mistgate-clientd"
	jobFile      = "/Library/LaunchDaemons/" + serviceLabel + ".plist"
)

// The groups of the system's services are below 500, and 400 to 499 is where other programs put theirs.
const (
	firstServiceGID = 400
	lastServiceGID  = 499
)

var errNotRoot = errors.New("root rights required")

// install puts this program in its place, over an earlier one, and has launchd run it with args now and at every start
// of the Mac.
func install(args []string) error {
	if os.Geteuid() != 0 {
		return errNotRoot
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := subs.ClaimFolder(filepath.Dir(programFile)); err != nil {
		return fmt.Errorf("the service's folder could not be secured: %w", err)
	}
	program, err := os.Open(self) // which may be the installed one
	if err != nil {
		return err
	}
	defer program.Close()
	job, err := jobOf(programFile, args)
	if err != nil {
		return err
	}
	if err := ensureGroup(); err != nil {
		return fmt.Errorf("the service's group: %w", err)
	}
	if err := putFile(programFile, program, 0755); err != nil {
		return err
	}
	if err := putFile(jobFile, bytes.NewReader(job), 0644); err != nil {
		return err
	}
	// an earlier service has run on from its old file: until here a failure leaves it at work
	if err := stopJob(); err != nil {
		return err
	}
	// a job that was switched off stays off through a new start of it
	if _, err := system("/bin/launchctl", "enable", "system/"+serviceLabel); err != nil {
		return err
	}
	_, err = system("/bin/launchctl", "bootstrap", "system", jobFile)
	return err
}

// uninstall works with a service that is dead or was never started, and goes on after a step that failed. The data
// (subscriptions, settings, the list of accounts) stays, as on Windows.
func uninstall() error {
	if os.Geteuid() != 0 {
		return errNotRoot
	}
	failed := stopJob()
	for _, path := range []string{jobFile, programFile, markFile, ipc.SocketPath, ipc.SocketPath + ".lock"} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}
	if _, err := groupID(); err == nil {
		_, err = system("/usr/bin/dscl", ".", "-delete", "/Groups/"+serviceGroup)
		failed = errors.Join(failed, err)
	}
	return failed
}

type plistDict []any // keys and values by turns

func jobOf(program string, args []string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n" + `<plist version="1.0">`)
	err := writePlist(&b, plistDict{
		"Label", serviceLabel,
		"ProgramArguments", append([]string{program, "run"}, args...),
		"UserName", "root",
		"GroupName", serviceGroup,
		"RunAtLoad", true,
		// after a crash and an error, not after a stop; launchd itself waits 10 s between two starts
		"KeepAlive", plistDict{"SuccessfulExit", false},
		"ProcessType", "Interactive", // the network of the whole Mac goes through it: not to be slowed down as a background job
	})
	b.WriteString("</plist>\n")
	return b.Bytes(), err
}

func writePlist(b *bytes.Buffer, value any) error {
	text := func(tag, s string) error {
		b.WriteString("<" + tag + ">")
		err := xml.EscapeText(b, []byte(s))
		b.WriteString("</" + tag + ">")
		return err
	}
	switch v := value.(type) {
	case string:
		return text("string", v)
	case bool:
		b.WriteString("<" + strconv.FormatBool(v) + "/>")
	case []string:
		b.WriteString("<array>")
		for _, s := range v {
			if err := text("string", s); err != nil {
				return err
			}
		}
		b.WriteString("</array>")
	case plistDict:
		b.WriteString("<dict>")
		for i := 0; i+1 < len(v); i += 2 {
			if err := text("key", v[i].(string)); err != nil {
				return err
			}
			if err := writePlist(b, v[i+1]); err != nil {
				return err
			}
		}
		b.WriteString("</dict>")
	}
	return nil
}

// putFile replaces a file whole; what is there stays until the new one is on the disk.
func putFile(path string, from io.Reader, mode os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".mistgate-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = io.Copy(temp, from)
	err = errors.Join(err, temp.Chown(0, 0), temp.Chmod(mode), temp.Sync(), temp.Close())
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// stopJob ends when the service is gone: it brings the tunnel down on its way out.
func stopJob() error {
	if !jobLoaded() {
		return nil
	}
	_, err := system("/bin/launchctl", "bootout", "system/"+serviceLabel)
	for range 100 { // bootout may answer before the end, with an error that says so
		if !jobLoaded() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.Join(errors.New("the service does not stop"), err)
}

func jobLoaded() bool {
	_, err := system("/bin/launchctl", "print", "system/"+serviceLabel)
	return err == nil
}

// ensureGroup makes the service's group. One that is there is used when nobody is in it: its members' programs would pass
// the packet filter as the service does.
func ensureGroup() error {
	if gid, err := groupID(); err == nil {
		if gid == 0 {
			return errors.New("it is root's own")
		}
		out, err := system("/usr/bin/dscl", ".", "-read", "/Groups/"+serviceGroup)
		if err != nil {
			return err
		}
		if groupHasMembers(out) {
			return errors.New("it has members")
		}
		return nil
	}
	out, err := system("/usr/bin/dscl", ".", "-list", "/Groups", "PrimaryGroupID")
	if err != nil {
		return err
	}
	gid, err := freeGID(out)
	if err != nil {
		return err
	}
	if _, err = system("/usr/bin/dscl", ".", "-create", "/Groups/"+serviceGroup); err == nil {
		_, err = system("/usr/bin/dscl", ".", "-create", "/Groups/"+serviceGroup, "PrimaryGroupID", strconv.Itoa(gid))
	}
	if err != nil {
		_, _ = system("/usr/bin/dscl", ".", "-delete", "/Groups/"+serviceGroup)
	}
	return err
}

func groupID() (int, error) {
	out, err := system("/usr/bin/dscl", ".", "-read", "/Groups/"+serviceGroup, "PrimaryGroupID")
	if err != nil {
		return 0, err
	}
	_, number, _ := strings.Cut(out, ":")
	return strconv.Atoi(strings.TrimSpace(number))
}

func groupHasMembers(record string) bool {
	record = strings.ReplaceAll(record, "\n ", " ") // a long value stands on a line of its own, after a space
	for _, line := range strings.Split(record, "\n") {
		key, value, _ := strings.Cut(line, ":")
		if (key == "GroupMembership" || key == "GroupMembers" || key == "NestedGroups") && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

// freeGID reads the list "name  number" of all the groups.
func freeGID(list string) (int, error) {
	var taken []int
	for _, line := range strings.Split(list, "\n") {
		if fields := strings.Fields(line); len(fields) > 1 {
			if gid, err := strconv.Atoi(fields[len(fields)-1]); err == nil {
				taken = append(taken, gid)
			}
		}
	}
	for gid := lastServiceGID; gid >= firstServiceGID; gid-- {
		if !slices.Contains(taken, gid) {
			return gid, nil
		}
	}
	return 0, errors.New("no free number for it")
}

// system runs a program of macOS by its full path and with nothing from the caller's environment.
func system(program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	cmd.Dir = "/"
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", filepath.Base(program), args[0], err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
