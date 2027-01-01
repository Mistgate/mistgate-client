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
	"log/slog"
	"regexp"
	"slices"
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

// PFTokenStore keeps the token of our PF reference past a crash: whoever comes next gives that one back, or uses it.
type PFTokenStore interface {
	Load() string            // empty when there is none, or it is from before the last start of the system
	Save(token string) error // an empty one removes it
}

// PFGuard owns the anchor and our PF reference token. The rules outlive the process that set them. The engine sets its own
// over those of a run that crashed, and calls Remove at its start only when nothing is to be held.
type PFGuard struct {
	run  PFRunner
	kept PFTokenStore

	mu     sync.Mutex
	token  string // from `pfctl -E`; empty when we hold none
	rules  string // what PF took from Apply last, for a reload; empty when nothing is guarded
	loaded string // the anchor as pfctl prints it back, for the check; empty when that is not known
}

func newPFGuard(r PFRunner, kept PFTokenStore) *PFGuard {
	return &PFGuard{run: r, kept: kept, token: kept.Load()}
}

var (
	pfToken    = regexp.MustCompile(`Token\s*:\s*(\d+)`)
	pfAttached = regexp.MustCompile(`(?m)^anchor "com\.apple/\*" all`)
	pfDisabled = regexp.MustCompile(`(?m)^Status:\s*Disabled`)
	pfEnabled  = regexp.MustCompile(`(?m)^Status:\s*Enabled`)
	// pfctl prints these on every call on a Mac without ALTQ or when it loads rules; they mean nothing
	pfBenign = []string{
		"No ALTQ support in kernel",
		"ALTQ related functions disabled",
		"Use of -f option, could result in flushing of rules",
		"present in the main ruleset added by the system at startup",
		"See /etc/pf.conf for further details",
	}
)

// pfctl runs one command and returns stdout. The error carries stderr without the benign lines.
func (g *PFGuard) pfctl(stdin string, args ...string) (string, error) {
	stdout, stderr, err := g.run.Run(stdin, args...)
	if err == nil && slices.Contains(args, "-s") && strings.Contains(stderr, "DIOC") {
		err = errors.New("not all of it could be read") // pfctl only prints that the kernel refused, and ends as if all were well
	}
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
	if err := g.kept.Save(g.token); err != nil { // the protection matters more: PF stays on after a crash until a restart
		slog.Warn("the packet filter's token is not saved", "error", err)
	}
	return nil
}

// ponytail: a token is a number that the kernel may give again after a `pfctl -d`, then to somebody else; compare the PID in
// the list too if that is ever seen.

// hold makes sure that PF is on and that our reference is a live one.
func (g *PFGuard) hold() (took bool, err error) {
	if g.token != "" {
		info, err := g.pfctl("", "-s", "info")
		if err != nil {
			return false, err
		}
		// after an outside `pfctl -d` and `-e` PF is on and our token dead. A list that cannot be read tells nothing.
		held, err := g.pfctl("", "-s", "References")
		if !pfDisabled.MatchString(info) && (err != nil || slices.Contains(strings.Fields(held), g.token)) {
			return false, nil
		}
	}
	return true, g.enable()
}

// attached: without Apple's line in the main rules PF does not look into our anchor at all, whatever is in it.
func (g *PFGuard) attached() (bool, error) {
	out, err := g.pfctl("", "-s", "rules")
	return pfAttached.MatchString(out), err
}

func (g *PFGuard) mustBeAttached() error {
	if ok, err := g.attached(); err != nil {
		return err
	} else if !ok {
		return errors.New(`pf: the main rules have no anchor "com.apple/*", ours have no effect`)
	}
	return nil
}

func (g *PFGuard) anchor() (string, error) {
	out, err := g.pfctl("", "-a", PFAnchor, "-s", "rules")
	if err != nil && strings.Contains(err.Error(), "DIOCGETRULES: Invalid argument") { // there is no such anchor
		return "", nil
	}
	return strings.TrimSpace(out), err
}

// load puts the rules in the anchor and remembers how pfctl prints them back. PF changes an anchor in one step: a refusal
// leaves the rules before in force, and in our memory.
func (g *PFGuard) load(rules string) error {
	if _, err := g.pfctl(rules, "-a", PFAnchor, "-f", "-"); err != nil {
		return err
	}
	g.rules, g.loaded = rules, ""
	out, err := g.anchor()
	if err != nil {
		return err
	}
	if out == "" {
		return errors.New("pf: the anchor is empty after loading")
	}
	g.loaded = out
	return nil
}

