//go:build windows

package engine

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

func TestBypassModeRoute(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	configured := settings.Defaults()
	configured.Mode = "bypass"
	if route := r.EffectiveRoute(configured); route != "bypass" {
		t.Fatalf("EffectiveRoute = %q", route)
	}
	if path := r.RoutePath(configured, Target{Server: "auto"}, ""); path != "bypass" {
		t.Fatalf("RoutePath = %q", path)
	}
	configured.Mode = "vpn"
	if path := r.RoutePath(configured, Target{Server: "auto"}, ""); path == "bypass" {
		t.Fatal("a VPN mode took the bypass path")
	}
}

func TestServiceDomains(t *testing.T) {
	domains := ServiceDomains("yt")
	if len(domains) == 0 {
		t.Fatal("the built-in set has no domains for yt")
	}
	if ServiceDomains("no-such-service") != nil {
		t.Fatal("an unknown service has domains")
	}
}

// With the bypass off the window still gets the catalogue and the services, none of them checked, and a check is refused.
func TestRealBypassStateOff(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	state := r.BypassState(true)
	if state.Active || state.Catalog == nil || len(state.Catalog.Services) == 0 || len(state.Services) == 0 {
		t.Fatalf("state = %+v", state)
	}
	for _, service := range state.Services {
		if service.On {
			t.Fatalf("%s is on with no rules", service.ID)
		}
		for _, part := range service.Parts {
			if part.Outcome == "bypass" || part.Outcome == "self" || part.Outcome == "address_closed" {
				t.Fatalf("%s/%s = %+v with the bypass off", service.ID, part.ID, part)
			}
		}
	}
	if r.BypassState(false).Catalog != nil {
		t.Fatal("an event carries the catalogue")
	}
	if _, err := r.BypassCheck(); !errors.Is(err, ErrBypassOff) {
		t.Fatalf("BypassCheck = %v", err)
	}
}

// With the bypass on, the state is the run's: its network, and what the memory holds for it.
func TestRealBypassStateOn(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	run := &bypassRun{}
	run.setNetwork("wifi", true, time.Unix(1_800_000_000, 0))
	run.begin(true, []flow.Target{{Service: "yt", Part: "site"}})
	r.bypassRun.Store(run)
	r.bypassOn.Store(true)
	state := r.BypassState(false)
	if !state.Active || state.Network.Kind != "wifi" || !state.Network.Known || state.Network.ChangedUnix != 1_800_000_000 || !state.Check.Running || !state.Check.First {
		t.Fatalf("state = %+v", state)
	}
	// the last event of a run says it is off, whatever the flag still says
	if last := r.bypassState(false, false); last.Active || last.Check.Running {
		t.Fatalf("final state = %+v", last)
	}
}

// lifecycle is a run of the bypass with the network key and the check in the test's hands: the check is the library's
// Check stood in for, and sees the targets, the probe and the context it was given.
type lifecycle struct {
	t       *testing.T
	r       *Real
	run     *bypassRun
	pub     *bypassPublisher
	mu      sync.Mutex
	key     string
	events  []BypassState
	checks  chan lifecycleCheck
	cancel  context.CancelFunc
	done    chan struct{}
	logged  *lockedBuffer
	checkFn func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found
}

type lifecycleCheck struct {
	ctx     context.Context
	targets []flow.Target
	probe   flow.Probe
}

