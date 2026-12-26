package engine

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mistgate-bypass/flow"
	"github.com/mistgate/mistgate-bypass/sets"
	"github.com/mistgate/mistgate-client/core/internal/geo"
)

// testBypassSet is a set of the tests' own: one service with a hidden part, a QUIC part and a part the library cannot
// act on, one plain, and one that has no way anywhere.
const testBypassSet = `{"v":1,"seq":7,"date_unix":1794960000,
 "countries":{"ru":{"quick":[6,16],"quic_off":["xs"]},"*":{"quick":[6],"quic_off":[]}},
 "categories":["popular"],
 "services":[
  {"id":"xs","name":"Example","icon":"media-video","categories":["popular"],"parts":[
   {"id":"site","kind":"tls","domains":["example.com"],"checks":["https://www.example.com/"]},
   {"id":"video","kind":"tls","domains":["media.example.com"],"checks":["https://media.example.com/"]},
   {"id":"api","kind":"tls","hidden":true,"domains":["api.example.com"],"checks":["https://api.example.com/"]},
   {"id":"quic","kind":"quic-off","domains":["example.com"]},
   {"id":"voice","kind":"voice"}]},
  {"id":"xt","name":"Example two","icon":"headset","categories":["popular"],"parts":[
   {"id":"main","kind":"tls","domains":["example.net"],"checks":["https://example.net/"]}]},
  {"id":"xn","name":"Example none","icon":"send-diagonal","categories":["popular"],"parts":[
   {"id":"main","kind":"tls","domains":["example.org"],"quick":{"*":[],"ru":[]}}]}
 ]}`

func testSet(t *testing.T) *sets.Set {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(private, []byte(testBypassSet)))
	set, err := sets.OpenWith(public, []byte(testBypassSet), []byte(sig), 0)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func rulesOn(ids ...string) geo.Rules {
	rules := geo.Rules{}
	for _, id := range ids {
		rules.Bypass.Collections = append(rules.Bypass.Collections, "service:"+id)
	}
	return rules
}

func partOf(state BypassState, service, part string) (BypassPart, bool) {
	for _, s := range state.Services {
		if s.ID == service {
			for _, p := range s.Parts {
				if p.ID == part {
					return p, true
				}
			}
		}
	}
	return BypassPart{}, false
}

var t0 = time.Unix(1_800_000_000, 0)

func TestBuildBypassStateListsWhatTheWindowShows(t *testing.T) {
	state := buildBypassState(true, testSet(t), "*", rulesOn("xt", "other"), nil, nil, nil)
	if len(state.Services) != 2 || state.Services[0].ID != "xs" || state.Services[1].ID != "xt" {
		t.Fatalf("services = %+v: only the ones with a way, in the order of the set", state.Services)
	}
	if state.Services[0].On || !state.Services[1].On {
		t.Fatalf("on = %v, %v: only xt is chosen", state.Services[0].On, state.Services[1].On)
	}
	var ids []string
	for _, p := range state.Services[0].Parts {
		ids = append(ids, p.ID+"="+p.Outcome)
	}
	// "api" is hidden; "quic" is off in "*" so it is not listed; "voice" is a part the library cannot act on
	want := []string{"site=unchecked", "video=unchecked", "voice=unsupported"}
	if len(ids) != len(want) {
		t.Fatalf("parts = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("parts = %v, want %v", ids, want)
		}
	}
	if state.Set.Seq != 7 || state.Set.DateUnix != 1794960000 {
		t.Fatalf("set = %+v", state.Set)
	}
}

func TestBuildBypassStateQUICOff(t *testing.T) {
	state := buildBypassState(true, testSet(t), "ru", geo.Rules{}, nil, nil, nil)
	if p, ok := partOf(state, "xs", "quic"); !ok || p.Outcome != "quic_off" || p.Strategy != 0 || p.AtUnix != 0 || p.Checking {
		t.Fatalf("quic = %+v, %v: refused in ru", p, ok)
	}
	// it has an outcome of its own even with no network or check: it is a fact of the set
	state = buildBypassState(false, testSet(t), "ru", geo.Rules{}, nil, nil, nil)
	if p, ok := partOf(state, "xs", "quic"); !ok || p.Outcome != "quic_off" {
		t.Fatalf("quic with the bypass off = %+v, %v", p, ok)
	}
}

