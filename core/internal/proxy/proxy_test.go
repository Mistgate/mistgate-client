package proxy

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// harness is a proxy whose way out is a function of the test: nothing here touches a network but the loopback.
type harness struct {
	t   *testing.T
	p   *Proxy
	dir string

	mu       sync.Mutex
	set      settings.Settings
	dials    []string
	fwCalls  [][]int
	fwErr    error
	fwStuck  func(context.Context) error
	dialFunc func(host string, port uint16) (net.Conn, error)
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, dir: t.TempDir(), set: settings.Settings{Proxy: true}} // the ports are 0: any free one
	h.dialFunc = func(string, uint16) (net.Conn, error) { return echoConn(), nil }
	h.p = New(Config{
		Dir:      h.dir,
		Settings: func() settings.Settings { h.mu.Lock(); defer h.mu.Unlock(); return h.set },
		Dial: func(_ context.Context, host string, port uint16) (net.Conn, error) {
			h.mu.Lock()
			h.dials = append(h.dials, net.JoinHostPort(host, strconv.Itoa(int(port))))
			fn := h.dialFunc
			h.mu.Unlock()
			return fn(host, port)
		},
		Host: func() string { return "192.168.1.5" },
		Firewall: func(ctx context.Context, ports []int) error {
			h.mu.Lock()
			h.fwCalls = append(h.fwCalls, ports)
			err, stuck := h.fwErr, h.fwStuck
			h.mu.Unlock()
			if stuck != nil {
				return stuck(ctx)
			}
			return err
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	h.p.failDelay = 20 * time.Millisecond
	h.p.handshake, h.p.dialTimeout = 3*time.Second, 3*time.Second
	t.Cleanup(h.p.Close)
	return h
}

func (h *harness) start() *harness {
	h.t.Helper()
	h.p.Reload()
	if state := h.p.State(); state.SocksError+state.HTTPError != "" {
		h.t.Fatalf("proxy did not start: %+v", state)
	}
	return h
}

func (h *harness) setSettings(s settings.Settings) {
	h.mu.Lock()
	h.set = s
	h.mu.Unlock()
}

func (h *harness) dialed() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.dials...)
}

func (h *harness) socksAddr() string {
	h.p.mu.Lock()
	defer h.p.mu.Unlock()
	return h.p.doors[socks].run.ln.Addr().String()
}

func (h *harness) httpAddr() string {
	h.p.mu.Lock()
	defer h.p.mu.Unlock()
	return h.p.doors[web].run.ln.Addr().String()
}

func (h *harness) password() string { return h.p.State().Password }

// echoConn is a "target" that sends back what it gets.
func echoConn() net.Conn {
	client, server := net.Pipe()
	go func() {
		_, _ = io.Copy(server, server)
		_ = server.Close()
	}()
	return client
}

func tcp(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	return c
}

func read(t *testing.T, c net.Conn, n int) []byte {
	t.Helper()
	buffer := make([]byte, n)
	if _, err := io.ReadFull(c, buffer); err != nil {
		t.Fatalf("read %d bytes: %v", n, err)
	}
	return buffer
}

// closedSoon: the other side closes without sending anything more.
func closedSoon(t *testing.T, c net.Conn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if n, err := c.Read(make([]byte, 1)); err == nil || n != 0 || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("connection not closed: n=%d err=%v", n, err)
	}
}

// socksOpen does the greeting and, when the proxy picks the login, the login; it returns the method chosen.
func socksOpen(t *testing.T, addr string, methods []byte, user, password string) (net.Conn, byte, bool) {
	t.Helper()
	c := tcp(t, addr)
	_, _ = c.Write(append([]byte{5, byte(len(methods))}, methods...))
	reply := read(t, c, 2)
	if reply[1] != 2 {
		return c, reply[1], false
	}
	login := append([]byte{1, byte(len(user))}, user...)
	login = append(append(login, byte(len(password))), password...)
	_, _ = c.Write(login)
	return c, 2, read(t, c, 2)[1] == 0
}

func socksRequest(t *testing.T, c net.Conn, command byte, host string, port uint16) byte {
	t.Helper()
	request := []byte{5, command, 0}
	if address, err := netip.ParseAddr(host); err == nil {
		if address.Is4() {
			a := address.As4()
			request = append(append(request, 1), a[:]...)
		} else {
			a := address.As16()
			request = append(append(request, 4), a[:]...)
		}
	} else {
		request = append(append(request, 3, byte(len(host))), host...)
	}
	request = append(request, byte(port>>8), byte(port))
	_, _ = c.Write(request)
	return read(t, c, 10)[1]
}

func echoes(t *testing.T, c net.Conn, text string) {
	t.Helper()
	_, _ = c.Write([]byte(text))
	if got := string(read(t, c, len(text))); got != text {
		t.Fatalf("echo = %q, want %q", got, text)
	}
}

func TestSocksConnectByNameAndAddress(t *testing.T) {
	h := newHarness(t).start()
	for _, target := range []struct {
		host string
		want string
	}{
		{"Example.COM", "example.com:443"},
		{"93.184.216.34", "93.184.216.34:443"},
		{"2606:4700::1111", "[2606:4700::1111]:443"},
	} {
		c, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
		if rep := socksRequest(t, c, 1, target.host, 443); rep != 0 {
			t.Fatalf("%s: reply %d", target.host, rep)
		}
		echoes(t, c, "ping through "+target.host)
		dials := h.dialed()
		if got := dials[len(dials)-1]; got != target.want {
			t.Fatalf("dialled %q, want %q", got, target.want)
		}
	}
}

