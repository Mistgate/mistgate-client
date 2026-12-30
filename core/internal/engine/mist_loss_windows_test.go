package engine

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mistgate/mist/pipe"
	"github.com/mistgate/mist/session"
)

// No service, adapter or firewall operations. Only two loopback TLS listeners
// and the same terminal channel the real session manager watches.
func TestMistSessionDoneOnlyAfterBothPathsFail(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	exit := session.NewServer(session.ServerConfig{Dial: func(context.Context, string, string, string) (net.Conn, error) {
		t.Error("unexpected origin dial")
		return nil, net.ErrClosed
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
	o, err := startMist(ctx, mistPaths{urls: []string{a.URL + "/mist/v1", b.URL + "/mist/v1"}}, key, tr)
	if err != nil {
		t.Fatal(err)
	}
	run := &realRun{ctx: ctx, cancel: cancel, tunnel: &realTunnel{}}
	if !run.tunnel.setMist(o) {
		t.Fatal("closed tunnel")
	}
	defer run.tunnel.Close()
	real := &Real{current: run}
	if real.SessionDone() != nil {
		t.Fatal("unverified session was monitored")
	}
	run.dial = o.dialProxy
	done := real.SessionDone()
	if done != o.client.Done() {
		t.Fatal("wrong session channel")
	}
	a.CloseClientConnections()
	a.Close()
	deadline := time.Now().Add(4 * time.Second)
	for {
		if s := o.client.Stats(); s.Connected && s.Epoch == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("backup failed to take over")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-done:
		t.Fatal("successful path change signaled a terminal loss")
	default:
	}
	if done != real.SessionDone() {
		t.Fatal("path change replaced the session channel")
	}
	b.CloseClientConnections()
	b.Close()
	select {
	case <-done:
		if ctx.Err() != nil || real.SessionDone() != done {
			t.Fatal("loss was not attributed to the active session")
		}
	case <-time.After(15 * time.Second): // Mist retries for 12 s before it gives the session up
		t.Fatal("both paths failed without a terminal signal")
	}
	real.current = &realRun{tunnel: &realTunnel{}}
	if real.SessionDone() != nil {
		t.Fatal("a replacement inherited a stale loss")
	}
	real.current = run
	cancel()
	if real.SessionDone() != nil {
		t.Fatal("manual cancellation looked like path loss")
	}
	run.tunnel.Close()
	if real.SessionDone() != nil {
		t.Fatal("closed tunnel remained visible")
	}
}

// A dead server must not hold the first connection for the whole recovery
// budget: automatic selection is waiting to try the next one.
func TestMistStartGivesUpOnDeadServer(t *testing.T) {
	defer func(d time.Duration) { mistStartWait = d }(mistStartWait)
	mistStartWait = 300 * time.Millisecond
	s := httptest.NewUnstartedServer(http.NotFoundHandler())
	s.EnableHTTP2 = true
	s.StartTLS()
	tr := s.Client().Transport.(*http.Transport).Clone()
	url := s.URL + "/mist/v1"
	s.Close()
	started := time.Now()
	o, err := startMist(t.Context(), mistPaths{urls: []string{url}}, strings.Repeat("ef", 32), tr)
	if o != nil || ErrorCode(err) != "no_server_answers" {
		t.Fatalf("got %v", err)
	}
	if d := time.Since(started); d > 3*time.Second {
		t.Fatalf("gave up after %s", d)
	}
}

// Closing a Mist stream waits up to 5 s for its data to be acknowledged. A
// disconnect cancels the run first, and that must release the waiting streams.
func TestMistStopReleasesBlockedClose(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	exit := session.NewServer(session.ServerConfig{Dial: func(context.Context, string, string, string) (net.Conn, error) {
		a, peer := net.Pipe() // an origin that never reads
		t.Cleanup(func() { peer.Close() })
		return a, nil
	}})
	defer exit.Close()
	s := httptest.NewUnstartedServer(pipe.Handler(func(string) (string, bool) { return "fixture", true }, exit.Serve))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	tr := s.Client().Transport.(*http.Transport).Clone()
	o, err := startMist(ctx, mistPaths{urls: []string{s.URL + "/mist/v1"}}, strings.Repeat("ab", 32), tr)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	conn, err := o.dialProxy(ctx, "target.example.test", 443)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("unacknowledged")); err != nil {
		t.Fatal(err)
	}
	s.CloseClientConnections()
	s.Listener.Close()
	closed := make(chan struct{})
	go func() { conn.Close(); close(closed) }()
	select {
	case <-closed:
		t.Fatal("the stream did not wait, the test proves nothing")
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("disconnect waits for a dead server")
	}
}
