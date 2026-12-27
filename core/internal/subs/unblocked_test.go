package subs

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// blockedStore is a store whose device the panel has blocked, with the service's own request that told it so.
func blockedStore(t *testing.T) (*fakePanel, *Store, Subscription, *time.Time) {
	t.Helper()
	panel, store, sub := managedStore(t)
	now := time.Now()
	store.SetClock(func() time.Time { return now })
	panel.set(func() { panel.keyCodes = map[string]string{keyOf(store): "device_blocked"} })
	if _, err := store.RefreshInBackground(context.Background(), sub.ID); errorCode(err) != "device_blocked" {
		t.Fatal(err)
	}
	return panel, store, sub, &now
}

func keyOf(store *Store) string { return store.state.Subscriptions[0].Key }

// asks lets the hours pass and says whether the service asks the panel then, doing it.
func asks(store *Store, now *time.Time, hours float64) bool {
	*now = now.Add(time.Duration(hours * float64(time.Hour)))
	ids := store.due(now.Unix())
	for _, id := range ids {
		_, _ = store.RefreshInBackground(context.Background(), id)
	}
	return len(ids) != 0
}

func (p *fakePanel) counts() (syncs, enrols, plains int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.syncAuth), len(p.enrolKeys), len(p.plainHwids)
}

func TestAnUnblockedDeviceReturnsByItselfOnce(t *testing.T) {
	panel, store, sub, now := blockedStore(t)
	store.state.Subscriptions[0].Report = true // the person's switch
	if asks(store, now, 4.1) {
		t.Error("asked sooner than in 6 hours, less the chance")
	}
	if !asks(store, now, 3.8) || store.List()[0].Error != "device_blocked" {
		t.Errorf("still blocked: %+v", store.List()[0])
	}
	old := keyOf(store)
	panel.set(func() { panel.keyCodes[old] = "device_removed" }) // unblocked: the old key stays revoked
	reopened := openTestStore(t, store.dir, panel.server)        // the service starts again meanwhile
	reopened.SetClock(func() time.Time { return *now })
	store = reopened
	panel.set(func() { panel.store = store })
	if asks(store, now, 4.1) || !asks(store, now, 3.8) {
		t.Error("the start of the service changed when the panel is asked")
	}
	got := store.List()[0]
	if got.Error != "" || !got.Managed || len(got.Servers) != 1 || keyOf(store) == old {
		t.Fatalf("after the unblock: %+v", got)
	}
	if got.ID != sub.ID || got.Servers[0].ID != sub.Servers[0].ID || !got.Report {
		t.Errorf("the chosen server or the switch is lost: %+v, had %+v", got, sub)
	}

	panel.set(func() { panel.keyCodes[keyOf(store)] = "device_removed" }) // and now it is removed: this is for a person
	_, before, _ := panel.counts()
	for range 3 {
		_, _ = store.RefreshInBackground(context.Background(), sub.ID)
		asks(store, now, 30)
	}
	if _, enrols, _ := panel.counts(); enrols != before || store.List()[0].Error != "device_removed" {
		t.Errorf("a removed device came back by itself: %d enrols, %+v", enrols-before, store.List()[0])
	}
}

// The new key is refused at once: the app does not go round.
func TestAnUnblockedDeviceThatIsRemovedAgainStops(t *testing.T) {
	panel, store, sub, now := blockedStore(t)
	panel.set(func() {
		panel.keyCodes[keyOf(store)], panel.syncStatus, panel.errBody = "device_removed", 401, `{"error":"device_removed"}`
	})
	for range 5 {
		asks(store, now, 30)
		_, _ = store.RefreshInBackground(context.Background(), sub.ID)
		store.RefreshBeforeConnect(context.Background(), sub.ID)
	}
	if _, enrols, _ := panel.counts(); enrols != 2 || store.List()[0].Error != "device_removed" {
		t.Errorf("%d enrols, want the first and one more; %+v", enrols, store.List()[0])
	}
	refreshReturns(t, panel, store, sub.ID)
}

