package mirrors

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testTLS() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
func TestWalkRequest(t *testing.T) {
	key, priv := testKeys(t)
	var raws [][]byte
	calls := 0
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/client/sealed" || r.Method != "POST" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		for _, h := range []string{"Authorization", "X-Mistgate-Caps", "If-None-Match", "Cookie"} {
			if r.Header.Get(h) != "" {
				t.Errorf("outside %s", h)
			}
		}
		if r.Header.Get("User-Agent") != "Mistgate" || r.Header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("headers %v", r.Header)
		}
		raw, p, _ := panelOpen(t, r, priv)
		raws = append(raws, raw)
		if len(raw) > 16<<10 || len(p)%1024 != 0 {
			t.Errorf("lengths %d %d", len(raw), len(p))
		}
		var in struct {
			Time    int64
			Key     string
			Headers map[string]string
		}
		if e := json.Unmarshal(p, &in); e != nil {
			t.Error(e)
		}
		if in.Time != 1800000000 || in.Key != "device-secret" || in.Headers["If-None-Match"] != "\"tag\"" || in.Headers["X-Mistgate-Caps"] != "mirrors=2" || in.Headers["User-Agent"] != "device-agent" {
			t.Errorf("inside %+v", in)
		}
		w.WriteHeader(502)
	}))
	defer s.Close()
	q := requestFor(key, s.URL+"/client/", s.URL+"/client")
	new(Route).Ask(context.Background(), q)
	if calls != 2 || len(raws) != 2 || bytes.Equal(raws[0], raws[1]) {
		t.Errorf("calls=%d", calls)
	}
	calls = 0
	q.Header.Set("Huge", strings.Repeat("x", 16<<10))
	new(Route).Ask(context.Background(), q)
	if calls != 0 {
		t.Errorf("oversize sent %d", calls)
	}
}
func TestWalkUnopened(t *testing.T) {
	for _, status := range []int{200, 302, 401, 404, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			key, priv := testKeys(t)
			calls := 0
			second := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				_, _, k := panelOpen(t, r, priv)
				w.Write(panelAnswer(t, k, 200, nil, []byte(`{"v":1}`)))
			}))
			defer second.Close()
			first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", second.URL)
				w.WriteHeader(status)
				io.WriteString(w, "not sealed")
			}))
			defer first.Close()
			_, v, ok := new(Route).Ask(context.Background(), requestFor(key, first.URL, second.URL))
			if !ok || !v.Accept || calls != 1 {
				t.Errorf("ok=%v verdict=%+v calls=%d", ok, v, calls)
			}
		})
	}
}
func TestWalkRotation(t *testing.T) {
	key, priv := testKeys(t)
	var visits []int
	success := -1
	var servers []*httptest.Server
	var bases []string
	for i := 0; i < 5; i++ {
		i := i
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			visits = append(visits, i)
			if i == success {
				_, _, k := panelOpen(t, r, priv)
				w.Write(panelAnswer(t, k, 200, nil, []byte(`{"v":1}`)))
				return
			}
			w.WriteHeader(502)
		}))
		servers = append(servers, s)
		bases = append(bases, s.URL)
	}
	defer func() {
		for _, s := range servers {
			s.Close()
		}
	}()
	r := new(Route)
	q := requestFor(key, bases...)
	r.Ask(context.Background(), q)
	r.Ask(context.Background(), q)
	if !reflect.DeepEqual(visits, []int{0, 1, 2, 3, 4, 0}) {
		t.Errorf("rotation %v", visits)
	}
	visits = nil
	q.All = true
	r.Ask(context.Background(), q)
	if len(visits) != 5 {
		t.Errorf("all: %v", visits)
	}
	visits = nil
	success = 2
	r.Ask(context.Background(), q)
	visits = nil
	r.Ask(context.Background(), q)
	if !reflect.DeepEqual(visits, []int{2}) {
		t.Errorf("last success: %v", visits)
	}
	visits = nil
	q.List.Bases = append([]string{bases[0] + "/new"}, bases[1:]...)
	r.Ask(context.Background(), q)
	if len(visits) == 0 || visits[0] != 0 {
		t.Errorf("changed list: %v", visits)
	}
}
func TestWalkClock(t *testing.T) {
	key, priv := testKeys(t)
	var stamps []int64
	calls := 0
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, p, k := panelOpen(t, r, priv)
		var in struct{ Time int64 }
		json.Unmarshal(p, &in)
		stamps = append(stamps, in.Time)
		calls++
		if calls == 2 {
			time.Sleep(1100 * time.Millisecond) // the time that passes is added to the panel's
		}
		w.Write(panelAnswer(t, k, 409, nil, []byte(`{"error":"clock","now":1900000000}`)))
	}))
	defer s.Close()
	next := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, p, k := panelOpen(t, r, priv)
		var in struct{ Time int64 }
		json.Unmarshal(p, &in)
		stamps = append(stamps, in.Time)
		w.Write(panelAnswer(t, k, 200, nil, []byte(`{"v":1}`)))
	}))
	defer next.Close()
	_, v, ok := new(Route).Ask(context.Background(), requestFor(key, s.URL, next.URL))
	if !ok || !v.Accept || calls != 2 || len(stamps) != 3 || stamps[0] != 1800000000 || stamps[1] < 1900000000 || stamps[1] > 1900000005 || stamps[2] <= stamps[1] || stamps[2] > 1900000010 {
		t.Errorf("calls=%d stamps=%v verdict=%+v", calls, stamps, v)
	}
	for _, body := range []string{`{"error":"clock"}`, `{"error":"clock","now":0}`, `{"error":"clock","now":"123"}`} {
		t.Run(body, func(t *testing.T) {
			n := 0
			a := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n++
				_, _, k := panelOpen(t, r, priv)
				w.Write(panelAnswer(t, k, 409, nil, []byte(body)))
			}))
			defer a.Close()
			_, _, ok := new(Route).Ask(context.Background(), requestFor(key, a.URL, next.URL))
			if !ok || n != 1 {
				t.Errorf("ok=%v calls=%d", ok, n)
			}
		})
	}
}
func TestWalkRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		status          int
		opened, blocked bool
	}{{429, true, true}, {503, true, true}, {500, true, false}, {503, false, false}} {
		t.Run(fmt.Sprintf("%d_%v", tc.status, tc.opened), func(t *testing.T) {
			key, priv := testKeys(t)
			n := 0
			s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n++
				if tc.opened {
					_, _, k := panelOpen(t, r, priv)
					w.Write(panelAnswer(t, k, tc.status, map[string]string{"Retry-After": "30"}, []byte(`{"error":"retry"}`)))
				} else {
					w.Header().Set("Retry-After", "30")
					w.WriteHeader(tc.status)
				}
			}))
			defer s.Close()
			q := requestFor(key, s.URL)
			q.All = true
			route := new(Route)
			route.Ask(context.Background(), q)
			route.Ask(context.Background(), q)
			want := 2
			if tc.blocked {
				want = 1
			}
			if n != want {
				t.Errorf("calls %d want %d", n, want)
			}
		})
	}
}
func TestWalkTimingAndCancellation(t *testing.T) {
	key, priv := testKeys(t)
	started := make(chan struct{}, 4)
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer s.Close()
	for _, newList := range []bool{false, true} {
		t.Run(fmt.Sprint(newList), func(t *testing.T) {
			route := &Route{bases: []string{"https://old"}, blocked: true}
			q := requestFor(key, s.URL)
			if !newList {
				route.bases = []string{s.URL}
			}
			before := *route
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan bool, 1)
			go func() { _, _, ok := route.Ask(ctx, q); done <- ok }()
			<-started
			cancel()
			if <-done || !reflect.DeepEqual(*route, before) {
				t.Errorf("cancel route=%+v want %+v", route, before)
			}
		})
	}
	route := new(Route)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	route.Ask(ctx, requestFor(key, s.URL, "https://other"))
	if route.next != 1 {
		t.Errorf("deadline next %d", route.next)
	}
	route = new(Route)
	route.oneWait = 50 * time.Millisecond
	route.Ask(context.Background(), requestFor(key, s.URL))
	good := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _, k := panelOpen(t, r, priv)
		w.Write(panelAnswer(t, k, 200, nil, []byte(`{"v":1}`)))
	}))
	defer good.Close()
	route = new(Route)
	if route.BaseWait() != 15*time.Second {
		t.Error("initial base wait")
	}
	route.Ask(context.Background(), requestFor(key, good.URL))
	if route.BaseWait() != 5*time.Second {
		t.Error("blocked base wait")
	}
	route.BaseAnswered()
	if route.BaseWait() != 15*time.Second {
		t.Error("restored base wait")
	}
	n := 0
	early := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n++ }))
	defer early.Close()
	q := requestFor(key, early.URL)
	q.Now = func() time.Time { return time.Date(2025, 12, 31, 23, 59, 59, 0, time.UTC) }
	new(Route).Ask(context.Background(), q)
	if n != 0 {
		t.Error("early clock asked mirror")
	}
}

