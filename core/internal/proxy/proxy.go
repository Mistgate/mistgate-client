// Package proxy is the local SOCKS5 and HTTP proxy: programs on this PC, and with a second switch the devices of the
// home network, reach the internet through the VPN tunnel that is up. Nothing it opens goes out any other way.
//
// What is never written to the log: the password, the logins tried, the clients' addresses, the destinations.
package proxy

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/aside"
	"github.com/mistgate/mistgate-client/core/internal/safe"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

const User = "mistgate"

// Why a port could not be had.
const (
	portBusy     = "port_busy"     // another program listens on it
	portReserved = "port_reserved" // Windows keeps it for itself: nobody listens there and nobody may
)

// Config is what the proxy is given; New fills in nothing that is missing except the optional hooks.
type Config struct {
	Dir      string                                                                // where proxy.json lives
	Settings func() settings.Settings                                              // the current settings
	Dial     func(ctx context.Context, host string, port uint16) (net.Conn, error) // a connection through the tunnel
	Host     func() string                                                         // this machine's home-network address, for display
	Firewall func(ctx context.Context, ports []int) error                          // the Windows Firewall rule lets the home network reach these and no others
	Logger   *slog.Logger
}

// State is the proxy.get object.
type State struct {
	On         bool   `json:"on"`
	LAN        bool   `json:"lan"`
	LocalLogin bool   `json:"local_login"` // this machine needs the login too
	Host       string `json:"host"`
	SocksPort  int    `json:"socks_port"`
	HTTPPort   int    `json:"http_port"`
	User       string `json:"user"`
	Password   string `json:"password"`
	SocksError string `json:"socks_error"` // "", portBusy or portReserved; the other proxy works all the same
	HTTPError  string `json:"http_error"`
	Clients    int    `json:"clients"`
}

type Proxy struct {
	cfg Config
	log *slog.Logger

	// The limits and clocks; tests change them before the first Reload.
	isLocal                func(netip.Addr) bool
	maxConns, maxPerAddr   int
	maxPerLocal            int
	handshake, dialTimeout time.Duration
	idle, halfCloseIdle    time.Duration
	failDelay              time.Duration
	fwAgain                time.Duration
	fails                  failureTable

	ctl sync.Mutex // one Reload, NewPassword or Close at a time; the firewall rule is changed under it
	mu  sync.Mutex // the state below, never held while closing or dialling

	closed     bool
	password   string
	heldFile   bool // the file of the password could not be read yet, see readAgain
	localLogin bool
	doors      [2]door // socks, web
	sessions   map[*session]struct{}
	perAddr    map[netip.Addr]int
	fwKnown    bool
	fwPorts    []int // what the firewall rule lets in

	fwStop  context.CancelFunc // ends a try that the timer began; under mu
	waiting int                // how many are at ctl for the person or the stop; under mu
	fwTimer *time.Timer        // the next try after a failure; under ctl, as fwWait
	fwWait  time.Duration      // how long until it: twice as long each time, 0 when the rule is right
}

const (
	socks = 0
	web   = 1
)

// door is one of the two proxies. Each starts, stops and fails alone.
type door struct {
	want place
	err  string // why it does not listen, though it should
	run  *run
}

// place is where a door listens: nowhere while off.
type place struct {
	on, lan bool
	port    int
}

// run is one start of a door.
type run struct {
	ctx    context.Context
	cancel context.CancelFunc
	ln     net.Listener
	stop   func() // what the door has beside the listener and the connections
}

func New(cfg Config) *Proxy {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	p := &Proxy{
		cfg: cfg, log: logger,
		isLocal: func(address netip.Addr) bool { return address.Unmap().IsLoopback() },
		// ponytail: 64 per address as asked, but the local machine's browsers hold many tunnels open: 256 for loopback
		maxConns: 512, maxPerAddr: 64, maxPerLocal: 256,
		handshake: 10 * time.Second, dialTimeout: 15 * time.Second,
		idle: 5 * time.Minute, halfCloseIdle: 15 * time.Second,
		failDelay: time.Second, fwAgain: time.Minute,
		sessions: make(map[*session]struct{}),
		perAddr:  make(map[netip.Addr]int),
	}
	var err error
	if p.password, err = readPassword(aside.Read, cfg.Dir); err != nil {
		p.heldFile = true
		logger.Warn("local proxy: the password could not be read, nobody can log in for now")
	}
	p.fails.m = make(map[netip.Addr]failure)
	return p
}