// refreshReturns is a person's refresh after the new key was removed as well: one is enough. The key is another one, since
// the panel answers a removed one with device_exists.
func refreshReturns(t *testing.T, panel *fakePanel, store *Store, id string) {
	t.Helper()
	panel.set(func() { panel.syncStatus, panel.errBody = 0, "" })
	got, err := store.Refresh(context.Background(), id)
	panel.mu.Lock()
	keys := panel.enrolKeys
	panel.mu.Unlock()
	if err != nil || !got.Managed || got.Error != "" || keys[len(keys)-1] == keys[len(keys)-2] {
		t.Errorf("one refresh does not bring the device back with a new key: %+v, %v", got, err)
	}
}

func TestAnUnblockedDeviceOverTheLimitStops(t *testing.T) {
	panel, store, _, now := blockedStore(t)
	panel.set(func() {
		panel.keyCodes[keyOf(store)], panel.enrolCode, panel.plain = "device_removed", "device_limit", ""
	})
	for range 4 {
		asks(store, now, 30)
	}
	if _, enrols, _ := panel.counts(); enrols != 2 || store.List()[0].Error != "device_limit" {
		t.Errorf("%d enrols, want the first and one more; %+v", enrols, store.List()[0])
	}
}

// A panel that cannot be reached is asked no more often than one that answers, and the block is not forgotten.
func TestABlockedDeviceAsksAnUnreachablePanelNoMoreOften(t *testing.T) {
	for name, down := range map[string]func(*fakePanel, *Store){
		"the sync": func(p *fakePanel, s *Store) { p.keyCodes, p.syncStatus, p.errBody = nil, 502, "<html>" },
		"the link": func(p *fakePanel, s *Store) { p.keyCodes[keyOf(s)], p.plainOut = "device_removed", 502 },
	} {
		t.Run(name, func(t *testing.T) {
			panel, store, sub, now := blockedStore(t)
			key := keyOf(store)
			panel.set(func() { down(panel, store) })
			asks(store, now, 8)
			first, _, _ := panel.counts()
			for range 48 { // a day, every half an hour
				asks(store, now, 0.5)
			}
			if syncs, _, _ := panel.counts(); syncs-first < 3 || syncs-first > 6 {
				t.Errorf("%d requests a day", syncs-first)
			}
			if got := store.List()[0]; got.Error != "device_blocked" || keyOf(store) != key {
				t.Errorf("the block is forgotten: %+v", got)
			}
			panel.set(func() {
				panel.syncStatus, panel.plainOut, panel.keyCodes = 0, 0, map[string]string{key: "device_removed"}
			})
			if asks(store, now, 8); store.List()[0].Error != "" || len(store.List()[0].Servers) != 1 || store.List()[0].ID != sub.ID {
				t.Errorf("the panel is back: %+v", store.List()[0])
			}
		})
	}
}

func TestAConnectAsksWhetherTheDeviceIsUnblocked(t *testing.T) {
	panel, store, sub, now := blockedStore(t)
	before, _, _ := panel.counts()
	press := func() { store.RefreshBeforeConnect(context.Background(), sub.ID) }
	*now = now.Add(time.Hour)
	press()
	press()
	*now = now.Add(4 * time.Minute)
	press()
	if syncs, _, _ := panel.counts(); syncs != before+1 {
		t.Errorf("%d requests in 5 minutes, want one", syncs-before)
	}
	panel.set(func() { panel.keyCodes[keyOf(store)], panel.plainOut = "device_removed", 502 })
	*now = now.Add(2 * time.Minute)
	press()
	if len(store.due(now.Unix())) == 0 {
		t.Error("the connect had no time to finish the return, and nobody does it after")
	}
	panel.set(func() { panel.plainOut = 0 })
	*now = now.Add(6 * time.Minute)
	press()
	if got := store.List()[0]; got.Error != "" || len(got.Servers) != 1 {
		t.Errorf("after the unblock: %+v", got)
	}
}