// A check that opened a target has written it to the memory itself, so the memory has the last word on it; one that found
// a target closed writes nothing, and counts only if it is newer than what the memory and the ladder know.
func TestBuildBypassStateCheckAgainstMemory(t *testing.T) {
	run := &bypassRun{
		found: map[flow.Target]flow.Found{
			{Service: "xs", Part: "site"}:  {Outcome: outBypass, Strategy: 6, At: t0},
			{Service: "xs", Part: "video"}: {Outcome: outExhausted, At: t0},
			{Service: "xt", Part: "main"}:  {Outcome: outAddressClosed, At: t0},
			{Site: "example.com"}:          {Outcome: outExhausted, At: t0},
			{Site: "example.net"}:          {Outcome: outSelf, Strategy: 1, At: t0},
		},
		opened: map[flow.Target]time.Time{{Site: "example.com"}: t0.Add(time.Second)},
	}
	memory := []flow.PartResult{
		{Service: "xs", Part: "site", Strategy: 3, At: t0.Add(-time.Minute)}, // a success: the memory says what the ladder will use
		{Service: "xs", Part: "video", Strategy: 4, At: t0.Add(time.Minute)}, // newer than the failure
		{Service: "xt", Part: "main", Strategy: 3, At: t0.Add(-time.Hour)},   // older than the failure
		{Service: "xs", Part: "api", Strategy: 2, At: t0.Add(time.Minute)},   // hidden
		{Service: "gone", Part: "main", Strategy: 5, At: t0},                 // not in the set
	}
	rules := rulesOn("xs", "xt")
	rules.Bypass.Sites = []string{"example.com", "example.net"}
	site := func(name string) (int, time.Time, bool) { // the memory's time moves once an hour at most, so it is old
		if name == "example.com" {
			return 2, t0.Add(-time.Minute), true
		}
		return 0, time.Time{}, false
	}
	state := buildBypassState(true, testSet(t), "*", rules, memory, site, run)
	if p, _ := partOf(state, "xs", "site"); p.Outcome != "bypass" || p.Strategy != 3 || p.AtUnix != t0.Add(-time.Minute).Unix() {
		t.Fatalf("site = %+v: the memory has the last word on a success", p)
	}
	if p, _ := partOf(state, "xs", "video"); p.Outcome != "bypass" || p.Strategy != 4 {
		t.Fatalf("video = %+v: the memory is newer than the failure", p)
	}
	if p, _ := partOf(state, "xt", "main"); p.Outcome != "address_closed" || p.Strategy != 0 || p.AtUnix != t0.Unix() {
		t.Fatalf("main = %+v: the failure is newer than the memory", p)
	}
	if got := state.Sites[0]; got.Outcome != "bypass" || got.Strategy != 2 {
		t.Fatalf("example.com = %+v: the ladder opened it after the failure, though the memory's time did not move", got)
	}
	if got := state.Sites[1]; got.Outcome != "self" || got.Strategy != 1 {
		t.Fatalf("example.net = %+v: a success the memory has no word on is the check's", got)
	}
	// a tie goes to the failure; with nothing known the check's word stands whenever it was
	run.opened = nil
	memory[2].At = t0
	state = buildBypassState(true, testSet(t), "*", rules, memory[:3], nil, run)
	if p, _ := partOf(state, "xt", "main"); p.Outcome != "address_closed" {
		t.Fatalf("main = %+v: a tie goes to the check", p)
	}
	// the memory alone: 1 is "opens as it is", more is a strategy
	state = buildBypassState(true, testSet(t), "*", rules, memory[:2], nil, nil)
	if p, _ := partOf(state, "xs", "site"); p.Outcome != "bypass" || p.Strategy != 3 {
		t.Fatalf("site from the memory = %+v", p)
	}
}

