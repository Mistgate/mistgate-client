package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
)

// told is the history in short, the oldest first: "p1>p2 no_server_answers service auto".
func told(moves Moves) (out []string) {
	for _, m := range slices.Backward(moves.Moves) {
		line := m.From.ID + ">" + m.To.ID + " " + m.Reason + " " + m.By
		if m.Auto {
			line += " auto"
		}
		out = append(out, line)
	}
	return out
}

func wantMoves(t *testing.T, manager *Manager, want ...string) {
	t.Helper()
	if got := told(manager.Moves()); !slices.Equal(got, want) {
		t.Fatalf("history = %q, want %q", got, want)
	}
}

func historyManager(t *testing.T, onServerDown string, paths ...string) (*Manager, *engine.Fake, func(server string), func(path string)) {
	t.Helper()
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetProfiles(autoProfiles(paths...)...)
	store := testSettings(t, "off")
	if _, err := store.Set(map[string]json.RawMessage{"on_server_down": json.RawMessage(`"` + onServerDown + `"`)}); err != nil {
		t.Fatal(err)
	}
	timing := defaultManagerTiming()
	timing.probeInterval = time.Hour
	manager := newManagerWithTimings(fake, store.Get, timing, []time.Duration{2 * time.Millisecond})
	t.Cleanup(manager.Close)
	subscription, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)
	connect := func(server string) {
		t.Helper()
		if _, err := manager.Connect(context.Background(), engine.Target{Server: server, Protocol: "auto", Sub: "sub"}); err != nil {
			t.Fatal(err)
		}
	}
	// the history is read at the event, as the window does
	up := func(path string) {
		t.Helper()
		if got := waitForStatus(t, subscription.C, connected); got.ServerID != path {
			t.Fatalf("connected to %q, want %s", got.ServerID, path)
		}
	}
	return manager, fake, connect, up
}

func TestHistoryOfAuto(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "reconnect", "p1", "p2", "p3")
	fake.SetFailing("p1")
	connect("auto")
	up("p2")
	wantMoves(t, manager, "p1>p2 no_server_answers service auto")
	fake.SetFailing("p2")
	manager.NetworkChanged("wake", time.Hour) // the connection dies on p2
	up("p1")
	wantMoves(t, manager, "p1>p2 no_server_answers service auto", "p2>p1 session_lost service auto")
	manager.NetworkChanged("wake", time.Hour) // and on p1, which is there again
	up("p1")
	connect("auto") // the person asks Auto again: another path, but not one they picked
	up("p1")
	fake.SetFailing()
	connect("p3")
	up("p3")
	connect("auto")
	up("p1")
	wantMoves(t, manager, "p1>p2 no_server_answers service auto", "p2>p1 session_lost service auto", "p1>p3  person", "p3>p1  person auto")
	moves := manager.Moves()
	if moves.Kept != "memory" || moves.Moves[0].N != 4 || moves.Moves[0].Unix == 0 || moves.Moves[0].From.Name != "p3" || moves.Moves[0].From.Protocol != "hysteria2" {
		t.Fatalf("moves = %+v", moves)
	}
}

func TestHistoryOfANamedServer(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "next", "p1", "p2", "p3")
	connect("p1")
	up("p1")
	wantMoves(t, manager)
	fake.SetFailing("p1")
	manager.NetworkChanged("wake", time.Hour)
	up("p2")
	wantMoves(t, manager, "p1>p2 session_lost service")
	fake.SetFailing("p1", "p2")
	manager.NetworkChanged("wake", time.Hour)
	up("p3") // from where it was, not from the server that was picked long ago
	wantMoves(t, manager, "p1>p2 session_lost service", "p2>p3 session_lost service")
}

func TestHistoryLeavesOut(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "reconnect", "p1", "p2")
	connect("p1")
	up("p1")
	if _, err := manager.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	connect("p2") // after a disconnect it is a new connect
	up("p2")
	fake.SetFailing("p1", "p2")
	manager.NetworkChanged("wake", time.Hour) // nothing answers: no move
	waitForStarts(t, fake, 6)
	wantMoves(t, manager)
	fake.SetFailing()
	up("p2")
	wantMoves(t, manager)
}