// lockedBuffer is a log the run's goroutines write and the test reads.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startLifecycle starts keepBypass on the network key, which the bypass's own site "example.com" is to be checked on.
// know: the memory has seen the network already.
func startLifecycle(t *testing.T, key string, know bool, checkFn func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found) *lifecycle {
	t.Helper()
	l := &lifecycle{t: t, key: key, checks: make(chan lifecycleCheck, 8), logged: &lockedBuffer{}}
	oldKey, oldLog := bypassNetworkKey, slog.Default()
	bypassNetworkKey = func([]byte) (string, string) {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.key, "wifi"
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(l.logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rules := geo.Rules{}
	rules.Bypass.Sites = []string{"example.com"}
	if _, _, err := store.SetRules(rules); err != nil {
		t.Fatal(err)
	}
	// A set region, not "auto": "auto" asks the network for the public address on every change of network, which
	// makes the test as slow as this machine's network.
	l.r = NewReal(nil, func() settings.Settings { s := settings.Defaults(); s.RouteRegion = "none"; return s }, store)
	l.r.OnBypass = func(s BypassState) {
		l.mu.Lock()
		l.events = append(l.events, s)
		l.mu.Unlock()
	}
	l.pub = newBypassPublisher()
	l.pub.every = 10 * time.Millisecond // the publisher of the run under test
	mem := l.r.bypassMemory()
	if know {
		mem.SetNetwork(key)
	}
	network := bypassNetwork{}
	_, known, kind := l.r.meetBypassNetwork(&network, mem, true)
	l.run = &bypassRun{}
	l.run.setNetwork(kind, known, time.Now())
	l.r.bypassRun.Store(l.run)
	l.r.bypassOn.Store(true)
	l.checkFn = checkFn
	check := func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found {
		l.checks <- lifecycleCheck{ctx, targets, p}
		if l.checkFn == nil {
			return nil
		}
		return l.checkFn(ctx, targets, p)
	}
	var ctx context.Context
	ctx, l.cancel = context.WithCancel(context.Background())
	l.done = make(chan struct{})
	go func() {
		defer close(l.done)
		l.r.keepBypass(ctx, mem, newDNSChain(ctx), network, l.run, l.pub, check)
	}()
	t.Cleanup(func() {
		l.stop()
		bypassNetworkKey = oldKey
		slog.SetDefault(oldLog)
	})
	return l
}

func (l *lifecycle) stop() {
	l.cancel()
	<-l.done
}

func (l *lifecycle) setKey(key string) {
	l.mu.Lock()
	l.key = key
	l.mu.Unlock()
	select {
	case l.r.bypassWake <- struct{}{}:
	default:
	}
}

// forgetAuto lets every network be checked by itself again at once, so that only what the run knows of the network holds a check back.
func (l *lifecycle) forgetAuto() {
	l.r.bypassAuto.mu.Lock()
	l.r.bypassAuto.at = nil
	l.r.bypassAuto.mu.Unlock()
}

func (l *lifecycle) nextCheck() lifecycleCheck {
	l.t.Helper()
	select {
	case c := <-l.checks:
		return c
	case <-time.After(3 * time.Second):
		l.t.Fatal("no check was made")
		return lifecycleCheck{}
	}
}

func (l *lifecycle) noCheck() {
	l.t.Helper()
	select {
	case <-l.checks:
		l.t.Fatal("a check was made")
	case <-time.After(150 * time.Millisecond):
	}
}

func (l *lifecycle) published() []BypassState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]BypassState(nil), l.events...)
}

// waitFor polls what the test needs to be true; the run's goroutines are not in step with it.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("it did not come true: %s", what)
}

func (l *lifecycle) ownSite() BypassSite {
	return l.r.BypassState(false).Sites[0]
}

// On a metered network a check looks at the start of the pages only, also when the person asked for it.
func TestKeepBypassShortOnAMeteredNetwork(t *testing.T) {
	was := bypassMetered
	t.Cleanup(func() { bypassMetered = was })
	for _, metered := range []bool{true, false} {
		bypassMetered = func() bool { return metered }
		l := startLifecycle(t, "net-a", false, nil)
		if c := l.nextCheck(); c.probe.Short != metered {
			t.Errorf("metered %v: short = %v", metered, c.probe.Short)
		}
		// The state says that a check is over a moment before the run takes the next one, so it is asked for until it comes.
		var asked lifecycleCheck
		waitFor(t, "a check that was asked for", func() bool {
			if _, err := l.r.BypassCheck(); err != nil {
				t.Fatal(err)
			}
			select {
			case asked = <-l.checks:
				return true
			default:
				return false
			}
		})
		if asked.probe.Short != metered {
			t.Errorf("metered %v, asked for: short = %v", metered, asked.probe.Short)
		}
		l.stop()
	}
}

