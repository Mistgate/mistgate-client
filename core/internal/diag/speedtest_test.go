package diag

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// speedHost is the test host on 127.0.0.1. down and up answer a request; asked and sent add up what was asked of it.
type speedHost struct {
	*httptest.Server
	down         func(w http.ResponseWriter, r *http.Request, n int)
	up           http.HandlerFunc
	open         atomic.Int32 // connections open now
	downs, ups   atomic.Int32 // requests
	asked, sent  atomic.Int64 // bytes
	mu           sync.Mutex
	downPeers    map[string]bool
	protocolSeen string
}

func newSpeedHost(t *testing.T) *speedHost {
	h := &speedHost{downPeers: map[string]bool{}}
	h.down = func(w http.ResponseWriter, r *http.Request, n int) { trickle(w, r, n, 16<<10, 3*time.Millisecond) }
	h.up = func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		time.Sleep(10 * time.Millisecond)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /__down", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
		h.downs.Add(1)
		h.asked.Add(int64(n))
		h.mu.Lock()
		h.downPeers[r.RemoteAddr], h.protocolSeen = true, r.Proto
		h.mu.Unlock()
		h.down(w, r, n)
	})
	mux.HandleFunc("POST /__up", func(w http.ResponseWriter, r *http.Request) {
		h.ups.Add(1)
		h.sent.Add(r.ContentLength)
		h.up(w, r)
	})
	h.Server = httptest.NewUnstartedServer(mux)
	h.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			h.open.Add(1)
		case http.StateClosed, http.StateHijacked:
			h.open.Add(-1)
		}
	}
	h.Start()
	t.Cleanup(h.Close)
	return h
}

// trickle answers n bytes, piece by piece with a pause.
func trickle(w http.ResponseWriter, r *http.Request, n, piece int, pause time.Duration) {
	w.Header().Set("Content-Length", strconv.Itoa(n))
	buffer := make([]byte, piece)
	for n > 0 && r.Context().Err() == nil {
		if _, err := w.Write(buffer[:min(n, piece)]); err != nil {
			return
		}
		w.(http.Flusher).Flush()
		n -= piece
		time.Sleep(pause)
	}
}

type speedRig struct {
	*SpeedTest
	server, session, network atomic.Value
	blocked                  atomic.Bool
	vpnDials, directDials    atomic.Int32
	mu                       sync.Mutex
	events                   []SpeedTestState
}

func newSpeedRig(t *testing.T, host *speedHost, change func(*speedRig, *SpeedTestConfig)) *speedRig {
	r := &speedRig{}
	r.server.Store("srv")
	r.session.Store("1")
	r.network.Store("net")
	config := SpeedTestConfig{
		DialVPN: func(ctx context.Context, name string, port uint16) (net.Conn, error) {
			r.vpnDials.Add(1)
			if name != "127.0.0.1" {
				return nil, errors.New("not the test host: " + name)
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort(name, strconv.Itoa(int(port))))
		},
		Connected: func() (string, string) { // the id is what changes; the name is the same everywhere
			if id := r.server.Load().(string); id != "" {
				return id, "Berlin"
			}
			return "", ""
		},
		Session:    func() string { return r.session.Load().(string) },
		NetworkKey: func() string { return r.network.Load().(string) },
		Blocked:    r.blocked.Load,
		host:       host.URL,
		physical: func() (dialContextFunc, error) {
			return func(ctx context.Context, network, address string) (net.Conn, error) {
				r.directDials.Add(1)
				return (&net.Dialer{}).DialContext(ctx, network, address)
			}, nil
		},
		downTime:  300 * time.Millisecond,
		upTime:    300 * time.Millisecond,
		tick:      50 * time.Millisecond,
		downChunk: 256 << 10,
	}
	if change != nil {
		change(r, &config)
	}
	r.SpeedTest = NewSpeedTest(config, func(state SpeedTestState) {
		r.mu.Lock()
		r.events = append(r.events, state)
		r.mu.Unlock()
	})
	t.Cleanup(func() { r.Cancel() })
	return r
}

func (r *speedRig) seen() []SpeedTestState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out waiting for " + what)
		}
	}
}

// wait is until the run has ended and said so.
func (r *speedRig) wait(t *testing.T) SpeedTestState {
	t.Helper()
	eventually(t, "the end of the run", func() bool {
		events := r.seen()
		return r.Get().State != "running" && len(events) > 0 && events[len(events)-1].State != "running"
	})
	return r.Get()
}

func (r *speedRig) run(t *testing.T, direct bool) SpeedTestState {
	t.Helper()
	state, err := r.Start(context.Background(), direct)
	if err != nil || state.State != "running" || state.Direct != direct {
		t.Fatalf("start: %+v, %v", state, err)
	}
	return r.wait(t)
}

// moving waits until the run has bytes on the way.
func (r *speedRig) moving(t *testing.T) {
	t.Helper()
	eventually(t, "bytes", func() bool { return r.Get().NowMbps > 0 })
}

func failedWith(t *testing.T, state SpeedTestState, code string) {
	t.Helper()
	if state.State != "failed" || state.Error != code || state.NowMbps != 0 || state.Stage != "" {
		t.Errorf("state %+v, want failed %s and no number", state, code)
	}
}

func TestSpeedTestSteady(t *testing.T) {
	host := newSpeedHost(t)
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
		c.downTime, c.upTime = 500*time.Millisecond, 600*time.Millisecond
	})
	if state := r.Get(); state.State != "idle" || host.downs.Load() != 0 {
		t.Fatalf("a run started by itself: %+v", state)
	}
	state := r.run(t, false)
	via := state.Via
	if state.State != "done" || state.Error != "" || state.NowMbps != 0 || state.Stage != "" || state.LimitMB != 260 || via == nil || state.DirectResult != nil {
		t.Fatalf("state %+v", state)
	}
	if via.DownMbps <= 0 || via.UpMbps <= 0 || via.FirstMbps <= 0 || via.LastMbps <= 0 || via.Server != "Berlin" {
		t.Errorf("result %+v", via)
	}
	if via.DownMbps != round1(via.DownMbps) || via.UpMbps != round1(via.UpMbps) {
		t.Errorf("not rounded: %+v", via)
	}
	host.mu.Lock()
	connections, protocol := len(host.downPeers), host.protocolSeen
	host.mu.Unlock()
	if connections != speedTestConnections || protocol != "HTTP/1.1" || int(host.downs.Load()) <= speedTestConnections {
		t.Errorf("%d requests on %d connections over %s, want many on 4 over HTTP/1.1", host.downs.Load(), connections, protocol)
	}
	if r.directDials.Load() != 0 {
		t.Error("a measurement through the VPN dialed beside it")
	}
	events := r.seen()
	stages, moved := []string{}, false
	for i, e := range events {
		if (e.State == "running") != (i < len(events)-1) {
			t.Errorf("event %d of %d is %s: the last one alone ends the run", i, len(events), e.State)
		}
		if e.State == "running" && (len(stages) == 0 || stages[len(stages)-1] != e.Stage) {
			stages = append(stages, e.Stage)
		}
		moved = moved || e.NowMbps > 0
	}
	if !moved || !slices.Equal(stages, []string{"down", "up"}) {
		t.Errorf("stages %v, a number moved: %t", stages, moved)
	}
	last, _ := json.Marshal(events[len(events)-1])
	now, _ := json.Marshal(r.Get())
	if string(last) != string(now) {
		t.Errorf("the last event %s is not the state %s", last, now)
	}
}

