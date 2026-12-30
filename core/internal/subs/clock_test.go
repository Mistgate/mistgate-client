package subs

import (
	"context"
	"testing"
	"time"
)

// Times that were saved while the clock was ahead. at is how far ahead of the right time each stands.
func TestAClockThatWasAheadStopsNoRefresh(t *testing.T) {
	const hour, day = int64(3600), int64(24 * 3600)
	now := time.Now().Unix()
	keyed := func(next, every int64) storedSubscription {
		return storedSubscription{apiState: apiState{Key: "k", NextUnix: next, SyncEvery: every}}
	}
	plain := func(updated, hours int64) storedSubscription {
		return storedSubscription{Subscription: Subscription{UpdatedUnix: updated}, IntervalHours: hours}
	}
	stopped := func(code string, halt bool, retry int64) storedSubscription {
		sub := plain(now-400*day, 12)
		sub.Error, sub.Halt, sub.RetryUnix = code, halt, retry
		return sub
	}
	blocked := stopped("device_blocked", true, now+400*day)
	blocked.Key, blocked.NextUnix = "k", now+400*day
	for name, c := range map[string]struct {
		sub  storedSubscription
		want bool
	}{
		"key, next in a year":                {keyed(now+365*day, hour), true},
		"key, next in its interval":          {keyed(now+hour, hour), false},
		"key, a week and its random part":    {keyed(now+7*day+16*hour, 7*day), false},
		"key, more than a week":              {keyed(now+7*day+18*hour, 7*day), true},
		"key, the panel asked for a day":     {keyed(now+day, 600), false},
		"link, refreshed in a year":          {plain(now+365*day, 12), true},
		"link, refreshed just now":           {plain(now, 12), false},
		"link, a clock a little ahead":       {plain(now+hour, 12), false},
		"link, half a day ahead":             {plain(now+12*hour, 12), true},
		"link, a month's interval":           {plain(now+day, 720), true},
		"link, its interval has passed":      {plain(now-12*hour, 12), true},
		"refused, asked again in a year":     {stopped("user_inactive", true, now+365*day), true},
		"refused, asked again in a day":      {stopped("user_inactive", true, now+day), false},
		"refused, a clock a minute back":     {stopped("user_inactive", true, now+day+60), false},
		"refused, for a person":              {stopped("device_limit", true, 0), false},
		"blocked, asked again in a year":     {blocked, true},
		"blocked, asked again in six hours":  {stopped("device_blocked", true, now+6*hour), false},
		"blocked without a halt, in a day":   {stopped("device_blocked", false, now+day), false},
		"blocked without a halt, in a month": {stopped("device_blocked", false, now+30*day), true},
	} {
		c.sub.ID, c.sub.Kind = "a", "url"
		s := &Store{}
		s.state.Subscriptions = []storedSubscription{c.sub}
		if got := len(s.due(now)) == 1; got != c.want {
			t.Errorf("%s: due %v, want %v", name, got, c.want)
		}
	}
}

// The clock is put right, or back by a person: the panel hears one question for it, and a stop stays one.
func TestAChangedClockLiftsNoStopAndAsksOnce(t *testing.T) {
	panel := newPanel(t, true)
	store := panel.openStore(t)
	now := time.Now().Add(365 * day)
	store.clock = func() time.Time { return now }
	panel.set(func() { panel.enrolCode = "user_inactive" })
	added, err := store.Add(context.Background(), panel.link("tok"))
	if err != nil || !store.state.Subscriptions[0].Halt {
		t.Fatalf("%+v, %v", added, err)
	}
	for _, back := range []time.Duration{0, 30 * day} {
		now = time.Now().Add(-back)
		before, asked := len(panel.enrolKeys), 0
		for range 6 * 20 { // twenty hours of ticks
			for _, id := range store.due(now.Unix()) {
				_, _ = store.RefreshInBackground(context.Background(), id)
				asked++
			}
			if st := store.state.Subscriptions[0]; !st.Halt || st.Error != "user_inactive" {
				t.Fatalf("the stop is gone: %+v", st)
			}
			now = now.Add(10 * time.Minute)
		}
		if asked != 1 || len(panel.enrolKeys) != before+1 {
			t.Errorf("%v back: refreshed %d times, %d enrolments", back, asked, len(panel.enrolKeys)-before)
		}
	}
}

func TestAConnectAsksAfterTheClockIsPutRight(t *testing.T) {
	panel := newPanel(t, false)
	store := panel.openStore(t)
	now := time.Now()
	store.clock = func() time.Time { return now }
	added, err := store.Add(context.Background(), panel.link("tok"))
	if err != nil {
		t.Fatal(err)
	}
	year := int64(365 * 24 * 3600)
	store.state.Subscriptions[0].UpdatedUnix += year
	store.triedBeforeConnect = map[string]int64{added.ID: now.Unix() + year}
	if _, _, _, synced := store.Renewal("", added.ID); synced != 0 {
		t.Error("a refresh of next year counts as one that has been")
	}
	before := panel.asked()
	store.RefreshBeforeConnect(context.Background(), added.ID)
	if panel.asked() == before {
		t.Fatal("the panel was not asked")
	}
	before = panel.asked()
	store.RefreshBeforeConnect(context.Background(), added.ID)
	if panel.asked() != before {
		t.Error("and asked again at the next connect")
	}
}