// The ladder calls a connection open at its first bytes, which a target that stalls brings too: what the ladder says
// after the check does not take the outcome away, the next check does.
func TestBuildBypassStateStallsOutlastsTheLadder(t *testing.T) {
	part, own := flow.Target{Service: "xs", Part: "video"}, flow.Target{Site: "example.com"}
	run := &bypassRun{}
	run.setNetwork("wifi", false, t0)
	gen, _ := run.begin(true, []flow.Target{part, own})
	for _, key := range []flow.Target{part, own} {
		run.record(gen, flow.Found{Target: key, Outcome: flow.OutStalls, At: t0})
		run.confirm(flow.Event{Kind: flow.EventOpened, Service: key.Service, Part: key.Part, Name: key.Site, At: t0.Add(time.Minute)})
	}
	run.finish(gen, t0, false)
	rules := rulesOn("xs")
	rules.Bypass.Sites = []string{"example.com"}
	memory := []flow.PartResult{{Service: "xs", Part: "video", Strategy: 1, At: t0.Add(time.Minute)}}
	site := func(string) (int, time.Time, bool) { return 3, t0.Add(time.Minute), true }
	want := func(when, video, own string) {
		t.Helper()
		state := buildBypassState(true, testSet(t), "*", rules, memory, site, run)
		if p, _ := partOf(state, "xs", "video"); p.Outcome != video || state.Sites[0].Outcome != own {
			t.Fatalf("%s: video = %+v, site = %+v", when, p, state.Sites[0])
		}
	}
	want("the ladder was there after the check", "stalls", "stalls")
	gen, _ = run.begin(false, []flow.Target{part, own})
	want("the next check is under way", "stalls", "stalls")
	run.record(gen, flow.Found{Target: part, Outcome: flow.OutSelf, Strategy: 1, At: t0.Add(2 * time.Minute)})
	run.record(gen, flow.Found{Target: own, Outcome: flow.OutBypass, Strategy: 3, At: t0.Add(2 * time.Minute)})
	want("the next check opened both", "self", "bypass")
}

// A short look says so in the state. It does not take "stalls" away, a check that has read the page does.
func TestBuildBypassStateShortLook(t *testing.T) {
	part, own := flow.Target{Service: "xs", Part: "video"}, flow.Target{Site: "example.com"}
	run := &bypassRun{}
	run.setNetwork("wifi", false, t0)
	rules := rulesOn("xs")
	rules.Bypass.Sites = []string{"example.com"}
	check := func(video, site flow.Found) (BypassPart, BypassSite) {
		t.Helper()
		gen, ok := run.begin(false, []flow.Target{part, own})
		if !ok {
			t.Fatal("a check is under way")
		}
		video.Target, site.Target = part, own
		video.At, site.At = time.Now(), time.Now() // an opening of now would say that TCP is not closed
		run.record(gen, video)
		run.record(gen, site)
		run.finish(gen, t0, false)
		state := buildBypassState(true, testSet(t), "*", rules, nil, nil, run)
		if state.Check.Done != 2 {
			t.Fatalf("check = %+v", state.Check)
		}
		p, _ := partOf(state, "xs", "video")
		return p, state.Sites[0]
	}
	if p, s := check(flow.Found{Outcome: flow.OutStalls}, flow.Found{Outcome: flow.OutSelf, Strategy: 1, Short: true}); p.Outcome != "stalls" || p.Short || s.Outcome != "self" || !s.Short {
		t.Fatalf("video = %+v, site = %+v", p, s)
	}
	if p, _ := check(flow.Found{Outcome: flow.OutSelf, Strategy: 1, Short: true}, flow.Found{Outcome: flow.OutSelf, Strategy: 1}); p.Outcome != "stalls" || !run.tcpClosed(part) {
		t.Fatalf("video = %+v after a short look, TCP closed = %v", p, run.tcpClosed(part))
	}
	if p, _ := check(flow.Found{Outcome: flow.OutExhausted, Short: true}, flow.Found{Outcome: flow.OutSelf, Strategy: 1}); p.Outcome != "stalls" {
		t.Fatalf("video = %+v after a short look that nothing opened", p)
	}
	if p, s := check(flow.Found{Outcome: flow.OutSelf, Strategy: 1}, flow.Found{Outcome: flow.OutAddressClosed}); p.Outcome != "self" || p.Short || s.Outcome != "address_closed" || s.Short {
		t.Fatalf("video = %+v, site = %+v after a whole look", p, s)
	}
}