func TestSpeedTestJSON(t *testing.T) {
	r := newSpeedRig(t, newSpeedHost(t), nil)
	got, _ := json.Marshal(r.Get())
	if want := `{"state":"idle","error":"","direct":false,"stage":"","now_mbps":0,"via":null,"direct_result":null,"limit_mb":260}`; string(got) != want {
		t.Errorf("idle: %s, want %s", got, want)
	}
	got, _ = json.Marshal(SpeedTestResult{Verdict: "ok", DownMbps: 1.5, UpMbps: 2, FirstMbps: 3, LastMbps: 4})
	if want := `{"verdict":"ok","down_mbps":1.5,"up_mbps":2,"first_mbps":3,"last_mbps":4}`; string(got) != want {
		t.Errorf("result: %s, want %s", got, want)
	}
}

// A host that begins to refuse ends the work of the connection it refused, and no connection asks again.
func TestSpeedTestRefusedInTheMiddle(t *testing.T) {
	for _, status := range []int{429, 403} {
		for _, kept := range []int{0, 1} { // how many connections go on being served
			t.Run(strconv.Itoa(status)+" keeps "+strconv.Itoa(kept), func(t *testing.T) {
				host := newSpeedHost(t)
				var requests, refused atomic.Int32
				host.down = func(w http.ResponseWriter, r *http.Request, n int) {
					if requests.Add(1) > 8 && int(refused.Add(1)) <= speedTestConnections-kept {
						w.WriteHeader(status)
						return
					}
					trickle(w, r, n, 8<<10, time.Millisecond)
				}
				r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
					c.downTime, c.downChunk = 800*time.Millisecond, 64<<10
					if kept == 0 { // on a clock that stands still, the run is over at once
						c.now = func() time.Time { return time.Unix(1000, 0) }
					}
				})
				state := r.run(t, false)
				if kept == 0 {
					failedWith(t, state, "no_answer")
					if state.Via != nil || host.ups.Load() != 0 || refused.Load() != speedTestConnections {
						t.Errorf("via %+v, %d uploads, %d requests refused; want one for each connection", state.Via, host.ups.Load(), refused.Load())
					}
				} else if state.State != "done" || state.Via == nil {
					t.Errorf("state %+v", state)
				}
			})
		}
	}
}

// A host that refuses from the start (as it may without a token) gives no number, and is not asked again.
func TestSpeedTestRefusedFromTheStart(t *testing.T) {
	refuse := func(status int) func(http.ResponseWriter, *http.Request, int) {
		return func(w http.ResponseWriter, _ *http.Request, _ int) { w.WriteHeader(status) }
	}
	cases := map[string]func(w http.ResponseWriter, r *http.Request, n int){
		"429":      refuse(429),
		"403":      refuse(403),
		"redirect": func(w http.ResponseWriter, r *http.Request, _ int) { http.Redirect(w, r, "/__down?bytes=100", 302) },
		"a page":   func(w http.ResponseWriter, _ *http.Request, _ int) { _, _ = w.Write([]byte("<html>sign in</html>")) },
		// 40 KB in all are too little to tell a speed from
		"too little": func(w http.ResponseWriter, _ *http.Request, _ int) { _, _ = w.Write(make([]byte, 10_000)) },
	}
	for name, down := range cases {
		t.Run("down "+name, func(t *testing.T) {
			host := newSpeedHost(t)
			host.down = down
			r := newSpeedRig(t, host, nil)
			state := r.run(t, false)
			failedWith(t, state, "no_answer")
			if state.Via != nil || host.downs.Load() != speedTestConnections || host.ups.Load() != 0 {
				t.Errorf("via %+v, %d downloads, %d uploads; want 4 and nothing more", state.Via, host.downs.Load(), host.ups.Load())
			}
		})
	}
	for _, status := range []int{429, 403} {
		t.Run("up "+strconv.Itoa(status), func(t *testing.T) {
			host := newSpeedHost(t)
			host.up = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
			r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.upTime = time.Hour })
			state := r.run(t, false)
			failedWith(t, state, "no_answer")
			if state.Via != nil || host.ups.Load() != speedTestConnections {
				t.Errorf("via %+v after %d uploads, want one for each connection", state.Via, host.ups.Load())
			}
		})
	}
	t.Run("up after the first piece", func(t *testing.T) {
		host := newSpeedHost(t)
		var count atomic.Int32
		host.up = func(w http.ResponseWriter, r *http.Request) {
			if count.Add(1) > 1 {
				w.WriteHeader(429)
				return
			}
			_, _ = io.Copy(io.Discard, r.Body)
		}
		r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.upTime = time.Hour })
		failedWith(t, r.run(t, false), "no_answer")
	})
	t.Run("up, all of them before there was time to measure", func(t *testing.T) {
		host := newSpeedHost(t)
		var count atomic.Int32
		host.up = func(w http.ResponseWriter, r *http.Request) {
			if count.Add(1) > 4 { // over 64 KiB are confirmed by then
				w.WriteHeader(429)
				return
			}
			_, _ = io.Copy(io.Discard, r.Body)
		}
		r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
			c.upTime, c.now = time.Hour, func() time.Time { return time.Unix(1000, 0) } // no time passes
		})
		failedWith(t, r.run(t, false), "no_answer")
	})
	t.Run("half of them", func(t *testing.T) {
		host := newSpeedHost(t)
		var count atomic.Int32
		host.down = func(w http.ResponseWriter, r *http.Request, n int) {
			if count.Add(1) <= 2 {
				w.WriteHeader(429)
				return
			}
			trickle(w, r, n, 16<<10, 3*time.Millisecond)
		}
		if state := newSpeedRig(t, host, nil).run(t, false); state.State != "done" || state.Via == nil {
			t.Errorf("state %+v", state)
		}
	})
}

