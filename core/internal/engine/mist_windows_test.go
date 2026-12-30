package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mist/frame"
	"github.com/mistgate/mist/pipe"
	"github.com/mistgate/mist/session"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// Two real H2 listeners, one exit. The test only dials loopback. Destinations
// are checked in the origin callback, then served by in-memory echo sockets.
func TestMistOutboundRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var opens atomic.Int32
	exit := session.NewServer(session.ServerConfig{Dial: func(_ context.Context, id, network, addr string) (net.Conn, error) {
		if id != "test-device" {
			return nil, errors.New("bad identity")
		}
		switch network + " " + addr {
		case "tcp [2001:db8::2]:443", "tcp target.example.test:443", "udp 192.0.2.2:53":
		default:
			return nil, errors.New("unexpected target")
		}
		opens.Add(1)
		c, peer := net.Pipe()
		go func() { defer peer.Close(); io.Copy(peer, peer) }()
		return c, nil
	}})
	key := strings.Repeat("ba", 32)
	makeServer := func() *httptest.Server {
		mux := http.NewServeMux()
		mux.Handle("/mist/v1", pipe.Handler(func(token string) (string, bool) { return "test-device", token == key }, exit.Serve))
		s := httptest.NewUnstartedServer(mux)
		s.EnableHTTP2 = true
		s.StartTLS()
		t.Cleanup(s.Close)
		return s
	}
	a, b := makeServer(), makeServer()
	defer exit.Close()
	raw, _ := json.Marshal(map[string]any{"urls": []string{a.URL + "/mist/v1", b.URL + "/mist/v1"}, "credential": key, "server_name": "example.com"})
	p, err := profile.ParseMistPath(raw)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := resolveMist(ctx, p, netip.ParseAddr)
	if err != nil {
		t.Fatal(err)
	}
	tr := paths.transport(p.ServerName, func(ctx context.Context, ep netip.AddrPort) (net.Conn, error) {
		if !ep.Addr().IsLoopback() {
			return nil, errors.New("not loopback")
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", ep.String())
	})
	tr.TLSClientConfig.RootCAs = a.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	out, err := startMist(ctx, paths, key, tr)
	if err != nil {
		t.Fatal(err)
	}
	tunnel := &realTunnel{}
	if !tunnel.setMist(out) {
		t.Fatal("outbound unavailable")
	}
	defer tunnel.Close()
	tcp, err := out.DialTCP(ctx, netip.MustParseAddrPort("[2001:db8::2]:443"))
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	byName, err := out.dialProxy(ctx, "target.example.test", 443)
	if err != nil {
		t.Fatal(err)
	}
	defer byName.Close()
	udp, err := out.ListenUDP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	dns := netip.MustParseAddrPort("192.0.2.2:53")
	check := func(step byte) {
		t.Helper()
		payload := bytes.Repeat([]byte{step}, 1472)
		for _, c := range []net.Conn{tcp, byName} {
			if _, err := c.Write(payload); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, len(payload))
			if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, payload) {
				t.Fatalf("TCP step %d: %v", step, err)
			}
		}
		if err := udp.WriteTo(payload, dns); err != nil {
			t.Fatal(err)
		}
		got, from, err := udp.ReadFrom()
		if err != nil || from != dns || !bytes.Equal(got, payload) {
			t.Fatalf("UDP step %d: %v", step, err)
		}
	}
	check(1)
	for i, active := range []*httptest.Server{a, b} {
		active.CloseClientConnections()
		check(byte(i + 2))
		if out.client.Stats().Epoch != uint64(i+2) {
			t.Fatal("path did not switch")
		}
	}
	if opens.Load() != 3 {
		t.Fatal("path switch reopened an origin")
	}
	if err := udp.WriteTo([]byte{1}, netip.MustParseAddrPort("192.0.2.3:53")); err == nil {
		t.Fatal("destination change accepted")
	}
	if err := udp.WriteTo(make([]byte, frame.MaxPacket+1), dns); !errors.Is(err, session.ErrPacket) {
		t.Fatal("oversized datagram accepted")
	}
	tunnel.Close()
	select {
	case <-out.client.Done():
	case <-time.After(time.Second):
		t.Fatal("session survived tunnel close")
	}
}

