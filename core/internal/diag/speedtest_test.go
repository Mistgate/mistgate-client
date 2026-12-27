package diag

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strconv"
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
		Connected:  func() string { return r.server.Load().(string) },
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
		upTime:    150 * time.Millisecond,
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
	state, err := r.Start(direct)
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
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.downTime, c.warp = 500*time.Millisecond, 10 })
	if state := r.Get(); state.State != "idle" || host.downs.Load() != 0 {
		t.Fatalf("a run started by itself: %+v", state)
	}
	state := r.run(t, false)
	via := state.Via
	if state.State != "done" || state.Error != "" || state.NowMbps != 0 || state.Stage != "" || state.LimitMB != 260 || via == nil || state.DirectResult != nil {
		t.Fatalf("state %+v", state)
	}
	if via.Verdict != "ok" || via.DownMbps <= 0 || via.UpMbps <= 0 || via.FirstMbps <= 0 || via.LastMbps <= 0 || via.Server != "srv" {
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

// slowFrom answers quickly until `after` from the first request, then slowly.
func slowFrom(after time.Duration) func(http.ResponseWriter, *http.Request, int) {
	var once sync.Once
	var start time.Time
	return func(w http.ResponseWriter, r *http.Request, n int) {
		once.Do(func() { start = time.Now() })
		w.Header().Set("Content-Length", strconv.Itoa(n))
		buffer := make([]byte, 32<<10)
		for n > 0 && r.Context().Err() == nil {
			piece, pause := 32<<10, time.Millisecond
			if time.Since(start) > after {
				piece, pause = 2<<10, 20*time.Millisecond
			}
			if _, err := w.Write(buffer[:min(n, piece)]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			n -= piece
			time.Sleep(pause)
		}
	}
}

func TestSpeedTestThrottled(t *testing.T) {
	host := newSpeedHost(t)
	host.down = slowFrom(150 * time.Millisecond)
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
		c.downTime, c.warp, c.downChunk = 600*time.Millisecond, 10, 40<<20
	})
	state := r.run(t, false)
	if state.Via == nil || state.Via.Verdict != "throttled" || state.Via.LastMbps >= 0.4*state.Via.FirstMbps {
		t.Errorf("state %+v, via %+v", state, state.Via)
	}
}

// A host that begins to refuse must not be told as a speed that was cut.
func TestSpeedTestRefusalIsNotThrottling(t *testing.T) {
	for _, status := range []int{429, 403} {
		for _, kept := range []int{0, 1} { // how many connections go on being served
			t.Run(strconv.Itoa(status)+" keeps "+strconv.Itoa(kept), func(t *testing.T) {
				host := newSpeedHost(t)
				var once sync.Once
				var start time.Time
				var late atomic.Int32
				host.down = func(w http.ResponseWriter, r *http.Request, n int) {
					once.Do(func() { start = time.Now() })
					// one refusal ends one connection's work, so this many of the four are left
					if time.Since(start) > 150*time.Millisecond && int(late.Add(1)) <= speedTestConnections-kept {
						w.WriteHeader(status)
						return
					}
					trickle(w, r, n, 8<<10, 2*time.Millisecond)
				}
				r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
					c.downTime, c.warp, c.downChunk = 800*time.Millisecond, 10, 64<<10
				})
				state := r.run(t, false)
				via := state.Via
				if state.State != "done" || via == nil || via.Verdict != "ok" {
					t.Fatalf("state %+v, via %+v", state, via)
				}
				// the numbers are of the time when all four were served, not of what was left of them
				if via.LastMbps < 0.5*via.FirstMbps || via.DownMbps < 0.5*via.FirstMbps {
					t.Errorf("the refusal shows as lost speed: %+v", via)
				}
				// with all refused, the run ends there; none of them is asked again
				if kept == 0 && late.Load() != speedTestConnections {
					t.Errorf("%d requests after the host began to refuse, want one for each connection", late.Load())
				}
			})
		}
	}
}

