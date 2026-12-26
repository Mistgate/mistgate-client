package subs

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// plainStore has a subscription by a link alone, on a server that knows no Client API, and a clock. Its interval has passed.
func plainStore(t *testing.T) (*fakePanel, *Store, string, *time.Time) {
	t.Helper()
	panel := newPanel(t, false)
	store := panel.openStore(t)
	sub, err := store.Add(context.Background(), panel.link("token"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(defaultIntervalHours * time.Hour)
	store.SetClock(func() time.Time { return now })
	return panel, store, sub.ID, &now
}

func (p *fakePanel) plainAnswers(status int) { p.set(func() { p.plainOut = status }) }

func (p *fakePanel) asked() int { _, _, plains := p.counts(); return plains }

// ticks is the service running for so long, and how often it asks meanwhile.
func ticks(panel *fakePanel, store *Store, now *time.Time, d time.Duration) int {
	before := panel.asked()
	for end := now.Add(d); now.Before(end); {
		asks(store, now, 1.0/6)
	}
	return panel.asked() - before
}

const day = 24 * time.Hour

func TestADeadLinkIsAskedOnceADay(t *testing.T) {
	panel, store, id, now := plainStore(t)
	panel.plainAnswers(http.StatusNotFound)
	if n := ticks(panel, store, now, 2*time.Hour); n < 2 || n > 4 {
		t.Errorf("%d requests in the first two hours: it may be back soon", n)
	}
	ticks(panel, store, now, 2*day)
	if n := ticks(panel, store, now, 3*day); n != 3 {
		t.Errorf("%d requests in three days", n)
	}
	if got := store.List()[0]; got.Error != "bad_link" || len(got.Servers) != 1 {
		t.Errorf("the servers it had are gone, or nothing is said: %+v", got)
	}

	reopened := openTestStore(t, store.dir, panel.server) // the service starts again
	reopened.SetClock(func() time.Time { return *now })
	if n := ticks(panel, reopened, now, 3*day); n != 3 {
		t.Errorf("%d requests in three days after a restart", n)
	}

	// a person's refresh and a connect ask at once
	before := panel.asked()
	if _, err := reopened.Refresh(context.Background(), id); errorCode(err) != "bad_link" || panel.asked() != before+1 {
		t.Errorf("by hand: %v, %d requests", err, panel.asked()-before)
	}
	reopened.RefreshBeforeConnect(context.Background(), id)
	if panel.asked() != before+2 {
		t.Error("a connect did not ask")
	}
	if n := ticks(panel, reopened, now, 3*day); n != 3 {
		t.Errorf("%d requests in three days after a refresh by hand", n)
	}

	panel.plainAnswers(0)
	if n := ticks(panel, reopened, now, day+time.Hour); n == 0 || reopened.List()[0].Error != "" {
		t.Errorf("the link works again: %d requests, %+v", n, reopened.List()[0])
	}
	// and the ordinary interval is back, for this link and for its next death
	at := reopened.List()[0].UpdatedUnix
	if len(reopened.due(at+defaultIntervalHours*3600-1)) != 0 || len(reopened.due(at+defaultIntervalHours*3600)) != 1 {
		t.Error("not on its interval")
	}
	panel.plainAnswers(http.StatusGone)
	if n := ticks(panel, reopened, now, 2*time.Hour); n < 2 {
		t.Errorf("dead again: %d requests in two hours", n)
	}
}

// Every request that the service makes by itself keeps the pause, whatever it is for: no server that answers, a refused key,
// the window that came to the front. A session is told at once that nothing came of it.
func TestNothingOfTheServicesOwnBreaksThePause(t *testing.T) {
	ctx := context.Background()
	roads := map[string]func(*Store, string) string{
		"no server answers": func(s *Store, id string) string {
			if got := s.Resync(ctx, id); got != "failed" {
				return "the session hears " + got
			}
			return ""
		},
		"the window or a refused key": func(s *Store, id string) string {
			if _, err := s.RefreshInBackground(ctx, id); errorCode(err) != "bad_link" {
				return "no word of the dead link"
			}
			return ""
		},
		"once more after a refusal": func(s *Store, id string) string {
			if errorCode(s.RefreshQuietly(ctx, id)) != "bad_link" {
				return "no word of the dead link"
			}
			return ""
		},
	}
	for name, ask := range roads {
		t.Run(name, func(t *testing.T) {
			panel, store, id, now := plainStore(t)
			panel.plainAnswers(http.StatusNotFound)
			ticks(panel, store, now, 3*day)
			for ticks(panel, store, now, 10*time.Minute) == 0 { // the day begins
			}
			before, was := panel.asked(), store.state.Subscriptions[0].apiState
			for range 23 * 6 {
				if wrong := ask(store, id); wrong != "" {
					t.Fatal(wrong)
				}
				*now = now.Add(10 * time.Minute)
			}
			if n := panel.asked() - before; n != 0 {
				t.Errorf("%d requests within the pause", n)
			}
			if is := store.state.Subscriptions[0].apiState; is.Dead != was.Dead || is.NextUnix != was.NextUnix {
				t.Errorf("the pause has moved: %d until %d, was %d until %d", is.Dead, is.NextUnix, was.Dead, was.NextUnix)
			}
			*now = now.Add(time.Hour + time.Minute) // the day is over
			if wrong := ask(store, id); wrong != "" || panel.asked() != before+1 {
				t.Errorf("after the pause: %q, %d requests", wrong, panel.asked()-before)
			}
			if _, err := store.Refresh(ctx, id); errorCode(err) != "bad_link" || panel.asked() != before+2 {
				t.Errorf("by hand, within the new pause: %v, %d requests", err, panel.asked()-before)
			}
			store.RefreshBeforeConnect(ctx, id)
			if panel.asked() != before+3 {
				t.Error("a person's connect, within the new pause, did not ask")
			}
		})
	}
}

// The quiet request may be the first to hear that the link is dead: the pause begins with it.
func TestAQuietRequestBeginsThePause(t *testing.T) {
	ctx := context.Background()
	panel, store, id, now := plainStore(t)
	panel.plainAnswers(http.StatusNotFound)
	before := panel.asked()
	for range 2 {
		if err := store.RefreshQuietly(ctx, id); errorCode(err) != "bad_link" {
			t.Fatal(err)
		}
		*now = now.Add(time.Minute)
	}
	if n := panel.asked() - before; n != 1 || store.List()[0].Error != "bad_link" {
		t.Errorf("%d requests, error %q", n, store.List()[0].Error)
	}
}

// A link that works, and a device with a key, have no such pause: the service asks as often as it has reason to.
func TestALivingSubscriptionHasNoPause(t *testing.T) {
	ctx := context.Background()
	panel, store, id, _ := plainStore(t)
	keyed, keyedStore, sub := managedStore(t)
	syncs := func() int { n, _, _ := keyed.counts(); return n }
	for _, c := range []struct {
		name  string
		store *Store
		id    string
		asked func() int
	}{{"a link", store, id, panel.asked}, {"a key", keyedStore, sub.ID, syncs}} {
		before := c.asked()
		if got := c.store.Resync(ctx, c.id); got != "same" {
			t.Errorf("%s: the session hears %s", c.name, got)
		}
		if _, err := c.store.RefreshInBackground(ctx, c.id); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if err := c.store.RefreshQuietly(ctx, c.id); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if n := c.asked() - before; n != 3 {
			t.Errorf("%s: %d requests of three", c.name, n)
		}
	}
}

// Another provider may say 404 for half an hour: nobody is left with the old servers for a day.
func TestALinkThatIsDeadForAMomentIsBackSoon(t *testing.T) {
	panel, store, _, now := plainStore(t)
	panel.plainAnswers(http.StatusNotFound)
	ticks(panel, store, now, 30*time.Minute)
	panel.plainAnswers(0)
	ticks(panel, store, now, 90*time.Minute)
	if got := store.List()[0]; got.Error != "" {
		t.Errorf("%+v", got)
	}
}

// Impatience is no proof: twenty presses count as one answer.
func TestPressesDoNotMakeALinkDeader(t *testing.T) {
	panel, store, id, now := plainStore(t)
	panel.plainAnswers(http.StatusNotFound)
	for range 20 {
		_, _ = store.Refresh(context.Background(), id)
		*now = now.Add(time.Second)
	}
	if panel.asked() != 21 {
		t.Errorf("%d requests: each press asks", panel.asked()-1)
	}
	if n := ticks(panel, store, now, 2*time.Hour); n < 2 {
		t.Errorf("%d requests in the two hours after", n)
	}
}

// Without an answer nothing is known of the link: it is asked as ever, and a pause that it has stays.
func TestNoAnswerIsNoDeadLink(t *testing.T) {
	panel, store, id, now := plainStore(t)
	panel.plainAnswers(http.StatusBadGateway)
	if n := ticks(panel, store, now, day); n < 140 {
		t.Errorf("%d requests in a day without an answer", n)
	}
	panel.plainAnswers(http.StatusNotFound)
	ticks(panel, store, now, 3*day)
	for ticks(panel, store, now, 10*time.Minute) == 0 { // the day begins
	}
	panel.plainAnswers(http.StatusBadGateway)
	if _, err := store.Refresh(context.Background(), id); errorCode(err) != "server_error" {
		t.Error(err)
	}
	if n := ticks(panel, store, now, 23*time.Hour); n != 0 {
		t.Errorf("no answer has lifted the pause: %d requests", n)
	}
	if n := ticks(panel, store, now, 3*time.Hour); n < 6 { // the day is over, and the question still open
		t.Errorf("%d requests", n)
	}
}

// The PC's clock was ahead when the pause began.
func TestAPauseFromTheFutureIsNone(t *testing.T) {
	panel, store, _, now := plainStore(t)
	panel.plainAnswers(http.StatusNotFound)
	was := *now
	*now = now.Add(300 * day)
	ticks(panel, store, now, 3*day)
	*now = was
	if n := ticks(panel, store, now, time.Hour); n == 0 {
		t.Error("asked in 300 days")
	}
}

// The panel has stopped the subscription. A refresh by hand that gets no answer changes nothing in that: neither what is said,
// nor when it is asked.
func TestNoAnswerLiftsNoStop(t *testing.T) {
	for _, code := range []string{"device_limit", "user_inactive", "device_removed", "device_exists"} {
		t.Run(code, func(t *testing.T) {
			panel, store, id, now := plainStore(t)
			stop := apiState{Halt: true}
			if retryCodes[code] {
				stop.RetryUnix = now.Add(day).Unix()
			}
			store.state.Subscriptions[0].Error, store.state.Subscriptions[0].apiState = code, stop
			panel.plainAnswers(http.StatusBadGateway)
			if _, err := store.Refresh(context.Background(), id); errorCode(err) != "server_error" {
				t.Errorf("the person is not told: %v", err)
			}
			if got := store.List()[0].Error; got != code {
				t.Errorf("%s has become %s", code, got)
			}
			if n := ticks(panel, store, now, 23*time.Hour); n != 0 {
				t.Errorf("%d requests", n)
			}
			if n := ticks(panel, store, now, 2*time.Hour); (n != 0) != retryCodes[code] { // the one a day is still made
				t.Errorf("%d requests after a day", n)
			}
			panel.plainAnswers(0)
			if got, err := store.Refresh(context.Background(), id); err != nil || got.Error != "" || len(got.Servers) != 1 {
				t.Errorf("by hand, with an answer: %+v, %v", got, err)
			}
		})
	}
}

// The panel's link gives a page that is no list of servers, and the enrolment gets no answer. That is no dead link, and it
// changes nothing in a stop, a wait or a block.
func TestAPlaceholderWithoutAnEnrolmentIsNoDeadLink(t *testing.T) {
	for _, code := range []string{"", "device_limit", "device_blocked", "bad_link"} {
		t.Run(code, func(t *testing.T) {
			panel, store, id, now := plainStore(t)
			panel.set(func() { panel.discover, panel.plain, panel.enrolFail = true, "nothing here", 1000 })
			stop := apiState{}
			switch code {
			case "device_limit":
				stop.Halt = true
			case "device_blocked":
				stop.Halt, stop.RetryUnix = true, now.Add(day).Unix()
			case "bad_link":
				stop.Dead, stop.NextUnix = 9, now.Add(day).Unix()
			}
			store.state.Subscriptions[0].Error, store.state.Subscriptions[0].apiState = code, stop
			if _, err := store.Refresh(context.Background(), id); err == nil {
				t.Fatal("no error")
			}
			if got := store.List()[0].Error; code != "" && got != code {
				t.Errorf("%s has become %s", code, got)
			}
			if n := ticks(panel, store, now, 23*time.Hour); (n == 0) != (code != "") {
				t.Errorf("%d requests", n)
			}
		})
	}
}