// The server the person picked fails and comes up all the same: the move is theirs, from where they were.
func TestHistoryOfAPickThatFailedFirst(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "reconnect", "p1", "p2")
	connect("p1")
	up("p1")
	manager.NetworkChanged("wake", time.Hour)
	fake.SetFailing("p1", "p2")
	starts := fake.StartCount()
	waitForStarts(t, fake, starts+1)
	connect("p2") // while the session is coming back, so it is retried
	waitForStarts(t, fake, fake.StartCount()+3)
	fake.SetFailing()
	up("p2")
	wantMoves(t, manager, "p1>p2  person")
}

// The server the person picked did not answer until the subscription was asked for again: still their pick.
func TestHistoryOfAPickThatCameUpLater(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "reconnect", "p1", "p2")
	connect("p1")
	up("p1")
	fake.SetFailing("p2")
	connect("p2")
	waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "error" })
	fake.SetFailing()
	manager.Resync("changed")
	up("p2")
	wantMoves(t, manager, "p1>p2  person")
}

// The person leaves a live session for something that does not come up at once.
func TestHistoryOfAConnectThatWentElsewhere(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "next", "p1", "p2", "p3")
	connect("p3")
	up("p3")
	fake.SetFailing("p1")
	connect("auto") // p1 fails, p2 comes up: from where they were
	up("p2")
	wantMoves(t, manager, "p3>p2  person auto")
	fake.SetFailing("p1", "p2")
	manager.NetworkChanged("wake", time.Hour)
	up("p3")
	fake.SetFailing("p1", "p3")
	manager.NetworkChanged("wake", time.Hour)
	up("p2")
	starts := fake.StartCount()
	fake.SetFailing("p1", "p2")
	manager.NetworkChanged("wake", time.Hour)
	waitForStarts(t, fake, starts+1)
	connect("p1") // while the session is coming back: it does not answer, and "next" goes on from it
	up("p3")
	moves := told(manager.Moves())
	if last := moves[len(moves)-1]; !strings.HasPrefix(last, "p1>p3 no_server_answers service") {
		t.Fatalf("history = %q", moves)
	}
}

// Without a network the picked server is given up too, and no path has failed by name: it was the service that went on.
func TestHistoryOfAPickGivenUpOffline(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "next", "p1", "p2", "p3")
	connect("p1")
	up("p1")
	fake.SetFailStartCode("offline")
	starts := fake.StartCount()
	manager.NetworkChanged("wake", time.Hour)
	waitForStarts(t, fake, starts+1)
	connect("p3")
	waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "reconnecting" && s.Server != "p1" && s.Server != "p3" })
	fake.SetFailing("p3")
	fake.SetFailStartCode("")
	waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "connected" })
	got := told(manager.Moves())
	if len(got) != 1 || !strings.HasPrefix(got[0], "p3>") || !strings.Contains(got[0], " service") {
		t.Fatalf("history = %q", got)
	}
}

// The person presses Connect again while the session is coming back, and the rule for allowlists moves it.
func TestHistoryOfTheRuleAfterAPress(t *testing.T) {
	r := newRigWith(t, "S", nil, whitelistProfiles()...)
	r.setting(t, "whitelist_auto", "true")
	r.fake.SetFailing("p1")
	connectTo(t, r.manager, "auto")
	waitForStatus(t, r.events.C, func(s Status) bool { return s.State == "connected" && s.ServerID == "p2" })
	r.fake.SetFailStartCode("offline")
	r.manager.NetworkChanged("wake", time.Hour)
	waitForStatus(t, r.events.C, func(s Status) bool { return s.State == "reconnecting" })
	connectTo(t, r.manager, "auto")
	waitForManagerStatus(t, r.manager, func(s Status) bool { return s.State == "reconnecting" && s.WhitelistByRule })
	r.fake.SetFailStartCode("")
	waitForManagerStatus(t, r.manager, func(s Status) bool { return s.State == "connected" })
	wantMoves(t, r.manager, "p1>p2 no_server_answers service auto", "p2>wl  service")
}