func TestSocksNoTunnelAndRefusals(t *testing.T) {
	h := newHarness(t).start()
	h.mu.Lock()
	h.dialFunc = func(string, uint16) (net.Conn, error) { return nil, engine.ErrNoTunnel }
	h.mu.Unlock()
	c, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
	if rep := socksRequest(t, c, 1, "example.com", 443); rep != 3 {
		t.Fatalf("no VPN: reply %d, want 3", rep)
	}
	// nothing the proxy refuses on its own reaches the tunnel
	before := len(h.dialed())
	for _, host := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.9.9", "0.0.0.0", "224.0.0.1",
		"::1", "fe80::1", "fd00::1", "100.64.0.1", "::ffff:10.0.0.1", "localhost", "router.lan", "printer.local", "intranet", "2130706433", "0x7f.1"} {
		c, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
		if rep := socksRequest(t, c, 1, host, 80); rep != 2 {
			t.Errorf("%s: reply %d, want 2", host, rep)
		}
	}
	if after := len(h.dialed()); after != before {
		t.Fatalf("a refused destination reached the tunnel (%d dials)", after-before)
	}
}

func TestSocksOnlyConnect(t *testing.T) {
	h := newHarness(t).start()
	for _, command := range []byte{2, 3, 9} { // BIND, UDP ASSOCIATE, nonsense
		c, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
		if rep := socksRequest(t, c, command, "example.com", 443); rep != 7 {
			t.Fatalf("command %d: reply %d, want 7", command, rep)
		}
	}
	if len(h.dialed()) != 0 {
		t.Fatal("a refused command dialled")
	}
}

func TestSocksLogin(t *testing.T) {
	h := newHarness(t)
	h.p.isLocal = func(netip.Addr) bool { return false } // every client looks like it is from elsewhere
	h.start()
	password := h.password()

	// no login offered: refused outright
	if _, method, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", ""); method != 0xFF {
		t.Fatalf("method %#x, want 0xFF", method)
	}
	// a wrong password: refused, and not at once
	started := time.Now()
	c, _, ok := socksOpen(t, h.socksAddr(), []byte{0, 2}, User, "wrong-password")
	if ok || time.Since(started) < h.p.failDelay {
		t.Fatalf("wrong password: ok=%v after %v", ok, time.Since(started))
	}
	closedSoon(t, c)
	// a wrong user name with the right password
	if _, _, ok := socksOpen(t, h.socksAddr(), []byte{2}, "root", password); ok {
		t.Fatal("wrong user accepted")
	}
	// the right one
	c, _, ok = socksOpen(t, h.socksAddr(), []byte{0, 2}, User, password)
	if !ok {
		t.Fatal("right login refused")
	}
	if rep := socksRequest(t, c, 1, "example.com", 443); rep != 0 {
		t.Fatalf("reply %d", rep)
	}
	echoes(t, c, "hello")
}

func TestSocksThisMachineNeedsNoLoginButAWrongOneFails(t *testing.T) {
	h := newHarness(t).start()
	if _, method, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", ""); method != 0 {
		t.Fatalf("method %#x, want none", method)
	}
	if _, _, ok := socksOpen(t, h.socksAddr(), []byte{0, 2}, User, "stale-password"); ok {
		t.Fatal("a wrong login from this machine was accepted")
	}
	if _, _, ok := socksOpen(t, h.socksAddr(), []byte{0, 2}, User, h.password()); !ok {
		t.Fatal("the right login from this machine was refused")
	}
	// this machine is never locked out of its own proxy
	for range maxFailures + 2 {
		socksOpen(t, h.socksAddr(), []byte{2}, User, "stale-password")
	}
	if _, method, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", ""); method != 0 {
		t.Fatal("this machine was locked out")
	}
}

func TestLockoutAfterWrongLogins(t *testing.T) {
	h := newHarness(t)
	h.p.isLocal = func(netip.Addr) bool { return false }
	h.p.failDelay = time.Millisecond
	h.start()
	for range maxFailures {
		socksOpen(t, h.socksAddr(), []byte{2}, User, "wrong-password")
	}
	// even the right password is not heard now: the connection is dropped without a word
	c := tcp(t, h.socksAddr())
	_, _ = c.Write([]byte{5, 1, 2})
	closedSoon(t, c)
	// and the same for the HTTP port
	c = tcp(t, h.httpAddr())
	_, _ = c.Write([]byte("GET http://example.com/ HTTP/1.1\r\nHost: example.com\r\n\r\n"))
	closedSoon(t, c)
}

func basic(password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(User+":"+password))
}