// Blocked before it had a key: the link is what there is to ask with, once a day.
func TestADeviceBlockedBeforeItEnrolledAsksOnceADay(t *testing.T) {
	panel := newPanel(t, true)
	store := panel.openStore(t)
	now := time.Now()
	store.SetClock(func() time.Time { return now })
	panel.set(func() { panel.enrolCode = "device_blocked" })
	if _, err := store.Add(context.Background(), panel.link("tok")); err != nil {
		t.Fatal(err)
	}
	if asks(store, &now, 23) || !asks(store, &now, 2) || asks(store, &now, 23) {
		t.Error("asked not once a day")
	}
	panel.set(func() { panel.plainOut = 502 })
	if !asks(store, &now, 2) || asks(store, &now, 23) || store.List()[0].Error != "device_blocked" {
		t.Errorf("a panel that cannot be reached: %+v", store.List()[0])
	}
	panel.set(func() { panel.enrolCode, panel.enrolFail, panel.plainOut = "", 1, 0 })
	if !asks(store, &now, 2) || asks(store, &now, 23) || store.List()[0].Error != "device_blocked" {
		t.Errorf("no answer to the enrolment: %+v", store.List()[0])
	}
	plain := panel.plain
	panel.set(func() { panel.discover, panel.plain = false, "" }) // the owner switched the Client API off: a placeholder
	if !asks(store, &now, 2) || asks(store, &now, 23) || store.List()[0].Error != "device_blocked" {
		t.Errorf("a placeholder: %+v", store.List()[0])
	}
	panel.set(func() { panel.discover, panel.plain = true, plain })
	if !asks(store, &now, 2) || !store.List()[0].Managed || store.List()[0].Error != "" {
		t.Errorf("after the unblock: %+v", store.List()[0])
	}
}

// Unblocked before it had a key: the connect has no time for the enrolment, and the background finishes it at once, not a
// day later.
func TestAConnectWithoutTimeToEnrolIsFinishedAfterIt(t *testing.T) {
	panel := newPanel(t, true)
	store := panel.openStore(t)
	now := time.Now()
	store.SetClock(func() time.Time { return now })
	panel.set(func() { panel.enrolCode = "device_blocked" })
	sub, err := store.Add(context.Background(), panel.link("tok"))
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	panel.set(func() { panel.enrolCode, panel.enrolFail = "", 1 })
	store.RefreshBeforeConnect(context.Background(), sub.ID)
	if got := store.List()[0]; got.Error != "device_blocked" {
		t.Fatalf("after the connect: %+v", got)
	}
	if !asks(store, &now, 0) || !store.List()[0].Managed || store.List()[0].Error != "" {
		t.Errorf("nobody finishes the return: %+v", store.List()[0])
	}
}

// The person disconnects while the connect brings an unblocked device back: the background does it then, not hours later.
func TestADisconnectLeavesTheReturnToTheBackground(t *testing.T) {
	panel, store, sub, now := blockedStore(t)
	panel.set(func() { panel.keyCodes[keyOf(store)] = "device_removed" })
	*now = now.Add(time.Hour)
	ctx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	client := store.client
	store.client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == panel.link("tok") {
			disconnect()
			return nil, context.Canceled
		}
		return client.Transport.RoundTrip(r)
	})}
	store.RefreshBeforeConnect(ctx, sub.ID)
	store.client = client
	if got := store.List()[0]; ctx.Err() == nil || got.Error != "device_blocked" {
		t.Fatalf("after the disconnect: %+v", got)
	}
	if !asks(store, now, 1) || store.List()[0].Error != "" {
		t.Errorf("nobody finishes the return: %+v", store.List()[0])
	}
}

// The new key is removed before its first sync: that is for a person, whatever the link gives.
func TestADeviceUnblockedWithoutAKeyThatIsRemovedStops(t *testing.T) {
	for _, link := range []string{"servers", "a placeholder"} {
		panel := newPanel(t, true)
		store := panel.openStore(t)
		now := time.Now()
		store.SetClock(func() time.Time { return now })
		panel.set(func() { panel.enrolCode = "device_blocked" })
		sub, err := store.Add(context.Background(), panel.link("tok"))
		if err != nil {
			t.Fatal(err)
		}
		_, before, _ := panel.counts()
		panel.set(func() {
			panel.enrolCode, panel.syncStatus, panel.errBody = "", 401, `{"error":"device_removed"}`
			if link == "a placeholder" {
				panel.plain = ""
			}
		})
		for range 3 {
			asks(store, &now, 30)
			store.RefreshBeforeConnect(context.Background(), sub.ID)
		}
		if _, enrols, _ := panel.counts(); enrols != before+1 || store.List()[0].Error != "device_removed" {
			t.Errorf("%s: %d enrols after the unblock, want one; %+v", link, enrols-before, store.List()[0])
		}
		refreshReturns(t, panel, store, sub.ID)
	}
}