// Another path was tried after a change of the settings and failed: the session is where it was.
func TestHistoryOfAReconnectThatCameBack(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "reconnect", "p1", "p2", "p3")
	fake.SetFailing("p1")
	connect("auto")
	up("p2")
	was := told(manager.Moves())
	fake.SetFailing("p1", "p3")
	fake.SetProfiles(autoProfiles("p1", "p3")...)
	fake.SetStale(true)
	manager.SubscriptionsChanged() // p2 is gone, the others do not answer yet
	starts := fake.StartCount()
	waitForStarts(t, fake, starts+2)
	fake.SetFailing("p1")
	up("p3")
	wantMoves(t, manager, append(was, "p2>p3  service auto")...)
}

// The subscription has no such path any more: a move of the service's, though a person began the session, and nothing failed.
func TestHistoryOfAPathThatIsGone(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "reconnect", "p1", "p2")
	connect("auto")
	up("p1")
	fake.SetProfiles(autoProfiles("p2")...)
	fake.SetStale(true)
	manager.SubscriptionsChanged()
	up("p2")
	wantMoves(t, manager, "p1>p2  service auto")
}

// The status tells why the path that is up now was taken, not why one before it was.
func TestTheNoteOfAMoveGoesWithItsPath(t *testing.T) {
	manager, fake, connect, up := historyManager(t, "reconnect", "p1", "p2", "p3")
	note := func() string {
		s, err := manager.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if s.Switched == nil {
			return ""
		}
		return s.Switched.FromServer + " " + s.Switched.Reason
	}
	fake.SetFailing("p1")
	connect("auto")
	up("p2")
	if got := note(); got != "p1 no_server_answers" {
		t.Fatalf("after the first path failed: %q", got)
	}
	fake.SetFailing("p1", "p3")
	manager.NetworkChanged("wake", time.Hour)
	up("p2")
	if got := note(); got != "p1 no_server_answers" {
		t.Fatalf("back on the same path: %q", got)
	}
	fake.SetFailing()
	fake.SetProfiles(autoProfiles("p3")...)
	fake.SetStale(true)
	manager.SubscriptionsChanged()
	up("p3")
	if got := note(); got != "" {
		t.Fatalf("on another path, which nothing led to but the list: %q", got)
	}
	wantMoves(t, manager, "p1>p2 no_server_answers service auto", "p2>p3  service auto")
}

// A quicker path answers the probes and then does not come up. The session is back where it was, and so is its note: not of
// the path that was tried.
func TestTheNoteStaysWhenAMoveByChoiceFails(t *testing.T) {
	r := newRigWith(t, "S", nil, autoProfiles("p0", "p1", "p2", "p3")...)
	r.fake.SetMeasure(map[string]time.Duration{"p2": 80 * time.Millisecond, "p3": 100 * time.Millisecond})
	r.fake.SetRTT(200)
	r.fake.SetFailing("p0")
	r.connect(t)
	r.idle(t, 40*time.Minute)
	r.measured(t, 1)
	r.fake.SetFailing("p0", "p2", "p3")
	r.c.advance(2*time.Hour + 5*time.Minute)
	r.measured(t, 2)
	s := waitForStatus(t, r.events.C, connected)
	if s.ServerID != "p1" || r.fake.StartCount() < 3 || s.Switched == nil || s.Switched.FromServer != "p0" || s.Switched.Reason != "no_server_answers" {
		t.Fatalf("on %s after %d starts, with the note %+v", s.ServerID, r.fake.StartCount(), s.Switched)
	}
}