func TestHTTPConnect(t *testing.T) {
	h := newHarness(t).start()
	c := tcp(t, h.httpAddr())
	// the first bytes of the tunnel follow the request without waiting for the answer
	_, _ = c.Write([]byte("CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n\r\nearly"))
	reader := bufio.NewReader(c)
	response, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"})
	if err != nil || response.StatusCode != 200 {
		t.Fatalf("CONNECT = %v, %v", response, err)
	}
	got := make([]byte, 5)
	if _, err := io.ReadFull(reader, got); err != nil || string(got) != "early" {
		t.Fatalf("early bytes = %q, %v", got, err)
	}
	_, _ = c.Write([]byte("more"))
	if _, err := io.ReadFull(reader, got[:4]); err != nil || string(got[:4]) != "more" {
		t.Fatalf("echo = %q, %v", got[:4], err)
	}
	if dials := h.dialed(); len(dials) != 1 || dials[0] != "example.com:443" {
		t.Fatalf("dialled %v", dials)
	}
}

func TestHTTPForwardsAPlainRequest(t *testing.T) {
	h := newHarness(t).start()
	seen := make(chan *http.Request, 1)
	h.mu.Lock()
	h.dialFunc = func(string, uint16) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			request, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				return
			}
			seen <- request
			reply := "hello from origin"
			_, _ = io.WriteString(server, "HTTP/1.1 200 OK\r\nContent-Length: 17\r\nConnection: close\r\n\r\n"+reply)
		}()
		return client, nil
	}
	h.mu.Unlock()

	proxyURL := &url.URL{Scheme: "http", Host: h.httpAddr(), User: url.UserPassword(User, h.password())}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}, Timeout: 5 * time.Second}
	request, _ := http.NewRequest("GET", "http://example.com/path?q=1", nil)
	request.Header.Set("X-Mine", "yes")
	request.Header.Set("Proxy-Connection", "keep-alive")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || string(body) != "hello from origin" {
		t.Fatalf("got %d %q", response.StatusCode, body)
	}
	origin := <-seen
	if origin.URL.RequestURI() != "/path?q=1" || origin.Host != "example.com" || origin.Header.Get("X-Mine") != "yes" {
		t.Fatalf("origin saw %s %s Host=%s", origin.Method, origin.URL, origin.Host)
	}
	for _, name := range []string{"Proxy-Authorization", "Proxy-Connection", "Forwarded", "X-Forwarded-For", "Via"} {
		if value := origin.Header.Get(name); value != "" {
			t.Errorf("origin got %s: %s", name, value)
		}
	}
	if dials := h.dialed(); len(dials) != 1 || dials[0] != "example.com:80" {
		t.Fatalf("dialled %v", dials)
	}
}

func TestHTTPLogin(t *testing.T) {
	h := newHarness(t)
	h.p.isLocal = func(netip.Addr) bool { return false }
	h.start()
	ask := func(header string) (int, string) {
		c := tcp(t, h.httpAddr())
		request := "CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n"
		if header != "" {
			request += "Proxy-Authorization: " + header + "\r\n"
		}
		_, _ = c.Write([]byte(request + "\r\n"))
		response, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: "CONNECT"})
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, response.Header.Get("Proxy-Authenticate")
	}
	if status, challenge := ask(""); status != 407 || !strings.HasPrefix(challenge, "Basic") {
		t.Fatalf("no login: %d %q", status, challenge)
	}
	started := time.Now()
	if status, _ := ask(basic("wrong-password")); status != 407 || time.Since(started) < h.p.failDelay {
		t.Fatalf("wrong password: %d after %v", status, time.Since(started))
	}
	if status, _ := ask("Bearer abc"); status != 407 {
		t.Fatalf("other scheme: %d", status)
	}
	if status, _ := ask(basic(h.password())); status != 200 {
		t.Fatalf("right login: %d", status)
	}
}

func TestHTTPThisMachineAndOddRequests(t *testing.T) {
	h := newHarness(t).start()
	roundTrip := func(request string) int {
		c := tcp(t, h.httpAddr())
		_, _ = c.Write([]byte(request))
		response, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode
	}
	// the proxy is not a web server
	if status := roundTrip("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"); status != 400 {
		t.Fatalf("origin-form request: %d, want 400", status)
	}
	// a wrong login from this machine is refused all the same
	if status := roundTrip("GET http://example.com/ HTTP/1.1\r\nHost: example.com\r\nProxy-Authorization: " + basic("stale") + "\r\n\r\n"); status != 407 {
		t.Fatalf("stale login: %d, want 407", status)
	}
	// destinations the proxy will not touch
	for _, request := range []string{
		"GET http://127.0.0.1:8080/ HTTP/1.1\r\nHost: 127.0.0.1:8080\r\n\r\n",
		"GET http://192.168.1.1/ HTTP/1.1\r\nHost: 192.168.1.1\r\n\r\n",
		"CONNECT 10.0.0.1:443 HTTP/1.1\r\nHost: 10.0.0.1:443\r\n\r\n",
		"CONNECT localhost:443 HTTP/1.1\r\nHost: localhost:443\r\n\r\n",
		"CONNECT [::1]:443 HTTP/1.1\r\nHost: [::1]:443\r\n\r\n",
	} {
		if status := roundTrip(request); status != 403 {
			t.Errorf("%q: %d, want 403", strings.SplitN(request, "\r\n", 2)[0], status)
		}
	}
	if len(h.dialed()) != 0 {
		t.Fatal("a refused destination reached the tunnel")
	}
}