func TestWalkBoundaries(t *testing.T) {
	key, priv := testKeys(t)
	for _, mode := range []string{"other request", "endless", "unpacked too large", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			var nextCalls atomic.Int32
			second := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalls.Add(1)
				_, _, k := panelOpen(t, r, priv)
				w.Write(panelAnswer(t, k, 200, nil, []byte(`{"v":1}`)))
			}))
			defer second.Close()
			first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _, k := panelOpen(t, r, priv)
				switch mode {
				case "other request":
					_, otherKey, err := seal(key, 1800000000, "other", nil)
					if err != nil {
						t.Error(err)
						return
					}
					k = otherKey
					w.Write(panelAnswer(t, k, 200, nil, []byte(`{"v":1}`)))
				case "endless":
					// far over the limit and never finished, but not without end: a reader with no limit is not to fill the memory
					chunk := bytes.Repeat([]byte{1}, 1<<20)
					for range 16 {
						if _, err := w.Write(chunk); err != nil {
							return
						}
					}
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				case "unpacked too large":
					w.Write(panelAnswer(t, k, 200, nil, bytes.Repeat([]byte("x"), 2048)))
				case "timeout":
					<-r.Context().Done()
				}
			}))
			defer first.Close()
			q := requestFor(key, first.URL, second.URL)
			q.Limit = 1024
			route, most := &Route{oneWait: 30 * time.Second}, 20*time.Second // what comes ends it, not the time
			if mode == "timeout" {
				// the second mirror has to answer in it, on a busy machine too; and it ends sooner than a mirror's usual wait
				route.oneWait, most = 2*time.Second, 8*time.Second
			}
			start := time.Now()
			a, v, ok := route.Ask(context.Background(), q)
			if time.Since(start) > most {
				t.Errorf("took %v", time.Since(start))
			}
			if mode == "unpacked too large" {
				if !ok || !v.Panel || v.Accept || !reflect.DeepEqual(a, Answer{}) || nextCalls.Load() != 0 || route.next != 0 || !route.blocked {
					t.Errorf("answer=%+v verdict=%+v ok=%v next=%d", a, v, ok, nextCalls.Load())
				}
			} else if !ok || !v.Accept || nextCalls.Load() != 1 {
				t.Errorf("verdict=%+v ok=%v next=%d", v, ok, nextCalls.Load())
			}
		})
	}
}
func TestWalkCancelledAfterFailure(t *testing.T) {
	key, _ := testKeys(t)
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) }))
	defer first.Close()
	started := make(chan struct{})
	second := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
	}))
	defer second.Close()
	route := &Route{bases: []string{first.URL, second.URL}, blocked: true}
	before := *route
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() { _, _, ok := route.Ask(ctx, requestFor(key, first.URL, second.URL)); done <- ok }()
	<-started
	cancel()
	if <-done || !reflect.DeepEqual(*route, before) {
		t.Errorf("route changed: %+v", route)
	}
}
func TestWalkKeyChangeKeepsPosition(t *testing.T) {
	key, priv := testKeys(t)
	calls := 0
	var visits []int
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; visits = append(visits, 0); w.WriteHeader(502) }))
	defer first.Close()
	second := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visits = append(visits, 1)
		if calls == 0 {
			w.WriteHeader(502)
			return
		}
		_, _, k := panelOpen(t, r, priv)
		w.Write(panelAnswer(t, k, 200, nil, []byte(`{"v":1}`)))
	}))
	defer second.Close()
	route := new(Route)
	q := requestFor(key, first.URL, second.URL)
	route.Ask(context.Background(), q)
	calls = 0
	visits = nil
	q.List.Key = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32))
	route.Ask(context.Background(), q)
	if !reflect.DeepEqual(visits, []int{1, 0}) {
		t.Errorf("changed key changed start, calls=%d next=%d", calls, route.next)
	}
}