func TestHistoryOfMovesByChoice(t *testing.T) {
	r := quickPath(t, nil)
	r.connect(t)
	r.confirmed(t)
	r.upgraded(t, "p2")
	wantMoves(t, r.manager, "p1>p2 upgrade service auto")

	r = whitelisted(t, nil)
	wantMoves(t, r.manager, "p1>wl session_lost service")
	r.answeredTwice(t)
	r.c.advance(4 * time.Second)
	r.ticks(t)
	r.c.advance(2 * time.Second)
	waitForStatus(t, r.events.C, connected)
	wantMoves(t, r.manager, "p1>wl session_lost service", "wl>p1 return service auto")
}

func testHistory(t *testing.T, dir string, c *clock) *History {
	t.Helper()
	h := OpenHistory(dir)
	h.Now = c.now
	h.kept.Since = min(h.kept.Since, c.now().Unix())
	t.Cleanup(h.Flush) // a write under way must not run into the end of the test's folder
	return h
}

func ids(moves Moves) (out []uint64) {
	for _, m := range moves.Moves {
		out = append(out, m.N)
	}
	return out
}

func TestHistoryOnTheDisk(t *testing.T) {
	dir, c := t.TempDir(), newClock()
	h := testHistory(t, dir, newClock()) // a clock of its own, which stands still: a late Flush of this one has nothing to write
	h.add(MovePath{ID: "a", Name: "Frankfurt"}, MovePath{ID: "b"}, "degraded", "service", true)
	h.Flush()
	c.advance(historyKeep - time.Hour)
	h = testHistory(t, dir, c)
	h.add(MovePath{ID: "b"}, MovePath{ID: "a"}, "", "person", false)
	got := h.Moves()
	if !slices.Equal(ids(got), []uint64{2, 1}) || got.Kept != "disk" || got.Moves[1].From.Name != "Frankfurt" || got.Moves[1].Reason != "degraded" || !got.Moves[1].Auto {
		t.Fatalf("after a restart: %+v", got)
	}
	c.advance(2 * time.Hour)
	if got := h.Moves(); !slices.Equal(ids(got), []uint64{2}) || got.SinceUnix != c.now().Add(-historyKeep).Unix() {
		t.Fatalf("after 7 days: %+v", got)
	}
	h.Flush()
	if data, _ := os.ReadFile(filepath.Join(dir, historyFile)); strings.Contains(string(data), "Frankfurt") || !strings.Contains(string(data), `"n":2`) {
		t.Fatalf("the file after 7 days: %s", data)
	}
	if err := os.WriteFile(filepath.Join(dir, historyFile), fmt.Appendf(nil, `{"moves":[{"n":1,"unix":%d,"auto":"x"}]}`, c.now().Unix()), 0600); err != nil {
		t.Fatal(err)
	}
	if got := testHistory(t, dir, c).Moves(); len(got.Moves) != 0 || got.SinceUnix == 0 {
		t.Fatalf("a broken file: %+v", got)
	}
}

func TestHistoryInMemoryWritesNothing(t *testing.T) {
	t.Chdir(t.TempDir())
	h := testHistory(t, "", newClock())
	h.add(MovePath{ID: "a"}, MovePath{ID: "b"}, "", "service", false)
	h.Flush()
	if files, _ := os.ReadDir("."); len(files) != 0 || h.Moves().Kept != "memory" {
		t.Fatalf("files = %v, kept %s", files, h.Moves().Kept)
	}
}

func TestHistoryKeepsAHundred(t *testing.T) {
	c := newClock()
	h := testHistory(t, "", c)
	for range historyMax + 5 {
		h.add(MovePath{ID: "a"}, MovePath{ID: "b"}, "", "service", false)
		c.advance(time.Second)
	}
	got := h.Moves()
	if len(got.Moves) != historyMax || got.Moves[0].N != historyMax+5 || got.SinceUnix != got.Moves[historyMax-1].Unix {
		t.Fatalf("%d moves, the last is %d, since %d", len(got.Moves), got.Moves[0].N, got.SinceUnix)
	}
}