// Reload makes the listeners match the settings: it is the one place that starts and stops them, and it is safe to
// call as often as wanted. A door whose place has not changed keeps its connections; one that failed is tried again.
func (p *Proxy) Reload() {
	p.lock()
	defer p.ctl.Unlock()
	p.readAgain()
	p.mu.Lock()
	closed, needPassword := p.closed, p.password == "" && !p.heldFile
	p.mu.Unlock()
	if closed {
		return
	}
	configured := p.cfg.Settings()
	p.mu.Lock()
	asked := configured.ProxyLocalLogin && !p.localLogin
	p.localLogin = configured.ProxyLocalLogin
	var out []*session
	if asked { // what came in without the login goes
		out = p.pick(func(s *session) bool { return !s.loggedIn })
	}
	p.mu.Unlock()
	kill(out)
	if configured.Proxy && needPassword {
		p.createPassword()
	}
	var start []int
	for i, port := range [2]int{configured.ProxySocksPort, configured.ProxyHTTPPort} {
		var want place
		if configured.Proxy {
			want = place{on: true, lan: configured.ProxyLAN, port: port}
		}
		p.mu.Lock()
		same := p.doors[i].want == want && p.doors[i].err == ""
		p.doors[i].want = want
		p.mu.Unlock()
		if !same {
			p.teardown(i) // all that has to go goes first: the two may have changed ports with each other
			start = append(start, i)
		}
	}
	for _, i := range start {
		p.open(i)
	}
	p.fwWait = 0 // only the tries of the timer get rarer
	p.syncFirewall(context.Background())
}

// lock takes ctl. A try of the firewall rule that the timer began gives way: with a stuck firewall it would hold for its 8 s
// the window, which waits 10 s for its answer, or the stop of the service.
func (p *Proxy) lock() {
	p.mu.Lock()
	p.waiting++
	if p.fwStop != nil {
		p.fwStop()
	}
	p.mu.Unlock()
	p.ctl.Lock()
	p.mu.Lock()
	p.waiting--
	p.mu.Unlock()
}

// FreePort finds a port that the door could have now, for one that did not get its own: that same one if it is free by
// now, or the next one up. It is 0 when
// the door listens or is off, and there is nothing to find.
func (p *Proxy) FreePort(name string) (setting string, port int, ok bool) {
	i, setting := socks, "proxy_socks_port"
	switch name {
	case "socks":
	case "http":
		i, setting = web, "proxy_http_port"
	default:
		return "", 0, false
	}
	p.lock()
	defer p.ctl.Unlock()
	p.mu.Lock()
	mine, other := p.doors[i], p.doors[1-i].want.port
	p.mu.Unlock()
	if mine.err == "" {
		return setting, 0, true
	}
	const first, last = 1024, 65535
	for n := range last - first + 1 {
		port := first + (mine.want.port-first+n)%(last-first+1)
		if port == other {
			continue
		}
		if ln, why := bind(mine.want.lan, port); why == "" {
			_ = ln.Close()
			return setting, port, true
		}
	}
	return setting, 0, true
}

// readAgain reads the password that another program held when the service started: until then the proxy is without one,
// which lets nobody log in, and makes no new one, which would leave the other devices with one that is dead.
func (p *Proxy) readAgain() {
	p.mu.Lock()
	held := p.heldFile
	p.mu.Unlock()
	if !held {
		return
	}
	password, err := readPassword(os.ReadFile, p.cfg.Dir)
	if err != nil {
		return
	}
	p.mu.Lock()
	if p.heldFile { // else a new one was made meanwhile
		p.password, p.heldFile = password, false
	}
	p.mu.Unlock()
	if password == "" { // it is gone or damaged after all
		go func() {
			defer safe.Recover("proxy")
			p.Reload() // makes a new one if the proxy is on
		}()
	}
}

