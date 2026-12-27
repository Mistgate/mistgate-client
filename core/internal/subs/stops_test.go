package subs

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// refusedStore has a subscription whose device the panel would not enrol, and a clock.
func refusedStore(t *testing.T, code string) (*fakePanel, *Store, string, *time.Time) {
	t.Helper()
	panel := newPanel(t, true)
	store := panel.openStore(t)
	now := time.Now()
	store.SetClock(func() time.Time { return now })
	panel.set(func() { panel.enrolCode = code })
	sub, err := store.Add(context.Background(), panel.link("tok"))
	if err != nil || sub.Error != code {
		t.Fatalf("%+v, %v", sub, err)
	}
	return panel, store, sub.ID, &now
}

// removedStore has a subscription whose device the owner has removed, as the service found by itself.
func removedStore(t *testing.T) (*fakePanel, *Store, string, *time.Time) {
	t.Helper()
	panel, store, sub := managedStore(t)
	now := time.Now()
	store.SetClock(func() time.Time { return now })
	panel.set(func() { panel.keyCodes = map[string]string{keyOf(store): "device_removed"} })
	if _, err := store.RefreshInBackground(context.Background(), sub.ID); errorCode(err) != "device_removed" || !store.List()[0].Removed {
		t.Fatalf("%v, %+v", err, store.List()[0])
	}
	return panel, store, sub.ID, &now
}

// allOfTheServices is every request that no person makes by hand.
func allOfTheServices(store *Store, id string) {
	_, _ = store.RefreshInBackground(context.Background(), id)
	_ = store.RefreshQuietly(context.Background(), id)
	store.Resync(context.Background(), id)
	store.RefreshBeforeConnect(context.Background(), id)
}

// A stop that the owner can lift is asked about once a day, also after the link was dead for a moment: else the home would
// stay without a VPN after the subscription is renewed.
func TestAStopSurvivesADeadLink(t *testing.T) {
	for code := range retryCodes {
		t.Run(code, func(t *testing.T) {
			panel, store, id, now := refusedStore(t, code)
			panel.plainAnswers(404)
			if n := ticks(panel, store, now, 25*time.Hour); n != 1 || store.List()[0].Error != "bad_link" {
				t.Fatalf("%d requests, %+v", n, store.List()[0])
			}
			before := panel.asked()
			for range 5 { // a session that keeps falling asks no more often, and does not put off the one that is due
				allOfTheServices(store, id)
			}
			if n := panel.asked() - before; n != 0 {
				t.Errorf("%d requests for a session", n)
			}
			if !store.LeftAlone(id) {
				t.Error("the session is not told that the link is left alone")
			}
			_, _ = store.Refresh(context.Background(), id) // a press is answered, and changes no wait
			if n := ticks(panel, store, now, 72*time.Hour); n != 3 {
				t.Errorf("%d requests in three days", n)
			}
			panel.set(func() { panel.plainOut, panel.enrolCode = 0, "" })
			ticks(panel, store, now, 25*time.Hour)
			if sub := store.List()[0]; sub.Error != "" || !sub.Managed {
				t.Errorf("the owner lifted the stop, and a day later: %+v", sub)
			}
		})
	}
}