func TestHistoryGoesWithTheSubscription(t *testing.T) {
	dir := t.TempDir()
	h := testHistory(t, dir, newClock())
	var live atomic.Value // a late Flush of an earlier move asks too
	live.Store([]string{"one", "two"})
	h.SubOf = func(path string) string { return map[string]string{"a": "one", "b": "one", "c": "two"}[path] }
	h.Subs = func() []string { return live.Load().([]string) }
	h.add(h.pathOf("a", "A", ""), h.pathOf("b", "B", ""), "", "service", false)
	h.add(h.pathOf("b", "B", ""), h.pathOf("c", "C", ""), "", "person", false)
	h.add(h.pathOf("c", "C", ""), h.pathOf("c", "C2", ""), "", "service", false)
	h.add(h.pathOf("c", "C", ""), h.pathOf("a", "A", ""), "", "service", false)
	from := h.pathOf("a", "A", "")
	h.Flush()
	live.Store([]string{"two"})
	h.Flush() // no window asks and nothing moves
	if data, _ := os.ReadFile(filepath.Join(dir, historyFile)); strings.Contains(string(data), `"one"`) {
		t.Fatalf("the file after the subscription was removed: %s", data)
	}
	if got := ids(h.Moves()); !slices.Equal(got, []uint64{3}) {
		t.Fatalf("after the subscription was removed: %v", got)
	}
	h.add(from, h.pathOf("c", "C", ""), "", "person", false) // the session was still on it
	h.Flush()
	if data, _ := os.ReadFile(filepath.Join(dir, historyFile)); strings.Contains(string(data), `"one"`) || !strings.Contains(string(data), `"two"`) {
		t.Fatalf("the file: %s", data)
	}
}

// A clock that was ahead: the moves noted then have a wrong time and are not shown, the later ones are, in their order.
func TestHistoryAndAClockThatWasAhead(t *testing.T) {
	c := newClock()
	h := testHistory(t, "", c)
	add := func() { h.add(MovePath{ID: "a"}, MovePath{ID: "b"}, "", "service", false) }
	add()
	c.advance(time.Hour)
	add()
	c.advance(-30 * time.Minute)
	add()
	if got := ids(h.Moves()); !slices.Equal(got, []uint64{3, 1}) {
		t.Fatalf("shown: %v", got)
	}
	// far ahead: what is gone is said to be, also when the clock is right again and a while after
	c.advance(historyKeep + time.Hour)
	if got := h.Moves(); len(got.Moves) != 0 {
		t.Fatalf("far ahead: %+v", got)
	}
	c.advance(-historyKeep - 30*time.Minute)
	gone := c.now().Add(30 * time.Minute).Unix()
	if got := h.Moves().SinceUnix; got != c.now().Unix() {
		t.Fatalf("since %d, now %d", got, c.now().Unix())
	}
	c.advance(time.Hour)
	if got := h.Moves().SinceUnix; got != gone {
		t.Fatalf("since %d, want %d", got, gone)
	}
	c.advance(-1000 * time.Hour) // far behind, and right again
	h.Moves()
	c.advance(1000 * time.Hour)
	if got := h.Moves().SinceUnix; got != gone {
		t.Fatalf("since %d after a clock that was behind, want %d", got, gone)
	}
}

// A refresh took the path out of the list while the session went to it.
func TestHistoryOfAPathThatLeftTheList(t *testing.T) {
	dir := t.TempDir()
	history := OpenHistory(dir)
	var removed atomic.Bool
	history.SubOf = func(string) string { return "" }
	history.Subs = func() []string {
		if removed.Load() {
			return nil
		}
		return []string{"sub"}
	}
	fake := engine.NewFake(engine.FakeConfig{StepDelay: time.Millisecond})
	fake.SetProfiles(autoProfiles("p1", "p2")...)
	manager := NewManager(fake, testSettings(t, "off").Get, RouteState{History: history})
	defer manager.Close()
	for _, server := range []string{"p1", "p2"} {
		if _, err := manager.Connect(context.Background(), engine.Target{Server: server, Protocol: "auto", Sub: "sub"}); err != nil {
			t.Fatal(err)
		}
		waitForManagerStatus(t, manager, func(s Status) bool { return s.State == "connected" && s.ServerID == server })
	}
	wantMoves(t, manager, "p1>p2  person")
	history.Flush()
	inFile := func() bool {
		data, err := os.ReadFile(filepath.Join(dir, historyFile))
		return err != nil || strings.Contains(string(data), `"p1"`)
	}
	if !inFile() {
		t.Fatal("the move is not in the file")
	}
	removed.Store(true)
	manager.SubscriptionsChanged() // nobody asks for the history
	waitUntilTrue(t, func() bool { history.mu.Lock(); defer history.mu.Unlock(); return len(history.kept.Moves) == 0 })
	history.Flush() // waits for the one under way
	if inFile() {
		t.Fatal("the move is in the file still")
	}
}