func TestSpeedTestNoAnswer(t *testing.T) {
	t.Run("silent", func(t *testing.T) {
		host := newSpeedHost(t)
		host.down = func(_ http.ResponseWriter, r *http.Request, _ int) { <-r.Context().Done() }
		failedWith(t, newSpeedRig(t, host, nil).run(t, false), "no_answer")
		eventually(t, "the connections to close", func() bool { return host.open.Load() == 0 })
	})
	t.Run("not there", func(t *testing.T) {
		host := newSpeedHost(t)
		r := newSpeedRig(t, host, nil)
		host.Close()
		failedWith(t, r.run(t, false), "no_answer")
	})
	t.Run("upload cut off", func(t *testing.T) {
		host := newSpeedHost(t)
		host.up = func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
		r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.upTime = time.Hour })
		state := r.run(t, false)
		failedWith(t, state, "no_answer")
		if state.Via != nil {
			t.Errorf("via %+v", state.Via)
		}
	})
}

// An upload of which nothing is answered for in its time is a speed of 0, not a failure: the download is told.
func TestSpeedTestUploadNotConfirmed(t *testing.T) {
	host := newSpeedHost(t)
	host.up = func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}
	state := newSpeedRig(t, host, nil).run(t, false)
	if state.State != "done" || state.Via == nil || state.Via.UpMbps != 0 || state.Via.DownMbps <= 0 {
		t.Errorf("state %+v, via %+v", state, state.Via)
	}
}

// Every connection breaking in the middle is not a measurement, however much had come.
func TestSpeedTestBrokenInTheMiddle(t *testing.T) {
	host := newSpeedHost(t)
	var requests atomic.Int32
	host.down = func(w http.ResponseWriter, _ *http.Request, n int) {
		w.Header().Set("Content-Length", strconv.Itoa(n))
		if requests.Add(1) <= 8 {
			_, _ = w.Write(make([]byte, n))
			return
		}
		_, _ = w.Write(make([]byte, n/2))
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler) // cuts the connection
	}
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.downTime = time.Hour })
	state := r.run(t, false)
	failedWith(t, state, "no_answer")
	if state.Via != nil || host.ups.Load() != 0 {
		t.Errorf("via %+v, %d uploads", state.Via, host.ups.Load())
	}
}

// The other connections send only when the first piece has been answered for: on a line that cannot carry four pieces
// in the time, that one is still confirmed.
func TestSpeedTestSlowUpload(t *testing.T) {
	host := newSpeedHost(t)
	var active, answered, early atomic.Int32
	host.up = func(_ http.ResponseWriter, r *http.Request) {
		if active.Add(1) > 1 && answered.Load() == 0 {
			early.Add(1)
		}
		defer active.Add(-1)
		_, _ = io.Copy(io.Discard, r.Body)
		if answered.Load() > 0 { // sharing the line, each of the others never gets there
			<-r.Context().Done()
			return
		}
		time.Sleep(30 * time.Millisecond)
		answered.Add(1)
	}
	state := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.upTime = 800 * time.Millisecond }).run(t, false)
	if state.State != "done" || state.Via == nil || state.Via.UpMbps <= 0 || early.Load() != 0 {
		t.Errorf("state %+v, via %+v, %d pieces sent beside the first", state, state.Via, early.Load())
	}
}

// Pieces that are answered for quickly grow, so that a host far away does not hold a fast line to small ones.
func TestSpeedTestUploadPiecesGrow(t *testing.T) {
	host := newSpeedHost(t)
	var mu sync.Mutex
	var sizes []int64
	host.up = func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sizes = append(sizes, r.ContentLength)
		mu.Unlock()
		_, _ = io.Copy(io.Discard, r.Body)
		time.Sleep(100 * time.Millisecond)
	}
	newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.upTime = 1500 * time.Millisecond }).run(t, false)
	mu.Lock()
	defer mu.Unlock()
	if len(sizes) == 0 || sizes[0] != 32<<10 || slices.Max(sizes) < 512<<10 || slices.Max(sizes) > 8<<20 {
		t.Errorf("pieces %v, want 32 KiB growing", sizes)
	}
}