func TestSpeedTestRefusedFromTheStart(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, r *http.Request, n int){
		"429":      func(w http.ResponseWriter, _ *http.Request, _ int) { w.WriteHeader(429) },
		"403":      func(w http.ResponseWriter, _ *http.Request, _ int) { w.WriteHeader(403) },
		"redirect": func(w http.ResponseWriter, r *http.Request, _ int) { http.Redirect(w, r, "/__down?bytes=100", 302) },
		"a page":   func(w http.ResponseWriter, _ *http.Request, _ int) { _, _ = w.Write([]byte("<html>sign in</html>")) },
		// 40 KB in all are too little to tell a speed from
		"too little": func(w http.ResponseWriter, _ *http.Request, _ int) { _, _ = w.Write(make([]byte, 10_000)) },
	}
	for name, down := range cases {
		t.Run(name, func(t *testing.T) {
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
	t.Run("upload refused", func(t *testing.T) {
		host := newSpeedHost(t)
		host.up = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) }
		r := newSpeedRig(t, host, nil)
		state := r.run(t, false)
		failedWith(t, state, "no_answer")
		if state.Via != nil || host.ups.Load() > speedTestConnections {
			t.Errorf("via %+v after %d uploads", state.Via, host.ups.Load())
		}
	})
}

// Every connection breaking in the middle is not a measurement, however much had come.
func TestSpeedTestBrokenInTheMiddle(t *testing.T) {
	host := newSpeedHost(t)
	var once sync.Once
	var start time.Time
	host.down = func(w http.ResponseWriter, r *http.Request, n int) {
		once.Do(func() { start = time.Now() })
		w.Header().Set("Content-Length", strconv.Itoa(n))
		buffer := make([]byte, 8<<10)
		for n > 0 && r.Context().Err() == nil {
			if time.Since(start) > 150*time.Millisecond {
				panic(http.ErrAbortHandler) // cuts the connection
			}
			_, _ = w.Write(buffer[:min(n, len(buffer))])
			w.(http.Flusher).Flush()
			n -= len(buffer)
			time.Sleep(2 * time.Millisecond)
		}
	}
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.downChunk = 64 << 20 })
	state := r.run(t, false)
	failedWith(t, state, "no_answer")
	if state.Via != nil || host.ups.Load() != 0 {
		t.Errorf("via %+v, %d uploads", state.Via, host.ups.Load())
	}
}

// On a line that cannot carry four pieces in the time, the first one alone is still confirmed.
func TestSpeedTestSlowUpload(t *testing.T) {
	host := newSpeedHost(t)
	var active atomic.Int32
	host.up = func(_ http.ResponseWriter, r *http.Request) {
		active.Add(1)
		defer active.Add(-1)
		_, _ = io.Copy(io.Discard, r.Body)
		time.Sleep(30 * time.Millisecond)
		// sharing the line, each takes much longer
		select {
		case <-time.After(time.Duration(active.Load()-1) * 200 * time.Millisecond):
		case <-r.Context().Done():
		}
	}
	state := newSpeedRig(t, host, nil).run(t, false)
	if state.State != "done" || state.Via == nil || state.Via.UpMbps <= 0 {
		t.Errorf("state %+v, via %+v", state, state.Via)
	}
}