// The others wait for a person: the timer does not ask, but a session without a server does, and is given the new paths.
// Once the link is dead it is asked once a day, by whoever comes first.
func TestAStopForAPersonHoldsTheTimer(t *testing.T) {
	for _, code := range []string{"device_limit", "device_exists"} {
		panel, store, id, now := refusedStore(t, code)
		before := panel.asked()
		for range 72 {
			if asks(store, now, 1) {
				t.Fatalf("%s: the timer asks", code)
			}
		}
		if n := panel.asked() - before; n != 0 || store.LeftAlone(id) {
			t.Errorf("%s: %d requests of the timer", code, n)
		}
		panel.set(func() { panel.plain = "hy2://auth@moved.example:443#Moved" })
		if how := store.Resync(context.Background(), id); how != "changed" || store.List()[0].Servers[0].Name != "Moved" {
			t.Errorf("%s: %s, %+v", code, how, store.List()[0])
		}
		panel.set(func() { panel.plain = "hy2://auth@window.example:443#Window" })
		if sub, err := store.RefreshInBackground(context.Background(), id); err != nil || sub.Servers[0].Name != "Window" {
			t.Errorf("%s: the window: %+v, %v", code, sub, err)
		}
		if sub := store.List()[0]; sub.Error != code || sub.Removed {
			t.Errorf("%+v", sub)
		}
		panel.plainAnswers(404)
		store.Resync(context.Background(), id)
		before = panel.asked()
		for range 71 {
			asks(store, now, 1)
			allOfTheServices(store, id)
		}
		if n := panel.asked() - before; n != 2 {
			t.Errorf("%s: %d requests for a dead link in 71 hours", code, n)
		}
		panel.set(func() { panel.plainOut, panel.enrolCode = 0, "" })
		if ticks(panel, store, now, 25*time.Hour); !store.List()[0].Managed {
			t.Errorf("%s: the link is alive again: %+v", code, store.List()[0])
		}
	}
}

// Servers that are gone are no new paths: a session has nothing to try again with.
func TestAStopWithoutServersIsNoChange(t *testing.T) {
	for _, code := range []string{"device_blocked", "device_removed"} {
		panel, store, sub := managedStore(t)
		panel.set(func() { panel.keyCodes = map[string]string{keyOf(store): code} })
		if how := store.Resync(context.Background(), sub.ID); how == "changed" || len(store.List()[0].Servers) != 0 {
			t.Errorf("%s: %s, %+v", code, how, store.List()[0])
		}
	}
}

// A subscription that has ended gives no servers and is not stopped: the session has to try again and learn it, or it would
// not come back after the renewal.
func TestAnEndedSubscriptionIsAChange(t *testing.T) {
	for name, body := range map[string]string{
		"expired":        syncDoc("expired"),
		"the app is off": strings.Replace(syncDoc("active"), `"v":1`, `"v":1,"reason":"app_disabled"`, 1),
	} {
		panel, store, sub := managedStore(t)
		panel.set(func() { panel.etag, panel.syncBody = "", body })
		if how := store.Resync(context.Background(), sub.ID); how != "changed" || len(store.List()[0].Servers) != 0 {
			t.Errorf("%s: %s, %+v", name, how, store.List()[0])
		}
	}
}

// A panel without the Client API took the device by giving servers to a person's refresh: they are kept fresh as before.
func TestARemovedDeviceThatIsGivenServersIsKeptFresh(t *testing.T) {
	for _, again := range []string{"refresh", "add"} {
		panel, store, id, now := removedStore(t)
		panel.set(func() { panel.discover = false })
		if again == "add" {
			_, _ = store.Add(context.Background(), panel.link("tok"))
		} else {
			_, _ = store.Refresh(context.Background(), id)
		}
		if sub := store.List()[0]; sub.Removed || sub.Error != "" || len(sub.Servers) == 0 {
			t.Fatalf("%s: %+v", again, sub)
		}
		panel.set(func() { panel.plain = "hy2://auth@moved.example:443#Moved" })
		if asks(store, now, 25); store.List()[0].Servers[0].Name != "Moved" {
			t.Errorf("%s: the timer: %+v", again, store.List()[0])
		}
		panel.set(func() { panel.plain = "hy2://auth@again.example:443#Again" })
		if how := store.Resync(context.Background(), id); how != "changed" {
			t.Errorf("%s: a session: %s", again, how)
		}
	}
}