func TestHTTPNoTunnel(t *testing.T) {
	h := newHarness(t).start()
	h.mu.Lock()
	h.dialFunc = func(string, uint16) (net.Conn, error) { return nil, engine.ErrNoTunnel }
	h.mu.Unlock()
	for _, request := range []string{
		"CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n\r\n",
		"GET http://example.com/ HTTP/1.1\r\nHost: example.com\r\n\r\n",
	} {
		c := tcp(t, h.httpAddr())
		_, _ = c.Write([]byte(request))
		response, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil || response.StatusCode != 503 {
			t.Fatalf("%q: %v, %v", request[:7], response, err)
		}
	}
}

func TestLimits(t *testing.T) {
	for _, name := range []string{"total", "per address"} {
		h := newHarness(t)
		if name == "total" {
			h.p.maxConns = 2
		} else {
			h.p.isLocal = func(netip.Addr) bool { return false }
			h.p.maxPerAddr = 2
		}
		h.start()
		// two clients that say nothing hold two places
		first, _ := tcp(t, h.socksAddr()), tcp(t, h.httpAddr())
		waitClients(t, h, 2)
		closedSoon(t, tcp(t, h.socksAddr()))
		closedSoon(t, tcp(t, h.httpAddr()))
		// a place is free again once a client goes
		_ = first.Close()
		waitClients(t, h, 1)
		c, _, _ := socksOpen(t, h.socksAddr(), []byte{0, 2}, User, h.password())
		if rep := socksRequest(t, c, 1, "example.com", 443); rep != 0 {
			t.Fatalf("%s: reply %d after a place was freed", name, rep)
		}
		h.p.Close()
	}
}

