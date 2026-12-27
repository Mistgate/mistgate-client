package subs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestMirrorLinkRefresh(t *testing.T) {
	for _, closed := range []bool{false, true} {
		t.Run(map[bool]string{false: "panel open", true: "panel closed"}[closed], func(t *testing.T) {
			p := newPanel(t, true)
			m := newMirrorTestServer(t)
			s := mirrorTestStore(t, p, m)
			s.state.Subscriptions[0].Mirrors.Bases = []string{"https://127.0.0.1:1/client", m.server.URL + "/client"}
			s.state.Hwids = map[string]string{originOf(p.server.URL): "panel-hwid"}
			before := map[string]string{originOf(p.server.URL): "panel-hwid"}
			link := m.server.URL + "/sub/token"
			preview, err := s.Preview(context.Background(), "  "+link+"  ")
			if err != nil || preview.ID != "" || len(preview.Servers) == 0 || m.count.Load() != 0 {
				t.Fatalf("preview: %#v, %v; mirror requests %d", preview, err, m.count.Load())
			}
			if len(p.plainHwids) != 0 || len(p.syncAuth) != 0 || len(p.enrolHwids) != 0 {
				t.Fatal("preview contacted panel")
			}
			if closed {
				p.server.Close()
			}
			got, err := s.Add(context.Background(), link)
			if err != nil || got.ID != "test" || len(s.state.Subscriptions) != 1 {
				t.Fatalf("add: %#v, %v; subscriptions %d", got, err, len(s.state.Subscriptions))
			}
			if !reflect.DeepEqual(s.state.Hwids, before) {
				t.Fatalf("hwids changed: %#v", s.state.Hwids)
			}
			if closed {
				if m.count.Load() != 1 {
					t.Fatalf("mirror requests: %d", m.count.Load())
				}
				select {
				case <-m.request:
				default:
					t.Fatal("no sealed sync")
				}
			} else if m.count.Load() != 0 || len(p.syncAuth) != 1 {
				t.Fatalf("mirror requests %d, panel syncs %d", m.count.Load(), len(p.syncAuth))
			}
		})
	}
}

func TestThroughMirrorMatchesWholeLink(t *testing.T) {
	p := newPanel(t, true)
	m := newMirrorTestServer(t)
	s := mirrorTestStore(t, p, m)
	other := cloneStored(s.state.Subscriptions[0])
	other.ID, other.URL = "other", p.link("other")
	s.state.Subscriptions = append([]storedSubscription{other}, s.state.Subscriptions...)
	link := m.server.URL + "/sub/token"
	if got, ok := s.known(link); !ok || got.ID != "test" {
		t.Fatalf("match: %#v, %v", got, ok)
	}
	for _, bad := range []string{"https://other.example/sub/token", m.server.URL + "/different/token", link + "?x=1", m.server.URL + "/sub/new-token"} {
		if got, ok := s.known(bad); ok {
			t.Errorf("matched %q: %#v", bad, got)
		}
	}
	s.state.Subscriptions[1].Key = ""
	for _, plain := range []string{link, p.link("token")} {
		if got, ok := s.known(plain); ok {
			t.Fatalf("unmanaged match: %#v", got)
		}
	}
}

func TestMirrorOtherTokenIsIndependent(t *testing.T) {
	p := newPanel(t, true)
	m := newMirrorTestServer(t)
	other := newPanel(t, false)
	s := mirrorTestStore(t, p, m)
	s.state.Subscriptions[0].Mirrors.Bases = []string{other.server.URL + "/client"}
	s.state.Hwids = map[string]string{originOf(p.server.URL): "panel-hwid"}
	before := cloneStored(s.state.Subscriptions[0])
	got, err := s.Add(context.Background(), other.link("new-token"))
	if err != nil || got.ID == "test" || len(s.state.Subscriptions) != 2 {
		t.Fatalf("add: %#v, %v", got, err)
	}
	if len(p.plainHwids) != 0 || len(p.syncAuth) != 0 || len(p.enrolHwids) != 0 {
		t.Fatal("panel was contacted")
	}
	if len(other.plainHwids) != 1 || other.plainHwids[0] == "" || other.plainHwids[0] == "panel-hwid" {
		t.Fatalf("mirror hwids: %#v", other.plainHwids)
	}
	if !reflect.DeepEqual(s.state.Subscriptions[0], before) {
		t.Fatal("panel subscription changed")
	}
}

func TestPlainBackgroundYieldsAndRetries(t *testing.T) {
	t.Run("working", func(t *testing.T) { plainYieldsAndRetries(t, storedSubscription{}) })
	t.Run("halted, asked again", func(t *testing.T) {
		halted := storedSubscription{apiState: apiState{Halt: true, RetryUnix: 1}}
		halted.Error = "client_api_off"
		plainYieldsAndRetries(t, halted)
	})
}

