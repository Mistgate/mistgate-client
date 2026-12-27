package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// pauseRig is a store with one stale list, on a clock and a network the test moves. The list's first source counts.
type pauseRig struct {
	store  *Store
	id     string
	answer atomic.Pointer[string] // nil: 503
	asked  atomic.Int32
	mu     sync.Mutex
	at     time.Time
	way    string
}

func newPauseRig(t *testing.T, id string) *pauseRig {
	t.Helper()
	r := &pauseRig{id: id, at: time.Now(), way: "direct home"}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/first" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		r.asked.Add(1)
		if body := r.answer.Load(); body != nil {
			_, _ = w.Write([]byte(*body))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	first, second := server.URL+"/first?%s", server.URL+"/second?%s"
	store, err := Open(t.TempDir(), Options{HTTPClient: server.Client(), PrimaryURLTemplate: first, FallbackURLTemplate: second,
		SitePrimaryURLTemplate: first, SiteFallbackURLTemplate: second})
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.at }
	store.SetWay(func() string { r.mu.Lock(); defer r.mu.Unlock(); return r.way })
	r.store = store
	t.Cleanup(func() { r.idle(t) })
	if err := os.WriteFile(r.path(), []byte(r.body()), 0600); err != nil {
		t.Fatal(err)
	}
	r.stale(t)
	return r
}

func (r *pauseRig) path() string {
	if r.id == "region:ru" {
		return r.store.dir + "/ru.list"
	}
	return r.store.sitePath(r.id)
}

func (r *pauseRig) body() string {
	if r.id == "region:ru" {
		return listBody("203.0.113.7/32")
	}
	return "a.example\n"
}

func (r *pauseRig) stale(t *testing.T) {
	t.Helper()
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(r.path(), old, old); err != nil {
		t.Fatal(err)
	}
}

func (r *pauseRig) move(d time.Duration) { r.mu.Lock(); r.at = r.at.Add(d); r.mu.Unlock() }
func (r *pauseRig) goes(way string)      { r.mu.Lock(); r.way = way; r.mu.Unlock() }

func (r *pauseRig) idle(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		r.store.mu.Lock()
		busy := r.store.refreshing["ru"] || r.store.siteRefreshing[r.id]
		r.store.mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the refresh does not end")
		}
	}
}

// look uses the list, as a flow or the window does, and says whether that made a request.
func (r *pauseRig) look(t *testing.T) bool {
	t.Helper()
	before := r.asked.Load()
	ok := false
	if r.id == "region:ru" {
		_, ok = r.store.Region("ru")
	} else {
		_, ok = r.store.Sites(r.id)
	}
	if !ok {
		t.Fatal("the copy at hand is not in use")
	}
	r.idle(t)
	return r.asked.Load() != before
}

// asks looks once a minute for d and returns the minutes at which a request was made.
func (r *pauseRig) asks(t *testing.T, d time.Duration) (at []int) {
	t.Helper()
	for minute := range int(d / time.Minute) {
		if r.look(t) {
			at = append(at, minute)
		}
		r.move(time.Minute)
	}
	return at
}

func eachList(t *testing.T, run func(*testing.T, *pauseRig)) {
	for _, id := range []string{"region:ru", "geosite:youtube"} {
		t.Run(id, func(t *testing.T) { run(t, newPauseRig(t, id)) })
	}
}

func TestAListThatFailsIsAskedMoreAndMoreRarely(t *testing.T) {
	empty := "# nothing here\n"
	for name, answer := range map[string]*string{"no answer": nil, "refused": &empty} {
		t.Run(name, func(t *testing.T) {
			eachList(t, func(t *testing.T, r *pauseRig) {
				r.answer.Store(answer)
				if got, want := r.asks(t, 5*time.Hour), []int{0, 1, 3, 7, 15, 31, 63, 123, 183, 243}; !slices.Equal(got, want) {
					t.Fatalf("asked at minutes %v, want %v", got, want)
				}
			})
		})
	}
}

func TestAnotherWayEndsThePause(t *testing.T) {
	eachList(t, func(t *testing.T, r *pauseRig) {
		r.asks(t, 70*time.Minute) // the wait is an hour by now
		for _, way := range []string{"direct cafe", "tunnel cafe"} {
			r.goes(way)
			if got, want := r.asks(t, 10*time.Minute), []int{0, 1, 3, 7}; !slices.Equal(got, want) {
				t.Fatalf("%s: asked at minutes %v, want %v", way, got, want)
			}
		}
	})
}