// Over TCP that freezes the app gets no further, so its QUIC is let go, as with a part no strategy opened.
func TestBypassCheckThatStallsClosesTCP(t *testing.T) {
	key := flow.Target{Service: "xs", Part: "video"}
	for outcome, closed := range map[string]bool{flow.OutStalls: true, flow.OutExhausted: true, flow.OutSelf: false} {
		run := &bypassRun{}
		run.setNetwork("wifi", false, t0)
		gen, _ := run.begin(true, []flow.Target{key})
		run.record(gen, flow.Found{Target: key, Outcome: outcome, At: time.Now()})
		if run.tcpClosed(key) != closed {
			t.Fatalf("%s: TCP closed = %v, want %v", outcome, !closed, closed)
		}
	}
}

func TestBuildBypassStateCheckingKeepsThePreviousOutcome(t *testing.T) {
	run := &bypassRun{
		check:    BypassCheck{Running: true, Done: 1, Total: 2},
		checking: map[flow.Target]struct{}{{Service: "xs", Part: "video"}: {}, {Site: "example.com"}: {}},
		found: map[flow.Target]flow.Found{
			{Service: "xs", Part: "site"}:  {Outcome: outSelf, Strategy: 1, At: t0},
			{Service: "xs", Part: "video"}: {Outcome: outExhausted, At: t0},
		},
	}
	rules := rulesOn("xs")
	rules.Bypass.Sites = []string{"example.com"}
	state := buildBypassState(true, testSet(t), "*", rules, nil, nil, run)
	if p, _ := partOf(state, "xs", "site"); p.Checking || p.Outcome != "self" {
		t.Fatalf("site = %+v: it is done", p)
	}
	if p, _ := partOf(state, "xs", "video"); !p.Checking || p.Outcome != "exhausted" {
		t.Fatalf("video = %+v: still being checked, and the window wants the old outcome", p)
	}
	if len(state.Sites) != 1 || !state.Sites[0].Checking || state.Sites[0].Outcome != "unchecked" {
		t.Fatalf("sites = %+v", state.Sites)
	}
	if !state.Check.Running || state.Check.Done != 1 || state.Check.Total != 2 {
		t.Fatalf("check = %+v", state.Check)
	}
}

func TestBuildBypassStateOffHasNoResults(t *testing.T) {
	run := &bypassRun{
		network:   BypassNetwork{Kind: "wifi", Known: true, ChangedUnix: 5},
		allowlist: true,
		check:     BypassCheck{Running: true, First: true, Total: 3},
		found:     map[flow.Target]flow.Found{{Service: "xs", Part: "site"}: {Outcome: outSelf, Strategy: 1, At: t0}},
	}
	memory := []flow.PartResult{{Service: "xs", Part: "video", Strategy: 4, At: t0}}
	rules := rulesOn("xs")
	rules.Bypass.Sites = []string{"example.com"}
	site := func(string) (int, time.Time, bool) { return 3, t0, true }
	state := buildBypassState(false, testSet(t), "*", rules, memory, site, run)
	if state.Active || state.Allowlist || state.Check != (BypassCheck{}) || state.Network != (BypassNetwork{}) {
		t.Fatalf("state = %+v: nothing of the run shows when it is off", state)
	}
	for _, p := range []string{"site", "video"} {
		if part, _ := partOf(state, "xs", p); part.Outcome != "unchecked" || part.Strategy != 0 || part.AtUnix != 0 {
			t.Fatalf("%s = %+v", p, part)
		}
	}
	if state.Sites[0].Outcome != "unchecked" {
		t.Fatalf("site = %+v", state.Sites[0])
	}
	if !state.Services[0].On {
		t.Fatal("a chosen service stays chosen while the bypass is off")
	}
}

func TestBuildBypassStateSites(t *testing.T) {
	run := &bypassRun{found: map[flow.Target]flow.Found{{Site: "example.net"}: {Outcome: outNoAddress, At: t0}}}
	rules := geo.Rules{}
	rules.Bypass.Sites = []string{"example.com", "example.net", "example.org"}
	site := func(name string) (int, time.Time, bool) {
		if name == "example.com" {
			return 3, t0, true
		}
		return 0, time.Time{}, false
	}
	state := buildBypassState(true, testSet(t), "*", rules, nil, site, run)
	got := state.Sites
	if len(got) != 3 || got[0].Outcome != "bypass" || got[0].Strategy != 3 || got[1].Outcome != "no_address" || got[2].Outcome != "unchecked" {
		t.Fatalf("sites = %+v", got)
	}
	if got[0].Site != "example.com" {
		t.Fatalf("sites are in the order of the rules: %+v", got)
	}
}