func plainYieldsAndRetries(t *testing.T, original storedSubscription) {
	entered := make(chan struct{}, 4)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-r.Context().Done()
	}))
	defer server.Close()
	s := openTestStore(t, t.TempDir(), server)
	original.ID, original.Kind, original.Servers, original.URL = "plain", "url", []Server{{ID: "old"}}, server.URL+"/sub/token"
	s.state.Subscriptions = []storedSubscription{original, {Subscription: Subscription{ID: "other", Kind: "links"}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := s.RefreshInBackground(ctx, "plain"); done <- err }()
	defer func() { cancel(); <-done }()
	select {
	case <-entered:
	case <-time.After(15 * time.Second):
		t.Fatal("first fetch did not start")
	}
	person := make(chan error, 1)
	go func() { _, err := s.Refresh(context.Background(), "other"); person <- err }()
	select {
	case err := <-person:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second): // sooner than the fetch gives up by itself, 15 s
		t.Fatal("person blocked by plain fetch")
	}
	select {
	case <-entered:
	case <-time.After(15 * time.Second):
		t.Fatal("background fetch did not retry")
	}
	got, _ := s.stored("plain")
	if !reflect.DeepEqual(got, original) {
		t.Fatalf("stopped refresh changed subscription: %#v", got)
	}
}

func TestMirrorPreviewWithoutServers(t *testing.T) {
	p := newPanel(t, true)
	m := newMirrorTestServer(t)
	s := mirrorTestStore(t, p, m)
	s.state.Subscriptions[0].Servers = nil
	before := cloneState(s.state)
	got, err := s.Preview(context.Background(), m.server.URL+"/sub/token")
	if err != nil || got.ID != "" || len(got.Servers) != 0 || m.count.Load() != 0 || len(p.plainHwids) != 0 || len(p.syncAuth) != 0 || !reflect.DeepEqual(before.Hwids, s.state.Hwids) {
		t.Fatalf("preview: %#v, %v", got, err)
	}
}

func TestKnownDirectAndFragment(t *testing.T) {
	p := newPanel(t, true)
	m := newMirrorTestServer(t)
	s := mirrorTestStore(t, p, m)
	p.plain = "proxies:\n- name: \"x\"\n  type: hysteria2\n  server: \"0.0.0.0\"\n  port: 1\n  password: \"off\"\n"
	got, err := s.Preview(context.Background(), p.link("token"))
	if err != nil || got.ID != "" || len(got.Servers) == 0 || len(p.plainHwids) != 0 {
		t.Fatalf("direct preview: %#v %v", got, err)
	}
	for _, stored := range []string{p.link("token"), p.link("token") + "#My VPN"} {
		s.state.Subscriptions[0].URL = stored
		for _, link := range []string{p.link("token"), m.server.URL + "/sub/token"} {
			for _, name := range []string{"", "#", "#My VPN", "#Other"} {
				got, err = s.Preview(context.Background(), link+name)
				if err != nil || len(got.Servers) == 0 || m.count.Load() != 0 || len(p.plainHwids) != 0 {
					t.Errorf("stored %q, preview %q: %#v %v", stored, link+name, got, err)
				}
			}
		}
	}
}

func TestStoredPlainLinkTakesPrecedence(t *testing.T) {
	p := newPanel(t, true)
	other := newPanel(t, false)
	m := newMirrorTestServer(t)
	s := mirrorTestStore(t, p, m)
	s.state.Subscriptions[0].Mirrors.Bases = []string{other.server.URL + "/client"}
	s.state.Subscriptions = append(s.state.Subscriptions, storedSubscription{Subscription: Subscription{ID: "plain", Kind: "url"}, URL: other.link("token")})
	got, err := s.Add(context.Background(), other.link("token"))
	if err != nil || got.ID != "plain" || len(other.plainHwids) != 1 || len(p.syncAuth) != 0 {
		t.Fatalf("add: %#v %v", got, err)
	}
}

func TestConnectLeavesPlainFetchAndServiceStop(t *testing.T) {
	entered := make(chan struct{}, 2)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { entered <- struct{}{}; <-r.Context().Done() }))
	defer server.Close()
	s := openTestStore(t, t.TempDir(), server)
	original := storedSubscription{Subscription: Subscription{ID: "plain", Kind: "url", Servers: []Server{{ID: "old"}}}, URL: server.URL + "/sub/token"}
	s.state.Subscriptions = []storedSubscription{original}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := s.RefreshInBackground(ctx, "plain"); done <- err }()
	<-entered
	start := time.Now()
	if s.connectLock(context.Background()) {
		s.opMu.Unlock()
		t.Fatal("connect acquired lock")
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("connect waited for fetch")
	}
	select {
	case <-entered:
		t.Fatal("fetch restarted")
	case err := <-done:
		t.Fatalf("fetch stopped: %v", err)
	case <-time.After(200 * time.Millisecond): // a stopped fetch comes back at once
	}
	cancel()
	<-done
	got, _ := s.stored("plain")
	if !reflect.DeepEqual(got, original) {
		t.Fatalf("stopped fetch changed subscription: %#v", got)
	}
}