// The day of a stop is a day, whatever interval the profile had asked for, and whatever the clock said at the refusal.
func TestAStopIsAskedAboutInADay(t *testing.T) {
	panel, store, _, now := refusedStore(t, "user_inactive")
	store.state.Subscriptions[0].IntervalHours = 24 * 30
	if n := ticks(panel, store, now, 73*time.Hour); n != 3 {
		t.Errorf("%d requests in three days with a long interval", n)
	}
	was := *now
	*now = now.Add(300 * day) // a clock that was wrong
	panel.plainAnswers(404)
	ticks(panel, store, now, 25*time.Hour)
	*now = was
	panel.set(func() { panel.plainOut, panel.enrolCode = 0, "" })
	if ticks(panel, store, now, 25*time.Hour); !store.List()[0].Managed {
		t.Errorf("after the clock was put right: %+v", store.List()[0])
	}
}

// The panel took the device after a person's refresh, and its first sync had no answer: the service finishes that, with
// the same key, or the home would wait for a second press.
func TestAnAcceptedDeviceIsFinishedByTheService(t *testing.T) {
	for _, plain := range []string{"hy2://auth@plain.example:443#Plain", ""} {
		panel, store, id, now := removedStore(t)
		panel.set(func() { panel.syncStatus, panel.errBody, panel.plain = 502, "<html>", plain })
		_, _ = store.Refresh(context.Background(), id)
		if sub := store.List()[0]; sub.Error != "server_error" || sub.Removed {
			t.Errorf("%q: %+v", plain, sub)
		}
		panel.set(func() { panel.syncStatus = 0 })
		ticks(panel, store, now, 25*time.Hour)
		if sub := store.List()[0]; !sub.Managed || sub.Error != "" {
			t.Errorf("%q, a day later: %+v", plain, sub)
		}
		panel.mu.Lock()
		if keys := panel.enrolKeys; keys[len(keys)-1] != keys[1] {
			t.Error("another key: a second device")
		}
		panel.mu.Unlock()
	}
}

// Each of the service's requests alone: one that went first would stop the others.
func TestNoRequestOfTheServiceEnrolsARemovedDevice(t *testing.T) {
	ctx := context.Background()
	for name, ask := range map[string]func(store *Store, id string){
		"timer":   func(store *Store, id string) { _, _ = store.RefreshInBackground(ctx, id) },
		"quiet":   func(store *Store, id string) { _ = store.RefreshQuietly(ctx, id) },
		"session": func(store *Store, id string) { store.Resync(ctx, id) },
		"connect": func(store *Store, id string) { store.RefreshBeforeConnect(ctx, id) },
	} {
		for _, code := range []string{"user_inactive", "device_blocked"} { // what a person's refresh got; at a connect a block is asked about
			panel, store, id, now := removedStore(t)
			panel.set(func() { panel.enrolCode = code })
			if sub, err := store.Refresh(ctx, id); err != nil || sub.Error != code || !sub.Removed {
				t.Fatalf("%+v, %v", sub, err)
			}
			panel.set(func() { panel.enrolCode = "" })
			_, enrols, plains := panel.counts()
			*now = now.Add(30 * time.Hour)
			ask(store, id)
			_, n, asked := panel.counts()
			if n != enrols || asked != plains || !store.LeftAlone(id) { // the panel makes a device at a plain request too
				t.Errorf("%s after %q: %d enrolments, %d requests, %+v", name, code, n-enrols, asked-plains, store.List()[0])
			}
		}
	}
}