// A computer keeps far more connections open than the library's default of 64.
func TestMistManyConnections(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	exit := session.NewServer(session.ServerConfig{MaxStreams: 256, Dial: func(context.Context, string, string, string) (net.Conn, error) {
		c, peer := net.Pipe()
		go func() { defer peer.Close(); io.Copy(peer, peer) }()
		return c, nil
	}})
	defer exit.Close()
	key := strings.Repeat("ba", 32)
	s := httptest.NewUnstartedServer(pipe.Handler(func(token string) (string, bool) { return "test-device", token == key }, exit.Serve))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	raw, _ := json.Marshal(map[string]any{"urls": []string{s.URL + "/mist/v1"}, "credential": key, "server_name": "example.com"})
	p, err := profile.ParseMistPath(raw)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := resolveMist(ctx, p, netip.ParseAddr)
	if err != nil {
		t.Fatal(err)
	}
	tr := paths.transport(p.ServerName, func(ctx context.Context, ep netip.AddrPort) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", ep.String())
	})
	tr.TLSClientConfig.RootCAs = s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	out, err := startMist(ctx, paths, key, tr)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	for i := range 200 {
		c, err := out.DialTCP(ctx, netip.MustParseAddrPort("192.0.2.1:443"))
		if err != nil {
			t.Fatalf("connection %d: %v", i+1, err)
		}
		defer c.Close()
		got := []byte{0}
		if _, err := c.Write([]byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(c, got); err != nil || got[0] != byte(i) {
			t.Fatalf("connection %d: echo %v, %v", i+1, got, err)
		}
	}
}

func TestMistPinnedRoutes(t *testing.T) {
	p := &profile.Mist{Paths: []profile.MistPath{
		{Host: "missing.example.test", Port: 443, URL: "https://missing.example.test:443/mist/v1"},
		{Host: "192.0.2.4", Port: 443, URL: "https://192.0.2.4:443/mist/v1"},
	}}
	routes, err := resolveMist(t.Context(), p, netip.ParseAddr)
	if err != nil || len(routes.urls) != 1 || len(routes.all) != 2 || routes.first.String() != "192.0.2.4:443" {
		t.Fatal("failed entry prevented alternate path")
	}
	tr := routes.transport("", func(context.Context, netip.AddrPort) (net.Conn, error) { t.Fatal("unexpected dial"); return nil, nil })
	if _, err := tr.DialContext(t.Context(), "tcp", "other.example.test:443"); err == nil {
		t.Fatal("undeclared address accepted")
	}
	flow, err := (&mistOutbound{}).ListenUDP(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	flow.Close()
	if err := flow.WriteTo([]byte{1}, routes.first); !errors.Is(err, context.Canceled) {
		t.Fatal("sent packet after close")
	}
	if _, _, err := flow.ReadFrom(); !errors.Is(err, context.Canceled) {
		t.Fatal("reader not canceled")
	}
}

func TestMistRejectsUntrustedIdentity(t *testing.T) {
	var attempts atomic.Int32
	s := httptest.NewUnstartedServer(pipe.Handler(func(string) (string, bool) {
		attempts.Add(1)
		return "", false
	}, func(context.Context, string, io.ReadWriteCloser) { t.Error("denied session accepted") }))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	key := strings.Repeat("bc", 32)
	raw, _ := json.Marshal(map[string]any{"urls": []string{s.URL + "/mist/v1"}, "credential": key})
	p, err := profile.ParseMistPath(raw)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := resolveMist(ctx, p, netip.ParseAddr)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		serverName, want string
		authCalls        int32
	}{
		{"wrong.example.test", "cert_rejected", 0},
		{"example.com", "auth_rejected", 1},
	} {
		tr := paths.transport(tt.serverName, func(ctx context.Context, ep netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", ep.String())
		})
		tr.TLSClientConfig.RootCAs = s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
		out, err := startMist(ctx, paths, key, tr)
		if out != nil {
			out.Close()
			t.Fatal("failed handshake opened a session")
		}
		if err == nil || ErrorCode(err) != tt.want || strings.Contains(err.Error(), key) || attempts.Load() != tt.authCalls {
			t.Fatalf("want %s after %d credential checks, got %s after %d checks", tt.want, tt.authCalls, ErrorCode(err), attempts.Load())
		}
	}
}
