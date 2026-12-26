package diag

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClockOffTakesTheSmallestDifference(t *testing.T) {
	said := func(off time.Duration) transfer { return transfer{Dated: true, Off: off} }
	for name, c := range map[string]struct {
		answers []transfer
		want    int64
		known   bool
	}{
		"nobody told":            {[]transfer{{}, {Replied: true}}, 0, false},
		"right":                  {[]transfer{said(2 * time.Second)}, 0, true},
		"under an hour":          {[]transfer{said(-59 * time.Minute)}, 0, true},
		"two days behind":        {[]transfer{{}, said(-48 * time.Hour)}, -172800, true},
		"three hours ahead":      {[]transfer{said(3 * time.Hour), said(3*time.Hour + time.Second)}, 10800, true},
		"one host's clock wrong": {[]transfer{said(-48 * time.Hour), said(time.Second)}, 0, true},
	} {
		if got, known := clockOff(c.answers); got != c.want || known != c.known {
			t.Errorf("%s: %d %v, want %d %v", name, got, known, c.want, c.known)
		}
	}
}

func TestClockAgainstAnAnswer(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	header := http.Header{"Date": {now.Add(48 * time.Hour).Format(http.TimeFormat)}}
	if off, ok := clockAgainst(header, now); !ok || off != -48*time.Hour {
		t.Fatalf("off %v %v", off, ok)
	}
	header.Set("Age", "172800")
	if _, ok := clockAgainst(header, now); ok {
		t.Fatal("the time of a cached answer was taken")
	}
	if _, ok := clockAgainst(http.Header{}, now); ok {
		t.Fatal("no Date, yet a time")
	}
}

// The downloads failed because every certificate looks out of date: the time is asked once more. The name and the chain
// still have to be right.
func TestClockIsAskedPastTheCertificatesDates(t *testing.T) {
	asked := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.Header().Set("Date", time.Now().Add(400*24*time.Hour).UTC().Format(http.TimeFormat))
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	client := func(config *tls.Config, name string) *http.Client {
		config.ServerName = name
		return &http.Client{Transport: &http.Transport{TLSClientConfig: config, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, server.Listener.Addr().String())
		}}}
	}
	urls := []string{"https://example.com/"}
	late := &tls.Config{RootCAs: roots, Time: func() time.Time { return server.Certificate().NotAfter.Add(time.Hour) }}
	if _, err := client(late, "example.com").Get(urls[0]); err == nil {
		t.Fatal("an ordinary client took the certificate past its date")
	}
	off := checkClock(context.Background(), []transfer{{}}, client(clockTLS(roots), "example.com"), urls)
	if want := int64(-400 * 24 * 3600); off < want-60 || off > want+60 {
		t.Fatalf("off %d, want about %d", off, want)
	}
	for what, c := range map[string]*http.Client{"a stranger's chain": client(clockTLS(x509.NewCertPool()), "example.com"), "another name": client(clockTLS(roots), "example.org")} {
		if off := checkClock(context.Background(), []transfer{{}}, c, urls); off != 0 {
			t.Errorf("%s was believed: %d", what, off)
		}
	}
	before := asked
	if off := checkClock(context.Background(), []transfer{{Dated: true}}, client(clockTLS(roots), "example.com"), urls); off != 0 || asked != before {
		t.Fatalf("the time was known, and it was asked again: %d", off)
	}
}