// Apply installs the rules over whatever is in the anchor, ours or of a run that crashed. After an error those before
// are in force, or the new ones if they could only not be read back: Closes says whether the network is closed.
func (g *PFGuard) Apply(c PFConfig) error {
	rules, err := PFRules(c)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.apply(rules)
}

// Ahead puts a rule that closes nothing in the anchor. macOS carries some connections past its own stack, where PF does not
// see them, and begins no more of them once PF has a rule of ours: so the kill switch has one in place as soon as it is
// switched on, well before it closes anything. What is open already goes on (see README.md here). Never with the kill switch
// off. Rules that are there are a rule as well, and may hold the network closed: they stay as they are, those of a run that
// crashed too, and are guarded. Only Apply and Remove open the network.
func (g *PFGuard) Ahead() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.rules == "" {
		out, err := g.anchor()
		if err != nil {
			return err
		}
		if out != "" {
			g.rules, g.loaded = out+"\n", out // pfctl reads what it prints
		}
	}
	if g.rules != "" {
		return g.check()
	}
	return g.apply(pfAhead)
}

func (g *PFGuard) apply(rules string) error {
	if _, err := g.pfctl(rules, "-n", "-a", PFAnchor, "-f", "-"); err != nil {
		return err
	}
	if err := g.mustBeAttached(); err != nil {
		return err
	}
	took, err := g.hold()
	if err != nil {
		return err
	}
	if err := g.load(rules); err != nil {
		if out, lookErr := g.anchor(); took && lookErr == nil && out == "" { // nothing needs PF on
			err = errors.Join(err, g.giveBack())
		}
		return err
	}
	return nil
}

// Closes says whether the rules in force close the network, whatever came of a change after them, and also when they are of
// a run that crashed. PF is asked; sure is false if it does not say.
func (g *PFGuard) Closes() (closes, sure bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	_ = g.check() // rules that somebody took away are put back, not given up
	out, err := g.anchor()
	if err != nil {
		return true, false
	}
	if !slices.Contains(strings.Split(out, "\n"), pfBlockOut) {
		return false, true
	}
	if g.loaded != "" && out != g.loaded { // others changed our rules and PF does not take them back: the line alone proves nothing
		return true, false
	}
	info, err := g.pfctl("", "-s", "info")
	if err != nil || pfEnabled.MatchString(info) == pfDisabled.MatchString(info) {
		return true, false
	}
	attached, err := g.attached()
	if err != nil {
		return true, false
	}
	return attached && pfEnabled.MatchString(info), true
}

// Check is one guard pass. Outside `pfctl -d` kills our protection and the token with it, so PF is enabled again
// (a new token), and an anchor that was emptied or changed is loaded again. The error means protection is lost.
func (g *PFGuard) Check() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.check()
}

func (g *PFGuard) check() error {
	if g.rules == "" {
		return nil
	}
	if _, err := g.hold(); err != nil {
		return err
	}
	out, err := g.anchor()
	if err != nil {
		return err
	}
	if g.loaded == "" || out != g.loaded {
		if err := g.load(g.rules); err != nil {
			return err
		}
	}
	return g.mustBeAttached()
}

// Remove flushes the anchor and gives our PF reference back, that of a run that crashed too. Idempotent. It forgets the
// rules even on error, so the guard stops enforcing them; a token that was not taken back is kept for the next try.
func (g *PFGuard) Remove() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	used := g.rules != "" || g.token != "" // the token is that of a run that crashed as well
	g.rules, g.loaded = "", ""
	// An anchor we have not used is left as it is: to macOS even emptying it is a change of PF, and the system gives up its
	// way past the kernel for it on a Mac where the kill switch has never been on. In one we have used there may be states
	// of ours, though somebody took the rules away. One that cannot be read is emptied: rules left behind would be worse.
	if out, err := g.anchor(); !used && err == nil && out == "" {
		return g.giveBack()
	}
	// ours only: `-a ... -F all` leaves everyone else's states alone, and a global `-F states` is never run
	_, err := g.pfctl("", "-a", PFAnchor, "-F", "all")
	if err != nil && pfAlreadyReleased(err) {
		err = nil
	}
	return errors.Join(err, g.giveBack())
}

func (g *PFGuard) giveBack() error {
	if g.token == "" {
		return g.kept.Save("") // one of an earlier start of the system may still lie there
	}
	// "pf not enabled": someone ran `pfctl -d`; "token invalid": PF was enabled again after that. Either way
	// the token is gone already.
	if _, err := g.pfctl("", "-X", g.token); err != nil && !pfAlreadyReleased(err) {
		return err
	}
	g.token = ""
	return g.kept.Save("")
}

func pfAlreadyReleased(err error) bool {
	s := err.Error()
	return strings.Contains(s, "pf not enabled") || strings.Contains(s, "token invalid")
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
