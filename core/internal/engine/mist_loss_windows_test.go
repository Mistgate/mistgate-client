//go:build windows && mistv1

package engine

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.mistgate.app/mistgate/mist/pipe"
	"git.mistgate.app/mistgate/mist/session"
)

// No service, adapter or firewall operations. Only two loopback TLS listeners
// and the same terminal channel the real session manager watches.
func TestMistSessionDoneOnlyAfterBothPathsFail(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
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
	case <-time.After(9 * time.Second):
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