// The older build kept no mark, and wrote these after a person's refresh of a removed device.
func TestARemovedDeviceOfAnOlderBuild(t *testing.T) {
	for _, was := range []struct {
		code  string
		halt  bool
		retry bool // it had a time to ask again
	}{
		{"device_removed", true, false}, {"bad_link", true, false}, {"unsupported_format", false, false}, {"no_servers", false, false},
		{"user_inactive", true, true}, {"app_disabled", true, true}, {"device_blocked", true, true}, {"device_blocked", true, false},
		{"device_limit", true, false}, {"fetch_failed", false, false},
	} {
		panel, store, id, now := removedStore(t)
		s := &store.state.Subscriptions[0]
		s.Removed, s.Error, s.Halt = false, was.code, was.halt
		if was.retry {
			s.RetryUnix = now.Add(time.Hour).Unix()
		}
		store.state.Marks = false
		if err := store.save(store.state); err != nil {
			t.Fatal(err)
		}
		_, enrols, _ := panel.counts()
		store = openTestStore(t, store.dir, panel.server)
		store.SetClock(func() time.Time { return *now })
		panel.store = store
		for range 3 {
			asks(store, now, 13)
			allOfTheServices(store, id)
		}
		if _, n, _ := panel.counts(); n != enrols {
			t.Errorf("%s: enrolled by itself", was.code)
		}
		if sub, err := store.Refresh(context.Background(), id); err != nil || !sub.Managed || sub.Removed {
			t.Errorf("%s: a person's refresh: %+v, %v", was.code, sub, err)
		}
	}
}

// The spare copy of the older build's file takes the place of a damaged one: its removed devices are marked as well.
func TestARemovedDeviceInTheSpareOfAnOlderBuild(t *testing.T) {
	panel, store, id, now := removedStore(t)
	s := &store.state.Subscriptions[0]
	s.Removed, s.Error, s.Halt, store.state.Marks = false, "bad_link", true, false
	if err := store.save(store.state); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path, []byte("zeros after a power cut"), 0600); err != nil {
		t.Fatal(err)
	}
	_, enrols, plains := panel.counts()
	store = openTestStore(t, store.dir, panel.server)
	store.SetClock(func() time.Time { return *now })
	panel.store = store
	if list := store.List(); len(list) != 1 || !list[0].Removed {
		t.Fatalf("%+v", list)
	}
	allOfTheServices(store, id)
	if _, n, asked := panel.counts(); n != enrols || asked != plains {
		t.Errorf("%d enrolments, %d requests by itself", n-enrols, asked-plains)
	}
}

// A person's refresh stops the one in the background and learns that the device is removed and the link dead: the
// background, which goes on after it, does not ask.
func TestTheInterruptedBackgroundLeavesARemovedDevice(t *testing.T) {
	panel, store, id, _ := removedStore(t)
	key := "old"
	s := &store.state.Subscriptions[0]
	s.Removed, s.Error, s.Halt, s.Key, s.Base = false, "", false, key, panel.server.URL
	entered, first := make(chan struct{}), true
	inner := panel.server.Config.Handler
	panel.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if first {
			first = false
			close(entered)
			<-r.Context().Done()
			return
		}
		inner.ServeHTTP(w, r)
	})
	done := make(chan error, 1)
	go func() { _, err := store.RefreshInBackground(context.Background(), id); done <- err }()
	<-entered
	if err := store.personLock(context.Background()); err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	s = &store.state.Subscriptions[0]
	s.Removed, s.Error, s.Halt, s.Key, s.Base = true, "", false, "", "" // no error to tell it by
	store.mu.Unlock()
	_, enrols, plains := panel.counts()
	store.opMu.Unlock()
	if err := <-done; errorCode(err) != "device_removed" {
		t.Errorf("the background: %v", err)
	}
	if _, n, asked := panel.counts(); n != enrols || asked != plains {
		t.Errorf("%d enrolments, %d requests by itself", n-enrols, asked-plains)
	}
}

// The homes that the older build had stopped for good: the owner renewed the subscription, and they come back by themselves.
func TestAStopOfAnOlderBuildComesBack(t *testing.T) {
	for _, code := range []string{"bad_link", "user_inactive", "app_disabled", "client_api_off", "refused"} {
		panel, store, _, now := refusedStore(t, "user_inactive")
		s := &store.state.Subscriptions[0]
		s.Error, s.RetryUnix, store.state.Marks = code, 0, false
		if err := store.save(store.state); err != nil {
			t.Fatal(err)
		}
		store = openTestStore(t, store.dir, panel.server)
		store.SetClock(func() time.Time { return *now })
		panel.store = store
		panel.plainAnswers(404)
		if n := ticks(panel, store, now, 23*time.Hour); n != 1 {
			t.Errorf("%s: %d requests in the first day", code, n)
		}
		panel.set(func() { panel.plainOut, panel.enrolCode = 0, "" })
		if ticks(panel, store, now, 3*time.Hour); !store.List()[0].Managed {
			t.Errorf("%s: %+v", code, store.List()[0])
		}
	}
}

