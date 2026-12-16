package firewall

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePF scripts pfctl the way a Mac answered in the real test (pf-RESULT.md): the token is on stderr, `-d` kills
// every token, `-X` of a dead token fails.
type fakePF struct {
	mu       sync.Mutex
	enabled  bool
	tokens   map[string]bool
	anchor   string
	next     int
	failLoad bool
	failInfo bool
	enables  int
	loads    int
	released []string // tokens passed to -X
}

func newFakePF() *fakePF { return &fakePF{tokens: map[string]bool{}, next: 1000} }

func (f *fakePF) Run(stdin string, args ...string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cmd := strings.Join(args, " ")
	const noise = "No ALTQ support in kernel\nALTQ related functions disabled\n"
	switch {
	case cmd == "-E":
		f.enables++
		f.enabled = true
		f.next++
		tok := fmt.Sprint(f.next)
		f.tokens[tok] = true
		return "", noise + "pf enabled\n\nToken : " + tok + "\n", nil
	case cmd == "-d":
		f.enabled, f.tokens = false, map[string]bool{}
		return "", "pf disabled\n", nil
	case strings.HasPrefix(cmd, "-X "):
		tok := strings.TrimPrefix(cmd, "-X ")
		f.released = append(f.released, tok)
		if !f.enabled {
			return "", "pfctl: pf not enabled\n", errors.New("exit status 1")
		}
		if !f.tokens[tok] {
			return "", "pfctl: pf: token invalid\n", errors.New("exit status 1")
		}
		delete(f.tokens, tok)
		if len(f.tokens) == 0 {
			f.enabled = false
		}
		return "", "", nil
	case cmd == "-s info":
		if f.failInfo {
			return "", "boom\n", errors.New("exit status 1")
		}
		if f.enabled {
			return "Status: Enabled for 0 days 00:01:00\n", "", nil
		}
		return "Status: Disabled for 0 days 00:01:00\n", "", nil
	case cmd == "-n -a "+PFAnchor+" -f -":
		return "", "pfctl: Use of -f option, could result in flushing of rules\n", nil
	case cmd == "-a "+PFAnchor+" -f -":
		if f.failLoad {
			return "", "pfctl: syntax error\n", errors.New("exit status 1")
		}
		f.loads++
		f.anchor = stdin
		return "", "", nil
	case cmd == "-a "+PFAnchor+" -s rules":
		return f.anchor, "", nil
	case cmd == "-a "+PFAnchor+" -F all":
		f.anchor = ""
		return "", "rules cleared\n", nil
	}
	return "", "unexpected: " + cmd, errors.New("exit status 1")
}

var testCfg = PFConfig{Tunnel: "utun5", GID: 4999, DNS: addrs("10.0.0.1")}

func applied(t *testing.T) (*PFGuard, *fakePF) {
	t.Helper()
	f := newFakePF()
	g := newPFGuard(f)
	if err := g.Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	return g, f
}

func TestApplyTokenFromStderrLoadsAndEnablesOnce(t *testing.T) {
	g, f := applied(t)
	if g.token != "1001" || !f.tokens["1001"] {
		t.Errorf("token %q, pf has %v", g.token, f.tokens)
	}
	want, _ := PFRules(testCfg)
	if f.anchor != want {
		t.Errorf("anchor not loaded")
	}
	// a second Apply (settings change) reloads but does not take another reference
	cfg := testCfg
	cfg.AllowLAN = true
	if err := g.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if f.enables != 1 || f.loads != 2 || len(f.tokens) != 1 {
		t.Errorf("enables %d loads %d tokens %v", f.enables, f.loads, f.tokens)
	}
}

func TestApplyBadRulesNeverTouchesPF(t *testing.T) {
	f := newFakePF()
	g := newPFGuard(f)
	if err := g.Apply(PFConfig{GID: 0}); err == nil || f.enables != 0 {
		t.Errorf("GID 0 must fail before pfctl: %v, enables %d", err, f.enables)
	}
}

func TestApplyFailedLoadRollsBack(t *testing.T) {
	f := newFakePF()
	f.failLoad = true
	g := newPFGuard(f)
	if err := g.Apply(testCfg); err == nil {
		t.Fatal("want an error")
	}
	if g.token != "" || len(f.tokens) != 0 || f.anchor != "" || len(f.released) != 1 {
		t.Errorf("not rolled back: token %q, pf tokens %v, anchor %q, released %v", g.token, f.tokens, f.anchor, f.released)
	}
}

