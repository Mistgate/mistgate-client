package subs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The person's own name is what every window gets. It outlives an update, the same link added again and a restart, and
// an empty one gives back the name of the panel, as it is by then.
func TestRename(t *testing.T) {
	var title atomic.Value
	title.Store("Panel")
	hold, entered := make(chan struct{}), make(chan struct{}, 1)
	var slow atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow.Load() {
			entered <- struct{}{}
			<-hold
		}
		w.Header().Set("Profile-Title", title.Load().(string))
		_, _ = w.Write([]byte("hy2://auth@one.example:443#first"))
	}))
	defer server.Close()
	dir, link := t.TempDir(), server.URL+"/sub/tok"
	store := openTestStore(t, dir, server)
	added, err := store.Add(context.Background(), link)
	if err != nil || added.Name != "Panel" {
		t.Fatalf("%+v, %v", added, err)
	}
	shown := func(store *Store, want string) {
		t.Helper()
		if got := store.List(); len(got) != 1 || got[0].Name != want || got[0].OwnName != "" {
			t.Fatalf("shown %+v, want %q", got, want)
		}
	}
	rename := func(name, want string) {
		t.Helper()
		if got, err := store.Rename(added.ID, name); err != nil || got.Name != want {
			t.Fatalf("%q: %+v, %v", name, got, err)
		}
		shown(store, want)
	}
	quiet := func() bool {
		select {
		case <-store.Changes():
			return false
		case <-time.After(20 * time.Millisecond):
			return true
		}
	}
	quiet()
	rename("  My\n VPN ", "My VPN")
	if quiet() {
		t.Fatal("the windows are not told")
	}
	shown(openTestStore(t, dir, server), "My VPN")
	rename(" My  VPN ", "My VPN")
	if !quiet() {
		t.Fatal("told of nothing")
	}
	rename(strings.Repeat("я", 70), strings.Repeat("я", 64))
	rename("My VPN", "My VPN")

	title.Store("Panel 2")
	if got, err := store.Refresh(context.Background(), added.ID); err != nil || got.Shown().Name != "My VPN" {
		t.Fatalf("%+v, %v", got, err)
	}
	shown(store, "My VPN")
	if _, err := store.Add(context.Background(), link); err != nil {
		t.Fatal(err)
	}
	shown(store, "My VPN")
	shown(openTestStore(t, dir, server), "My VPN")
	rename("", "Panel 2")

	// a name given while an update is on its way is not lost with its answer
	slow.Store(true)
	done := make(chan error, 1)
	go func() { _, err := store.Refresh(context.Background(), added.ID); done <- err }()
	<-entered
	rename("Meanwhile", "Meanwhile")
	slow.Store(false)
	close(hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	shown(store, "Meanwhile")

	// the panel's own name is no name of the person: it goes on following the panel
	rename("Panel 2", "Panel 2")
	title.Store("Panel 3")
	if _, err := store.Refresh(context.Background(), added.ID); err != nil {
		t.Fatal(err)
	}
	shown(store, "Panel 3")

	var coded *Error
	if _, err := store.Rename("nobody", "x"); !errors.As(err, &coded) || coded.Code != "unknown_subscription" {
		t.Fatal(err)
	}
}
