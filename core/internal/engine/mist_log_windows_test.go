package engine

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mist/pipe"
	"github.com/mistgate/mist/session"
)

type mistLogBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *mistLogBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *mistLogBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// Loopback only: the first entry goes away, one stream too many is asked for, then the session ends.
func TestMistLogLines(t *testing.T) {
	var out mistLogBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	exit := session.NewServer(session.ServerConfig{MaxStreams: 3, Dial: func(context.Context, string, string, string) (net.Conn, error) {
		a, _ := net.Pipe()
		return a, nil
	}})
	defer exit.Close()
	key := strings.Repeat("cd", 32)
	entry := func() *httptest.Server {
		s := httptest.NewUnstartedServer(pipe.Handler(func(k string) (string, bool) { return "fixture", k == key }, exit.Serve))
		s.EnableHTTP2 = true
		s.StartTLS()
		t.Cleanup(s.Close)
		return s
	}
	a, b := entry(), entry()
	tr := a.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	o, err := startMist(t.Context(), mistPaths{
		all:  []string{"https://missing.example.test:443/mist/v1", a.URL + "/mist/v1", b.URL + "/mist/v1"},
		urls: []string{a.URL + "/mist/v1", b.URL + "/mist/v1"},
	}, key, tr)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := o.ListenUDP(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	open := []io.Closer{flow}
	target := netip.MustParseAddrPort("192.0.2.1:443")
	for i, connect := range []func() (io.Closer, error){
		func() (io.Closer, error) { return o.dialProxy(t.Context(), "example.com", 443) },
		func() (io.Closer, error) { return o.DialTCP(t.Context(), target) },
		func() (io.Closer, error) { return flow, flow.WriteTo([]byte{1}, target) },
	} {
		c, err := connect()
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
		o.log.mu.Lock()
		peak := o.log.peak
		o.log.mu.Unlock()
		if peak != i+1 {
			t.Fatalf("connection %d is not counted: the peak is %d", i+1, peak)
		}
	}
	if _, err := o.dialProxy(t.Context(), "example.com", 443); err == nil {
		t.Fatal("no limit")
	}
	used, other, change := a, b, "2 -> 3"
	if strings.HasSuffix(b.URL, "/"+o.path()) { // a slow machine may start with the second
		used, other, change = b, a, "3 -> 2"
	}
	used.CloseClientConnections()
	used.Close()
	wait := func(want string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !strings.Contains(out.String(), want); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %q in:\n%s", want, out.String())
			}
		}
	}
	wait("Mist: path " + change + " of 3, cause=transport, recovery_ms=")
	for _, c := range open {
		c.Close()
	}
	for end := time.Now().Add(5 * time.Second); o.client.Stats().Streams > 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the connections did not close")
		}
	}
	o.Close()
	wait("peak=3 limit=3 refused=1 minutes=0 ended=true") // the peak is of the whole period, not of its end

	every := mistLogEvery
	mistLogEvery = 20 * time.Millisecond
	defer func() { mistLogEvery = every }()
	o, err = startMist(t.Context(), mistPaths{urls: []string{other.URL + "/mist/v1"}}, key, tr)
	if err != nil {
		t.Fatal(err)
	}
	open = nil
	for range 3 {
		c, err := o.dialProxy(t.Context(), "example.com", 443)
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
	}
	if _, err := o.dialProxy(t.Context(), "example.com", 443); err == nil {
		t.Fatal("no limit")
	}
	wait("peak=3 limit=3 refused=1 minutes=0 ended=false")
	open[0].Close()
	open[1].Close()
	wait("peak=1 limit=3 refused=0 minutes=0 ended=false")
	o.Close()
	wait("refused=0 minutes=0 ended=true")
	if s := out.String(); strings.Contains(s, "127.0.0.1") || strings.Contains(s, "example") || strings.Contains(s, "192.0.2.1") {
		t.Errorf("an address in the log:\n%s", s)
	}
	t.Log("\n" + out.String())
}
