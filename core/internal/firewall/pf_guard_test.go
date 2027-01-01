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

// fakePF scripts pfctl the way a Mac answered in the real test: the token is on stderr, `-d` kills
// every token, `-X` of a dead token fails.
type fakePF struct {
	mu       sync.Mutex
	enabled  bool
	tokens   map[string]bool
	anchor   string
	next     int
	failLoad bool
	failInfo bool
	failRead bool   // the anchor cannot be printed
	failFree bool   // -X fails for a reason of its own
	detached bool   // the main rules lost Apple's line
	fail     string // this command fails
	garbled  string // and this one is cut short, but ends as if all were well
	silent   string // and this one says nothing at all
	enables  int
	loads    int
	flushes  int
	released []string // tokens passed to -X
}

// memStore outlives a guard, as the file outlives the service.
type memStore struct {
	token string
	fail  bool
}

func (m *memStore) Load() string { return m.token }
func (m *memStore) Save(token string) error {
	if m.fail {
		return errors.New("disk full")
	}
	m.token = token
	return nil
}

func newFakePF() *fakePF { return &fakePF{tokens: map[string]bool{}, next: 1000} }

func (f *fakePF) Run(stdin string, args ...string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cmd := strings.Join(args, " ")
	if cmd == f.garbled {
		return "", "No ALTQ support in kernel\npfctl: DIOCGETRULE: Device busy\n", nil
	}
	if cmd == f.silent {
		return "", "", nil
	}
	if cmd == f.fail {
		return "", "boom\n", errors.New("exit status 1")
	}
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
		if f.failFree {
			return "", "pfctl: Operation not permitted\n", errors.New("exit status 1")
		}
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
	case cmd == "-s References":
		list := "TOKENS:\nPID      Process Name                 TOKEN                    TIMESTAMP\n"
		for tok := range f.tokens {
			list += "77       pfctl                        " + tok + "     0 days 00:00:01\n"
		}
		return list, "", nil
	case cmd == "-s rules":
		if f.detached {
			return "pass all\n", "", nil
		}
		return "scrub-anchor \"com.apple/*\" all fragment reassemble\nanchor \"com.apple/*\" all\n", "", nil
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
		if f.failRead {
			return "", "boom\n", errors.New("exit status 1")
		}
		if f.anchor == "" && f.loads == 0 { // no such anchor yet
			return "", noise + "pfctl: DIOCGETRULES: Invalid argument\n", nil
		}
		return f.anchor, "", nil
	case cmd == "-a "+PFAnchor+" -F all":
		f.anchor = ""
		f.flushes++
		return "", "rules cleared\n", nil
	}
	return "", "unexpected: " + cmd, errors.New("exit status 1")
}

var testCfg = PFConfig{Tunnel: "utun5", GID: 4999, DNS: addrs("10.0.0.1")}

func applied(t *testing.T) (*PFGuard, *fakePF) {
	t.Helper()
	f := newFakePF()
	g := newPFGuard(f, &memStore{})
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
	g := newPFGuard(f, &memStore{})
	if err := g.Apply(PFConfig{GID: 0}); err == nil || f.enables != 0 {
		t.Errorf("GID 0 must fail before pfctl: %v, enables %d", err, f.enables)
	}
}