// createPassword makes the first password. A disk that will not take it still gives a working proxy until the
// service restarts.
func (p *Proxy) createPassword() {
	password, err := newPassword()
	if err != nil {
		return // no randomness: the proxy stays without a password, and nobody can log in from outside
	}
	if err := writePassword(p.cfg.Dir, password); err != nil {
		p.log.Warn("local proxy: the password could not be saved")
	}
	p.mu.Lock()
	p.password = password
	p.mu.Unlock()
}

// NewPassword replaces the password and drops the connections that needed the old one.
func (p *Proxy) NewPassword() (State, error) {
	p.lock()
	password, err := newPassword()
	if err == nil {
		err = writePassword(p.cfg.Dir, password)
	}
	var out []*session
	if err == nil {
		p.mu.Lock()
		p.password, p.heldFile = password, false
		for s := range p.sessions {
			s.loggedIn = false // it was with the old one
		}
		out = p.pick(func(s *session) bool { return !s.local || p.localLogin })
		p.mu.Unlock()
	}
	p.ctl.Unlock()
	if err != nil {
		return p.State(), errors.New("the new password could not be saved")
	}
	kill(out)
	return p.State(), nil
}

// Close stops everything and takes the firewall rule away.
func (p *Proxy) Close() {
	p.lock()
	defer p.ctl.Unlock()
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.teardown(socks)
	p.teardown(web)
	if p.fwTimer != nil {
		p.fwTimer.Stop()
	}
	if p.cfg.Firewall != nil {
		_ = p.cfg.Firewall(context.Background(), nil)
	}
}

func (p *Proxy) State() State {
	p.readAgain()
	configured := p.cfg.Settings()
	p.mu.Lock()
	var why [2]string
	for i, port := range [2]int{configured.ProxySocksPort, configured.ProxyHTTPPort} {
		if d := p.doors[i]; d.want.port == port { // else Reload has not come to the new port yet
			why[i] = d.err
		}
	}
	state := State{
		On: configured.Proxy, LAN: configured.Proxy && configured.ProxyLAN, LocalLogin: configured.ProxyLocalLogin,
		SocksPort: configured.ProxySocksPort, HTTPPort: configured.ProxyHTTPPort, User: User, Password: p.password,
		SocksError: why[socks], HTTPError: why[web], Clients: len(p.sessions),
	}
	p.mu.Unlock()
	if p.cfg.Host != nil {
		state.Host = p.cfg.Host()
	}
	return state
}

// bind takes a port, on the loopback only, or on every IPv4 address when the home network is allowed. why is "" when it
// was had.
func bind(lan bool, port int) (ln net.Listener, why string) {
	host := "127.0.0.1"
	if lan {
		host = "0.0.0.0" // clients are vetted one by one in admit
	}
	// Asked first: Windows gives the loopback's port to a second program without a word when the first one listens on every
	// address, and what its own clients send there would come to us. When it does refuse, it does so with the error of a
	// reserved port.
	if taken(lan, port) {
		return nil, portBusy
	}
	ln, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
	switch {
	case err == nil:
		return ln, ""
	case keptByWindows(err) && !taken(lan, port): // unless a program has come since we asked
		return nil, portReserved
	}
	return nil, portBusy
}

// open starts a door where it should be.
func (p *Proxy) open(i int) {
	name := [2]string{"socks", "http"}[i]
	p.mu.Lock()
	want := p.doors[i].want
	p.mu.Unlock()
	if !want.on {
		p.log.Info("local proxy off", "proxy", name)
		return
	}
	ln, why := bind(want.lan, want.port)
	if why != "" {
		p.mu.Lock()
		p.doors[i].err = why
		p.mu.Unlock()
		p.log.Warn("local proxy: no port", "proxy", name, "port", want.port, "error", why)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{ctx: ctx, cancel: cancel, ln: ln, stop: func() {}}
	guarded := &admitListener{Listener: ln, p: p, ctx: ctx}
	serve := func() { p.acceptSocks(guarded) }
	if i == web {
		srv, transport := p.newHTTPServer(ctx)
		r.stop = func() { _ = srv.Close(); transport.CloseIdleConnections() }
		serve = func() { _ = srv.Serve(guarded) }
	}
	p.mu.Lock()
	p.doors[i].run = r
	p.mu.Unlock()
	go serve()
	p.log.Info("local proxy on", "proxy", name, "port", want.port, "lan", want.lan)
}

// teardown closes a door and every connection that came through it.
func (p *Proxy) teardown(i int) {
	p.mu.Lock()
	r := p.doors[i].run
	p.doors[i].run, p.doors[i].err = nil, ""
	p.mu.Unlock()
	if r == nil {
		return
	}
	r.cancel() // before the sessions are listed: admit refuses a new one once this is done
	_ = r.ln.Close()
	r.stop()
	p.mu.Lock()
	out := p.pick(func(s *session) bool { return s.ctx == r.ctx })
	p.mu.Unlock()
	kill(out)
}

// withoutLogin says whether a connection that sent no login may go on: from the home network never, from this machine
// unless the person asked for the login there too.
func (p *Proxy) withoutLogin(s *session) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.loggedIn = false // an earlier request of the connection may have had one
	return s.local && !p.localLogin
}