// The field names and shapes are the window's contract (docs/ipc.md, ui/src/live-bypass.ts).
func TestBypassStateJSON(t *testing.T) {
	run := &bypassRun{
		network:   BypassNetwork{Kind: "wifi", Known: true, ChangedUnix: 100},
		allowlist: false,
		check:     BypassCheck{Running: true, First: true, Done: 1, Total: 3, LastUnix: 200},
		checking:  map[flow.Target]struct{}{{Service: "xs", Part: "video"}: {}},
		found: map[flow.Target]flow.Found{
			{Service: "xs", Part: "site"}: {Outcome: outBypass, Strategy: 6, At: time.Unix(150, 0)},
			{Site: "example.com"}:         {Outcome: outSelf, Strategy: 1, At: time.Unix(160, 0)},
		},
	}
	rules := rulesOn("xs")
	rules.Bypass.Sites = []string{"example.com"}
	state := buildBypassState(true, testSet(t), "ru", rules, nil, nil, run)
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"active":true,"set":{"seq":7,"date_unix":1794960000},` +
		`"network":{"kind":"wifi","known":true,"changed_unix":100},"allowlist":false,` +
		`"check":{"running":true,"first":true,"done":1,"total":3,"last_unix":200},` +
		`"services":[{"id":"xs","on":true,"parts":[` +
		`{"id":"site","outcome":"bypass","strategy":6,"at_unix":150},` +
		`{"id":"video","outcome":"unchecked","checking":true},` +
		`{"id":"quic","outcome":"quic_off"},` +
		`{"id":"voice","outcome":"unsupported"}]},` +
		`{"id":"xt","on":false,"parts":[{"id":"main","outcome":"unchecked"}]}],` +
		`"sites":[{"site":"example.com","outcome":"self","strategy":1,"at_unix":160}]}`
	if string(encoded) != want {
		t.Fatalf("json:\n got %s\nwant %s", encoded, want)
	}
	// with nothing on, lists are [] and not null; the catalogue is only added for bypass.get
	encoded, _ = json.Marshal(buildBypassState(false, testSet(t), "ru", geo.Rules{}, nil, nil, nil).withCatalog(testSet(t), "ru"))
	var decoded struct {
		Sites   []any `json:"sites"`
		Catalog struct {
			Services []struct {
				ID   string `json:"id"`
				Ways bool   `json:"ways"`
			} `json:"services"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded.Sites == nil || len(decoded.Catalog.Services) != 3 {
		t.Fatalf("empty state = %s, %v", encoded, err)
	}
}

func TestBypassTargets(t *testing.T) {
	rules := rulesOn("xs", "xn", "other")
	for i := 0; i < 20; i++ {
		rules.Bypass.Sites = append(rules.Bypass.Sites, "site"+string(rune('a'+i))+".example")
	}
	got := bypassTargets(testSet(t), "*", rules)
	// xs: the two visible parts that have a check address (not the hidden one, nor quic or voice); xn has no way
	if len(got) != 2+bypassMaxSites || got[0] != (flow.Target{Service: "xs", Part: "site"}) || got[1] != (flow.Target{Service: "xs", Part: "video"}) || got[2].Site != "sitea.example" {
		t.Fatalf("targets = %v", got)
	}
}