func TestApplyFailedLoadRollsBack(t *testing.T) {
	f := newFakePF()
	f.failLoad = true
	g := newPFGuard(f, &memStore{})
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

var dnsOnly = PFConfig{Tunnel: "utun5", GID: 4999, DoNotRestrict: true, DNS: addrs("10.0.0.1")}

func wantCloses(t *testing.T, g *PFGuard, closes, sure bool) {
	t.Helper()
	if c, s := g.Closes(); c != closes || s != sure {
		t.Errorf("Closes() = %v, %v, want %v, %v", c, s, closes, sure)
	}
}

func TestRefusedRulesLeaveThoseBefore(t *testing.T) {
	g, f := applied(t)
	before := f.anchor
	f.failLoad = true
	if err := g.Apply(dnsOnly); err == nil {
		t.Fatal("want an error")
	}
	if f.anchor != before || len(f.released) != 0 || !f.enabled {
		t.Fatalf("a refusal opened the network: anchor %q, released %v, enabled %v", f.anchor, f.released, f.enabled)
	}
	wantCloses(t, g, true, true)
	// the guard puts back what was in force, not what was refused
	f.failLoad, f.anchor = false, ""
	if err := g.Check(); err != nil || f.anchor != before {
		t.Errorf("the guard loaded something else: %v\n%s", err, f.anchor)
	}
}

func TestClosesTellsWhatIsInForce(t *testing.T) {
	f := newFakePF()
	g := newPFGuard(f, &memStore{})
	wantCloses(t, g, false, true)
	if err := g.Apply(dnsOnly); err != nil {
		t.Fatal(err)
	}
	wantCloses(t, g, false, true)
	if err := g.Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	wantCloses(t, g, true, true)

	f.anchor = "" // taken away by others: put back, not given up
	wantCloses(t, g, true, true)
	f.anchor, f.failLoad = "", true
	wantCloses(t, g, false, true)
	f.anchor = "pass out quick all\n" + pfBlockOut + "\n"
	wantCloses(t, g, true, false)
	f.failLoad = false
	wantCloses(t, g, true, true)
	f.failRead = true
	wantCloses(t, g, true, false)
	f.failRead, f.failInfo = false, true
	wantCloses(t, g, true, false)
	f.failInfo, f.detached = false, true
	wantCloses(t, g, false, true)
	f.detached = false
	if err := g.Remove(); err != nil {
		t.Fatal(err)
	}
	wantCloses(t, g, false, true)
}

// The rules and the reference outlive a service that crashed.
func TestTheNextRunTakesOverFromOneThatCrashed(t *testing.T) {
	f, disk := newFakePF(), &memStore{}
	if err := newPFGuard(f, disk).Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	g := newPFGuard(f, disk)
	wantCloses(t, g, true, true) // before it has set anything
	f.failLoad = true
	if err := g.Apply(dnsOnly); err == nil {
		t.Fatal("want an error")
	}
	wantCloses(t, g, true, true)
	f.failLoad = false
	if err := g.Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	if f.enables != 1 || len(f.tokens) != 1 {
		t.Errorf("a reference more after a crash: %d, %v", f.enables, f.tokens)
	}
	// and one that has nothing to hold takes all of it away
	if err := newPFGuard(f, disk).Remove(); err != nil {
		t.Fatal(err)
	}
	if f.anchor != "" || len(f.tokens) != 0 || f.enabled || disk.token != "" {
		t.Errorf("left behind: anchor %q, tokens %v, on %v, saved %q", f.anchor, f.tokens, f.enabled, disk.token)
	}
}

func TestRefusedRulesOverACrashedRunKeepPFOn(t *testing.T) {
	f, disk := newFakePF(), &memStore{}
	if err := newPFGuard(f, disk).Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	disk.token = "" // was not saved, and somebody switched PF off
	f.Run("", "-d")
	f.failLoad = true
	g := newPFGuard(f, disk)
	if err := g.Apply(testCfg); err == nil {
		t.Fatal("want an error")
	}
	wantCloses(t, g, true, true)
}

func TestPFSwitchedOffAfterACrashIsNotClosed(t *testing.T) {
	f, disk := newFakePF(), &memStore{}
	if err := newPFGuard(f, disk).Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	f.Run("", "-d")
	wantCloses(t, newPFGuard(f, disk), false, true)
}

func TestAnUnreadableListOfReferencesTakesNoNewOne(t *testing.T) {
	g, f := applied(t)
	f.fail = "-s References"
	if err := g.Check(); err != nil || f.enables != 1 {
		t.Errorf("%v, enables %d", err, f.enables)
	}
	f.Run("", "-d")
	if err := g.Check(); err != nil || !f.enabled {
		t.Errorf("PF was switched off and stays so: %v", err)
	}
}

func TestWhatCouldNotBeReadIsNotSure(t *testing.T) {
	g, f := applied(t)
	for _, cmd := range []string{"-s rules", "-s info", "-a " + PFAnchor + " -s rules"} {
		f.fail, f.garbled = cmd, ""
		wantCloses(t, g, true, false)
		f.fail, f.garbled = "", cmd
		wantCloses(t, g, true, false)
	}
	f.garbled, f.silent = "", "-s info"
	wantCloses(t, g, true, false)
}

func TestAFailedFlushIsTold(t *testing.T) {
	g, f := applied(t)
	f.fail = "-a " + PFAnchor + " -F all"
	if g.Remove() == nil {
		t.Error("the network is still closed, and nobody is told")
	}
}

func TestADryRunThatFailsTouchesNothing(t *testing.T) {
	f := newFakePF()
	f.fail = "-n -a " + PFAnchor + " -f -"
	if newPFGuard(f, &memStore{}).Apply(testCfg) == nil || f.enables != 0 || f.anchor != "" {
		t.Errorf("enables %d, anchor %q", f.enables, f.anchor)
	}
}

func TestOthersKeepTheirReference(t *testing.T) {
	f := newFakePF()
	f.Run("", "-E") // somebody else's
	g := newPFGuard(f, &memStore{})
	if err := g.Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	if err := g.Remove(); err != nil {
		t.Fatal(err)
	}
	if !f.enabled || !f.tokens["1001"] || len(f.tokens) != 1 {
		t.Errorf("on %v, tokens %v", f.enabled, f.tokens)
	}
}

func TestADeadTokenIsReplaced(t *testing.T) {
	g, f := applied(t)
	f.Run("", "-d")
	f.Run("", "-E") // on again, but for somebody else: when they are done PF goes off
	if err := g.Check(); err != nil {
		t.Fatal(err)
	}
	if !f.tokens[g.token] || len(f.tokens) != 2 {
		t.Errorf("token %s, pf has %v", g.token, f.tokens)
	}
}

func TestATokenThatWasNotTakenBackIsKept(t *testing.T) {
	f, disk := newFakePF(), &memStore{}
	g := newPFGuard(f, disk)
	if err := g.Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	f.failFree = true
	if err := g.Remove(); err == nil || disk.token != "1001" || f.anchor != "" {
		t.Fatalf("%v, saved %q, anchor %q", err, disk.token, f.anchor)
	}
	f.failFree = false
	if err := newPFGuard(f, disk).Remove(); err != nil || len(f.tokens) != 0 || disk.token != "" {
		t.Errorf("%v, tokens %v, saved %q", err, f.tokens, disk.token)
	}
}

func TestATokenThatCannotBeSavedDoesNotStopTheProtection(t *testing.T) {
	g := newPFGuard(newFakePF(), &memStore{fail: true})
	if err := g.Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	wantCloses(t, g, true, true)
}

func TestRulesThatWouldHaveNoEffectAreAnError(t *testing.T) {
	f := newFakePF()
	f.detached = true
	if err := newPFGuard(f, &memStore{}).Apply(testCfg); err == nil || f.enables != 0 {
		t.Errorf("%v, enables %d", err, f.enables)
	}
	g, f := applied(t)
	f.detached = true
	if g.Check() == nil {
		t.Error("the guard says that all is well")
	}
}

func TestRulesThatCannotBeReadBackAreStillGuarded(t *testing.T) {
	g, f := applied(t)
	f.failRead = true
	if g.Apply(dnsOnly) == nil {
		t.Fatal("want an error")
	}
	f.failRead, f.anchor = false, ""
	want, _ := PFRules(dnsOnly)
	if err := g.Check(); err != nil || f.anchor != want {
		t.Errorf("%v, the anchor is\n%s", err, f.anchor)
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

// The rule ahead closes nothing, is guarded like the others, and gives way to them.
func TestAheadClosesNothingAndIsGuarded(t *testing.T) {
	f := newFakePF()
	g := newPFGuard(f, &memStore{})
	if err := g.Ahead(); err != nil {
		t.Fatal(err)
	}
	if f.anchor != pfAhead || !f.enabled {
		t.Fatalf("in PF: %q, on: %v", f.anchor, f.enabled)
	}
	wantCloses(t, g, false, true)
	f.anchor = ""
	if err := g.Check(); err != nil || f.anchor != pfAhead {
		t.Errorf("after somebody emptied the anchor: %v, %q", err, f.anchor)
	}
	if err := g.Apply(testCfg); err != nil {
		t.Fatal(err)
	}
	wantCloses(t, g, true, true)
	if err := g.Ahead(); err != nil {
		t.Fatal(err)
	}
	wantCloses(t, g, true, true) // it does not open what is closed
	if err := g.Remove(); err != nil || f.anchor != "" || f.enabled || len(f.tokens) != 0 {
		t.Errorf("left: %v, %q, on: %v, %v", err, f.anchor, f.enabled, f.tokens)
	}
}

// What a run that crashed has closed stays closed: its rules do for the system what the rule ahead is for.
func TestAheadLeavesTheRulesOfACrashedRun(t *testing.T) {
	_, f := applied(t)
	was := f.anchor
	g := newPFGuard(f, &memStore{})
	if err := g.Ahead(); err != nil || f.anchor != was {
		t.Errorf("%v, in PF: %q", err, f.anchor)
	}
	wantCloses(t, g, true, true)
	f.anchor, f.enabled, f.tokens = "", false, map[string]bool{} // they are guarded from now on
	if err := g.Check(); err != nil || strings.TrimSpace(f.anchor) != strings.TrimSpace(was) || !f.enabled {
		t.Errorf("somebody took them away: %v, in PF: %q, on: %v", err, f.anchor, f.enabled)
	}

	f.failRead = true
	if err := newPFGuard(f, &memStore{}).Ahead(); err == nil || strings.TrimSpace(f.anchor) != strings.TrimSpace(was) {
		t.Errorf("an anchor that cannot be read: %v, in PF: %q", err, f.anchor)
	}
}

// A Mac where the kill switch has never been on stays as it is. Rules go also when the token of their run was not saved, and
// when nobody can say whether there are any.
func TestRemoveLeavesOnlyAnEmptyAnchor(t *testing.T) {
	for _, c := range []struct {
		name, anchor string
		unreadable   bool
		flushes      int
	}{
		{"never used", "", false, 0},
		{"rules, and no token", pfBlockOut + "\n", false, 1},
		{"rules, and they cannot be read", pfBlockOut + "\n", true, 1},
	} {
		f := newFakePF()
		f.anchor, f.failRead = c.anchor, c.unreadable
		if err := newPFGuard(f, &memStore{}).Remove(); err != nil || f.flushes != c.flushes || f.anchor != "" {
			t.Errorf("%s: %v, emptied %d times, in PF: %q", c.name, err, f.flushes, f.anchor)
		}
	}
}