// A network the memory has not seen is checked as the run begins, and what the check finds is in the state; one the
// memory knows is not.
func TestKeepBypassChecksAnUnknownNetwork(t *testing.T) {
	l := startLifecycle(t, "net-one", false, func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found {
		found := flow.Found{Target: targets[0], Outcome: flow.OutBypass, Strategy: 6, At: time.Now()}
		p.Progress(found)
		return []flow.Found{found}
	})
	got := l.nextCheck()
	if len(got.targets) != 1 || got.targets[0] != (flow.Target{Site: "example.com"}) || got.probe.Resolve == nil || got.probe.Dial == nil || got.probe.Roots != nil {
		t.Fatalf("check = %+v: the person's site, and the system's roots", got)
	}
	waitFor(t, "the check is done", func() bool {
		return !l.r.BypassState(false).Check.Running && l.r.BypassState(false).Check.LastUnix != 0
	})
	state := l.r.BypassState(false)
	if site := state.Sites[0]; site.Outcome != "bypass" || site.Strategy != 6 || site.Checking {
		t.Fatalf("site = %+v", site)
	}
	if !state.Check.First || state.Check.Done != 1 || state.Check.Total != 1 || state.Network.Known {
		t.Fatalf("check = %+v, network %+v", state.Check, state.Network)
	}
	l.stop()
	if text := l.logged.String(); !strings.Contains(text, "check started (0 parts, 1 sites)") || !strings.Contains(text, "check done: 1 of 1 open") {
		t.Fatalf("log = %q", text)
	}
	// the same service, now on a network it knows: nothing is checked
	known := startLifecycle(t, "net-two", true, nil)
	known.noCheck()
	if known.r.BypassState(false).Check.Running {
		t.Fatal("a check is running on a known network")
	}
}

// A new network in the middle of a check: the check is cancelled, the new network has a check of its own, and what the
// old one says later is not in the state of the new.
func TestKeepBypassNetworkChangeRestartsTheCheck(t *testing.T) {
	var first atomic.Bool
	l := startLifecycle(t, "net-one", false, func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found {
		if first.CompareAndSwap(false, true) {
			<-ctx.Done() // the first one hangs until it is cancelled
			return nil
		}
		<-ctx.Done()
		return nil
	})
	old := l.nextCheck()
	if !l.r.BypassState(false).Check.Running {
		t.Fatal("the first check is not running")
	}
	l.setKey("net-two")
	next := l.nextCheck()
	if old.ctx.Err() == nil {
		t.Fatal("the check of the old network was not cancelled")
	}
	if next.ctx.Err() != nil {
		t.Fatal("the new check is cancelled")
	}
	waitFor(t, "the new network is the state's", func() bool {
		s := l.r.BypassState(false)
		return s.Check.Running && !s.Check.First && !s.Network.Known
	})
	// the old check's report comes late
	old.probe.Progress(flow.Found{Target: flow.Target{Site: "example.com"}, Outcome: flow.OutExhausted, At: time.Now()})
	state := l.r.BypassState(false)
	if site := state.Sites[0]; site.Outcome != "unchecked" || !site.Checking || state.Check.Done != 0 {
		t.Fatalf("the late report of the old check shows: site %+v, check %+v", site, state.Check)
	}
	// a network the file had ends the check and starts none, though nothing holds a check back by time
	l.r.bypassMemory().SetNetwork("net-three")
	l.forgetAuto()
	l.setKey("net-three")
	waitFor(t, "the check of the new network is cancelled", func() bool { return next.ctx.Err() != nil })
	l.noCheck()
	if s := l.r.BypassState(false); s.Check.Running || !s.Network.Known {
		t.Fatalf("state = %+v", s)
	}
	l.stop()
	text := l.logged.String()
	for _, want := range []string{"check started", "check canceled", "network changed (new)", "network changed (known)"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no %q in the log %q", want, text)
		}
	}
}

// A check cut short by a change of network is not forgotten: the network is checked when it comes back (once the time
// between automatic checks has passed), and a network whose check ended is not.
func TestKeepBypassChecksAgainWhatWasCutShort(t *testing.T) {
	l := startLifecycle(t, "net-a", false, func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found {
		<-ctx.Done()
		return nil
	})
	l.nextCheck()
	l.setKey("net-b")
	l.nextCheck()
	l.noCheck()
	l.forgetAuto()
	l.setKey("net-a") // cut short, so not familiar
	l.nextCheck()
	l.noCheck()
}

func TestKeepBypassDoesNotCheckAgainWhatWasChecked(t *testing.T) {
	l := startLifecycle(t, "net-a", false, func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found {
		found := flow.Found{Target: targets[0], Outcome: flow.OutSelf, Strategy: 1, At: time.Now()}
		p.Progress(found)
		return []flow.Found{found}
	})
	l.nextCheck()
	waitFor(t, "net-a is checked", func() bool { return l.r.bypassAuto.isFamiliar("net-a") })
	l.setKey("net-b")
	l.nextCheck()
	waitFor(t, "net-b is checked", func() bool { return l.r.bypassAuto.isFamiliar("net-b") })
	l.forgetAuto()
	l.setKey("net-a")
	waitFor(t, "back on net-a", func() bool { return l.r.BypassState(false).Network.Known })
	l.noCheck()
	if l.r.BypassState(false).Check.Running {
		t.Fatal("a check is running on a network that was checked")
	}
}

