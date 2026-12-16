/* SPDX-License-Identifier: MIT
 *
 * Mistgate's macOS kill switch: loading the anchor and keeping it alive (see README.md here). No build tag: the
 * logic runs against a fake PFRunner in tests; the real runner is pf_darwin.go.
 */

package firewall

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

// PFAnchor sits under Apple's own `anchor "com.apple/*"` of the stock /etc/pf.conf, so the main ruleset is never
// edited. A top-level anchor of ours would not be attached.
const PFAnchor = "com.apple/100.mistgate"

// PFRunner runs `pfctl args...` with stdin and returns what it printed. The real one sets LC_ALL=C.
type PFRunner interface {
	Run(stdin string, args ...string) (stdout, stderr string, err error)
}

// PFGuard owns the anchor and our PF reference token.
type PFGuard struct {
	run PFRunner

	mu     sync.Mutex
	token  string // from `pfctl -E`; empty when we hold none
	rules  string // what Apply generated, for a reload
	loaded string // the anchor as pfctl prints it back, for the check
}

func newPFGuard(r PFRunner) *PFGuard { return &PFGuard{run: r} }

var (
	pfToken    = regexp.MustCompile(`Token\s*:\s*(\d+)`)
	pfDisabled = regexp.MustCompile(`(?m)^Status:\s*Disabled`)
	// pfctl prints these on every call on a Mac without ALTQ or when it loads rules; they mean nothing
	pfBenign = []string{
		"No ALTQ support in kernel",
		"ALTQ related functions disabled",
		"Use of -f option, could result in flushing of rules",
	}
)

// pfctl runs one command and returns stdout. The error carries stderr without the benign lines.
func (g *PFGuard) pfctl(stdin string, args ...string) (string, error) {
	stdout, stderr, err := g.run.Run(stdin, args...)
	if err == nil {
		return stdout, nil
	}
	return stdout, fmt.Errorf("pfctl %s: %w: %s", strings.Join(args, " "), err, pfStderr(stderr))
}

func pfStderr(s string) string {
	var keep []string
nextLine:
	for _, l := range strings.Split(s, "\n") {
		for _, b := range pfBenign {
			if strings.Contains(l, b) {
				continue nextLine
			}
		}
		if l = strings.TrimSpace(l); l != "" {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "; ")
}

// enable takes a PF reference. The token is printed on stderr, not stdout.
func (g *PFGuard) enable() error {
	stdout, stderr, err := g.run.Run("", "-E")
	if err != nil {
		return fmt.Errorf("pfctl -E: %w: %s", err, pfStderr(stderr))
	}
	m := pfToken.FindStringSubmatch(stderr + "\n" + stdout)
	if m == nil {
		return errors.New("pfctl -E: no token in its output")
	}
	g.token = m[1]
	return nil
}

// load puts the rules in the anchor and remembers how pfctl prints them back.
func (g *PFGuard) load() error {
	if _, err := g.pfctl(g.rules, "-a", PFAnchor, "-f", "-"); err != nil {
		return err
	}
	out, err := g.pfctl("", "-a", PFAnchor, "-s", "rules")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "" {
		return errors.New("pf: the anchor is empty after loading")
	}
	g.loaded = strings.TrimSpace(out)
	return nil
}

// Apply installs the rules (replacing ours if already loaded). PF is enabled only when we hold no token yet.
func (g *PFGuard) Apply(c PFConfig) error {
	rules, err := PFRules(c)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, err := g.pfctl(rules, "-n", "-a", PFAnchor, "-f", "-"); err != nil {
		return err
	}
	took := g.token == ""
	if took {
		if err := g.enable(); err != nil {
			return err
		}
	}
	g.rules = rules
	if err := g.load(); err != nil {
		if took { // a failed reload of rules already in force leaves them in force
			_ = g.release()
		}
		return err
	}
	return nil
}

// Check is one guard pass. Outside `pfctl -d` kills our protection and the token with it, so PF is enabled again
// (a new token), and an anchor that was emptied or changed is loaded again. The error means protection is lost.
func (g *PFGuard) Check() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.loaded == "" {
		return nil
	}
	info, err := g.pfctl("", "-s", "info")
	if err != nil {
		return err
	}
	// ponytail: `pfctl -d` then `-e` by someone else between two checks leaves PF on and our token dead; the rules
	// still hold, only the reference is lost. Compare the token with `pfctl -s References` if that ever matters.
	if pfDisabled.MatchString(info) {
		if err := g.enable(); err != nil {
			return err
		}
	}
	out, err := g.pfctl("", "-a", PFAnchor, "-s", "rules")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != g.loaded {
		return g.load()
	}
	return nil
}

// Remove flushes the anchor and gives our PF reference back. Idempotent.
func (g *PFGuard) Remove() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.release()
}

// release needs g.mu. It forgets the rules even on error, so the guard stops enforcing them.
func (g *PFGuard) release() error {
	g.rules, g.loaded = "", ""
	err := g.flush()
	if g.token != "" {
		// "pf not enabled": someone ran `pfctl -d`; "token invalid": PF was enabled again after that. Either way
		// the token is gone already.
		_, xerr := g.pfctl("", "-X", g.token)
		g.token = ""
		if xerr != nil && !pfAlreadyReleased(xerr) {
			err = errors.Join(err, xerr)
		}
	}
	return err
}

func (g *PFGuard) flush() error {
	// ours only: `-a ... -F all` leaves everyone else's states alone, and a global `-F states` is never run
	if _, err := g.pfctl("", "-a", PFAnchor, "-F", "all"); err != nil && !pfAlreadyReleased(err) {
		return err
	}
	return nil
}

func pfAlreadyReleased(err error) bool {
	s := err.Error()
	return strings.Contains(s, "pf not enabled") || strings.Contains(s, "token invalid")
}

// ResetStale is for daemon start after a crash: the rules outlived the process, its token did not.
func (g *PFGuard) ResetStale() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rules, g.loaded, g.token = "", "", ""
	return g.flush()
}

// Watch runs Check every `every` and on each value of recheck (a network change) until ctx ends. onLost gets
// the error when the protection could not be restored.
func (g *PFGuard) Watch(ctx context.Context, every time.Duration, recheck <-chan struct{}, onLost func(error)) {
	if every <= 0 {
		every = 5 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-recheck:
		}
		if err := g.Check(); err != nil && onLost != nil {
			onLost(err)
		}
	}
}
