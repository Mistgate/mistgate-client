package subs

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// Why the panel stopped a subscription stands while it cannot be asked again, over a restart of the service too, beside the
// code of what went wrong; and any answer of the panel about the subscription takes its place.
func TestTheReasonOfAStopOutlivesAFailure(t *testing.T) {
	ctx := context.Background()
	appOff := strings.Replace(syncDoc("active"), `"v":1`, `"v":1,"reason":"app_disabled"`, 1)
	reasons := map[string]string{"disabled": syncDoc("disabled"), "expired": syncDoc("expired"), "limited": syncDoc("limited"), "app_disabled": appOff}
	normal := func(p *fakePanel) { p.syncStatus, p.errBody = 0, "" }
	failures := map[string]func(*fakePanel, *Store){
		"server_error":       func(p *fakePanel, _ *Store) { p.syncStatus, p.errBody = 500, "" },
		"unsupported_format": func(p *fakePanel, _ *Store) { p.syncBody = strings.Replace(p.syncBody, `"v":1`, `"v":2`, 1) },
		"offline":            func(_ *fakePanel, s *Store) { s.client = unreachable(); s.Online = func() bool { return false } },
		"fetch_failed":       func(_ *fakePanel, s *Store) { s.client = unreachable(); s.Online = func() bool { return true } },
	}
	device := func(code string) func(*fakePanel) {
		return func(p *fakePanel) { p.syncStatus, p.errBody = 401, `{"error":"`+code+`"}` }
	}
	answers := map[string]struct {
		set            func(*fakePanel)
		error, stopped string
	}{
		"active":         {func(p *fakePanel) { p.syncBody = syncDoc("active") }, "", ""},
		"another reason": {func(p *fakePanel) { p.syncBody = syncDoc("paused") }, "inactive", "paused"},
		"device_removed": {device("device_removed"), "device_removed", ""},
		"device_blocked": {device("device_blocked"), "device_blocked", ""},
		"link_changed":   {device("link_changed"), "link_changed", ""},
	}
	for reason, doc := range reasons {
		t.Run(reason, func(t *testing.T) {
			panel, store, sub := managedStore(t)
			client := store.client
			check := func(what, code, stopped string) {
				t.Helper()
				if got := store.List()[0]; got.Error != code || got.Stopped != stopped || stopped != "" && len(got.Servers) != 0 {
					t.Fatalf("%s: error %q, stopped %q with %d servers; want %q, %q", what, got.Error, got.Stopped, len(got.Servers), code, stopped)
				}
			}
			stop := func() {
				t.Helper()
				store.client, store.Online = client, nil
				panel.set(func() { normal(panel); panel.syncBody = doc })
				if _, err := store.Refresh(ctx, sub.ID); err != nil {
					t.Fatal(err)
				}
			}
			for code, fail := range failures {
				stop()
				panel.set(func() { fail(panel, store) })
				for range 2 { // the second starts from the first one's code
					if _, err := store.Refresh(ctx, sub.ID); errorCode(err) != code {
						t.Fatalf("%s: %v", code, err)
					}
					check(code, code, reason)
				}
				store = openTestStore(t, filepath.Dir(store.path), panel.server)
				client = store.client
				check(code+", after a restart", code, reason)
			}
			// what an older build has saved: no reason of its own
			stop()
			store.state.Subscriptions[0].Stopped = ""
			panel.set(func() { panel.syncStatus = 500 })
			_, _ = store.Refresh(ctx, sub.ID)
			check("a failure after an update of the app", "server_error", reason)
			for what, answer := range answers {
				stop()
				panel.set(func() { panel.syncStatus = 500 })
				_, _ = store.Refresh(ctx, sub.ID)
				check("before "+what, "server_error", reason)
				panel.set(func() { normal(panel); answer.set(panel) })
				_, _ = store.Refresh(ctx, sub.ID)
				check(what, answer.error, answer.stopped)
				if answer.error == "" { // the reason is gone for good, not only out of sight
					panel.set(func() { panel.syncStatus = 500 })
					_, _ = store.Refresh(ctx, sub.ID)
					check("a failure after "+what, "server_error", "")
				}
				if kept := store.state.Subscriptions[0].Stopped; kept != answer.stopped {
					t.Fatalf("%s: the saved subscription still has the reason %q", what, kept)
				}
				if answer.error == "device_removed" || answer.error == "device_blocked" || answer.error == "link_changed" { // for a person: a new store
					panel, store, sub = managedStore(t)
					client = store.client
				}
			}
		})
	}
}

// unreachable answers as a PC without a network does.
func unreachable() *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", IsNotFound: true}}
	}}}
}