// The panel took the device, and the owner removed it again before the first sync: its key is no good any more, and
// another one is for a person.
func TestADeviceRemovedBeforeItsFirstSync(t *testing.T) {
	panel, store, id, now := removedStore(t)
	panel.set(func() { panel.syncStatus, panel.errBody = 502, "<html>" })
	_, _ = store.Refresh(context.Background(), id)
	panel.set(func() { panel.syncStatus, panel.enrolCode = 0, "device_exists" })
	if ticks(panel, store, now, 25*time.Hour); store.List()[0].Error != "device_exists" || !store.List()[0].Removed {
		t.Fatalf("%+v", store.List()[0])
	}
	panel.set(func() { panel.enrolCode = "" })
	_, enrols, _ := panel.counts()
	for range 3 {
		asks(store, now, 13)
		allOfTheServices(store, id)
	}
	if _, n, _ := panel.counts(); n != enrols {
		t.Errorf("enrolled %d times by itself", n-enrols)
	}
}

// The same with another refusal in between: the panel gives it before it looks at the key, which stays the only sign.
func TestARefusalDoesNotHideARemoval(t *testing.T) {
	for _, code := range []string{"user_inactive", "app_disabled", "client_api_off", "device_limit"} {
		panel, store, id, now := removedStore(t)
		panel.set(func() { panel.syncStatus, panel.errBody = 502, "<html>" })
		_, _ = store.Refresh(context.Background(), id) // taken again, and its first sync is lost
		panel.set(func() { panel.syncStatus, panel.enrolCode = 0, code })
		ticks(panel, store, now, 25*time.Hour)
		panel.set(func() { panel.enrolCode = "device_exists" }) // the refusal is over, and the device was removed meanwhile
		ticks(panel, store, now, 25*time.Hour)
		store.Resync(context.Background(), id) // device_limit holds the timer
		if sub := store.List()[0]; !sub.Removed {
			t.Errorf("%s: %+v", code, sub)
		}
		panel.mu.Lock()
		if keys := panel.enrolKeys; keys[len(keys)-1] != keys[1] {
			t.Errorf("%s: another key was sent", code)
		}
		panel.mu.Unlock()
	}
}

// A block is no removal: the panel revoked the key, whose first sync was lost, and an unblocked device comes with a new one.
func TestADeviceBlockedBeforeItsFirstSyncComesBack(t *testing.T) {
	panel, store, _, now := refusedStore(t, "user_inactive")
	panel.set(func() { panel.enrolCode, panel.syncStatus, panel.errBody = "", 502, "<html>" })
	ticks(panel, store, now, 25*time.Hour) // taken, and its first sync is lost
	panel.mu.Lock()
	old := panel.enrolKeys[len(panel.enrolKeys)-1]
	panel.mu.Unlock()
	panel.set(func() { panel.syncStatus, panel.errBody, panel.enrolCode = 0, "", "device_blocked" })
	if ticks(panel, store, now, 25*time.Hour); store.List()[0].Error != "device_blocked" || store.List()[0].Removed {
		t.Fatalf("%+v", store.List()[0])
	}
	panel.set(func() { panel.enrolCode = "" })
	ticks(panel, store, now, 25*time.Hour)
	panel.mu.Lock()
	key := panel.enrolKeys[len(panel.enrolKeys)-1]
	panel.mu.Unlock()
	if sub := store.List()[0]; !sub.Managed || sub.Removed || key == old { // the panel answers the old one with device_exists
		t.Errorf("%+v, the old key again: %v", sub, key == old)
	}
}