// An older build wrote no time beside the block.
func TestABlockFromAnOlderBuildIsAskedAbout(t *testing.T) {
	_, store, _, now := blockedStore(t)
	store.state.Subscriptions[0].RetryUnix = 0
	if !asks(store, now, 2) || asks(store, now, 4.1) {
		t.Error("asked never, or without a pause")
	}
}

// The link was changed as well: that is for a person, and the pause of the block does not bring the request back.
func TestABlockedDeviceWithAChangedLinkStops(t *testing.T) {
	panel, store, _, now := blockedStore(t)
	panel.set(func() { panel.keyCodes[keyOf(store)] = "link_changed" })
	if !asks(store, now, 8) || asks(store, now, 30) || store.List()[0].Error != "link_changed" {
		t.Errorf("%+v", store.List()[0])
	}
}

// The panel took the new key, and the app did not hear of it: the block stands, and the same key goes there again. Another
// one would be of a device the panel does not know, for an hwid that has one already.
func TestAnEnrolmentWithoutAnAnswerIsMadeAgainWithTheSameKey(t *testing.T) {
	for name, lose := range map[string]func(*fakePanel){
		"the enrolment":  func(p *fakePanel) { p.enrolFail = 1 },
		"the first sync": func(p *fakePanel) { p.syncStatus, p.errBody = 502, "<html>" },
	} {
		for _, plain := range []string{"hy2://auth@plain.example:443#Plain", ""} { // "": a placeholder without servers
			t.Run(name+", "+plain, func(t *testing.T) {
				panel, store, sub, now := blockedStore(t)
				panel.set(func() { panel.keyCodes[keyOf(store)], panel.plain = "device_removed", plain; lose(panel) })
				asks(store, now, 8)
				if got := store.List()[0]; got.Error != "device_blocked" || len(got.Servers) != 0 {
					t.Fatalf("no answer to the enrolment: %+v", got)
				}
				panel.set(func() { panel.syncStatus = 0 })
				asks(store, now, 8)
				got := store.List()[0]
				if got.Error != "" || !got.Managed || len(got.Servers) != 1 || got.Servers[0].ID != sub.Servers[0].ID {
					t.Errorf("after the answer: %+v", got)
				}
				if keys := panel.enrolKeys; len(keys) != 3 || keys[1] != keys[2] || keyOf(store) != keys[2] {
					t.Errorf("%d enrolments, the last two with one key: %v", len(keys), keys[1] == keys[len(keys)-1])
				}
				if len(store.state.Pending) != 0 {
					t.Error("the key is still pending")
				}
			})
		}
	}
}

// A request that could not be answered does not put off the one that can be.
func TestAFutileRequestDoesNotPutOffTheNext(t *testing.T) {
	for _, hasKey := range []bool{true, false} {
		panel, store, sub, now := blockedStore(t)
		if !hasKey {
			store.state.Subscriptions[0].Key = ""
		}
		panel.set(func() { panel.keyCodes, panel.syncStatus, panel.plainOut = nil, 502, 502 })
		due := store.state.Subscriptions[0].RetryUnix
		*now = time.Unix(due, 0)
		store.RefreshBeforeConnect(context.Background(), sub.ID)
		store.Online = func() bool { return false }
		_, _ = store.RefreshInBackground(context.Background(), sub.ID)
		if got := store.state.Subscriptions[0]; got.RetryUnix != due || got.Error != "device_blocked" {
			t.Errorf("key %v: put off by %d s, error %q", hasKey, got.RetryUnix-due, got.Error)
		}
		store.Online = nil
		_, _ = store.RefreshInBackground(context.Background(), sub.ID)
		if store.state.Subscriptions[0].RetryUnix <= due {
			t.Errorf("key %v: an unreachable panel is asked again at once", hasKey)
		}
	}
}

// Unblocked, but the link is gone: the window has to say more than that the device is blocked.
func TestAnUnblockedDeviceWithADeadLinkIsNotShownAsBlocked(t *testing.T) {
	panel, store, _, now := blockedStore(t)
	panel.set(func() { panel.keyCodes[keyOf(store)], panel.plainOut = "device_removed", 404 })
	if !asks(store, now, 8) || store.List()[0].Error != "device_removed" || asks(store, now, 30) {
		t.Errorf("%+v", store.List()[0])
	}
}