func TestPlainPartialBodyYieldsAndRetries(t *testing.T) {
	entered := make(chan struct{}, 4)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hy2://"))
		w.(http.Flusher).Flush()
		entered <- struct{}{}
		<-r.Context().Done()
	}))
	defer server.Close()
	s := openTestStore(t, t.TempDir(), server)
	original := storedSubscription{Subscription: Subscription{ID: "plain", Kind: "url", Servers: []Server{{ID: "old"}}}, URL: server.URL + "/sub/token"}
	s.state.Subscriptions = []storedSubscription{original, {Subscription: Subscription{ID: "other", Kind: "links"}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := s.RefreshInBackground(ctx, "plain"); done <- err }()
	defer func() { cancel(); <-done }()
	<-entered
	person := make(chan error, 1)
	go func() { _, err := s.Refresh(context.Background(), "other"); person <- err }()
	select {
	case err := <-person:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second): // sooner than the fetch gives up by itself, 15 s
		t.Fatal("person blocked")
	}
	select {
	case <-entered:
	case <-time.After(15 * time.Second):
		t.Fatal("fetch did not retry")
	}
	got, _ := s.stored("plain")
	if !reflect.DeepEqual(got, original) {
		t.Fatalf("stopped fetch changed subscription: %#v", got)
	}
}

func TestConnectDuringBackgroundEnrolment(t *testing.T) {
	p := newPanel(t, true)
	s := p.openStore(t)
	p.enrolEntered, p.enrolRelease = make(chan struct{}, 1), make(chan struct{})
	s.state.Subscriptions = []storedSubscription{{Subscription: Subscription{ID: "plain", Kind: "url"}, URL: p.link("token")}}
	done := make(chan error, 1)
	go func() { _, err := s.RefreshInBackground(context.Background(), "plain"); done <- err }()
	select {
	case <-p.enrolEntered:
	case <-time.After(15 * time.Second):
		t.Fatal("enrolment did not start")
	}
	start := time.Now()
	if s.connectLock(context.Background()) {
		s.opMu.Unlock()
		t.Error("connect acquired lock")
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Error("connect waited for enrolment")
	}
	close(p.enrolRelease)
	<-done
}

// A halt that is not due is not asked about again after a person's refresh has got the same answer.
func TestInterruptedLastingHaltIsNotRepeated(t *testing.T) {
	p := newPanel(t, true)
	p.enrolCode = "user_inactive"
	entered, first := make(chan struct{}), true // the background's request is over before the person's begins
	p.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if first {
			first = false
			close(entered)
			<-r.Context().Done()
			return
		}
		p.ServeHTTP(w, r)
	})
	s := p.openStore(t)
	s.state.Subscriptions = []storedSubscription{{Subscription: Subscription{ID: "plain", Kind: "url", Error: "user_inactive"}, URL: p.link("token"), apiState: apiState{Halt: true, RetryUnix: 1}}}
	done := make(chan error, 1)
	go func() { _, err := s.RefreshInBackground(context.Background(), "plain"); done <- err }()
	<-entered
	_, _ = s.Refresh(context.Background(), "plain")
	<-done
	if len(p.enrolHwids) != 1 {
		t.Errorf("%d enrolments, want the person's only", len(p.enrolHwids))
	}
}

func TestManagedLinkGoesBeforeItsPlainCopy(t *testing.T) {
	for _, name := range []string{"", "#Managed", "#Plain", "#Other"} {
		p := newPanel(t, true)
		s := mirrorTestStore(t, p, newMirrorTestServer(t))
		s.state.Subscriptions[0].URL += "#Managed"
		s.state.Subscriptions = append([]storedSubscription{{Subscription: Subscription{ID: "plain", Kind: "url"}, URL: p.link("token") + "#Plain"}}, s.state.Subscriptions...)
		if _, err := s.Preview(context.Background(), p.link("token")+name); err != nil {
			t.Errorf("preview %q: %v", name, err)
		}
		got, err := s.Add(context.Background(), p.link("token")+name)
		if err != nil || got.ID != "test" || len(p.plainHwids) != 0 || len(p.enrolKeys) != 0 || len(s.state.Subscriptions) != 2 {
			t.Errorf("add %q: %s %v, %d plain requests, %d enrolments", name, got.ID, err, len(p.plainHwids), len(p.enrolKeys))
		}
	}
}