// An ordinary request of the service finds it, and the link gives a placeholder that nobody can read.
func TestARemovalFoundWithAPlaceholderIsKept(t *testing.T) {
	panel, store, id, now := removedStore(t)
	panel.set(func() { panel.syncStatus, panel.errBody, panel.plain = 502, "<html>", "" })
	_, _ = store.Refresh(context.Background(), id)
	panel.set(func() { panel.syncStatus, panel.enrolCode = 0, "device_exists" })
	*now = now.Add(25 * time.Hour)
	_, _ = store.RefreshInBackground(context.Background(), id)
	if sub := store.List()[0]; !sub.Removed || sub.Error != "device_exists" {
		t.Errorf("%+v", sub)
	}
}

// The new key of an unblocked device was taken, its first sync was lost, and the owner removed the device.
func TestAnUnblockedDeviceRemovedBeforeItsFirstSync(t *testing.T) {
	for _, plain := range []string{"hy2://auth@plain.example:443#Plain", ""} { // servers, or a placeholder nobody can read
		panel, store, sub, now := blockedStore(t)
		panel.set(func() {
			panel.keyCodes[keyOf(store)], panel.syncStatus, panel.errBody, panel.plain = "device_removed", 502, "<html>", plain
		})
		asks(store, now, 8)
		panel.set(func() { panel.syncStatus, panel.errBody, panel.enrolCode = 0, "", "device_exists" })
		for range 3 {
			asks(store, now, 8)
		}
		if got := store.List()[0]; !got.Removed {
			t.Errorf("%q: %+v", plain, got)
		}
		panel.set(func() { panel.enrolCode = "" })
		_, enrols, _ := panel.counts()
		for range 3 {
			asks(store, now, 30)
			allOfTheServices(store, sub.ID)
		}
		if _, n, _ := panel.counts(); n != enrols {
			t.Errorf("%q: enrolled %d times by itself", plain, n-enrols)
		}
		refreshReturns(t, panel, store, sub.ID)
	}
}

// The same, found by a request that keeps nothing of a failure: the mark is kept with the key's end, or the next request
// would enrol the device with a new one.
func TestARemovalFoundQuietlyIsKept(t *testing.T) {
	panel, store, id, now := refusedStore(t, "user_inactive")
	panel.set(func() { panel.plain, panel.enrolCode, panel.syncStatus, panel.errBody = "", "", 502, "<html>" })
	*now = now.Add(25 * time.Hour)
	_ = store.RefreshQuietly(context.Background(), id) // the panel took the device, and nothing here says so but the key
	panel.set(func() { panel.syncStatus, panel.enrolCode = 0, "device_exists" })
	_ = store.RefreshQuietly(context.Background(), id)
	if !store.List()[0].Removed {
		t.Errorf("%+v", store.List()[0])
	}
	panel.set(func() { panel.enrolCode = "" })
	_, enrols, _ := panel.counts()
	for range 3 {
		asks(store, now, 13)
		allOfTheServices(store, id)
	}
	if _, n, _ := panel.counts(); n != enrols {
		t.Errorf("enrolled %d times by itself", n-enrols)
	}
	if sub, err := store.Refresh(context.Background(), id); err != nil || !sub.Managed || sub.Removed {
		t.Errorf("a person's refresh: %+v, %v", sub, err)
	}
}