// Unblocked while the subscription is switched off: that refusal has its own request a day.
func TestAnUnblockedDeviceOfASwitchedOffSubscription(t *testing.T) {
	panel, store, _, now := blockedStore(t)
	plain := panel.plain
	panel.set(func() {
		panel.keyCodes[keyOf(store)], panel.enrolCode, panel.plain = "device_removed", "user_inactive", ""
	})
	if asks(store, now, 8); store.List()[0].Error != "user_inactive" {
		t.Fatalf("%+v", store.List()[0])
	}
	panel.set(func() { panel.enrolCode, panel.plain = "", plain })
	if asks(store, now, 23) || !asks(store, now, 2) || store.List()[0].Error != "" {
		t.Errorf("%+v", store.List()[0])
	}
}

// Devices blocked at one moment do not ask at one moment.
func TestThePauseOfABlockIsSpread(t *testing.T) {
	_, store, sub, now := blockedStore(t)
	seen := map[int64]bool{}
	for range 20 {
		_, _ = store.RefreshInBackground(context.Background(), sub.ID)
		pause := store.state.Subscriptions[0].RetryUnix - now.Unix()
		if pause < 4*3600 || pause > 8*3600 {
			t.Fatalf("a pause of %d s", pause)
		}
		seen[pause] = true
	}
	if len(seen) < 5 {
		t.Errorf("%d different pauses of 20", len(seen))
	}
}

// Blocked without a key, and the link is gone: that is what there is to say.
func TestABlockedDeviceWithoutAKeyWhoseLinkIsDead(t *testing.T) {
	panel, store, _, now := blockedStore(t)
	store.state.Subscriptions[0].Key = ""
	panel.set(func() { panel.plainOut = 404 })
	if asks(store, now, 30); store.List()[0].Error != "bad_link" {
		t.Errorf("%+v", store.List()[0])
	}
	if asks(store, now, 0.2) || asks(store, now, 23) || !asks(store, now, 2) {
		t.Error("a dead link is not asked once a day")
	}
	id := store.List()[0].ID
	for _, answer := range []int{404, 502, 404} { // a person, then the window, ask in vain: the service still waits
		panel.set(func() { panel.plainOut = answer })
		_, _ = store.Refresh(context.Background(), id)
		_, _ = store.RefreshInBackground(context.Background(), id)
		_ = store.RefreshQuietly(context.Background(), id)
		if asks(store, now, 0.2) || asks(store, now, 22) || !asks(store, now, 3) || store.List()[0].Error != "bad_link" {
			t.Errorf("after a refresh by hand answered with %d a dead link is not asked once a day: %+v", answer, store.List()[0])
		}
	}
	n := 0
	for range 144 { // a day of the service's looks
		if asks(store, now, 1.0/6) {
			n++
		}
	}
	if n > 1 {
		t.Errorf("a dead link is asked %d times in a day", n)
	}
	panel.set(func() { panel.plainOut = 0 }) // the link works again: a refresh by hand brings the servers
	if sub, err := store.Refresh(context.Background(), store.List()[0].ID); err != nil || sub.Error != "" {
		t.Errorf("a refresh by hand: %+v, %v", sub, err)
	}
}

// The connection breaks between the answer to the old key and the link.
func TestAnUnblockedDeviceThatLosesTheNetworkOnTheWay(t *testing.T) {
	panel, store, _, now := blockedStore(t)
	panel.set(func() { panel.keyCodes[keyOf(store)] = "device_removed" })
	works := store.client.Transport
	store.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.Path, "/client/") {
			return nil, &net.OpError{Op: "dial", Err: errors.New("refused")}
		}
		return works.RoundTrip(r)
	})
	if asks(store, now, 8); store.List()[0].Error != "device_blocked" {
		t.Errorf("the block is forgotten: %+v", store.List()[0])
	}
	store.client.Transport = works
	if asks(store, now, 8); store.List()[0].Error != "" {
		t.Errorf("the network is back: %+v", store.List()[0])
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
