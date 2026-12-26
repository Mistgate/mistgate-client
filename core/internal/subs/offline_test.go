package subs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A server that is not there is not "no internet": the person would look at their own network, which works.
func TestOfflineIsSaidOnlyWithoutTheNetwork(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	link := "https" + strings.TrimPrefix(server.URL, "http") + "/sub/one"
	server.Close() // its port is closed now
	for online, want := range map[bool]string{true: "fetch_failed", false: "offline"} {
		same := func(data []byte) ([]byte, error) { return data, nil }
		store, err := openStore(t.TempDir(), same, same, func(string) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		store.Online = func() bool { return online }
		for name, ask := range map[string]func() error{
			"a new link":   func() error { _, err := store.preview(context.Background(), link, ""); return err },
			"an enrolment": func() error { _, err := store.enrol(context.Background(), link, "hwid", "key", ""); return err },
			"a sync": func() error {
				_, err := store.syncNow(context.Background(), storedSubscription{Subscription: Subscription{ID: "u1", Kind: "url"}, URL: link, Base: link, Key: "key"})
				return err
			},
		} {
			var coded *Error
			if err := ask(); !errors.As(err, &coded) || coded.Code != want {
				t.Errorf("%s, network %v: %v, want %s", name, online, err, want)
			}
		}
	}
}

// A server that answers with anything but a subscription is not silent.
func TestAnErrorOfTheServerIsNoSilence(t *testing.T) {
	var status int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer server.Close()
	same := func(data []byte) ([]byte, error) { return data, nil }
	store, err := openStore(t.TempDir(), same, same, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	store.client = server.Client()
	link := server.URL + "/sub/one"
	for name, ask := range map[string]func() error{
		"a new link":   func() error { _, err := store.preview(context.Background(), link, ""); return err },
		"an enrolment": func() error { _, err := store.enrol(context.Background(), link, "hwid", "key", ""); return err },
		"a sync": func() error {
			_, err := store.syncNow(context.Background(), storedSubscription{Subscription: Subscription{ID: "u1", Kind: "url"}, URL: link, Base: link, Key: "key"})
			return err
		},
	} {
		for code, want := range map[int]string{204: "server_error", 302: "server_error", 400: "server_error", 429: "server_error", 500: "server_error", 503: "server_error", 522: "server_error"} {
			status = code
			if got := errorCode(ask()); got != want {
				t.Errorf("%s, %d: %s, want %s", name, code, got, want)
			}
		}
	}
	if !unanswered("server_error") {
		t.Error("an error of the server is taken for an answer about the subscription")
	}
}

// The panel's address is silent, and a mirror brings the panel's own error.
func TestAnErrorThroughAMirror(t *testing.T) {
	p, m := newPanel(t, false), newMirrorTestServer(t)
	s := mirrorTestStore(t, p, m)
	s.state.Subscriptions[0].Base = "https://127.0.0.1:1"
	for i, status := range []int{500, 429} {
		m.status, m.body = status, `{"error":"internal"}`
		if _, err := s.Refresh(context.Background(), "test"); errorCode(err) != "server_error" || int(m.count.Load()) <= i {
			t.Errorf("%d: %v, %d requests to the mirror", status, err, m.count.Load())
		}
	}
	s.Online = func() bool { return true }
	asked := m.count.Load()
	m.status, m.body = 200, strings.Repeat(" ", maxBodyBytes+1)
	if _, err := s.Refresh(context.Background(), "test"); errorCode(err) != "fetch_failed" || m.count.Load() == asked {
		t.Errorf("an answer too large to read: %v, %d requests to the mirror", err, m.count.Load()-asked)
	}
}