func TestSpeedTestCancel(t *testing.T) {
	host := newSpeedHost(t)
	before := runtime.NumGoroutine()
	// long enough that nothing ends by itself; and a connection that came free would have let another one be dialled for good reason
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.downTime, c.downChunk = 5*time.Second, 32<<20 })
	if _, err := r.Start(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	r.moving(t)
	eventually(t, "every connection of the run", func() bool { return host.open.Load() >= speedTestConnections }) // bytes come before the last one is there
	if again, err := r.Start(context.Background(), false); err != nil || again.State != "running" {
		t.Errorf("a second start: %+v, %v", again, err)
	}
	time.Sleep(50 * time.Millisecond) // one that is too many has shown by now
	if r.vpnDials.Load() != speedTestConnections {
		t.Errorf("%d connections, a second start must not add any", r.vpnDials.Load())
	}
	state := r.Cancel()
	failedWith(t, state, "cancelled")
	if state.Via != nil {
		t.Errorf("a cancelled run gave %+v", state.Via)
	}
	// the run may be telling its last progress just now: then it tells of the cancel too
	eventually(t, "the event of the cancel", func() bool { events := r.seen(); return events[len(events)-1].Error == "cancelled" })
	eventually(t, "every connection to close", func() bool { return host.open.Load() == 0 })
	time.Sleep(20 * time.Millisecond)
	dials, asked := r.vpnDials.Load(), host.downs.Load() // a dial or a request on its way at the cancel has shown by now
	time.Sleep(100 * time.Millisecond)
	if host.downs.Load() != asked || r.vpnDials.Load() != dials || host.ups.Load() != 0 {
		t.Error("requests after the cancel")
	}
	eventually(t, "the goroutines to end", func() bool { return runtime.NumGoroutine() <= before+2 })

	// cancel and at once again
	r = newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.downTime = 600 * time.Millisecond })
	if _, err := r.Start(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	r.moving(t)
	r.Cancel()
	if again := r.run(t, false); again.State != "done" || again.Via == nil {
		t.Fatalf("after cancel: %+v", again)
	}
	eventually(t, "every connection to close after the end", func() bool { return host.open.Load() == 0 })
	eventually(t, "the goroutines to end after the end", func() bool { return runtime.NumGoroutine() <= before+2 })
	// a run that is cancelled leaves the finished result as it was
	if _, err := r.Start(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if state := r.Cancel(); state.Via == nil {
		t.Errorf("the finished result is gone: %+v", state)
	}
}

// A run ends with the connection of the window that asked for it, and only with that one.
func TestSpeedTestOwnerGone(t *testing.T) {
	host := newSpeedHost(t)
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.downTime = time.Hour })
	first, gone := context.WithCancel(context.Background())
	other, otherGone := context.WithCancel(context.Background())
	if _, err := r.Start(first, false); err != nil {
		t.Fatal(err)
	}
	r.moving(t)
	if _, err := r.Start(other, false); err != nil { // it finds the run, and does not own it
		t.Fatal(err)
	}
	otherGone()
	time.Sleep(20 * time.Millisecond)
	if state := r.Get(); state.State != "running" {
		t.Fatalf("after another window left: %+v", state)
	}
	gone()
	failedWith(t, r.wait(t), "cancelled")
	eventually(t, "the connections to close", func() bool { return host.open.Load() == 0 })

	// an owner that leaves after its run has ended takes no later run with it
	r.config.downTime = 100 * time.Millisecond
	late, lateGone := context.WithCancel(context.Background())
	if _, err := r.Start(late, false); err != nil {
		t.Fatal(err)
	}
	r.wait(t)
	r.config.downTime = time.Hour
	if _, err := r.Start(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	lateGone()
	time.Sleep(20 * time.Millisecond)
	if state := r.Get(); state.State != "running" {
		t.Errorf("after the owner of an ended run left: %+v", state)
	}

	// an owner that is gone already
	r.Cancel()
	if _, err := r.Start(first, false); err != nil {
		t.Fatal(err)
	}
	failedWith(t, r.wait(t), "cancelled")
}

// A dial that is on the way when the run is cancelled ends with it, and its connection is not used.
func TestSpeedTestCancelDuringDial(t *testing.T) {
	var waiting, gone atomic.Int32
	r := newSpeedRig(t, newSpeedHost(t), func(_ *speedRig, c *SpeedTestConfig) {
		c.DialVPN = func(ctx context.Context, _ string, _ uint16) (net.Conn, error) {
			waiting.Add(1)
			<-ctx.Done()
			gone.Add(1)
			return nil, ctx.Err()
		}
		c.downTime = 2 * time.Second
	})
	if _, err := r.Start(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the dials", func() bool { return waiting.Load() == speedTestConnections })
	r.Cancel()
	eventually(t, "the dials to end", func() bool { return gone.Load() == speedTestConnections })
}

func TestSpeedTestVPNGoesAway(t *testing.T) {
	changes := map[string]func(*speedRig){
		"disconnected": func(r *speedRig) { r.server.Store("") },
		"other server": func(r *speedRig) { r.server.Store("other") },
		"reconnected":  func(r *speedRig) { r.session.Store("2") },
		"network":      func(r *speedRig) { r.network.Store("elsewhere") },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			host := newSpeedHost(t)
			// nothing is published here: the reasons to stop are looked at on their own
			r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
				c.downTime, c.tick, c.watch = time.Hour, time.Hour, 10*time.Millisecond
			})
			if _, err := r.Start(context.Background(), false); err != nil {
				t.Fatal(err)
			}
			eventually(t, "requests", func() bool { return host.downs.Load() > speedTestConnections })
			change(r)
			state := r.wait(t)
			failedWith(t, state, "vpn_down")
			if state.Via != nil || host.ups.Load() != 0 {
				t.Errorf("via %+v, %d uploads", state.Via, host.ups.Load())
			}
			eventually(t, "the connections to close", func() bool { return host.open.Load() == 0 })
		})
	}
	t.Run("not connected", func(t *testing.T) {
		host := newSpeedHost(t)
		r := newSpeedRig(t, host, nil)
		r.server.Store("")
		failedWith(t, r.run(t, false), "vpn_down")
		if r.vpnDials.Load() != 0 || host.downs.Load() != 0 {
			t.Error("asked the host without a VPN")
		}
	})
	t.Run("no tunnel to dial", func(t *testing.T) {
		r := newSpeedRig(t, newSpeedHost(t), func(_ *speedRig, c *SpeedTestConfig) {
			c.DialVPN = func(context.Context, string, uint16) (net.Conn, error) { return nil, ErrSpeedNoTunnel }
		})
		failedWith(t, r.run(t, false), "vpn_down")
		if r.directDials.Load() != 0 {
			t.Error("fell back to the way beside the VPN")
		}
	})
	t.Run("gone before a new connection", func(t *testing.T) {
		var asked atomic.Int32
		r := newSpeedRig(t, newSpeedHost(t), func(rig *speedRig, c *SpeedTestConfig) {
			c.tick, c.watch = time.Hour, time.Hour
			c.Connected = func() (string, string) {
				if asked.Add(1) > 3 { // the start, the run's own note of the server and its first check see it
					return "", ""
				}
				return "srv", "Berlin"
			}
		})
		failedWith(t, r.run(t, false), "vpn_down")
		if r.vpnDials.Load() != 0 {
			t.Errorf("%d connections made with the VPN gone", r.vpnDials.Load())
		}
	})
}

func TestSpeedTestDirectWithoutTheVPN(t *testing.T) {
	changes := map[string]struct {
		code   string
		change func(*speedRig)
	}{
		"disconnected or paused": {"vpn_down", func(r *speedRig) { r.server.Store("") }},
		"other server":           {"vpn_down", func(r *speedRig) { r.server.Store("other") }},
		"reconnected":            {"vpn_down", func(r *speedRig) { r.session.Store("2") }},
		"network":                {"offline", func(r *speedRig) { r.network.Store("elsewhere") }},
	}
	for name, c := range changes {
		t.Run(name, func(t *testing.T) {
			host := newSpeedHost(t)
			r := newSpeedRig(t, host, nil)
			r.run(t, false)
			r.config.downTime, r.config.tick, r.config.watch = time.Hour, time.Hour, 10*time.Millisecond
			before := host.downs.Load()
			if _, err := r.Start(context.Background(), true); err != nil {
				t.Fatal(err)
			}
			eventually(t, "requests", func() bool { return host.downs.Load() > before+speedTestConnections })
			c.change(r)
			failedWith(t, r.wait(t), c.code)
			eventually(t, "the connections to close", func() bool { return host.open.Load() == 0 })
		})
	}
}