// A subscription that still has servers was not removed: the older build's file changes nothing in it, but for such a stop.
func TestAnOlderFileMarksNoOtherSubscription(t *testing.T) {
	for _, code := range []string{"", "bad_link", "fetch_failed", "no_servers", "device_limit", "device_exists", "device_blocked"} {
		panel, store, _, _ := plainStore(t)
		s := &store.state.Subscriptions[0]
		s.Error, s.Halt, store.state.Marks = code, strings.HasPrefix(code, "device_"), false
		if err := store.save(store.state); err != nil {
			t.Fatal(err)
		}
		store = openTestStore(t, store.dir, panel.server)
		if sub := store.state.Subscriptions[0]; sub.Removed || sub.RetryUnix != 0 || !store.state.Marks {
			t.Errorf("%q: %+v", code, sub)
		}
	}
	panel, store, _ := managedStore(t) // a managed one may have none: it is not active, or this build can read none of them
	store.state.Subscriptions[0].Servers, store.state.Subscriptions[0].Entries, store.state.Marks = nil, nil, false
	if err := store.save(store.state); err != nil {
		t.Fatal(err)
	}
	if store = openTestStore(t, store.dir, panel.server); store.List()[0].Removed {
		t.Error("a managed subscription without servers is taken for a removed device")
	}
}

// What the older build could not have written without a removal: neither a new link nor a refresh saves an empty list.
func TestNoLinkIsKeptWithoutServers(t *testing.T) {
	for _, plain := range []string{"", "<html></html>", "ss://x@y:1#a"} {
		for _, sync := range []int{0, 502} { // the panel took the device, and its first sync had no answer
			panel := newPanel(t, sync != 0)
			panel.set(func() { panel.plain, panel.syncStatus, panel.errBody = plain, sync, "<html>" })
			store := panel.openStore(t)
			if _, err := store.Add(context.Background(), panel.link("tok")); err == nil || len(store.List()) != 0 {
				t.Errorf("%q, sync %d: a new link: %v, %+v", plain, sync, err, store.List())
			}
			panel, store, id, _ := plainStore(t)
			panel.set(func() {
				panel.plain, panel.discover, panel.syncStatus, panel.errBody = plain, sync != 0, sync, "<html>"
			})
			if _, _ = store.Refresh(context.Background(), id); len(store.List()[0].Servers) != 1 {
				t.Errorf("%q, sync %d: a refresh took the servers away: %+v", plain, sync, store.List()[0])
			}
		}
	}
}

// Only a file of the older build is read that way: the same look now is of a device that the panel has taken.
func TestAnAcceptedDeviceSurvivesARestart(t *testing.T) {
	panel, store, id, now := removedStore(t)
	panel.set(func() { panel.syncStatus, panel.errBody, panel.plain = 502, "<html>", "" })
	_, _ = store.Refresh(context.Background(), id)
	store = openTestStore(t, store.dir, panel.server)
	store.SetClock(func() time.Time { return *now })
	panel.store = store
	panel.set(func() { panel.syncStatus = 0 })
	if ticks(panel, store, now, 25*time.Hour); !store.List()[0].Managed {
		t.Errorf("%+v", store.List()[0])
	}
}

