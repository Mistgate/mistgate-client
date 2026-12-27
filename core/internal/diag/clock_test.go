package diag

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"math/big"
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
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	year := 365 * 24 * time.Hour
	form := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"example.com"}, NotBefore: time.Now().Add(-3 * year), NotAfter: time.Now().Add(-2 * year), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, form, form, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.Header().Set("Date", time.Now().Add(-2*year).UTC().Format(http.TimeFormat))
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	client := func(config *tls.Config, name string) *http.Client {
		config.ServerName = name
		return &http.Client{Transport: &http.Transport{TLSClientConfig: config, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, server.Listener.Addr().String())
		}}}
	}
	urls := []string{"https://example.com/"}
	if _, err := client(&tls.Config{RootCAs: roots}, "example.com").Get(urls[0]); err == nil {
		t.Fatal("an ordinary client took the certificate past its date")
	}
	off, _ := checkClock(context.Background(), []transfer{{}}, client(clockTLS(roots), "example.com"), urls)
	if want := int64(2 * year / time.Second); off < want-60 || off > want+60 {
		t.Fatalf("off %d, want about %d", off, want)
	}
	for what, c := range map[string]*http.Client{"a stranger's chain": client(clockTLS(x509.NewCertPool()), "example.com"), "another name": client(clockTLS(roots), "example.org")} {
		if off, known := checkClock(context.Background(), []transfer{{}}, c, urls); off != 0 || known {
			t.Errorf("%s was believed: %d %v", what, off, known)
		}
	}
	before := asked
	if off, known := checkClock(context.Background(), []transfer{{Dated: true}}, client(clockTLS(roots), "example.com"), urls); off != 0 || !known || asked != before {
		t.Fatalf("the time was known, and it was asked again: %d", off)
	}
}

// The downloads of the freeze test tell the time by themselves.
func TestADownloadTellsTheTime(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", time.Now().Add(-48*time.Hour).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusForbidden) // a refusal has the time too
	}))
	defer server.Close()
	got := fetch(context.Background(), server.Client(), server.URL, 1, 5*time.Second, 5*time.Second)
	if off, known := clockOff([]transfer{got}); !known || off < 48*3600-60 || off > 48*3600+60 {
		t.Fatalf("off %d, known %v", off, known)
	}
}

type answer func(*http.Request) (*http.Response, error)

func (f answer) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The check of the network has the clock in its result: from its downloads, and when they fail, from the other client.
func TestTheCheckTellsTheClock(t *testing.T) {
	dated := func(off time.Duration) *http.Client {
		return &http.Client{Transport: answer(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusForbidden, Body: http.NoBody, Header: http.Header{"Date": {time.Now().Add(-off).UTC().Format(http.TimeFormat)}}}, nil
		})}
	}
	fails := &http.Client{Transport: answer(func(*http.Request) (*http.Response, error) { return nil, io.EOF })}
	for name, c := range map[string]struct {
		load, ask *http.Client
		want      int64
		said      string
	}{
		"the downloads tell it":      {dated(48 * time.Hour), dated(96 * time.Hour), 48 * 3600, "off"},
		"they fail: asked once more": {fails, dated(96 * time.Hour), 96 * 3600, "off"},
		"nobody tells it":            {fails, fails, 0, "unknown"},
		"it is right":                {dated(time.Minute), fails, 0, "ok"},
	} {
		result, beside := &Result{}, false
		if err := NewRunner(Config{}, nil).downloads(context.Background(), result, c.load, c.ask, func() { beside = true }); err != nil || !beside {
			t.Fatalf("%s: %v, beside %v", name, err, beside)
		}
		if off := result.ClockOff - c.want; off < -60 || off > 60 || result.Clock != c.said {
			t.Errorf("%s: %s, off %d, want %s, %d", name, result.Clock, result.ClockOff, c.said, c.want)
		}
	}
}
