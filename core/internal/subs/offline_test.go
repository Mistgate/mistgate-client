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
