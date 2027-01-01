//go:build darwin

/* SPDX-License-Identifier: MIT
 *
 * Mistgate's macOS kill switch: the real pfctl runner and the token's file (see README.md here).
 */

package firewall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type execPFRunner struct{}

// Run executes /sbin/pfctl with LC_ALL=C, so the messages the guard looks for are in English.
func (execPFRunner) Run(stdin string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/sbin/pfctl", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	cmd.Dir = "/"
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// pfTokenFile is in the service's own folder, where only root can make a name.
const pfTokenFile = "/Library/Mistgate/pf.json"

type pfTokenFileStore struct{ path, boot string }

type savedPFToken struct {
	Boot  string `json:"boot"` // a token is of one start of the system, as PF's references are
	Token string `json:"token"`
}

var pfTokenDigits = regexp.MustCompile(`^[0-9]+$`)

func (s pfTokenFileStore) Load() string {
	var saved savedPFToken
	data, err := os.ReadFile(s.path)
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Boot != s.boot || !pfTokenDigits.MatchString(saved.Token) {
		return ""
	}
	return saved.Token
}

// Save replaces the file whole: the service may be killed at any moment.
func (s pfTokenFileStore) Save(token string) error {
	if token == "" {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, _ := json.Marshal(savedPFToken{Boot: s.boot, Token: token})
	temp, err := os.CreateTemp(filepath.Dir(s.path), ".mistgate-*.tmp") // mode 0600
	if err != nil {
		return err
	}
	_, err = temp.Write(data)
	if err = errors.Join(err, temp.Close()); err == nil {
		err = os.Rename(temp.Name(), s.path)
	}
	if err != nil {
		_ = os.Remove(temp.Name())
	}
	return err
}

// LogPast writes down whether macOS may still begin connections past PF, and how many there are: for the journal alone,
// nothing is decided by it and nothing is changed. Only a number: whose they are and where they go is not our business.
func LogPast(ctx context.Context, when string) {
	begins, open := past(ctx)
	slog.Info("connections past the packet filter", "when", when, "macos_begins_new", begins, "open", open)
}

func past(ctx context.Context) (begins, open string) {
	begins, open = "unknown", "unknown"
	if v, err := unix.SysctlUint32("net.link.generic.system.enable_netagent"); err == nil {
		begins = strconv.FormatBool(v != 0)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/skywalkctl", "flow", "-n")
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	cmd.Dir = "/"
	out, err := cmd.Output()
	if n, ok := countPast(string(out)); err == nil && ok {
		open = strconv.Itoa(n)
	}
	return begins, open
}

func NewPFGuard() *PFGuard {
	boot, _ := unix.Sysctl("kern.bootsessionuuid") // without it a token is still looked up in PF's own list before use
	return newPFGuard(execPFRunner{}, pfTokenFileStore{path: pfTokenFile, boot: boot})
}