// The network could not be closed after a sign-in when the person picked Auto: the connect that follows is theirs, and what
// was lost before is not told as its reason.
func TestHistoryOfAConnectAfterASignIn(t *testing.T) {
	times := still
	times.tick = 5 * time.Millisecond
	r := newLoginRig(t, "while", times)
	r.open()
	r.fake.SetFailing()
	r.fake.SetProfiles(autoProfiles("p2")...)
	r.fake.SetHoldResult(false)
	connectTo(t, r.Manager, "auto")
	r.fake.SetHoldResult(true)
	status := waitForManagerStatus(t, r.Manager, func(s Status) bool { return s.State == "connected" })
	if status.Switched != nil {
		t.Fatalf("switched = %+v", status.Switched)
	}
	if got := told(r.Moves()); !slices.Equal(got, []string{"p1>p2  person auto"}) {
		t.Fatalf("history = %q", got)
	}
}

// The window's contract: the names of the keys, and an empty list that is a list.
func TestHistoryJSON(t *testing.T) {
	h := testHistory(t, "", newClock())
	if data, _ := json.Marshal(h.Moves()); string(data) != fmt.Sprintf(`{"kept":"memory","since_unix":%d,"moves":[]}`, h.now().Unix()) {
		t.Fatalf("empty: %s", data)
	}
	h.add(MovePath{"a", "A", "vless", "s"}, MovePath{"b", "B", "awg", "s"}, "degraded", "service", true)
	want := fmt.Sprintf(`[{"n":1,"unix":%d,"from":{"id":"a","name":"A","protocol":"vless","sub":"s"},"to":{"id":"b","name":"B","protocol":"awg","sub":"s"},"reason":"degraded","by":"service","auto":true}]`, h.now().Unix())
	if data, _ := json.Marshal(h.Moves().Moves); string(data) != want {
		t.Fatalf("%s, want %s", data, want)
	}
}

// A file that cannot be read at the start may be whole: it is not written over, and is there again at the next start.
func TestAHistoryThatIsHeldAtTheStart(t *testing.T) {
	dir, c := t.TempDir(), newClock()
	h := testHistory(t, dir, c)
	h.add(MovePath{ID: "a"}, MovePath{ID: "b"}, "", "person", false)
	h.Flush()
	path := filepath.Join(dir, historyFile)
	if err := errors.Join(os.Rename(path, path+"-away"), os.Mkdir(path, 0700)); err != nil { // nobody can read a directory
		t.Fatal(err)
	}
	h = testHistory(t, dir, c)
	if err := errors.Join(os.Remove(path), os.Rename(path+"-away", path)); err != nil {
		t.Fatal(err)
	}
	h.add(MovePath{ID: "b"}, MovePath{ID: "c"}, "", "person", false)
	h.Flush()
	if got := h.Moves(); len(got.Moves) != 1 || got.Moves[0].To.ID != "c" || got.Kept != "memory" {
		t.Fatalf("this run: %+v", got)
	}
	if got := testHistory(t, dir, c).Moves(); len(got.Moves) != 1 || got.Moves[0].To.ID != "b" || got.Kept != "disk" {
		t.Fatalf("at the next start: %+v", got)
	}
}