func TestSpeedTestResultsOfAnotherServerOrNetwork(t *testing.T) {
	r := newSpeedRig(t, newSpeedHost(t), nil)
	if r.run(t, false).Via == nil || r.run(t, true).DirectResult == nil {
		t.Fatal("no results")
	}
	for name, set := range map[string]func(string){
		"server":  func(v string) { r.server.Store(v) },
		"network": func(v string) { r.network.Store(v) },
	} {
		old := r.Get()
		set("something else")
		if state := r.Get(); state.Via != nil || state.DirectResult != nil {
			t.Errorf("another %s still gets %+v %+v", name, state.Via, state.DirectResult)
		}
		if _, err := r.Start(context.Background(), true); !errors.Is(err, ErrSpeedNoResult) {
			t.Errorf("another %s, direct: %v", name, err)
		}
		set(map[string]string{"server": "srv", "network": "net"}[name])
		if state := r.Get(); state.Via == nil || *state.Via != *old.Via || state.DirectResult == nil {
			t.Errorf("back on the same %s: %+v", name, state)
		}
	}
	// a failed run leaves them, a new one through the VPN clears the one beside it
	host := r.config.host
	r.config.host = "http://127.0.0.1:1"
	if state := r.run(t, false); state.State != "failed" || state.Via == nil || state.DirectResult == nil {
		t.Errorf("after a failed run: %+v", state)
	}
	r.config.host = host
	if state := r.run(t, false); state.Via == nil || state.DirectResult != nil {
		t.Errorf("after a new run: %+v", state)
	}
}

func TestSpeedTestDirect(t *testing.T) {
	t.Run("needs a result through the VPN", func(t *testing.T) {
		host := newSpeedHost(t)
		r := newSpeedRig(t, host, nil)
		if _, err := r.Start(context.Background(), true); !errors.Is(err, ErrSpeedNoResult) {
			t.Fatalf("err %v", err)
		}
		if r.Get().State != "idle" || r.directDials.Load() != 0 {
			t.Error("it ran all the same")
		}
	})
	t.Run("measures beside", func(t *testing.T) {
		r := newSpeedRig(t, newSpeedHost(t), nil)
		via := r.run(t, false).Via
		dials := r.vpnDials.Load()
		state := r.run(t, true)
		if state.State != "done" || !state.Direct || state.DirectResult == nil || state.DirectResult.Server != "" || state.DirectResult.DownMbps <= 0 || state.Via == nil || *state.Via != *via {
			t.Errorf("state %+v, direct %+v", state, state.DirectResult)
		}
		if r.vpnDials.Load() != dials || r.directDials.Load() == 0 {
			t.Error("measured through the VPN")
		}
	})
	t.Run("a panic ends the run, with no number", func(t *testing.T) {
		r := newSpeedRig(t, newSpeedHost(t), func(_ *speedRig, c *SpeedTestConfig) {
			c.physical = func() (dialContextFunc, error) { panic("test") }
		})
		r.run(t, false)
		failedWith(t, r.run(t, true), "no_answer")
	})
	t.Run("offline", func(t *testing.T) {
		r := newSpeedRig(t, newSpeedHost(t), func(_ *speedRig, c *SpeedTestConfig) {
			c.physical = func() (dialContextFunc, error) { return nil, errors.New("offline") }
		})
		r.run(t, false)
		dials := r.vpnDials.Load()
		failedWith(t, r.run(t, true), "offline")
		if r.vpnDials.Load() != dials {
			t.Error("fell back to the VPN")
		}
	})
}

func TestSpeedTestDirectBlocked(t *testing.T) {
	t.Run("blocked", func(t *testing.T) {
		host := newSpeedHost(t)
		r := newSpeedRig(t, host, nil)
		r.run(t, false)
		asked := host.downs.Load()
		r.blocked.Store(true)
		state := r.run(t, true)
		failedWith(t, state, "blocked")
		if r.directDials.Load() != 0 || host.downs.Load() != asked || state.DirectResult != nil {
			t.Errorf("%d dials past the block", r.directDials.Load())
		}
	})
	t.Run("blocked before a new connection", func(t *testing.T) {
		var asked atomic.Int32
		r := newSpeedRig(t, newSpeedHost(t), func(rig *speedRig, c *SpeedTestConfig) {
			c.Blocked = func() bool { return rig.blocked.Load() && asked.Add(1) > 1 }
		})
		r.run(t, false)
		r.config.tick, r.config.watch = time.Hour, time.Hour
		r.blocked.Store(true)
		failedWith(t, r.run(t, true), "blocked")
		if r.directDials.Load() != 0 {
			t.Errorf("%d connections made past the block", r.directDials.Load())
		}
	})
	t.Run("blocked in the middle", func(t *testing.T) {
		host := newSpeedHost(t)
		r := newSpeedRig(t, host, nil)
		r.run(t, false)
		r.config.downTime = time.Hour
		if _, err := r.Start(context.Background(), true); err != nil {
			t.Fatal(err)
		}
		r.moving(t)
		r.blocked.Store(true)
		state := r.wait(t)
		failedWith(t, state, "blocked")
		if state.DirectResult != nil {
			t.Errorf("a number all the same: %+v", state.DirectResult)
		}
		eventually(t, "the connections to close", func() bool { return host.open.Load() == 0 })
	})
	t.Run("nothing says it is open", func(t *testing.T) {
		r := newSpeedRig(t, newSpeedHost(t), func(_ *speedRig, c *SpeedTestConfig) { c.Blocked = nil })
		r.run(t, false)
		failedWith(t, r.run(t, true), "blocked")
	})
}