func TestSpeedTestCancel(t *testing.T) {
	host := newSpeedHost(t)
	before := runtime.NumGoroutine()
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.downTime = 2 * time.Second })
	if _, err := r.Start(false); err != nil {
		t.Fatal(err)
	}
	r.moving(t)
	if again, err := r.Start(false); err != nil || again.State != "running" {
		t.Errorf("a second start: %+v, %v", again, err)
	}
	if r.vpnDials.Load() != speedTestConnections {
		t.Errorf("%d connections, a second start must not add any", r.vpnDials.Load())
	}
	state := r.Cancel()
	failedWith(t, state, "cancelled")
	if state.Via != nil {
		t.Errorf("a cancelled run gave %+v", state.Via)
	}
	if events := r.seen(); events[len(events)-1].Error != "cancelled" {
		t.Errorf("the last event is %+v", events[len(events)-1])
	}
	eventually(t, "every connection to close", func() bool { return host.open.Load() == 0 })
	time.Sleep(20 * time.Millisecond)
	dials, asked := r.vpnDials.Load(), host.downs.Load() // a dial or a request on its way at the cancel has shown by now
	time.Sleep(100 * time.Millisecond)
	if host.downs.Load() != asked || r.vpnDials.Load() != dials || host.ups.Load() != 0 {
		t.Error("requests after the cancel")
	}
	eventually(t, "the goroutines to end", func() bool { return runtime.NumGoroutine() <= before+2 })

	// cancel and at once again
	r.config.downTime = 300 * time.Millisecond
	if _, err := r.Start(false); err != nil {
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
	if _, err := r.Start(false); err != nil {
		t.Fatal(err)
	}
	if state := r.Cancel(); state.Via == nil {
		t.Errorf("the finished result is gone: %+v", state)
	}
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
	if _, err := r.Start(false); err != nil {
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
			r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) { c.downTime = 2 * time.Second })
			if _, err := r.Start(false); err != nil {
				t.Fatal(err)
			}
			r.moving(t)
			change(r)
			changed := time.Now()
			state := r.wait(t)
			if took := time.Since(changed); took > time.Second {
				t.Errorf("it went on for %v without the VPN", took)
			}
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
			c.tick = time.Hour
			c.Connected = func() string {
				if asked.Add(1) > 3 { // the start, the run's own note of the server and its first check see it
					return ""
				}
				return "srv"
			}
		})
		failedWith(t, r.run(t, false), "vpn_down")
		if r.vpnDials.Load() != 0 {
			t.Errorf("%d connections made with the VPN gone", r.vpnDials.Load())
		}
	})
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
		if _, err := r.Start(true); !errors.Is(err, ErrSpeedNoResult) {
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
		if _, err := r.Start(true); !errors.Is(err, ErrSpeedNoResult) {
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
		r.config.tick = time.Hour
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
		r.config.downTime = 2 * time.Second
		if _, err := r.Start(true); err != nil {
			t.Fatal(err)
		}
		r.moving(t)
		r.blocked.Store(true)
		changed := time.Now()
		state := r.wait(t)
		if took := time.Since(changed); took > time.Second {
			t.Errorf("it went on for %v past the block", took)
		}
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
		config.downChunk != 8<<20 || config.tick != 500*time.Millisecond || config.warp != 1 || config.host != "https://speed.cloudflare.com" || SpeedTestLimitMB != 260 {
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
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
		c.downLimit, c.upLimit, c.downChunk = 1_000_000, 600_000, 300_000
		c.downTime, c.upTime = 2*time.Second, 2*time.Second
	})
	start := time.Now()
	state := r.run(t, false)
	if state.State != "done" || state.Via == nil || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("a run that the volume ends: %+v after %v", state, time.Since(start))
	}
	// the end of the volume ends the stage, so its last pieces may not be asked for or sent
	if asked, sent := host.asked.Load(), host.sent.Load(); asked > 1_000_000 || asked < 300_000 || downBytes.Load() > 1_000_000 || sent > 600_000 || sent < 256<<10 || upBytes.Load() > 600_000 {
		t.Errorf("down %d asked %d, up %d sent %d; want at most 1000000 and 600000", downBytes.Load(), host.asked.Load(), upBytes.Load(), host.sent.Load())
	}
	// what was asked counts, whether it came or not
	host.asked.Store(0)
	var count atomic.Int32
	host.down = func(w http.ResponseWriter, _ *http.Request, n int) {
		if count.Add(1) == 1 {
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write(make([]byte, n))
	}
	if state := r.run(t, false); state.State != "done" || host.asked.Load() > 1_000_000 {
		t.Errorf("with a refusal: %s, %d asked", state.State, host.asked.Load())
	}
}

// On a fast line the volume is used up early, and one slow end of the last pieces must not be told as a speed that fell.
func TestSpeedTestSlowEndOfTheVolume(t *testing.T) {
	host := newSpeedHost(t)
	host.down = func(w http.ResponseWriter, r *http.Request, n int) {
		if host.downs.Load() == 38 {
			trickle(w, r, n, 1<<10, 10*time.Millisecond) // a second for this piece
			return
		}
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write(make([]byte, n))
	}
	r := newSpeedRig(t, host, func(_ *speedRig, c *SpeedTestConfig) {
		c.downTime, c.warp, c.downChunk, c.downLimit = 2*time.Second, 10, 100_000, 4_000_000
	})
	start := time.Now()
	state := r.run(t, false)
	if via := state.Via; via == nil || via.Verdict != "ok" || via.DownMbps < 0.5*via.FirstMbps || via.LastMbps < 0.5*via.FirstMbps {
		t.Errorf("state %+v, via %+v", state, via)
	}
	if took := time.Since(start); took > 900*time.Millisecond {
		t.Errorf("%v: it waits for the slow end", took)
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