// The person's own request starts a check on a known network; a second request during it starts nothing.
func TestBypassCheckStartsACheckOnce(t *testing.T) {
	l := startLifecycle(t, "net-one", true, func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found {
		<-ctx.Done()
		return nil
	})
	l.noCheck()
	state, err := l.r.BypassCheck()
	if err != nil || !state.Check.Running || state.Check.First || state.Check.Total != 1 {
		t.Fatalf("BypassCheck = %+v, %v", state.Check, err)
	}
	l.nextCheck()
	if state, err = l.r.BypassCheck(); err != nil || !state.Check.Running {
		t.Fatalf("a second request = %+v, %v", state.Check, err)
	}
	l.noCheck()
	// no network: nothing to check on
	l.setKey("")
	waitFor(t, "the check stops with the network", func() bool { return !l.r.BypassState(false).Check.Running })
	if _, err := l.r.BypassCheck(); err != ErrBypassOffline {
		t.Fatalf("BypassCheck with no network = %v", err)
	}
	l.r.bypassOn.Store(false)
	if _, err := l.r.BypassCheck(); !errors.Is(err, ErrBypassOff) {
		t.Fatalf("BypassCheck with the bypass off = %v", err)
	}
}

// The run's context ends: the check under way is cancelled and has ended when keepBypass returns, the last event says
// the bypass is off, and nothing is published after.
func TestKeepBypassEndsWithTheRun(t *testing.T) {
	var ended atomic.Bool
	l := startLifecycle(t, "net-one", false, func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found {
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		ended.Store(true)
		return nil
	})
	l.nextCheck()
	waitFor(t, "an event of the running check", func() bool {
		for _, e := range l.published() {
			if e.Check.Running {
				return true
			}
		}
		return false
	})
	l.stop()
	if !ended.Load() {
		t.Fatal("keepBypass returned while the check was still running")
	}
	events := l.published()
	if last := events[len(events)-1]; last.Active || last.Check.Running {
		t.Fatalf("the last event = %+v", last)
	}
	l.pub.signal()
	time.Sleep(100 * time.Millisecond)
	if got := len(l.published()); got != len(events) {
		t.Fatalf("%d events after keepBypass returned", got-len(events))
	}
}

// The log has counts and codes: not the names of the sites, nor the network's key or kind.
func TestBypassLifecycleLogHoldsNoNames(t *testing.T) {
	l := startLifecycle(t, "net-secret-key", false, func(ctx context.Context, targets []flow.Target, p flow.Probe) []flow.Found {
		found := flow.Found{Target: targets[0], Outcome: flow.OutNoAddress, At: time.Now()}
		p.Progress(found)
		return []flow.Found{found}
	})
	l.nextCheck()
	waitFor(t, "the check is done", func() bool { return l.r.BypassState(false).Check.LastUnix != 0 })
	l.setKey("net-other-key")
	l.nextCheck()
	waitFor(t, "the second check is done", func() bool { s := l.r.BypassState(false); return s.Check.LastUnix != 0 && !s.Check.Running })
	l.stop()
	text := l.logged.String()
	if !strings.Contains(text, "bypass: check done") {
		t.Fatalf("log = %q", text)
	}
	for _, name := range []string{"example", "net-", "secret", "wifi", "yt"} {
		if strings.Contains(text, name) {
			t.Fatalf("the log has %q: %s", name, text)
		}
	}
}

// bypassAuto lets a network be checked on its own once in bypassAutoEvery.
func TestBypassAutoDue(t *testing.T) {
	var auto bypassAuto
	now := time.Unix(1_800_000_000, 0)
	if !auto.due("a", now) || auto.due("a", now.Add(bypassAutoEvery-time.Second)) || !auto.due("b", now) {
		t.Fatal("a network is due once, and each has its own turn")
	}
	if !auto.due("a", now.Add(bypassAutoEvery)) {
		t.Fatal("a network is due again after the time")
	}
	if len(auto.at) != 1 {
		t.Fatalf("%d networks held: the ones past the time are let go", len(auto.at))
	}
}