// A device that the owner removed is enrolled again by a person's refresh and by nothing else, whatever the link or the
// panel said to a refresh in between, and after a restart as well.
func TestARemovedDeviceIsEnrolledByAPersonOnly(t *testing.T) {
	answers := map[string]func(panel *fakePanel){
		"nothing":        nil,
		"a dead link":    func(panel *fakePanel) { panel.plainOut = 404 },
		"no answer":      func(panel *fakePanel) { panel.plainOut = 502 },
		"a page":         func(panel *fakePanel) { panel.discover, panel.plain = false, "<html></html>" },
		"JSON":           func(panel *fakePanel) { panel.discover, panel.plain = false, "{}" },
		"no enrolment":   func(panel *fakePanel) { panel.enrolFail = 9 },
		"over the limit": func(panel *fakePanel) { panel.enrolCode = "device_limit" },
		"switched off":   func(panel *fakePanel) { panel.enrolCode = "user_inactive" },
		"blocked":        func(panel *fakePanel) { panel.enrolCode = "device_blocked" },
		"removed again":  func(panel *fakePanel) { panel.enrolCode, panel.plain = "device_removed", "<html></html>" },
	}
	for name, between := range answers {
		for _, again := range []string{"refresh", "add"} {
			t.Run(name+"/"+again, func(t *testing.T) {
				panel, store, id, now := removedStore(t)
				plain := panel.plain
				if between != nil {
					panel.set(func() { between(panel) })
					for range 2 {
						if again == "add" { // the same link
							_, _ = store.Add(context.Background(), panel.link("tok"))
						} else {
							_, _ = store.Refresh(context.Background(), id)
						}
					}
					panel.set(func() {
						panel.discover, panel.plain, panel.plainOut, panel.enrolFail, panel.enrolCode = true, plain, 0, 0, ""
					})
				}
				_, enrols, _ := panel.counts()
				for range 2 {
					for range 10 {
						asks(store, now, 13)
						allOfTheServices(store, id)
					}
					store = openTestStore(t, store.dir, panel.server) // a restart
					store.SetClock(func() time.Time { return *now })
					panel.store = store
				}
				if _, n, _ := panel.counts(); n != enrols || keyOf(store) != "" {
					t.Fatalf("the service enrolled the device %d times by itself: %+v", n-enrols, store.List()[0])
				}
				got, err := store.Refresh(context.Background(), id)
				if err != nil || !got.Managed || got.Error != "" {
					t.Fatalf("a person's refresh: %+v, %v", got, err)
				}
				if !asks(store, now, 30) || store.List()[0].Error != "" {
					t.Errorf("it is not kept fresh after that: %+v", store.List()[0])
				}
			})
		}
	}
}

// The person's own name and the mark of a removed device are in one record, and each has to outlive what is done for the other.
func TestTheNameAndTheMarkOfARemovedDevice(t *testing.T) {
	ctx := context.Background()
	for _, old := range []bool{false, true} { // the file of an older build has no mark
		panel, store, id, now := removedStore(t)
		both := func(when, name string, removed bool) {
			t.Helper()
			if sub := store.List()[0]; sub.Name != name || sub.Removed != removed {
				t.Fatalf("%s: %q, removed %v", when, sub.Name, sub.Removed)
			}
		}
		reopen := func() {
			store = openTestStore(t, store.dir, panel.server)
			store.SetClock(func() time.Time { return *now })
			panel.store = store
		}
		rename := func(name string) {
			t.Helper()
			if _, err := store.Rename(id, name); err != nil {
				t.Fatal(err)
			}
			both("renamed", name, true)
		}
		rename("Mine")
		if old {
			store.state.Marks, store.state.Subscriptions[0].Removed = false, false
			if err := store.save(store.state); err != nil {
				t.Fatal(err)
			}
		}
		reopen()
		both("read from the file", "Mine", true)
		allOfTheServices(store, id)
		both("asked by the service", "Mine", true)

		panel.set(func() { panel.enrolCode = "user_inactive" })
		if _, err := store.Refresh(ctx, id); err != nil {
			t.Fatal(err)
		}
		both("an update that is refused", "Mine", true)
		if _, err := store.Add(ctx, panel.link("tok")); err != nil {
			t.Fatal(err)
		}
		both("added again", "Mine", true)
		rename("Mine 2")
		panel.plainAnswers(502)
		_, _ = store.Refresh(ctx, id)
		both("no answer", "Mine 2", true)
		reopen()
		both("read again", "Mine 2", true)

		panel.set(func() { panel.plainOut, panel.enrolCode = 0, "" })
		if sub, err := store.Refresh(ctx, id); err != nil || !sub.Managed {
			t.Fatalf("%+v, %v", sub, err)
		}
		both("enrolled again by a person", "Mine 2", false)
		reopen()
		both("and read", "Mine 2", false)
	}
	// a live subscription without servers is not taken for a removed one after a new name
	panel := newPanel(t, true)
	store := panel.openStore(t)
	sub, err := store.Add(ctx, panel.link("tok"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Rename(sub.ID, "Mine"); err != nil || !store.state.Marks {
		t.Fatalf("%v, marks %v", err, store.state.Marks)
	}
}