func waitClients(t *testing.T, h *harness, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for h.p.State().Clients != want {
		if time.Now().After(deadline) {
			t.Fatalf("clients = %d, want %d", h.p.State().Clients, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestNewPasswordCutsConnectionsFromElsewhere(t *testing.T) {
	h := newHarness(t)
	var thisMachine atomic.Bool
	thisMachine.Store(true)
	h.p.isLocal = func(netip.Addr) bool { return thisMachine.Load() }
	h.start()
	old := h.password()

	here, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
	if rep := socksRequest(t, here, 1, "example.com", 443); rep != 0 {
		t.Fatalf("reply %d", rep)
	}
	thisMachine.Store(false)
	away, _, ok := socksOpen(t, h.socksAddr(), []byte{2}, User, old)
	if !ok || socksRequest(t, away, 1, "example.org", 443) != 0 {
		t.Fatal("could not open the remote tunnel")
	}
	echoes(t, here, "a")
	echoes(t, away, "b")

	state, err := h.p.NewPassword()
	if err != nil || state.Password == old || len(state.Password) != passwordLength {
		t.Fatalf("NewPassword() = %+v, %v", state, err)
	}
	closedSoon(t, away)
	echoes(t, here, "still here")
	// the old password is dead, the new one works
	if _, _, ok := socksOpen(t, h.socksAddr(), []byte{2}, User, old); ok {
		t.Fatal("the old password still works")
	}
	if _, _, ok := socksOpen(t, h.socksAddr(), []byte{2}, User, state.Password); !ok {
		t.Fatal("the new password does not work")
	}
	if saved, _ := readPassword(os.ReadFile, h.dir); saved != state.Password {
		t.Fatal("the new password was not saved")
	}
}

// httpAsk sends a request on an open connection and returns the status; login "" sends none.
func httpAsk(t *testing.T, c net.Conn, reader *bufio.Reader, line, login string) int {
	t.Helper()
	request := line + " HTTP/1.1\r\nHost: example.com\r\n"
	if login != "" {
		request += "Proxy-Authorization: " + login + "\r\n"
	}
	_, _ = c.Write([]byte(request + "\r\n"))
	method, _, _ := strings.Cut(line, " ")
	response, err := http.ReadResponse(reader, &http.Request{Method: method})
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 {
		_, _ = io.Copy(io.Discard, response.Body)
	}
	return response.StatusCode
}

func TestThisMachineNeedsTheLoginWhenAsked(t *testing.T) {
	const connect = "CONNECT example.com:443"
	h := newHarness(t).start()
	password := h.password()
	socksTunnel := func(methods []byte) net.Conn {
		t.Helper()
		c, _, _ := socksOpen(t, h.socksAddr(), methods, User, password)
		if rep := socksRequest(t, c, 1, "example.com", 443); rep != 0 {
			t.Fatalf("reply %d", rep)
		}
		echoes(t, c, "a")
		return c
	}
	httpTunnel := func(login string) net.Conn {
		t.Helper()
		c := tcp(t, h.httpAddr())
		if status := httpAsk(t, c, bufio.NewReader(c), connect, login); status != 200 {
			t.Fatalf("CONNECT = %d", status)
		}
		echoes(t, c, "a")
		return c
	}
	without := []net.Conn{socksTunnel([]byte{0}), httpTunnel("")}
	with := []net.Conn{socksTunnel([]byte{0, 2}), httpTunnel(basic(password))}
	// one that has not said yet whether it has a login, and one whose last request had none
	silent, mixed := tcp(t, h.socksAddr()), tcp(t, h.httpAddr())
	reader := bufio.NewReader(mixed)
	httpAsk(t, mixed, reader, "GET /", basic(password))
	httpAsk(t, mixed, reader, "GET /", "")
	// and one whose last request had something that is no login
	garbled := tcp(t, h.httpAddr())
	reader = bufio.NewReader(garbled)
	httpAsk(t, garbled, reader, "GET /", basic(password))
	if status := httpAsk(t, garbled, reader, "GET /", "Basic ?"); status != 407 {
		t.Fatalf("a garbled login = %d", status)
	}
	waitClients(t, h, 7)

	h.setSettings(settings.Settings{Proxy: true, ProxyLocalLogin: true})
	h.p.Reload()
	if !h.p.State().LocalLogin {
		t.Fatal("proxy.get does not say it")
	}
	for _, c := range append(without, silent, mixed, garbled) {
		closedSoon(t, c)
	}
	for _, c := range with {
		echoes(t, c, "still here")
	}

	dials := len(h.dialed())
	if _, method, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", ""); method != 0xFF {
		t.Fatalf("SOCKS without a login: method %#x", method)
	}
	if _, _, ok := socksOpen(t, h.socksAddr(), []byte{0, 2}, User, "wrong-password"); ok {
		t.Fatal("SOCKS took a wrong password")
	}
	for _, line := range []string{connect, "GET http://example.com/"} {
		for _, login := range []string{"", basic("wrong-password")} {
			c := tcp(t, h.httpAddr())
			if status := httpAsk(t, c, bufio.NewReader(c), line, login); status != 407 {
				t.Fatalf("%s, login %q = %d", line, login, status)
			}
		}
	}
	if len(h.dialed()) != dials {
		t.Fatal("a request without the login went out")
	}
	// a program with an old password is not locked out: the right one works at once
	for range maxFailures {
		socksOpen(t, h.socksAddr(), []byte{2}, User, "wrong-password")
	}
	socksTunnel([]byte{2})

	// a new password ends what the old one had opened
	state, err := h.p.NewPassword()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range with {
		closedSoon(t, c)
	}
	password = state.Password
	again := httpTunnel(basic(password))

	// switched off: nobody is cut, and no login is needed
	h.setSettings(settings.Settings{Proxy: true})
	h.p.Reload()
	echoes(t, again, "still here")
	socksTunnel([]byte{0})
}

// A login with a password that is no more is none: the tunnels it opened end when the login begins to be needed here.
func TestAnOldLoginEndsWhenThisMachineNeedsOne(t *testing.T) {
	h := newHarness(t).start()
	old := h.password()
	overSocks, _, _ := socksOpen(t, h.socksAddr(), []byte{2}, User, old)
	if rep := socksRequest(t, overSocks, 1, "example.com", 443); rep != 0 {
		t.Fatalf("reply %d", rep)
	}
	overHTTP := tcp(t, h.httpAddr())
	if status := httpAsk(t, overHTTP, bufio.NewReader(overHTTP), "CONNECT example.com:443", basic(old)); status != 200 {
		t.Fatalf("CONNECT = %d", status)
	}
	if _, err := h.p.NewPassword(); err != nil {
		t.Fatal(err)
	}
	echoes(t, overSocks, "not needed here yet")
	echoes(t, overHTTP, "not needed here yet")
	h.setSettings(settings.Settings{Proxy: true, ProxyLocalLogin: true})
	h.p.Reload()
	closedSoon(t, overSocks)
	closedSoon(t, overHTTP)
}

// Programs that send the login with every request are not cut, whenever the setting is switched.
func TestSwitchingNeverCutsALogin(t *testing.T) {
	h := newHarness(t).start()
	login := basic(h.password())
	const programs = 4
	done, failed := make(chan struct{}), make(chan error, programs)
	for range programs {
		c := tcp(t, h.httpAddr())
		reader := bufio.NewReader(c)
		// a request to the proxy itself: 400 is past the login, 407 is not
		if status := httpAsk(t, c, reader, "GET /", login); status != 400 {
			t.Fatalf("status %d", status)
		}
		go func() {
			for {
				select {
				case <-done:
					failed <- nil
					return
				default:
				}
				_, _ = c.Write([]byte("GET / HTTP/1.1\r\nHost: example.com\r\nProxy-Authorization: " + login + "\r\n\r\n"))
				response, err := http.ReadResponse(reader, nil)
				if err == nil {
					_, err = io.Copy(io.Discard, response.Body)
				}
				if err == nil && response.StatusCode != 400 {
					err = errors.New(response.Status)
				}
				if err != nil {
					failed <- err
					return
				}
			}
		}()
	}
	for began, on := time.Now(), true; time.Since(began) < time.Second; on = !on {
		h.setSettings(settings.Settings{Proxy: true, ProxyLocalLogin: on})
		h.p.Reload()
	}
	close(done)
	for range programs {
		if err := <-failed; err != nil {
			t.Error(err)
		}
	}
}

// While there is no password at all, an empty one is not it.
func TestNoPasswordLetsNobodyIn(t *testing.T) {
	h := newHarness(t)
	h.setSettings(settings.Settings{Proxy: true, ProxyLocalLogin: true})
	h.start()
	h.p.mu.Lock()
	h.p.password = ""
	h.p.mu.Unlock()
	c := tcp(t, h.httpAddr())
	if status := httpAsk(t, c, bufio.NewReader(c), "CONNECT example.com:443", basic("")); status != 407 {
		t.Fatalf("status %d", status)
	}
}

// The setting is there before the first connection, not after it.
func TestTheLoginIsNeededFromTheStart(t *testing.T) {
	h := newHarness(t)
	h.setSettings(settings.Settings{Proxy: true, ProxyLocalLogin: true})
	h.start()
	if _, method, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", ""); method != 0xFF {
		t.Fatalf("method %#x", method)
	}
}

func TestPasswordFile(t *testing.T) {
	h := newHarness(t)
	h.setSettings(settings.Settings{})
	h.p.Reload()
	if _, err := os.Stat(filepath.Join(h.dir, passwordFile)); err == nil {
		t.Fatal("a password was made before the proxy was ever on")
	}
	if h.password() != "" {
		t.Fatal("password before first enable")
	}
	h.setSettings(settings.Settings{Proxy: true})
	h.p.Reload()
	password := h.password()
	if len(password) != passwordLength || strings.ContainsAny(password, "0O1lI") || strings.Trim(password, passwordAlphabet) != "" {
		t.Fatalf("password %q is not 16 characters of the alphabet", password)
	}
	data, err := os.ReadFile(filepath.Join(h.dir, passwordFile))
	if err != nil || string(data) != `{"password":"`+password+`"}` {
		t.Fatalf("file = %q, %v", data, err)
	}
	// off and on again, and a new process: the same password
	h.setSettings(settings.Settings{})
	h.p.Reload()
	h.setSettings(settings.Settings{Proxy: true})
	h.p.Reload()
	again := New(Config{Dir: h.dir, Settings: func() settings.Settings { return settings.Settings{} }})
	if h.password() != password || again.State().Password != password {
		t.Fatal("the password changed")
	}
	// a broken file starts a new one
	_ = os.WriteFile(filepath.Join(h.dir, passwordFile), []byte("{"), 0600)
	if New(Config{Dir: h.dir, Settings: func() settings.Settings { return settings.Settings{} }}).State().Password != "" {
		t.Fatal("a broken file gave a password")
	}
}

func TestReloadFollowsTheSettings(t *testing.T) {
	h := newHarness(t)
	h.setSettings(settings.Settings{})
	h.p.Reload()
	if state := h.p.State(); state.On || state.SocksError+state.HTTPError != "" || state.Host != "192.168.1.5" || state.User != User {
		t.Fatalf("state = %+v", state)
	}
	h.p.mu.Lock()
	listening := h.p.doors[socks].run != nil || h.p.doors[web].run != nil
	h.p.mu.Unlock()
	if listening {
		t.Fatal("listening while off")
	}
	// proxy_lan alone does nothing
	h.setSettings(settings.Settings{ProxyLAN: true})
	h.p.Reload()
	if state := h.p.State(); state.On || state.LAN {
		t.Fatalf("state = %+v", state)
	}

	h.setSettings(settings.Settings{Proxy: true})
	h.p.Reload()
	addr := h.socksAddr()
	echoOK := func() {
		c, _, _ := socksOpen(t, addr, []byte{0}, "", "")
		if socksRequest(t, c, 1, "example.com", 443) != 0 {
			t.Fatal("no tunnel")
		}
	}
	echoOK()
	if state := h.p.State(); !state.On || state.LAN {
		t.Fatalf("state = %+v", state)
	}

	h.setSettings(settings.Settings{Proxy: true, ProxyLAN: true})
	h.p.Reload()
	if state := h.p.State(); !state.LAN {
		t.Fatalf("state = %+v", state)
	}
	addr = h.socksAddr()
	if !strings.HasPrefix(addr, "0.0.0.0:") {
		t.Fatalf("home network on, listening on %s", addr)
	}
	addr = strings.Replace(addr, "0.0.0.0", "127.0.0.1", 1)
	echoOK()

	h.setSettings(settings.Settings{})
	h.p.Reload()
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Fatal("still listening after off")
	}
	h.mu.Lock()
	calls := h.fwCalls
	h.mu.Unlock()
	// the rule is set up once on the first Reload, added for the home network, taken away again: never repeated
	if want := [][]int{nil, {0, 0}, nil}; !slices.EqualFunc(calls, want, slices.Equal) {
		t.Fatalf("firewall calls = %v, want %v", calls, want)
	}
}

func TestIdleTunnelIsClosed(t *testing.T) {
	h := newHarness(t)
	h.p.idle = 150 * time.Millisecond
	h.start()
	c, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
	if socksRequest(t, c, 1, "example.com", 443) != 0 {
		t.Fatal("no tunnel")
	}
	// talking keeps it open past the idle time
	for range 4 {
		time.Sleep(60 * time.Millisecond)
		echoes(t, c, "x")
	}
	closedSoon(t, c)
}

func TestHalfClose(t *testing.T) {
	// a target that answers only after it has seen the end of the request
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		data, _ := io.ReadAll(conn)
		_, _ = conn.Write(append([]byte("answer to: "), data...))
	}()
	h := newHarness(t).start()
	h.mu.Lock()
	h.dialFunc = func(string, uint16) (net.Conn, error) { return net.Dial("tcp", ln.Addr().String()) }
	h.mu.Unlock()
	c, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
	if socksRequest(t, c, 1, "example.com", 80) != 0 {
		t.Fatal("no tunnel")
	}
	_, _ = c.Write([]byte("request"))
	_ = c.(*net.TCPConn).CloseWrite()
	got, err := io.ReadAll(c)
	if err != nil || string(got) != "answer to: request" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// tunnelTo is a client's connection through the proxy to a target of its own.
func tunnelTo(t *testing.T, h *harness, target func(*net.TCPConn)) *net.TCPConn {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		if conn, err := ln.Accept(); err == nil {
			target(conn.(*net.TCPConn))
		}
	}()
	h.start()
	h.mu.Lock()
	h.dialFunc = func(string, uint16) (net.Conn, error) { return net.Dial("tcp", ln.Addr().String()) }
	h.mu.Unlock()
	c, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
	if socksRequest(t, c, 1, "example.com", 80) != 0 {
		t.Fatal("no tunnel")
	}
	return c.(*net.TCPConn)
}