func TestBypassRunCheckLifecycle(t *testing.T) {
	run := &bypassRun{}
	targets := []flow.Target{{Service: "xs", Part: "site"}, {Site: "example.com"}}
	gen, ok := run.begin(true, targets)
	if !ok {
		t.Fatal("no check was under way")
	}
	if _, ok := run.begin(false, targets); ok {
		t.Fatal("a second check began while one was under way")
	}
	found := flow.Found{Target: targets[0], Outcome: outSelf, Strategy: 1, At: t0}
	run.record(gen, found)
	run.record(gen, found) // twice: counted once
	if run.check.Done != 1 || run.check.Total != 2 || !run.check.First {
		t.Fatalf("check = %+v", run.check)
	}
	run.finish(gen, t0, true)
	if run.check.Running || run.check.LastUnix != t0.Unix() || !run.allowlist || len(run.checking) != 0 {
		t.Fatalf("check = %+v, allowlist %v", run.check, run.allowlist)
	}
	gen, ok = run.begin(false, targets)
	if !ok || run.check.LastUnix != t0.Unix() {
		t.Fatalf("a new check keeps the time of the last: %+v", run.check)
	}
	run.setNetwork("mobile", false, t0)
	if run.check != (BypassCheck{}) || run.allowlist || run.found != nil || run.network.Kind != "mobile" || run.network.Known {
		t.Fatalf("a new network starts clean: %+v", run)
	}
	// the check of the network that was left, still reporting
	run.record(gen, found)
	run.finish(gen, t0, true)
	if run.found != nil || run.check != (BypassCheck{}) || run.allowlist {
		t.Fatalf("a late report of the old check is in the new network's state: %+v", run)
	}
}

// What an old check says after a newer one has begun is not in the state, and the state read meanwhile is a copy.
func TestBypassRunGenerations(t *testing.T) {
	run := &bypassRun{}
	targets := []flow.Target{{Service: "xs", Part: "site"}}
	old, _ := run.begin(false, targets)
	run.setNetwork("wifi", true, t0)
	next, ok := run.begin(true, targets)
	if !ok || next == old {
		t.Fatalf("gen %d after %d, %v", next, old, ok)
	}
	run.record(old, flow.Found{Target: targets[0], Outcome: outExhausted, At: t0})
	run.finish(old, t0, true)
	if snap := run.snapshot(); len(snap.found) != 0 || !snap.check.Running || snap.allowlist || snap.check.Done != 0 {
		t.Fatalf("the old check wrote into the new one: %+v", snap)
	}
	snap := run.snapshot()
	run.record(next, flow.Found{Target: targets[0], Outcome: outSelf, Strategy: 1, At: t0})
	if len(snap.found) != 0 {
		t.Fatal("the snapshot changed with the run")
	}
	run.confirm(flow.Event{Kind: flow.EventOpened, Name: "Example.COM"})
	run.confirm(flow.Event{Kind: flow.EventFailed, Service: "xs", Part: "site"})
	if got := run.snapshot().opened; len(got) != 1 || got[flow.Target{Site: "example.com"}].IsZero() {
		t.Fatalf("opened = %v", got)
	}
}

// At most two events a second, however many signals come: the hub drops a window whose queue fills up.
func TestBypassPublisherLimitsRate(t *testing.T) {
	pub := newBypassPublisher()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var published int
	var mu sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		pub.run(ctx, func() { mu.Lock(); published++; mu.Unlock() })
	}()
	start := time.Now()
	for time.Since(start) < 100*time.Millisecond {
		pub.signal() // 50 signals and more in 100 ms
		time.Sleep(time.Millisecond)
	}
	time.Sleep(1100*time.Millisecond - time.Since(start))
	mu.Lock()
	got := published
	mu.Unlock()
	if got < 1 || got > 2 {
		t.Fatalf("%d events in 1.1 s of signals", got)
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if published != got {
		t.Fatalf("it published after its context ended: %d, was %d", published, got)
	}
}

// An IDN entry is shown in UTF-8, and the memory is asked by the punycode the flows carry.
func TestBuildBypassStateShowsIDNInUTF8(t *testing.T) {
	var asked string
	site := func(name string) (int, time.Time, bool) { asked = name; return 0, time.Time{}, false }
	state := buildBypassState(true, testSet(t), "*", geo.Rules{Bypass: geo.Selection{Sites: []string{"xn--e1afmkfd.xn--p1ai"}}}, nil, site, nil)
	if len(state.Sites) != 1 || state.Sites[0].Site != "пример.рф" || asked != "xn--e1afmkfd.xn--p1ai" {
		t.Fatalf("sites = %+v, memory asked for %q", state.Sites, asked)
	}
}