func TestCheckHealthyDoesNothing(t *testing.T) {
	g, f := applied(t)
	if err := g.Check(); err != nil || f.enables != 1 || f.loads != 1 {
		t.Errorf("err %v enables %d loads %d", err, f.enables, f.loads)
	}
}

// If the re-enable after `pfctl -d` is removed from Check, this fails: PF stays disabled and Remove sends the old
// token.
func TestCheckReenablesAfterDisableAndRemoveReleasesNewToken(t *testing.T) {
	g, f := applied(t)
	f.Run("", "-d")
	if err := g.Check(); err != nil {
		t.Fatal(err)
	}
	if !f.enabled || f.enables != 2 {
		t.Fatalf("PF was not enabled again: enabled %v enables %d", f.enabled, f.enables)
	}
	if g.token != "1002" {
		t.Fatalf("token %q, want the new 1002", g.token)
	}
	if err := g.Remove(); err != nil {
		t.Fatal(err)
	}
	if len(f.released) != 1 || f.released[0] != "1002" {
		t.Errorf("released %v, want only the new token", f.released)
	}
	if f.enabled || f.anchor != "" {
		t.Errorf("enabled %v anchor %q after Remove", f.enabled, f.anchor)
	}
}

func TestCheckReloadsEmptiedAnchor(t *testing.T) {
	g, f := applied(t)
	f.anchor = ""
	if err := g.Check(); err != nil {
		t.Fatal(err)
	}
	want, _ := PFRules(testCfg)
	if f.anchor != want || f.loads != 2 || f.enables != 1 {
		t.Errorf("loads %d enables %d anchor ok %v", f.loads, f.enables, f.anchor == want)
	}
	f.anchor = "pass all\n" // changed, not just emptied
	if err := g.Check(); err != nil || f.anchor != want {
		t.Errorf("changed anchor not restored: %v", err)
	}
}

func TestRemoveToleratesDeadTokens(t *testing.T) {
	// someone ran `pfctl -d`: "pf not enabled"
	g, f := applied(t)
	f.Run("", "-d")
	if err := g.Remove(); err != nil {
		t.Errorf("pf not enabled: %v", err)
	}
	// PF was enabled by someone else after that: "token invalid"
	g, f = applied(t)
	f.Run("", "-d")
	f.Run("", "-E")
	if err := g.Remove(); err != nil {
		t.Errorf("token invalid: %v", err)
	}
	// idempotent: nothing left to release
	n := len(f.released)
	if err := g.Remove(); err != nil || len(f.released) != n {
		t.Errorf("second Remove: %v, released %v", err, f.released)
	}
}

func TestResetStaleFlushesOnly(t *testing.T) {
	_, f := applied(t)
	g := newPFGuard(f) // the daemon restarted: new guard, old anchor, old token we cannot know
	if err := g.ResetStale(); err != nil {
		t.Fatal(err)
	}
	if f.anchor != "" || len(f.released) != 0 || !f.enabled {
		t.Errorf("anchor %q released %v enabled %v", f.anchor, f.released, f.enabled)
	}
}

func TestWatchCallsOnLost(t *testing.T) {
	g, f := applied(t)
	f.mu.Lock()
	f.anchor = ""
	f.failLoad = true // recovery cannot work
	f.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lost := make(chan error, 4)
	recheck := make(chan struct{})
	done := make(chan struct{})
	go func() {
		g.Watch(ctx, time.Hour, recheck, func(err error) { lost <- err })
		close(done)
	}()
	recheck <- struct{}{} // a network change triggers a pass without waiting for the ticker
	select {
	case err := <-lost:
		if err == nil {
			t.Error("nil error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("onLost not called")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Watch did not stop")
	}
}

func TestWatchStopsOnCancelAndStaysQuietWhenHealthy(t *testing.T) {
	g, _ := applied(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	called := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		g.Watch(ctx, 5*time.Millisecond, nil, func(error) { called <- struct{}{} })
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Watch did not stop")
	}
	if len(called) != 0 {
		t.Error("onLost called while healthy")
	}
}