// The network came, or the tunnel is up, moments after a failure: a site list may be looked at that one time only.
func TestAnotherWayCountsAtOnceForASiteList(t *testing.T) {
	r := newPauseRig(t, "geosite:youtube")
	r.look(t)
	r.goes("tunnel home")
	if !r.look(t) {
		t.Fatal("not asked for by the new way")
	}
	if r.look(t) {
		t.Fatal("asked again by the same way")
	}
}

// The panel's lists are named while the network is held; the session looks at the routes when the tunnel is up.
func TestAPanelListIsAskedForWhenTheTunnelIsUp(t *testing.T) {
	r := newPauseRig(t, "geosite:youtube")
	r.goes("held home")
	r.store.SetPanelSites([]string{r.id}, false)
	r.idle(t)
	before := r.asked.Load()
	r.goes("tunnel home")
	r.store.Routes("all", "none", "")
	r.idle(t)
	if r.asked.Load() == before {
		t.Fatal("the list is not asked for through the tunnel")
	}
}

// A look during the wait is not lost: the list is looked at once more when the wait ends.
func TestALookDuringTheWaitIsMadeLater(t *testing.T) {
	r := newPauseRig(t, "geosite:youtube")
	r.look(t)
	r.move(firstPause - 10*time.Millisecond)
	if r.look(t) || r.look(t) {
		t.Fatal("asked during the wait")
	}
	r.move(time.Minute)
	for deadline := time.Now().Add(10 * time.Second); r.asked.Load() != 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the list was not looked at again")
		}
	}
	r.idle(t)
}

// An automatic download that was under way when the person asked does not count beside the person's own.
func TestAnOlderFailureDoesNotLengthenTheWait(t *testing.T) {
	r := newPauseRig(t, "geosite:youtube")
	r.look(t)
	older := r.store.begin(r.id)
	r.store.Update(context.Background(), "") // clears the waits
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	r.store.failed(r.id, attempt{way: r.way})
	r.store.failed(r.id, older)
	if got := r.store.pauses[r.id].wait; got != firstPause {
		t.Fatalf("the wait is %s, want %s", got, firstPause)
	}
}

func TestThePersonsUpdateEndsThePause(t *testing.T) {
	eachList(t, func(t *testing.T, r *pauseRig) {
		region := ""
		if r.id == "region:ru" {
			region = "ru"
		} else if _, _, err := r.store.SetRules(Rules{VPN: Selection{Collections: []string{r.id}}}); err != nil {
			t.Fatal(err)
		}
		r.idle(t)
		r.asks(t, 70*time.Minute)
		before := r.asked.Load()
		r.store.Update(context.Background(), region)
		if r.asked.Load() != before+1 {
			t.Fatal("the person's update did not ask")
		}
		if got, want := r.asks(t, 10*time.Minute), []int{1, 3, 7}; !slices.Equal(got, want) {
			t.Fatalf("asked at minutes %v after the update, want %v", got, want)
		}
	})
}

func TestAGoodDownloadEndsThePause(t *testing.T) {
	eachList(t, func(t *testing.T, r *pauseRig) {
		r.asks(t, 60*time.Minute)
		body := r.body()
		r.answer.Store(&body)
		if got, want := r.asks(t, 30*time.Minute), []int{3}; !slices.Equal(got, want) {
			t.Fatalf("asked at minutes %v, want %v and no more: the list is fresh", got, want)
		}
		r.stale(t)
		r.answer.Store(nil)
		if got, want := r.asks(t, 10*time.Minute), []int{0, 1, 3, 7}; !slices.Equal(got, want) {
			t.Fatalf("a day later asked at minutes %v, want %v", got, want)
		}
	})
}

// A list taken out of the rules and put back is asked for at once: the person has just named it.
func TestAListNamedAgainIsAskedAtOnce(t *testing.T) {
	r := newPauseRig(t, "geosite:youtube")
	named := Rules{VPN: Selection{Collections: []string{r.id}}}
	if _, _, err := r.store.SetRules(named); err != nil {
		t.Fatal(err)
	}
	r.idle(t)
	r.asks(t, 70*time.Minute)
	if _, _, err := r.store.SetRules(Rules{}); err != nil {
		t.Fatal(err)
	}
	before := r.asked.Load()
	if _, _, err := r.store.SetRules(named); err != nil {
		t.Fatal(err)
	}
	r.idle(t)
	if r.asked.Load() == before {
		t.Fatal("the old pause goes on")
	}
}
