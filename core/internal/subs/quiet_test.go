package subs

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// A silent panel is asked ever more seldom, but no more seldom than the usual interval, and a change of what the silence
// may come from starts the count anew. The minutes are those of the requests since the service started.
func TestRunAsksASilentPanelLessOften(t *testing.T) {
	const down, limited, link = 0, 429, -1
	type world struct {
		s                  *Store
		breaks, breaksLate atomic.Bool // the network goes as the other subscription, or this one, is asked
		answer             atomic.Int32
		online, person     atomic.Bool
		way                atomic.Value
	}
	for _, tc := range []struct {
		name    string
		every   int64 // the panel's interval in seconds; hours * link: a subscription by the link alone
		at      int   // the minute change comes at
		change  func(*world)
		until   int
		minutes []int
	}{
		{"up to the panel's hour", 3600, 0, nil, 300, []int{0, 10, 30, 70, 130, 190, 250}},
		{"the shortest interval", 600, 0, nil, 45, []int{0, 10, 20, 30, 40}},
		{"66 minutes are the turn at 70, as without the waits", 3960, 0, nil, 215, []int{0, 10, 30, 70, 140, 210}},
		{"a week is a day", 7 * 24 * 3600, 0, nil, 60 * 24 * 3, []int{0, 10, 30, 70, 150, 310, 630, 1270, 2550, 3990}},
		{"by the link alone", 3 * link, 0, nil, 700, []int{0, 10, 30, 70, 150, 310, 490, 670}},
		{"by the link alone, no interval", 0, 0, nil, 60 * 34, []int{0, 10, 30, 70, 150, 310, 630, 1270, 1990}},
		{"by the link alone, a week", 7 * 24 * link, 0, nil, 60 * 24 * 3, []int{0, 10, 30, 70, 150, 310, 630, 1270, 2550, 3990}},
		{"an error is no answer either", 3600, 0, func(w *world) { w.answer.Store(limited) }, 100, []int{0, 10, 30, 70}},
		{"the VPN came on", 3600, 75, func(w *world) { w.way.Store("tunnel") }, 125, []int{0, 10, 30, 70, 80, 90, 110}},
		{"another network", 3600, 75, func(w *world) { w.way.Store("direct at home") }, 125, []int{0, 10, 30, 70, 80, 90, 110}},
		{"the network went", 3600, 75, func(w *world) { w.online.Store(false) }, 105, []int{0, 10, 30, 70, 80, 90, 100}},
		{"no network at first", 3600, 0, func(w *world) {
			w.online.Store(false)
			time.AfterFunc(5*time.Minute, func() { w.online.Store(true) })
		}, 75, []int{0, 10, 20, 40}},
		{"the network came during the first request", 3600, 0, func(w *world) {
			w.online.Store(false)
			time.AfterFunc(3*time.Second/2, func() { w.online.Store(true) }) // the other one is asked in the first second
		}, 75, []int{0, 10, 20, 40}},
		{"a person got through", 3600, 71, func(w *world) { w.person.Store(true) }, 200, []int{0, 10, 30, 70, 71, 140, 150, 170}},
		// a person got through, and the PC slept until the next time was over: no turn has seen it "not due"
		{"a success that no turn has seen", 3600, 75, func(w *world) {
			w.s.mu.Lock()
			w.s.state.Subscriptions[len(w.s.state.Subscriptions)-1].UpdatedUnix = time.Now().Unix()
			w.s.mu.Unlock()
		}, 125, []int{0, 10, 30, 70, 80, 90, 110}},
		// the network goes while the one before it is asked, and is back before the next turn
		{"the network went between two requests", 3600, 75, func(w *world) { w.breaks.Store(true) }, 125, []int{0, 10, 30, 70, 80, 90, 100, 120}},
		{"the network went during the request", 3600, 65, func(w *world) { w.breaksLate.Store(true) }, 125, []int{0, 10, 30, 70, 80, 90, 110}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := openTestStore(t, t.TempDir(), nil)
				var w world
				w.s = s
				w.online.Store(true)
				w.way.Store("direct")
				s.Online, s.Way = w.online.Load, func() string { return w.way.Load().(string) }
				start := time.Now()
				var minutes []int
				others := 0 // requests of the other subscription
				s.client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
					defer time.Sleep(time.Second) // so the wait begins a little after the timer's turn, as it does for real
					away := func() {
						w.online.Store(false)
						time.AfterFunc(5*time.Minute, func() { w.online.Store(true) })
					}
					if r.URL.Host == "other.example" {
						others++
						if w.breaks.CompareAndSwap(true, false) {
							away()
						}
						return nil, errors.New("no route")
					}
					minutes = append(minutes, int(time.Since(start)/time.Minute))
					if w.breaksLate.CompareAndSwap(true, false) {
						away()
					}
					answer := func(status int, body string) (*http.Response, error) {
						return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
					}
					switch {
					case w.person.Load():
						return answer(200, `{"v":1,"status":"active","sync_every_s":3600,"servers":[]}`)
					case w.answer.Load() != down:
						return answer(int(w.answer.Load()), `{"error":"too_many_requests"}`)
					}
					return nil, errors.New("no route")
				})}
				sub := storedSubscription{Subscription: Subscription{ID: "one", Kind: "url"}, apiState: apiState{SyncEvery: 600}, URL: "https://panel.example/sub/token", IntervalHours: -tc.every}
				if tc.every > 0 {
					sub.Managed, sub.apiState = true, apiState{Key: "key", Base: "https://panel.example/sub/token/client", SyncEvery: tc.every}
				}
				// beside it one with the shortest interval: each has its own count
				other := storedSubscription{Subscription: Subscription{ID: "two", Kind: "url", Managed: true}, apiState: apiState{Key: "key", Base: "https://other.example/client", SyncEvery: minSyncSeconds}, URL: "https://other.example/sub"}
				s.state.Subscriptions = []storedSubscription{sub}
				if tc.until < 1000 { // each of its requests is written to the disk: too slow for days
					s.state.Subscriptions = []storedSubscription{other, sub}
				}

				ctx, cancel := context.WithCancel(context.Background())
				if tc.change != nil && tc.at == 0 {
					tc.change(&w)
				}
				go s.Run(ctx)
				time.Sleep(time.Duration(tc.at) * time.Minute)
				if tc.change != nil && tc.at != 0 {
					tc.change(&w)
				}
				if w.person.Load() {
					if _, err := s.Refresh(ctx, "one"); err != nil {
						t.Error(err)
					}
					w.person.Store(false)
				}
				time.Sleep(time.Duration(tc.until-tc.at)*time.Minute - time.Second)
				cancel()
				synctest.Wait()
				if !slices.Equal(minutes, tc.minutes) {
					t.Errorf("asked at %v, want %v", minutes, tc.minutes)
				}
				if want := (tc.until-1)/10 + 1; tc.until < 1000 && others != want {
					t.Errorf("the other one was asked %d times, want %d", others, want)
				}
			})
		})
	}
}