// A client that does not answer the target's end with its own keeps the tunnel for halfCloseIdle, not for idle.
func TestTargetsEndIsNotHeld(t *testing.T) {
	h := newHarness(t)
	h.p.idle, h.p.halfCloseIdle = time.Hour, 100*time.Millisecond
	c := tunnelTo(t, h, func(conn *net.TCPConn) { _ = conn.CloseWrite() })
	defer c.Close()
	closedSoon(t, c)
	waitClients(t, h, 0)
}

// After the target's end the client may still send, for longer than the limit.
func TestUploadGoesOnAfterTheTargetsEnd(t *testing.T) {
	h := newHarness(t)
	h.p.idle, h.p.halfCloseIdle = time.Hour, time.Second
	got := make(chan int, 1)
	c := tunnelTo(t, h, func(conn *net.TCPConn) {
		defer conn.Close()
		_ = conn.CloseWrite()
		data, _ := io.ReadAll(conn)
		got <- len(data)
	})
	defer c.Close()
	closedSoon(t, c)
	for range 12 {
		time.Sleep(125 * time.Millisecond)
		if _, err := c.Write([]byte("x")); err != nil {
			t.Fatalf("the tunnel was closed during an upload: %v", err)
		}
	}
	_ = c.CloseWrite()
	select {
	case n := <-got:
		if n != 12 {
			t.Fatalf("the target got %d bytes of 12", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the target did not see the end")
	}
}

// The client's end is another matter: the target may take its time to answer.
func TestAnswerAfterTheClientsEndMayBeLate(t *testing.T) {
	h := newHarness(t)
	h.p.idle, h.p.halfCloseIdle = time.Hour, 100*time.Millisecond
	c := tunnelTo(t, h, func(conn *net.TCPConn) {
		defer conn.Close()
		_, _ = io.ReadAll(conn)
		time.Sleep(500 * time.Millisecond)
		_, _ = conn.Write([]byte("late"))
	})
	_ = c.CloseWrite()
	if got, err := io.ReadAll(c); err != nil || string(got) != "late" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// slowTarget has ended its side and takes the first write after a while.
type slowTarget struct {
	net.Conn
	wait  time.Duration
	taken atomic.Int64
}

func (s *slowTarget) Read([]byte) (int, error) { return 0, io.EOF }
func (s *slowTarget) CloseWrite() error        { return nil }
func (s *slowTarget) Close() error             { return nil }
func (s *slowTarget) Write(b []byte) (int, error) {
	time.Sleep(s.wait)
	s.taken.Add(int64(len(b)))
	return len(b), nil
}

func TestAWaitingWriteIsNotQuiet(t *testing.T) {
	h := newHarness(t)
	h.p.idle, h.p.halfCloseIdle = time.Hour, 600*time.Millisecond
	client, program := net.Pipe()
	target := &slowTarget{wait: 1300 * time.Millisecond}
	over := make(chan struct{})
	go func() { h.p.relay(client, target); close(over) }()
	for range 2 {
		if _, err := program.Write([]byte("x")); err != nil {
			t.Fatalf("the tunnel was closed during a write: %v", err)
		}
	}
	select { // and quiet after it
	case <-over:
	case <-time.After(5 * time.Second):
		t.Fatal("the tunnel is still open")
	}
	if n := target.taken.Load(); n != 2 {
		t.Fatalf("the target took %d of 2", n)
	}
}

// A write has all of idle for itself, though it begins after a long silence.
func TestALateWriteHasItsOwnTime(t *testing.T) {
	h := newHarness(t)
	h.p.idle, h.p.halfCloseIdle = 1600*time.Millisecond, 1600*time.Millisecond
	client, program := net.Pipe()
	target := &slowTarget{wait: 1100 * time.Millisecond}
	over := make(chan struct{})
	go func() { h.p.relay(client, target); close(over) }()
	time.Sleep(time.Second)
	for range 2 {
		if _, err := program.Write([]byte("x")); err != nil {
			t.Fatalf("the tunnel was closed during a write: %v", err)
		}
	}
	_ = program.Close()
	<-over
}

// The silence after a long write is counted from its end.
func TestALongWriteEndsNow(t *testing.T) {
	moved := &movement{start: time.Now()}
	_, _ = touchWriter{Conn: &slowTarget{wait: 500 * time.Millisecond}, moved: moved}.Write([]byte("x"))
	if quiet := moved.quiet(); quiet >= 500*time.Millisecond {
		t.Fatalf("quiet for %v right after a write", quiet)
	}
}

func TestTargetClosingEndsTheClient(t *testing.T) {
	h := newHarness(t).start()
	h.mu.Lock()
	h.dialFunc = func(string, uint16) (net.Conn, error) {
		client, server := net.Pipe()
		go func() { _ = server.Close() }()
		return client, nil
	}
	h.mu.Unlock()
	c, _, _ := socksOpen(t, h.socksAddr(), []byte{0}, "", "")
	socksRequest(t, c, 1, "example.com", 80)
	closedSoon(t, c) // the target's end of data reaches the client as an end of data...
	_ = c.Close()    // ...and a client that answers with a close frees the place
	waitClients(t, h, 0)
}

func TestDestinationPolicy(t *testing.T) {
	for text, want := range map[string]bool{
		"1.1.1.1": true, "8.8.8.8": true, "93.184.216.34": true, "2606:4700::1111": true, "::ffff:8.8.8.8": true,
		"127.0.0.1": false, "127.5.5.5": false, "0.0.0.0": false, "10.0.0.1": false, "172.31.255.1": false, "192.168.0.1": false,
		"169.254.1.1": false, "224.0.0.251": false, "255.255.255.255": false, "100.100.100.100": false, "198.18.0.1": false,
		"::": false, "::1": false, "fe80::1": false, "fc00::1": false, "ff02::1": false, "2002:a00:1::": false, "64:ff9b::a00:1": false,
		"::ffff:127.0.0.1": false, "fe80::1%eth0": false,
	} {
		address, err := netip.ParseAddr(text)
		if err != nil {
			t.Fatal(text, err)
		}
		if got := AllowedAddr(address); got != want {
			t.Errorf("AllowedAddr(%s) = %v, want %v", text, got, want)
		}
	}
	for host, want := range map[string]bool{
		"example.com": true, "a.b.example.co.uk": true, "xn--80ak6aa92e.com": true, "my_host.example.org": true, "Example.COM.": true,
		"localhost": false, "foo.localhost": false, "printer.local": false, "nas.lan": false, "x.internal": false, "single": false,
		"a..b.com": false, "-a.com": false, "a.com-": false, "exa mple.com": false, "пример.рф": false, "1.2.3": false,
		"127.1": false, "0x7f.0.0.1": false, "2130706433": false, "a.b.123": false, "": false,
	} {
		_, err := cleanTarget(host, 443)
		if (err == nil) != want {
			t.Errorf("cleanTarget(%q) = %v, want ok=%v", host, err, want)
		}
	}
	if _, err := cleanTarget("example.com", 0); err == nil {
		t.Error("port 0 allowed")
	}
	for text, want := range map[string]bool{"127.0.0.1": true, "10.2.3.4": true, "192.168.1.9": true, "172.20.0.1": true, "169.254.3.3": true,
		"8.8.8.8": false, "172.32.0.1": false, "100.64.0.1": false} {
		if got := lanAddr(netip.MustParseAddr(text)); got != want {
			t.Errorf("lanAddr(%s) = %v, want %v", text, got, want)
		}
	}
}

// A password that cannot be read at the start is not made anew, which would shut out the devices that have it: nobody can
// log in until it can be read, and then the old one works, without a press.
func TestAPasswordThatIsHeldAtTheStart(t *testing.T) {
	h := newHarness(t).start()
	old, cfg := h.p.State().Password, h.p.cfg
	h.p.Close()
	path := filepath.Join(h.dir, passwordFile)
	if err := errors.Join(os.Rename(path, path+"-away"), os.Mkdir(path, 0700)); err != nil { // nobody can read a directory
		t.Fatal(err)
	}
	h.p = New(cfg)
	h.p.failDelay = 20 * time.Millisecond
	h.p.isLocal = func(netip.Addr) bool { return false } // a TV, which is shut out for a minute after five wrong logins
	t.Cleanup(h.p.Close)
	h.start()
	if state := h.p.State(); state.Password != "" {
		t.Fatal("a new password was made")
	}
	for _, password := range []string{old, "", old, old, old, old} {
		if _, _, ok := socksOpen(t, h.socksAddr(), []byte{2}, User, password); ok {
			t.Fatalf("a login without a password in force (%d signs)", len(password))
		}
	}
	if err := errors.Join(os.Remove(path), os.Rename(path+"-away", path)); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := socksOpen(t, h.socksAddr(), []byte{2}, User, old); !ok {
		t.Fatal("the old password does not work")
	}
	if h.p.State().Password != old {
		t.Fatal("another password is shown")
	}
}

// Damaged after all, when it can be read: a new one is made then, not at the next change of a setting.
func TestAPasswordThatWasHeldAndIsDamaged(t *testing.T) {
	h := newHarness(t)
	h.p.mu.Lock()
	h.p.heldFile = true
	h.p.mu.Unlock()
	if err := os.WriteFile(filepath.Join(h.dir, passwordFile), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(10 * time.Second); h.p.State().Password == ""; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("no password")
		}
	}
}
