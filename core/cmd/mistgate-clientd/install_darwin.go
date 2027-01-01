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

	"github.com/mistgate/mistgate-client/core/internal/firewall"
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

// tempFiles are putFile's: a file that is not whole yet.
const tempFiles = ".mistgate-*.tmp"

// jobStopWait is what launchd gives the service to bring the tunnel down before it kills it.
const jobStopWait = 10 * time.Second

var errNotRoot = errors.New("root rights required")

// install puts this program in its place, over an earlier one, and has launchd run it with args now and at every start
// of the Mac. A later service that is there stays and is started again. An empty list of accounts gets the person at the
// screen before the service starts.
func install(args []string) error {
	asked, args, err := forWhom(args)
	if err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return errNotRoot
	}
	for _, arg := range args {
		if name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "="); strings.HasPrefix(arg, "-") && name == "data" {
			return errors.New("an installed service has its data in " + defaultDataDir()) // where its first account is written, and -erase looks
		}
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	lock, err := lockInstall()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := sweep(); err != nil {
		return err
	}
	newer, err := newerService()
	if err != nil {
		return err
	}
	dataDir, err := subs.ClaimDirectoryForAdministrators(defaultDataDir())
	if err != nil {
		return err
	}
	// with a damaged list the service still has to come: it is told of at the end
	list := giveToConsole(dataDir, consoleFile, asked, false)
	if list != nil && codeOf(list) != codeListDamaged {
		return list
	}
	if err := ensureGroup(); err != nil {
		return fmt.Errorf("the service's group: %w", err)
	}
	if !newer {
		err = putService(self, args)
	} else if _, missing := os.Lstat(jobFile); errors.Is(missing, fs.ErrNotExist) { // the later one's install was cut off
		err = putJob(args)
	}
	if err != nil {
		return err
	}
	if err := startJob(); err != nil { // before the list: its code says that the service has started
		return err
	}
	return list
}

func putService(self string, args []string) error {
	program, err := os.Open(self) // which may be the installed one
	if err != nil {
		return err
	}
	defer program.Close()
	if err := putFile(programFile, program, 0755); err != nil {
		return err
	}
	return putJob(args)
}

func putJob(args []string) error {
	job, err := jobOf(programFile, args)
	if err != nil {
		return err
	}
	return putFile(jobFile, bytes.NewReader(job), 0644)
}

// startJob has launchd run the service anew.
func startJob() error {
	// a job that was switched off stays off through a new start of it
	if _, err := system("/bin/launchctl", "enable", "system/"+serviceLabel); err != nil {
		return err
	}
	// an earlier service has run on from its old file: until here a failure leaves it at work
	if err := stopJob(); err != nil {
		return err
	}
	_, err := system("/bin/launchctl", "bootstrap", "system", jobFile)
	return err
}

// removeService works with a service that is dead or was never started, and goes on after a step that failed. The data
// (subscriptions, settings, the list of accounts) stays, as on Windows.
func removeService() error {
	// the rules of a service that died may still hold the network closed. Only ours go, PF stays as others have it
	stopped := errors.Join(stopJob(), serviceGone(serviceLockFile), serviceGone(ipc.SocketPath+".lock"))
	failed := errors.Join(stopped, firewall.NewPFGuard().Remove(), removeFiles([]string{jobFile, programFile, markFile}), sweep())
	if stopped == nil { // while one runs, its lock is what the next removal knows it by
		failed = errors.Join(failed, removeFiles([]string{ipc.SocketPath, ipc.SocketPath + ".lock"}))
	}
	record, there, err := readGroup()
	failed = errors.Join(failed, err)
	if _, foreign := ownGroup(record, nil); foreign != nil {
		fmt.Fprintf(os.Stderr, "the group %s is left as it is: %v\n", serviceGroup, foreign)
	} else if there {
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
		"AssociatedBundleIdentifiers", []string{"net.mistgate.client"}, // Login Items then has it under the name of the app, when one team has signed both
		"ProgramArguments", append([]string{program, "run"}, args...),
		"UserName", "root",
		"GroupName", serviceGroup,
		"RunAtLoad", true,
		// after a crash and an error, not after a stop; launchd itself waits 10 s between two starts
		"KeepAlive", plistDict{"SuccessfulExit", false},
		"ExitTimeOut", int(jobStopWait.Seconds()),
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
	case int:
		return text("integer", strconv.Itoa(v))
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
	temp, err := os.CreateTemp(filepath.Dir(path), tempFiles)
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
	if loaded, err := jobLoaded(); err != nil || !loaded {
		return err
	}
	_, err := system("/bin/launchctl", "bootout", "system/"+serviceLabel)
	for end := time.Now().Add(2 * jobStopWait); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		// bootout may answer before the end, with an error that says so
		if loaded, err := jobLoaded(); err == nil && !loaded {
			return nil
		}
	}
	return errors.Join(errors.New("the service does not stop"), err)
}

func jobLoaded() (bool, error) {
	_, err := system("/bin/launchctl", "print", "system/"+serviceLabel)
	if saidNo(err, 113, "Could not find service") {
		return false, nil
	}
	return err == nil, err
}

// saidNo tells "there is no such thing" from a program that failed, did not run or did not answer in time.
func saidNo(err error, code int, words string) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() > 0 && (exit.ExitCode() == code || strings.Contains(err.Error(), words))
}

// ensureGroup makes the service's group, or finishes one that was left without a number.
func ensureGroup() error {
	record, _, err := readGroup()
	if err != nil {
		return err
	}
	groups, err := system("/usr/bin/dscl", ".", "-list", "/Groups", "PrimaryGroupID")
	if err != nil {
		return err
	}
	accounts, err := system("/usr/bin/dscl", ".", "-list", "/Users", "PrimaryGroupID")
	if err != nil {
		return err
	}
	taken := append(gidsOf(groups, serviceGroup), gidsOf(accounts, "")...) // the service has no account: one of its name is another's
	if made, err := ownGroup(record, taken); err != nil || made {
		return err
	}
	gid, err := freeGID(taken)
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

func readGroup() (record string, there bool, err error) {
	record, err = system("/usr/bin/dscl", ".", "-read", "/Groups/"+serviceGroup)
	if saidNo(err, 56, "eDSRecordNotFound") {
		return "", false, nil
	}
	return record, err == nil, err
}

// ownGroup says whether the group is there with its number. Anyone else's is refused: the programs of its members, or of
// those whose number it shares, would pass the packet filter as the service does.
func ownGroup(record string, taken []int) (made bool, err error) {
	if groupHasMembers(record) {
		return false, errors.New("it has members")
	}
	for _, line := range strings.Split(record, "\n") {
		number, ok := strings.CutPrefix(line, "PrimaryGroupID:")
		if !ok {
			continue
		}
		number = strings.TrimSpace(number)
		if gid, err := strconv.Atoi(number); err != nil || gid < firstServiceGID || gid > lastServiceGID {
			return false, errors.New("its number is not one of a service: " + number)
		} else if slices.Contains(taken, gid) {
			return false, errors.New("others have its number: " + number)
		}
		return true, nil
	}
	return false, nil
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

// gidsOf reads dscl's list "name  number", without the one named except.
func gidsOf(list, except string) (gids []int) {
	for _, line := range strings.Split(list, "\n") {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] != except {
			if gid, err := strconv.Atoi(fields[len(fields)-1]); err == nil {
				gids = append(gids, gid)
			}
		}
	}
	return gids
}

func freeGID(taken []int) (int, error) {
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