func TestSpeedTestLimits(t *testing.T) {
	config := NewSpeedTest(SpeedTestConfig{}, nil).config
	if config.downLimit != 200_000_000 || config.upLimit != 60_000_000 || config.downTime != 8*time.Second || config.upTime != 4*time.Second ||
		config.downChunk != 8<<20 || config.tick != 500*time.Millisecond || config.watch != 100*time.Millisecond || config.host != "https://speed.cloudflare.com" || SpeedTestLimitMB != 260 {
		t.Errorf("defaults %+v", config)
	}
	host := newSpeedHost(t)
	var downBytes, upBytes atomic.Int64
	host.down = func(w http.ResponseWriter, _ *http.Request, n int) {
		written, _ := w.Write(make([]byte, n))
		downBytes.Add(int64(written))
	}
	host.up = func(_ http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		upBytes.Add(n)
	}
	limits := func(_ *speedRig, c *SpeedTestConfig) {
		c.downLimit, c.upLimit, c.downChunk = 1_000_000, 600_000, 300_000
		c.downTime, c.upTime = time.Hour, time.Hour
	}
	state := newSpeedRig(t, host, limits).run(t, false)
	if state.State != "done" || state.Via == nil {
		t.Fatalf("a run that the volume ends: %+v", state)
	}
	host.Close() // it waits for the requests that the end of the run broke off: they count too
	// the end of the volume ends the stage, so its last pieces may not be asked for or sent
	if asked, sent := host.asked.Load(), host.sent.Load(); asked > 1_000_000 || asked < 300_000 || downBytes.Load() > 1_000_000 || sent > 600_000 || sent < 32<<10 || upBytes.Load() > 600_000 {
		t.Errorf("down %d asked %d, up %d sent %d; want at most 1000000 and 600000", downBytes.Load(), host.asked.Load(), upBytes.Load(), host.sent.Load())
	}
	// what was asked counts, whether it came or not
	host = newSpeedHost(t)
	var count atomic.Int32
	host.down = func(w http.ResponseWriter, _ *http.Request, n int) {
		if count.Add(1) == 1 {
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write(make([]byte, n))
	}
	state = newSpeedRig(t, host, limits).run(t, false)
	host.Close()
	if state.State != "done" || host.asked.Load() > 1_000_000 {
		t.Errorf("with a refusal: %s, %d asked", state.State, host.asked.Load())
	}
}

// On a fast line the volume is used up early, and the stage does not wait for the last pieces: one slow end of them
// would be told as a speed that fell.
func TestSpeedTestSlowEndOfTheVolume(t *testing.T) {
	host := newSpeedHost(t)
	var requests atomic.Int32
	host.down = func(w http.ResponseWriter, r *http.Request, n int) {
		if requests.Add(1) == 38 {
			<-r.Context().Done() // this piece never comes
			return
		}
		_, _ = w.Write(make([]byte, n))
	}
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
		c.downTime, c.downChunk, c.downLimit = time.Hour, 100_000, 4_000_000
	})
	if state := r.run(t, false); state.State != "done" || state.Via == nil {
		t.Errorf("state %+v", state)
	}
}

// testMeter is a speedMeter on a clock that the test sets, at counts from the start of the stage.
type testMeter struct {
	*speedMeter
	clock time.Time
}

func newTestMeter() *testMeter {
	m := &testMeter{clock: time.Unix(1000, 0)}
	m.speedMeter = &speedMeter{now: func() time.Time { return m.clock }, left: 1 << 40, empty: make(chan struct{})}
	return m
}

func (m *testMeter) at(at time.Duration) { m.clock = time.Unix(1000, 0).Add(at) }

// come lets bytes arrive at mbit from one time to another, evenly over the connections that are left.
func (m *testMeter) come(from, to time.Duration, mbit float64) *testMeter {
	each := make([]float64, speedTestConnections)
	for i := m.lost; i < speedTestConnections; i++ {
		each[i] = mbit / float64(speedTestConnections-m.lost)
	}
	return m.comeOn(from, to, each...)
}

// comeOn is come with a speed of each connection.
func (m *testMeter) comeOn(from, to time.Duration, mbit ...float64) *testMeter {
	for at := from; at < to; at += 100 * time.Millisecond {
		m.at(at)
		sum, sent := 0.0, 0
		for i, v := range mbit {
			sum += v
			n := int(math.Round(sum*1e6/8/10)) - sent // so that the parts add up to the whole
			sent += n
			if n > 0 {
				m.add(i, n)
			}
		}
	}
	return m
}

// lose drops the next n connections, the first ones first.
func (m *testMeter) lose(at time.Duration, n int) *testMeter {
	m.at(at)
	for range n {
		m.drop(m.lost, true, errSpeedRefused)
	}
	return m
}

// cutOff breaks one connection off.
func (m *testMeter) cutOff(at time.Duration) *testMeter {
	m.at(at)
	m.drop(m.lost, true, io.ErrUnexpectedEOF)
	return m
}