// pick lists the connections that have to go; the caller holds p.mu, so that the list is of the moment of its change, and
// kills them after it.
func (p *Proxy) pick(which func(*session) bool) (list []*session) {
	for s := range p.sessions {
		if which(s) {
			list = append(list, s)
		}
	}
	return list
}

func kill(list []*session) {
	for _, s := range list {
		s.kill()
	}
}

// syncFirewall keeps the rule for the home network at the ports where the proxy listens for it, and no others. The caller
// holds p.ctl.
func (p *Proxy) syncFirewall(ctx context.Context) {
	if p.cfg.Firewall == nil {
		return
	}
	var want []int
	p.mu.Lock()
	for _, d := range p.doors {
		if d.want.lan && d.run != nil {
			want = append(want, d.want.port)
		}
	}
	done := p.fwKnown && slices.Equal(p.fwPorts, want)
	p.mu.Unlock()
	if done {
		return
	}
	if p.fwTimer != nil {
		p.fwTimer.Stop()
	}
	err := p.cfg.Firewall(ctx, want)
	p.mu.Lock()
	p.fwKnown, p.fwPorts = err == nil, want // after a failure nobody knows what the rule says: it is set anew
	p.mu.Unlock()
	if err == nil {
		p.fwWait = 0
	} else {
		// Windows' firewall may only have been slow. Left so until the next change of the settings, an old port stays let in, or
		// the home network stays out although the window says that it is let in.
		if ctx.Err() != nil { // it gave way, which says nothing of the firewall
			p.fwWait = 0
		}
		p.fwWait = min(max(2*p.fwWait, p.fwAgain), 32*p.fwAgain)
		p.fwTimer = time.AfterFunc(p.fwWait, p.firewallAgain)
		p.log.Warn("local proxy: the firewall rule could not be changed", "error", err)
	}
}

func (p *Proxy) firewallAgain() {
	defer safe.Recover("proxy")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.mu.Lock()
	p.fwStop = cancel // whoever comes for ctl from now on ends this try
	p.mu.Unlock()
	p.ctl.Lock()
	defer p.ctl.Unlock()
	p.mu.Lock()
	closed := p.closed
	if p.waiting != 0 { // came for ctl before this try could be ended, and was slower
		cancel()
	}
	p.mu.Unlock()
	if !closed {
		p.syncFirewall(ctx)
	}
}

func (p *Proxy) credsOK(s *session, user, password string) bool {
	p.readAgain()
	p.mu.Lock() // the answer and the mark are one step for a new password and for Reload
	defer p.mu.Unlock()
	expected := p.password
	// both are compared, always
	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(User))
	passwordOK := subtle.ConstantTimeCompare([]byte(password), []byte(expected))
	s.loggedIn = userOK&passwordOK == 1 && expected != ""
	s.unasked = expected == ""
	return s.loggedIn
}

// authFailed answers a wrong login: it is counted against the address (a client in the home network gets a few tries
// a minute, this machine is not locked out of its own proxy) and it is made to wait.
func (p *Proxy) authFailed(s *session) {
	if !s.local && !s.unasked {
		p.fails.add(s.remote, time.Now())
	}
	timer := time.NewTimer(p.failDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-s.ctx.Done():
	}
}

