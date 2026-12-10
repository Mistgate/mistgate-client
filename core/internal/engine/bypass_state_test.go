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

func TestBuildBypassStateNewerOfCheckAndMemory(t *testing.T) {
	run := &bypassRun{found: map[bypassKey]bypassFound{
		{Service: "xs", Part: "site"}:  {Outcome: outBypass, Strategy: 6, At: t0},
		{Service: "xs", Part: "video"}: {Outcome: outAddressClosed, At: t0},
		{Service: "xt", Part: "main"}:  {Outcome: outSelf, Strategy: 1, At: t0},
	}}
	memory := []flow.PartResult{
		{Service: "xs", Part: "site", Strategy: 1, At: t0.Add(-time.Minute)},  // older than the check
		{Service: "xs", Part: "video", Strategy: 4, At: t0.Add(time.Minute)},  // newer than the check
		{Service: "xt", Part: "main", Strategy: 3, At: t0},                    // same time: the check
		{Service: "xs", Part: "api", Strategy: 2, At: t0.Add(time.Minute)},    // hidden
		{Service: "gone", Part: "main", Strategy: 5, At: t0.Add(time.Minute)}, // not in the set
	}
	state := buildBypassState(true, testSet(t), "*", rulesOn("xs"), memory, nil, run)
	site, _ := partOf(state, "xs", "site")
	if site.Outcome != "bypass" || site.Strategy != 6 || site.AtUnix != t0.Unix() {
		t.Fatalf("site = %+v: the check is newer", site)
	}
	video, _ := partOf(state, "xs", "video")
	if video.Outcome != "bypass" || video.Strategy != 4 || video.AtUnix != t0.Add(time.Minute).Unix() {
		t.Fatalf("video = %+v: the memory is newer", video)
	}
	main, _ := partOf(state, "xt", "main")
	if main.Outcome != "self" || main.Strategy != 1 {
		t.Fatalf("main = %+v: a tie goes to the check", main)
	}
	// the memory alone: 1 is "opens as it is", more is a strategy
	state = buildBypassState(true, testSet(t), "*", rulesOn("xs"), memory[:2], nil, nil)
	if p, _ := partOf(state, "xs", "site"); p.Outcome != "self" || p.Strategy != 1 {
		t.Fatalf("site from the memory = %+v", p)
	}
	if p, _ := partOf(state, "xs", "video"); p.Outcome != "bypass" || p.Strategy != 4 {
		t.Fatalf("video from the memory = %+v", p)
	}
}

func TestBuildBypassStateCheckingKeepsThePreviousOutcome(t *testing.T) {
	run := &bypassRun{
		check:    BypassCheck{Running: true, Done: 1, Total: 2},
		checking: map[bypassKey]struct{}{{Service: "xs", Part: "video"}: {}, {Site: "example.com"}: {}},
		found: map[bypassKey]bypassFound{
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
		found:     map[bypassKey]bypassFound{{Service: "xs", Part: "site"}: {Outcome: outSelf, Strategy: 1, At: t0}},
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
	run := &bypassRun{found: map[bypassKey]bypassFound{{Site: "example.net"}: {Outcome: outNoAddress, At: t0}}}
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
		checking:  map[bypassKey]struct{}{{Service: "xs", Part: "video"}: {}},
		found: map[bypassKey]bypassFound{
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
	if len(got) != 2+bypassMaxSites || got[0] != (bypassKey{Service: "xs", Part: "site"}) || got[1] != (bypassKey{Service: "xs", Part: "video"}) || got[2].Site != "sitea.example" {
		t.Fatalf("targets = %v", got)
	}
}

func TestBypassRunCheckLifecycle(t *testing.T) {
	run := &bypassRun{}
	targets := []bypassKey{{Service: "xs", Part: "site"}, {Site: "example.com"}}
	if !run.begin(true, targets) {
		t.Fatal("no check was under way")
	}
	if run.begin(false, targets) {
		t.Fatal("a second check began while one was under way")
	}
	run.record(targets[0], bypassFound{Outcome: outSelf, Strategy: 1, At: t0})
	run.record(targets[0], bypassFound{Outcome: outSelf, Strategy: 1, At: t0}) // twice: counted once
	if run.check.Done != 1 || run.check.Total != 2 || !run.check.First {
		t.Fatalf("check = %+v", run.check)
	}
	run.finish(t0, true)
	if run.check.Running || run.check.LastUnix != t0.Unix() || !run.allowlist || len(run.checking) != 0 {
		t.Fatalf("check = %+v, allowlist %v", run.check, run.allowlist)
	}
	if !run.begin(false, targets) || run.check.LastUnix != t0.Unix() {
		t.Fatalf("a new check keeps the time of the last: %+v", run.check)
	}
	run.setNetwork("mobile", false, t0)
	if run.check != (BypassCheck{}) || run.allowlist || run.found != nil || run.network.Kind != "mobile" || run.network.Known {
		t.Fatalf("a new network starts clean: %+v", run)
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