func TestSpeedDownResult(t *testing.T) {
	const s = time.Second
	ms := time.Millisecond
	type numbers struct {
		verdict           string
		down, first, last float64
	}
	steady := func(verdict string, mbit float64) numbers { return numbers{verdict, mbit, mbit, mbit} }
	cases := map[string]struct {
		meter   *testMeter
		elapsed time.Duration
		early   bool
		want    numbers
	}{
		"steady":                    {newTestMeter().come(0, 8*s, 100), 8 * s, false, steady("ok", 100)},
		"cut":                       {newTestMeter().come(0, 2*s, 100).come(2*s, 8*s, 10), 8 * s, false, numbers{"throttled", 28, 100, 10}},
		"four seconds":              {newTestMeter().come(0, 4*s, 100), 4 * s, false, steady("ok", 100)},
		"under four seconds":        {newTestMeter().come(0, 4*s, 100), 4*s - ms, false, numbers{"short", 100, 100, 100.1}},
		"the volume on a fast line": {newTestMeter().come(0, 1500*ms, 800), 1500 * ms, false, steady("short", 800)},
		"too little":                {newTestMeter().come(0, 100*ms, 4), 8 * s, false, numbers{verdict: "failed"}},
		// so little with a connection gone is no measurement
		"very slow and one refused": {newTestMeter().come(0, 8*s, 0.05).lose(4*s, 1), 8 * s, false, numbers{verdict: "failed"}},
		"very slow and one cut off": {newTestMeter().come(0, 8*s, 0.05).cutOff(4 * s), 8 * s, false, numbers{verdict: "failed"}},
		// under 64 KiB in all, and still a speed: a phone out of its paid volume
		"a very slow line": {newTestMeter().come(0, 8*s, 0.05), 8 * s, false, numbers{"short", 0.1, 0.1, 0.1}},

		// a connection that carried most of it: its share is what it carried, not a quarter
		"the one that carried 80 % is lost": {newTestMeter().comeOn(0, 3*s, 80, 8, 8, 4).lose(3*s, 1).comeOn(3*s, 8*s, 0, 8, 8, 4), 8 * s, false, steady("short", 100)},
		"and a real fall with it":           {newTestMeter().comeOn(0, 3*s, 80, 8, 8, 4).lose(3*s, 1).comeOn(3*s, 8*s, 0, 2, 1, 1), 8 * s, false, numbers{"throttled", 36, 100, 4}},

		// a connection that dropped out
		"one lost and a real fall":              {newTestMeter().come(0, 2500*ms, 100).lose(2500*ms, 1).come(2500*ms, 8*s, 10), 8 * s, false, numbers{"throttled", 34, 100, 10}},
		"the loss explains the fall, after 5 s": {newTestMeter().come(0, 5*s, 100).lose(5*s, 3).come(5*s, 8*s, 30), 8 * s, false, steady("ok", 100)},
		"the loss explains the fall, after 3 s": {newTestMeter().come(0, 3*s, 100).lose(3*s, 3).come(3*s, 8*s, 30), 8 * s, false, steady("short", 100)},
		"two of four refused at a ceiling each": {newTestMeter().come(0, 3*s, 100).lose(3*s, 2).come(3*s, 8*s, 50), 8 * s, false, steady("short", 100)},
		"a real fall before the loss":           {newTestMeter().come(0, 2*s, 100).come(2*s, 6*s, 10).lose(6*s, 1).come(6*s, 8*s, 10), 8 * s, false, numbers{"throttled", 28, 100, 10}},
		"lost too soon to tell without it":      {newTestMeter().come(0, 1500*ms, 100).lose(1500*ms, 3).come(1500*ms, 8*s, 20), 8 * s, false, numbers{"short", 30.7, 80, 20}},

		// every connection refused: the stage is over before its time
		"all refused after the first kilobytes": {newTestMeter().come(0, 300*ms, 100).lose(300*ms, 4), 300 * ms, true, numbers{verdict: "failed"}},
		"all refused just under 2 s":            {newTestMeter().come(0, 2*s, 100).lose(1900*ms, 4), 2*s - ms, true, numbers{verdict: "failed"}},
		"all refused after 2 s":                 {newTestMeter().come(0, 2*s, 100).lose(2*s, 4), 2 * s, true, steady("short", 100)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			c.meter.early = c.early
			verdict, down, first, last := c.meter.downResult(c.elapsed)
			got := numbers{verdict, round1(down), round1(first), round1(last)}
			if verdict == "failed" { // it gives no number, whatever was counted
				got = numbers{verdict: verdict}
			}
			if got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
	// the last connections to leave after the volume is used up are not lost ones
	m := newTestMeter().come(0, s, 100)
	m.left = 0
	m.take(1)
	if m.lose(s, 4); m.lost != 0 || m.broke {
		t.Errorf("lost %d, broke %t", m.lost, m.broke)
	}
}

// uploadOn plays the upload stage on a clock of its own: a line that the connections share, rate Mbit/s at each moment,
// and a host that answers wait after a piece has arrived.
func uploadOn(rate func(time.Duration) float64, wait time.Duration) float64 {
	m := newTestMeter()
	m.left = SpeedTestUpLimit
	var c [speedTestConnections]struct {
		size            int
		toSend          float64
		started, answer time.Duration
	}
	var at time.Duration
	begin := func(i, piece int) bool {
		n := m.take(piece)
		if n > 0 {
			m.fly(i, n)
		}
		c[i].size, c[i].toSend, c[i].started = n, float64(n), at
		return n > 0
	}
	stop := func() float64 {
		m.at(at)
		m.stopped = m.clock
		return m.upMbps()
	}
	begin(0, speedTestUpFirst)
	for ; at < speedTestUpTime; at += time.Millisecond {
		sending := 0
		for i := range c {
			if c[i].toSend > 0 {
				sending++
			}
		}
		for i := range c { // what is on the way arrives
			if c[i].toSend > 0 {
				if c[i].toSend -= rate(at) * 1e6 / 8 / 1000 / float64(sending); c[i].toSend <= 0 {
					c[i].answer = at + wait
				}
			}
		}
		for i := range c { // and what is answered for is followed by the next
			if c[i].size == 0 || c[i].toSend > 0 || at < c[i].answer {
				continue
			}
			m.at(at)
			if !begin(i, nextUpPiece(c[i].size, m.confirm(i, c[i].size, time.Unix(1000, 0).Add(c[i].started)))) {
				return stop()
			}
			for j := 1; j < len(c); j++ { // the first answer lets the others in
				if c[j].size == 0 && !begin(j, speedTestUpFirst) {
					return stop()
				}
			}
		}
	}
	return stop()
}

func flatLine(mbit float64) func(time.Duration) float64 {
	return func(time.Duration) float64 { return mbit }
}

func TestSpeedUpload(t *testing.T) {
	// uploadOn has the four answered at the same moment, so the line stands idle for every wait: the worst there is
	for _, mbit := range []float64{1, 2, 10, 50, 100} {
		for wait, least := range map[time.Duration]float64{20 * time.Millisecond: 0.85, 100 * time.Millisecond: 0.85, 200 * time.Millisecond: 0.75} {
			if got := uploadOn(flatLine(mbit), wait); got < least*mbit || got > 1.05*mbit {
				t.Errorf("%v Mbit/s answered after %v: %.1f", mbit, wait, got)
			}
		}
	}
	// pieces of one size, 256 KiB, stop at 42 Mbit/s here
	if got := uploadOn(flatLine(300), 200*time.Millisecond); got < 150 {
		t.Errorf("a fast line far away: %.1f", got)
	}
	for _, wait := range []time.Duration{20 * time.Millisecond, 200 * time.Millisecond} {
		if got := uploadOn(flatLine(0.3), wait); got < 0.2 || got > 0.3 {
			t.Errorf("a slow line answered after %v: %.2f", wait, got)
		}
	}
	if got := newTestMeter().upMbps(); got != 0 {
		t.Errorf("nothing confirmed: %v", got)
	}
	// what was on the way is not counted as such once it is answered for, or its connection is lost
	for name, forget := range map[string]func(*testMeter){
		"answered": func(m *testMeter) { m.fly(0, 10_000_000); m.confirm(0, 500_000, time.Unix(1000, 0)) },
		"lost": func(m *testMeter) {
			m.fly(0, 10_000_000)
			m.lose(time.Second, 1)
			m.confirm(1, 500_000, time.Unix(1000, 0))
		},
	} {
		m := newTestMeter()
		m.at(time.Second)
		forget(m)
		m.stopped = time.Unix(1004, 0)
		if got := m.upMbps(); got != 1 { // 500 kB in the 4 s of the stage
			t.Errorf("%s: %v, want 1", name, got)
		}
	}
	// with a connection lost, all that was confirmed over the time it took
	m := newTestMeter()
	m.at(time.Second)
	m.confirm(0, 1_000_000, time.Unix(1000, 0))
	m.lose(time.Second, 1)
	m.at(2 * time.Second)
	m.confirm(1, 1_000_000, time.Unix(1000, 0).Add(1500*time.Millisecond))
	m.stopped = m.clock
	if got := m.upMbps(); got != 8 {
		t.Errorf("after a loss: %v, want 8", got)
	}
}

func TestSpeedUploadFailed(t *testing.T) {
	for _, c := range []struct {
		name          string
		early, refuse bool
		total         int
		took          time.Duration
		want          bool
	}{
		{"nothing for want of time", false, false, 0, 4 * time.Second, false},
		{"all refused before 2 s", true, true, 1 << 20, 2*time.Second - time.Millisecond, true},
		{"all refused after 2 s", true, true, 1 << 20, 2 * time.Second, false},
		{"refused with almost nothing confirmed", false, true, 64<<10 - 1, 4 * time.Second, true},
		{"refused with some confirmed", false, true, 64 << 10, 4 * time.Second, false},
	} {
		m := &speedMeter{early: c.early, refused: c.refuse, total: c.total}
		if got := m.upFailed(c.took); got != c.want {
			t.Errorf("%s: failed %t", c.name, got)
		}
	}
}

// The stage notes the piece each connection has on the way when it stops, and when that was: upMbps is bounded by them.
func TestSpeedUploadNotesWhatIsOnTheWay(t *testing.T) {
	host := newSpeedHost(t)
	var count atomic.Int32
	host.up = func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if count.Add(1) > 1 {
			<-r.Context().Done()
		}
	}
	speed := NewSpeedTest(SpeedTestConfig{host: host.URL, upTime: 500 * time.Millisecond}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	before := time.Now()
	meter, _, why := speed.stage(&speedRun{ctx: ctx, cancel: cancel}, &http.Client{Transport: transport}, "up", func() string { return "" })
	if why != "" || meter.flying != [speedTestConnections]int{64 << 10, 32 << 10, 32 << 10, 32 << 10} || meter.stopped.Before(before) {
		t.Errorf("%q: on the way %v, stopped %v", why, meter.flying, meter.stopped)
	}
}

// The download is counted by connection: downResult takes a lost one's share from that.
func TestSpeedDownloadCountsEachConnection(t *testing.T) {
	speed := NewSpeedTest(SpeedTestConfig{host: newSpeedHost(t).URL, downTime: 500 * time.Millisecond, downChunk: 256 << 10}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	meter, _, why := speed.stage(&speedRun{ctx: ctx, cancel: cancel}, &http.Client{Transport: transport}, "down", func() string { return "" })
	sum := 0
	for _, n := range meter.per {
		sum += n
	}
	if why != "" || slices.Min(meter.per[:]) == 0 || sum != meter.total {
		t.Errorf("%q: %v of %d", why, meter.per, meter.total)
	}
}

// The start of a piece keeps the monotonic reading of the clock, by which its end is counted.
func TestSpeedZerosStart(t *testing.T) {
	z := &zeros{left: 1}
	_, _ = z.Read(make([]byte, 1))
	if start := z.start.Load(); start == nil || !strings.Contains(start.String(), " m=") {
		t.Errorf("start %v", start)
	}
}

// A line that falls, or all but stalls, in the middle of the upload: the pieces then on the way are never answered for,
// and what came before them alone would be told as the speed.
func TestSpeedUploadFalls(t *testing.T) {
	for _, after := range []float64{5, 0.1} {
		for _, fall := range []time.Duration{time.Second, 1500 * time.Millisecond, 2500 * time.Millisecond} {
			// what the line carried over the whole stage
			truth := (100*fall.Seconds() + after*(speedTestUpTime-fall).Seconds()) / speedTestUpTime.Seconds()
			for _, wait := range []time.Duration{20 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond} {
				got := uploadOn(func(at time.Duration) float64 {
					if at < fall {
						return 100
					}
					return after
				}, wait)
				t.Logf("100 to %v Mbit/s at %v, answered after %v: %.1f of %.1f", after, fall, wait, got, truth)
				if got > 1.6*truth || got > 80 {
					t.Errorf("100 to %v Mbit/s at %v, answered after %v: %.1f, the line carried %.1f", after, fall, wait, got, truth)
				}
			}
		}
	}
}

func TestSpeedNextUpPiece(t *testing.T) {
	for _, c := range []struct {
		size int
		took time.Duration
		want int
	}{{32 << 10, 100 * time.Millisecond, 64 << 10}, {32 << 10, 500 * time.Millisecond, 32 << 10}, {6 << 20, time.Millisecond, 8 << 20}, {8 << 20, time.Millisecond, 8 << 20}} {
		if got := nextUpPiece(c.size, c.took); got != c.want {
			t.Errorf("after %d in %v: %d, want %d", c.size, c.took, got, c.want)
		}
	}
}

func TestSpeedNumbersOfAShortRun(t *testing.T) {
	// 6 MB in 0.6 s, the last few bytes of it after the first 500 ms: the mean is 80 Mbit/s, not what those few say
	if _, down, _, _ := speedNumbers([]int{6_000_000 - 1000, 1000}, 600*time.Millisecond); down != 80 {
		t.Errorf("down %v, want 80", down)
	}
	if _, down, _, _ := speedNumbers([]int{0, 1_000_000, 1_000_000}, 1500*time.Millisecond); down != 16 {
		t.Errorf("down %v, want 16 without the ramp-up", down)
	}
}
