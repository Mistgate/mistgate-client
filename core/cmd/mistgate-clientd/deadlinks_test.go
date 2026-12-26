package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"github.com/mistgate/mistgate-client/core/internal/subs"
)

// links answers a subscription link by its token: a list, or 404, or nothing at all.
type links struct {
	mu     sync.Mutex
	dead   map[string]bool
	silent map[string]bool
	asked  []string
}

func (l *links) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:]
	l.mu.Lock()
	l.asked = append(l.asked, token)
	dead, silent := l.dead[token], l.silent[token]
	l.mu.Unlock()
	if silent {
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
		return
	}
	if dead {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = w.Write([]byte("hy2://a@" + token + ".example:443#" + token))
}

func (l *links) set(f func()) { l.mu.Lock(); defer l.mu.Unlock(); f() }

func (l *links) take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	asked := strings.Join(l.asked, " ")
	l.asked = nil
	return asked
}

// A person's connect with Auto among all the subscriptions asks each dead link: one that works again is in the choice at
// once, and not after its wait of a day. A link that is not dead is not asked, and the bypass asks nobody.
func TestAutoAsksTheDeadLinks(t *testing.T) {
	panel := &links{}
	server := httptest.NewTLSServer(panel)
	t.Cleanup(server.Close)
	old := http.DefaultTransport // the store's client uses it
	http.DefaultTransport = server.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = old })

	open := func(t *testing.T) (*subs.Store, map[string]subs.Subscription) {
		panel.set(func() { panel.dead, panel.silent = nil, nil })
		store, err := subs.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		added := make(map[string]subs.Subscription)
		for _, token := range []string{"one", "two", "three"} {
			if added[token], err = store.Add(context.Background(), server.URL+"/sub/"+token); err != nil {
				t.Fatal(err)
			}
		}
		panel.set(func() { panel.dead = map[string]bool{"one": true, "three": true} })
		for _, token := range []string{"one", "three"} {
			if _, err := store.Refresh(context.Background(), added[token].ID); err == nil {
				t.Fatal("the link is not dead")
			}
		}
		store.SetClock(func() time.Time { return time.Now().Add(10 * time.Minute) }) // past the pause between two requests
		panel.take()
		return store, added
	}
	before := func(t *testing.T, store *subs.Store, configured settings.Settings, target engine.Target) {
		manager := newSession(engine.NewFake(engine.FakeConfig{}), store, func() settings.Settings { return configured }, session.RouteState{})
		defer manager.Close()
		manager.BeforeConnect(context.Background(), target)
	}
	auto := engine.Target{Server: "auto"}

	for _, c := range []struct {
		name    string
		mode    string
		lastSub string // a token
		target  engine.Target
		server  string // a token: this subscription's server instead of the target
		want    string
	}{
		{name: "Auto among all", mode: "vpn", target: auto, want: "one three"},
		{name: "Auto of one", mode: "vpn", lastSub: "three", target: auto, want: "three"},
		{name: "a server", mode: "vpn", server: "one", want: "one"},
		{name: "the bypass", mode: "bypass", target: auto},
	} {
		t.Run(c.name, func(t *testing.T) {
			store, added := open(t)
			panel.set(func() { panel.dead = nil }) // both work again, and nobody has told the app
			if c.server != "" {
				c.target.Server = added[c.server].Servers[0].ID
			}
			before(t, store, settings.Settings{Mode: c.mode, LastSub: added[c.lastSub].ID}, c.target)
			if got := panel.take(); got != c.want {
				t.Errorf("asked %q, want %q", got, c.want)
			}
			for _, sub := range store.List() {
				if asked := strings.Contains(c.want, sub.Servers[0].Name); asked && sub.Error != "" {
					t.Errorf("%s works and is still %s", sub.Servers[0].Name, sub.Error)
				}
			}
		})
	}

	t.Run("a silent link leaves time for the next", func(t *testing.T) {
		store, _ := open(t)
		panel.set(func() { panel.dead, panel.silent = nil, map[string]bool{"one": true} })
		before(t, store, settings.Settings{Mode: "vpn"}, auto)
		if got := panel.take(); got != "one three" || store.List()[2].Error != "" {
			t.Errorf("asked %q, the working one is %q", got, store.List()[2].Error)
		}
	})

	t.Run("silent links hold the connect once", func(t *testing.T) {
		store, _ := open(t)
		panel.set(func() { panel.silent = map[string]bool{"one": true, "three": true} })
		start := time.Now()
		before(t, store, settings.Settings{Mode: "vpn"}, auto)
		if took := time.Since(start); took < deadLinksWait/2 || took > 2*deadLinksWait-deadLinksWait/6 {
			t.Errorf("the connect waited %v, want about %v for all of them", took, deadLinksWait)
		}
	})
}
