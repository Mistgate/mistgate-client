package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"github.com/mistgate/mistgate-client/core/internal/subs"
)

// devicePanel is a panel with one device and the node that takes its key.
type devicePanel struct {
	mu      sync.Mutex
	url     string
	key     string // of the device that is there; "": it was removed
	enrols  int
	syncs   int
	down    bool   // no answer of the panel's: a proxy's page
	blocked bool   // the owner blocked it
	refuse  string // the panel's own refusal of a sync, a code
	expires int64
	open    func(bool) // the node takes the device's key, or refuses it
}

func (p *devicePanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case strings.HasSuffix(r.URL.Path, "/client/enrol"): // the panel takes a removed device back with a new key: this is how a person returns it
		var body struct {
			DeviceKey string `json:"device_key"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		p.enrols++
		p.key = body.DeviceKey
		if p.enrols > 1 { // the node hears of the new key after the app does
			time.AfterFunc(200*time.Millisecond, func() { p.open(true) })
		}
		_, _ = fmt.Fprintf(w, `{"device_id":"dev_1","base":"%s/client","sync_every_s":3600}`, p.url)
	case strings.HasSuffix(r.URL.Path, "/client/sync"):
		p.syncs++
		if p.down {
			w.WriteHeader(http.StatusBadGateway)
		} else if p.refuse != "" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprintf(w, `{"error":%q}`, p.refuse)
		} else if p.blocked {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"device_blocked"}`))
		} else if r.Header.Get("Authorization") != "Bearer "+p.key {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"device_removed"}`))
		} else {
			_, _ = fmt.Fprintf(w, `{"v":1,"status":"active","sync_every_s":3600,"plan":{"expires_unix":%d},"servers":[{"id":"srv","city":"X","country":"DE","paths":[{"id":"pth","protocol":"hysteria2","via":"direct","settings":{"server":"node.example.test","port":443,"auth":"a","tls":"ca"}}]}]}`, p.expires)
		}
	default:
		w.Header().Set("Mistgate-Client-Api", "1")
		_, _ = w.Write([]byte("hy2://a@plain.example:443#Plain"))
	}
}

func (p *devicePanel) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

// The whole road of a refused key, wired as in run: the node refuses it, the panel is asked at once, and once more some
// time after. A renewal or the end of a block brings the VPN back by itself; a device the owner removed comes back only when a person refreshes.
func TestOnlyAPersonReturnsARemovedDevice(t *testing.T) {
	const after = 200 * time.Millisecond
	for name, c := range map[string]struct {
		refused func(*devicePanel) // what is on the panel when the node refuses the key
		later   func(*devicePanel) // and before the second request
		removed bool
		enrols  int
	}{
		"removed":                    {refused: func(p *devicePanel) { p.key = "" }, later: func(*devicePanel) {}, removed: true, enrols: 2},
		"blocked, unblocked later":   {refused: func(p *devicePanel) { p.key, p.blocked = "", true }, later: func(p *devicePanel) { p.blocked = false }, enrols: 2},
		"expired, renewed later":     {refused: func(*devicePanel) {}, later: func(p *devicePanel) { p.expires += 86400 }, enrols: 1},
		"the panel refuses at first": {refused: func(p *devicePanel) { p.refuse = "client_api_off" }, later: func(p *devicePanel) { p.refuse = ""; p.expires += 86400 }, enrols: 1},
		"the panel is down at first": {refused: func(p *devicePanel) { p.down = true }, later: func(p *devicePanel) { p.down = false; p.expires += 86400 }, enrols: 1},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fake := engine.NewFake(engine.FakeConfig{FailStartCode: "auth_rejected"})
			panel := &devicePanel{expires: time.Now().Add(48 * time.Hour).Unix(), open: func(open bool) {
				if fake.SetFailStartCode("auth_rejected"); open {
					fake.SetFailStartCode("")
				}
			}}
			server := httptest.NewTLSServer(panel)
			defer server.Close()
			panel.url = server.URL
			old := http.DefaultTransport // the store's client uses it
			http.DefaultTransport = server.Client().Transport
			defer func() { http.DefaultTransport = old }()
			dir := t.TempDir()
			store, err := subs.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			sub, err := store.Add(ctx, server.URL+"/sub/tok")
			if err != nil || !sub.Managed {
				t.Fatalf("add = %#v, %v", sub, err)
			}
			if store, err = subs.Open(dir); err != nil { // another start of the service: the key is not new any more
				t.Fatal(err)
			}
			load := func() {
				profiles, _ := store.Profiles()
				fake.SetProfiles(profiles...)
			}
			load()
			configured := settings.Settings{LastOn: true, LastSub: sub.ID, LastServer: sub.Servers[0].ID, KillSwitch: "while"}
			manager := newSession(fake, store, func() settings.Settings { return configured }, session.RouteState{})
			defer manager.Close()
			go func() { // as the service does when the store has changed
				for {
					select {
					case <-store.Changes():
						load()
						manager.SubscriptionsChanged()
					case <-ctx.Done():
						return
					}
				}
			}()
			subInUse := func(serverID string) string { return subscriptionOf(store.List(), serverID, sub.ID) }
			asked, ready := make(chan struct{}, 8), make(chan struct{}) // ready: the second request may go
			first, err := manager.Events().Subscribe([]string{"status"})
			if err != nil {
				t.Fatal(err)
			}
			go refreshOnRejection(first.C, subInUse, func(sub string, _ bool) {
				go func() { _, _ = store.RefreshInBackground(ctx, sub); asked <- struct{}{} }()
			}, time.Now)
			second, err := manager.Events().Subscribe([]string{"status"})
			if err != nil {
				t.Fatal(err)
			}
			go refreshOnceMore(second.C, func(serverID string) (string, string) { return subInUse(serverID), "" }, func() bool { return true }, func(sub string) {
				go func() { <-ready; _ = store.RefreshQuietly(ctx, sub); asked <- struct{}{} }()
			}, after, time.Hour)
			wait := func(what string) {
				t.Helper()
				select {
				case <-asked:
				case <-time.After(5 * time.Second):
					t.Fatal("no request: " + what)
				}
			}
			state := func() session.Status { status, _ := manager.Status(ctx); return status }

			panel.set(func() { c.refused(panel) })
			if _, err := manager.Connect(ctx, engine.Target{Server: sub.Servers[0].ID, Protocol: "auto", Sub: sub.ID}); err != nil {
				t.Fatal(err)
			}
			wait("at the refusal")
			if s := state(); s.Error != "auth_rejected" {
				t.Fatalf("after the refusal: %+v", s)
			}
			if got := store.List()[0]; c.removed != (got.Error == "device_removed") {
				t.Fatalf("after the first request: error %q", got.Error)
			}
			panel.set(func() { c.later(panel); panel.open(!c.removed) })
			close(ready)
			wait("some time after")
			if c.removed {
				_, _ = store.RefreshInBackground(ctx, sub.ID) // refused again, in another session
				_ = store.Resync(ctx, sub.ID)                 // no server answers
				time.Sleep(200 * time.Millisecond)
				panel.set(func() {
					if panel.enrols != 1 {
						t.Errorf("the app returned the removed device by itself: %d enrols", panel.enrols)
					}
				})
				if got := store.List()[0]; got.Error != "device_removed" || len(got.Servers) != 0 || state().State == "connected" {
					t.Errorf("the removed device: error %q, %d servers, session %q", got.Error, len(got.Servers), state().State)
				}
				if _, err := store.Refresh(ctx, sub.ID); err != nil { // the person presses Update
					t.Fatal(err)
				}
			}
			for i := 0; state().State != "connected"; i++ {
				if i == 300 {
					t.Fatalf("the VPN did not come back: %+v", state())
				}
				time.Sleep(10 * time.Millisecond)
			}
			panel.set(func() {
				if panel.enrols != c.enrols {
					t.Errorf("%d enrols, want %d", panel.enrols, c.enrols)
				}
			})
		})
	}
}

// No server answers, and the link is dead: the service leaves the link alone, and the session is told so and goes on.
func TestASessionHearsOfALinkThatIsLeftAlone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var requests, status atomic.Int32
	status.Store(http.StatusOK)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte("hy2://a@plain.example:443#Plain"))
	}))
	defer server.Close()
	old := http.DefaultTransport // the store's client uses it
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = old }()
	store, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sub, err := store.Add(ctx, server.URL+"/sub/tok")
	if err != nil {
		t.Fatal(err)
	}
	status.Store(http.StatusNotFound)
	if _, err := store.Refresh(ctx, sub.ID); err == nil {
		t.Fatal("the link is not dead")
	}
	fake := engine.NewFake(engine.FakeConfig{FailStartCode: "no_server_answers"})
	profiles, _ := store.Profiles()
	fake.SetProfiles(profiles...)
	manager := newSession(fake, store, func() settings.Settings { return settings.Settings{LastSub: sub.ID, KillSwitch: "while"} }, session.RouteState{})
	defer manager.Close()
	seen, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	go refreshOnRejection(seen.C, func(string) string { return sub.ID }, askForSession(ctx, store, manager), time.Now)
	told, err := manager.Events().Subscribe([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	before := requests.Load()
	if _, err := manager.Connect(ctx, engine.Target{Server: sub.Servers[0].ID, Protocol: "auto", Sub: sub.ID}); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		now, _ := manager.Status(ctx)
		if now.Resync == "failed" {
			break
		}
		if i == 300 {
			t.Fatalf("the session was not told: %+v", now)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := requests.Load() - before; n != 0 {
		t.Errorf("%d requests to a link that is left alone", n)
	}
	for heard := ""; heard != "failed"; {
		if heard = (<-told.C).Data.(session.Status).Resync; heard == "running" {
			t.Fatal("the session heard of a request that nobody made")
		}
	}
	fake.SetFailStartCode("") // the servers are back: a person's connect works as ever
	if _, err := manager.Connect(ctx, engine.Target{Server: sub.Servers[0].ID, Protocol: "auto", Sub: sub.ID}); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		now, _ := manager.Status(ctx)
		if now.State == "connected" && now.Resync == "" {
			return
		}
		if i == 300 {
			t.Fatalf("no connection: %+v", now)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