// The ladder names a connection (www.example.com); the state keeps what it heard under the entry of the rules.
func TestOpenedEventIsUnderTheOwnSiteEntry(t *testing.T) {
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rules := geo.Rules{}
	rules.Bypass.Sites = []string{"example.com"}
	if _, _, err := store.SetRules(rules); err != nil {
		t.Fatal(err)
	}
	r := NewReal(nil, settings.Defaults, store)
	run := &bypassRun{}
	run.confirm(r.withOwnEntry(flow.Event{Kind: flow.EventOpened, Name: "www.example.com"}))
	if got := run.snapshot().opened; len(got) != 1 || got[flow.Target{Site: "example.com"}].IsZero() {
		t.Fatalf("opened = %v", got)
	}
	if r.ownBypassSite("notexample.com") || !r.ownBypassSite("example.com") || r.ownBypassEntry("example.org") != "" {
		t.Fatal("the rule for a name under an entry changed")
	}
}

// Requests that came while no run was there are answered, not left to be served by the next.
func TestAnswerCheckRequests(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	ack := make(chan struct{})
	r.bypassCheckReq <- ack
	r.answerCheckRequests()
	select {
	case <-ack:
	default:
		t.Fatal("the request was not answered")
	}
	if len(r.bypassCheckReq) != 0 {
		t.Fatal("the request is still there")
	}
}

// An old run that ends after a new one has begun does not say "off": the new run's state is the truth then.
func TestRealKeepBypassOfOldRunStaysSilent(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	events := make(chan BypassState, 8)
	r.OnBypass = func(s BypassState) { events <- s }
	old, next := &bypassRun{}, &bypassRun{}
	r.bypassRun.Store(old)
	r.bypassOn.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.keepBypass(ctx, r.bypassMemory(), newDNSChain(ctx), bypassNetwork{}, old, newBypassPublisher(), nil)
	}()
	r.bypassRun.Store(next) // the next run is up before the old one is out of its loop
	cancel()
	<-done
	select {
	case s := <-events:
		t.Fatalf("the old run published %+v after the new one began", s)
	default:
	}
}

func TestChangesBypassState(t *testing.T) {
	for _, c := range []struct {
		event flow.Event
		want  bool
	}{
		{flow.Event{Kind: flow.EventOpened, Service: "xs", Part: "site"}, true},
		{flow.Event{Kind: flow.EventBroken, Service: "xs", Part: "site"}, true},
		{flow.Event{Kind: flow.EventOpened, Name: "example.com"}, true},
		{flow.Event{Kind: flow.EventOpened}, false},                // a name outside the set, only counted
		{flow.Event{Kind: flow.EventFailed, Service: "xs"}, false}, // a failure changes no result
		{flow.Event{Kind: flow.EventFailed, Name: "example.com"}, false},
	} {
		if got := changesBypassState(c.event); got != c.want {
			t.Fatalf("%+v: %v, want %v", c.event, got, c.want)
		}
	}
}

// A new network: the run's state follows, one event is due, and the log says known or new and nothing else.
func TestAnnounceBypassNetwork(t *testing.T) {
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)
	run, pub := &bypassRun{}, newBypassPublisher()
	announceBypassNetwork(run, pub, "mobile", false)
	if run.network.Kind != "mobile" || run.network.Known || run.network.ChangedUnix == 0 || len(pub.sig) != 1 {
		t.Fatalf("run = %+v, signals %d", run.network, len(pub.sig))
	}
	announceBypassNetwork(run, pub, "wifi", true)
	if !run.network.Known || run.network.Kind != "wifi" {
		t.Fatalf("run = %+v", run.network)
	}
	text := logged.String()
	if !strings.Contains(text, "network changed (new)") || !strings.Contains(text, "network changed (known)") || strings.Contains(text, "mobile") || strings.Contains(text, "wifi") {
		t.Fatalf("log = %q", text)
	}
}

// An IDN entered as UTF-8 is stored as punycode, so the names flows carry find it.
func TestOwnBypassSiteIDN(t *testing.T) {
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.SetRules(geo.Rules{Bypass: geo.Selection{Sites: []string{"Пример.РФ"}}}); err != nil {
		t.Fatal(err)
	}
	r := &Real{geo: store}
	for name, want := range map[string]bool{"xn--e1afmkfd.xn--p1ai": true, "www.xn--e1afmkfd.xn--p1ai": true, "example.com": false} {
		if got := r.ownBypassSite(name); got != want {
			t.Errorf("ownBypassSite(%q) = %t", name, got)
		}
	}
}
