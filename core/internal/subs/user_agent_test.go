package subs

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/version"
)

func TestSubscriptionUserAgentsUseServiceVersion(t *testing.T) {
	if !strings.Contains(apiUserAgent, "Mistgate/"+version.Service+" ") {
		t.Fatal("managed subscription User-Agent does not use the service version")
	}
	if got := plainUserAgent(); !strings.HasPrefix(got, "mihomo/1.19.33 ") || !strings.Contains(got, "Mistgate/"+version.Service+" ") {
		t.Fatal("plain subscription User-Agent changed its mihomo prefix or omitted the service version")
	}
}

// Another host, where a redirect leads, is told neither the device nor the address that led there.
func TestARedirectedFetchSaysNothingOfTheFirst(t *testing.T) {
	requests := make(chan *http.Request, 10) // more than a client follows
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Clone(context.Background())
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "https://example.com/sub", http.StatusFound) // httptest's certificate has the name
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	store := openTestStore(t, t.TempDir(), server)
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) { // the other host is here too
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	store.client = &http.Client{Transport: transport}
	_, _ = store.loadURL(context.Background(), server.URL+"/moved", "")
	if len(requests) != 2 {
		t.Fatalf("%d requests, want the subscription's own host and the other one", len(requests))
	}
	if (<-requests).Header.Get("x-hwid") == "" {
		t.Error("the subscription's own host was not told the device")
	}
	request := <-requests
	for _, name := range []string{"x-hwid", "Referer"} {
		if got := request.Header.Get(name); got != "" {
			t.Errorf("another host was told %s = %q", name, got)
		}
	}
}