// dial vets the destination, then asks the tunnel; there is no other way out.
func (p *Proxy) dial(ctx context.Context, host string, port uint16) (net.Conn, error) {
	host, err := cleanTarget(host, port)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, p.dialTimeout)
	defer cancel()
	return p.cfg.Dial(ctx, host, port)
}

var quietLog = log.New(io.Discard, "", 0)

// session is an accepted connection, counted and vetted. Close forgets it; kill also closes what it was relaying to.
type session struct {
	net.Conn
	p        *Proxy
	ctx      context.Context // the run's
	remote   netip.Addr
	local    bool
	once     sync.Once
	loggedIn bool // with the password of now; under Proxy.mu
	unasked  bool // the last login met no password: no guess, so it is not counted. The connection's goroutine only
	mu       sync.Mutex
	up       net.Conn
	dead     bool
}

func (s *session) Close() error {
	s.once.Do(func() { s.p.forget(s) })
	return s.Conn.Close()
}

// CloseWrite is the half-close of the client's side of a tunnel.
func (s *session) CloseWrite() error {
	if half, ok := s.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return errors.ErrUnsupported
}

// setUpstream remembers the connection that kill must close too; false if kill came first.
func (s *session) setUpstream(up net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dead {
		return false
	}
	s.up = up
	return true
}

func (s *session) kill() {
	s.mu.Lock()
	s.dead = true
	up := s.up
	s.mu.Unlock()
	if up != nil {
		_ = up.Close()
	}
	_ = s.Close()
}

func (p *Proxy) forget(s *session) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.sessions, s)
	if p.perAddr[s.remote]--; p.perAddr[s.remote] <= 0 {
		delete(p.perAddr, s.remote)
	}
}

// admit decides whether a new connection is served at all; a refused one is closed without a word.
func (p *Proxy) admit(ctx context.Context, raw net.Conn) *session {
	tcp, ok := raw.RemoteAddr().(*net.TCPAddr)
	var remote netip.Addr
	if ok {
		remote, ok = netip.AddrFromSlice(tcp.IP)
	}
	remote = remote.Unmap()
	local := ok && p.isLocal(remote)
	if !ok || !local && (!lanAddr(remote) || p.fails.blocked(remote, time.Now())) {
		_ = raw.Close()
		return nil
	}
	limit := p.maxPerAddr
	if local {
		limit = p.maxPerLocal
	}
	p.mu.Lock()
	if ctx.Err() != nil || len(p.sessions) >= p.maxConns || p.perAddr[remote] >= limit {
		p.mu.Unlock()
		_ = raw.Close()
		return nil
	}
	s := &session{Conn: raw, p: p, ctx: ctx, remote: remote, local: local}
	p.sessions[s] = struct{}{}
	p.perAddr[remote]++
	p.mu.Unlock()
	return s
}

type admitListener struct {
	net.Listener
	p   *Proxy
	ctx context.Context
}

func (l *admitListener) Accept() (net.Conn, error) {
	for {
		raw, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if s := l.p.admit(l.ctx, raw); s != nil {
			return s, nil
		}
	}
}

// failureTable counts wrong logins per address.
type failureTable struct {
	mu sync.Mutex
	m  map[netip.Addr]failure
}

type failure struct {
	n     int
	since time.Time
}

const (
	maxFailures   = 5
	failureWindow = time.Minute
)

func (t *failureTable) blocked(address netip.Addr, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, ok := t.m[address]
	return ok && now.Sub(f.since) < failureWindow && f.n >= maxFailures
}

func (t *failureTable) add(address netip.Addr, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.m) > 256 { // ponytail: swept when it grows, not on a timer; fine for the few addresses of a home
		for key, f := range t.m {
			if now.Sub(f.since) >= failureWindow {
				delete(t.m, key)
			}
		}
	}
	f := t.m[address]
	if f.n == 0 || now.Sub(f.since) >= failureWindow {
		f = failure{since: now}
	}
	f.n++
	t.m[address] = f
}

func (t *failureTable) clear(address netip.Addr) {
	t.mu.Lock()
	delete(t.m, address)
	t.mu.Unlock()
}
