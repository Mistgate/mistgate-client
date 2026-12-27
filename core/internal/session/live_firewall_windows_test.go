//go:build windows && livefw

// The kill switch on the real Windows firewall, counted in packets: .github/workflows/live-firewall.yml. Never on a
// person's PC: it closes the network of the whole machine again and again, installs a driver and runs as a service.
//
// Three parts of one program, each a test of its own:
//   - TestLiveFirewall runs as a Windows service (only a service is let through by the firewall rules, as the real one):
//     the real session and engine, with a Hysteria2 server of its own that takes the key, refuses it or is silent, and an
//     AmneziaWG server that takes the key or is silent;
//   - TestLiveProbe runs beside it as an ordinary program and sends all the time to an address nobody has
//     (documentation, RFC 5737 and 3849): what leaves the network card is seen, and reaches no one;
//   - TestLiveCount reads what pktmon saw on the network cards and holds it against the phases of the first part.
//
// A phase that must be empty proves nothing by itself, so there are phases that must not be.

package session

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/server"
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
	rules "github.com/mistgate/mistgate-client/core/internal/firewall"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

var liveDir = flag.String("live.dir", "", "the folder of the live firewall check")

const (
	liveV4 = "192.0.2.77"
	liveV6 = "2001:db8::77"
)

func TestMain(m *testing.M) {
	flag.Parse()
	if service, err := svc.IsWindowsService(); err != nil || !service {
		os.Exit(m.Run())
	}
	out, err := os.Create(filepath.Join(*liveDir, "service.log"))
	if err != nil {
		os.Exit(2)
	}
	os.Stdout, os.Stderr = out, out
	slog.SetDefault(slog.New(slog.NewTextHandler(out, nil)))
	_ = svc.Run("MistgateLive", liveService{m})
}

type liveService struct{ m *testing.M }

func (s liveService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	done := make(chan int, 1)
	go func() { done <- s.m.Run() }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop}
	for {
		select {
		case code := <-done:
			_ = os.WriteFile(filepath.Join(*liveDir, "done"), []byte(strconv.Itoa(code)), 0600)
			return false, 0
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				status <- request.CurrentStatus
			case svc.Stop:
				return false, 0 // the process ends, and its firewall rules with it
			}
		}
	}
}

// livePhase is a stretch of time and what may leave the network card in it: "none", "some", "" for the record only, or
// "closing": it begins with the order to close the network, which takes liveClosing at most; then nothing may.
type livePhase struct {
	Name     string
	Want     string
	From, To int64 // unix nanoseconds
	Shut     int64 // closing: when the service had the rules in place
}

const (
	liveClosing = 100 * time.Millisecond
	liveClock   = time.Millisecond // how well the times of pktmon and ours can be compared, see liveDrift
)

// liveServer is the Hysteria2 server of the check. It sends nothing on: what comes out of the tunnel ends in it.
type liveServer struct {
	t    *testing.T
	tls  server.TLSConfig
	addr *net.UDPAddr
	stop func()
}

type liveAuth bool

func (a liveAuth) Authenticate(net.Addr, string, uint64) (bool, string) { return bool(a), "person" }

type liveSink struct{}

// liveDeaf: the server takes the key and answers no connection, so an attempt stays at its last step, with its adapter there.
var liveDeaf atomic.Bool

func (liveSink) TCP(string) (net.Conn, error) {
	for liveDeaf.Load() {
		time.Sleep(50 * time.Millisecond)
	}
	near, far := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, far); _ = far.Close() }()
	return near, nil
}
func (liveSink) UDP(string) (server.UDPConn, error) {
	return &liveSinkUDP{done: make(chan struct{})}, nil
}
func (liveSink) CheckUDP(string) error { return nil }

type liveSinkUDP struct {
	done   chan struct{}
	closed atomic.Bool
}

func (c *liveSinkUDP) ReadFrom([]byte) (int, string, error)    { <-c.done; return 0, "", net.ErrClosed }
func (c *liveSinkUDP) WriteTo(b []byte, _ string) (int, error) { return len(b), nil }
func (c *liveSinkUDP) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		close(c.done)
	}
	return nil
}

func newLiveServer(t *testing.T) *liveServer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	s := &liveServer{t: t, stop: func() {}, addr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: 24443},
		tls: server.TLSConfig{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}}
	t.Cleanup(func() { s.stop() })
	return s
}

func (s *liveServer) listen() *net.UDPConn {
	s.t.Helper()
	s.stop()
	var err error
	for range 50 {
		var socket *net.UDPConn
		if socket, err = net.ListenUDP("udp4", s.addr); err == nil {
			return socket
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.t.Fatal("the server's port: ", err)
	return nil
}

// up starts the server anew: it takes the key or refuses it. The connections of the one before are lost.
func (s *liveServer) up(accept bool) {
	s.t.Helper()
	socket := s.listen()
	srv, err := server.NewServer(&server.Config{TLSConfig: s.tls, QUICConfig: server.QUICConfig{MaxIdleTimeout: 4 * time.Second},
		Conn: socket, Outbound: liveSink{}, Authenticator: liveAuth(accept)})
	if err != nil {
		s.t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	s.stop = func() { _ = srv.Close(); _ = socket.Close() }
}

// silent takes the packets and never answers.
func (s *liveServer) silent() {
	s.t.Helper()
	socket := s.listen()
	s.stop = func() { _ = socket.Close() }
}

// liveEngine is the real engine, a count of its attempts, and the times of the first closing since shutAgain.
type liveEngine struct {
	*engine.Real
	starts      atomic.Int64
	asked, shut atomic.Int64
}

func (e *liveEngine) shutAgain() { e.asked.Store(0); e.shut.Store(0) }

func (e *liveEngine) Hold() bool {
	e.asked.CompareAndSwap(0, time.Now().UnixNano())
	ok := e.Real.Hold()
	if ok {
		e.shut.CompareAndSwap(0, time.Now().UnixNano())
	}
	return ok
}

func (e *liveEngine) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	e.starts.Add(1)
	return e.Real.Start(ctx, target, report)
}

type liveRun struct {
	t       *testing.T
	manager *Manager
	store   *settings.Store
	eng     *liveEngine
	sub     atomic.Pointer[SubState]
	months  int
	network atomic.Value // the name of the network
	phases  []livePhase
}

func (l *liveRun) save() {
	data, _ := json.MarshalIndent(l.phases, "", " ")
	if err := os.WriteFile(filepath.Join(*liveDir, "phases.json"), data, 0600); err != nil {
		l.t.Error(err)
	}
}

func (l *liveRun) begin(name, want string) {
	l.t.Logf("%s == %s", time.Now().Format("15:04:05.000"), name)
	l.phases = append(l.phases, livePhase{Name: name, Want: want, From: time.Now().UnixNano()})
}

func (l *liveRun) end() { l.phases[len(l.phases)-1].To = time.Now().UnixNano(); l.save() }

func (l *liveRun) phase(name, want string, length time.Duration) {
	l.begin(name, want)
	time.Sleep(length)
	l.end()
}

func (l *liveRun) wait(what string, limit time.Duration, match func(Status) bool) Status {
	l.t.Helper()
	var status Status
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		status, _ = l.manager.Status(context.Background())
		if match(status) {
			l.t.Logf("%s    %s: %s %s", time.Now().Format("15:04:05.000"), what, status.State, status.Error)
			return status
		}
	}
	l.t.Fatalf("%s: not in %v; the status is %#v", what, limit, status)
	return status
}

func (l *liveRun) attempts(more int64, limit time.Duration) {
	l.t.Helper()
	want := l.eng.starts.Load() + more
	for deadline := time.Now().Add(limit); l.eng.starts.Load() < want; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			status, _ := l.manager.Status(context.Background())
			l.t.Fatalf("%d attempts are missing after %v; the status is %#v", want-l.eng.starts.Load(), limit, status)
		}
	}
	l.t.Logf("%s    %d attempts more", time.Now().Format("15:04:05.000"), more)
}

func (l *liveRun) connect() {
	l.t.Helper()
	if _, err := l.manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		l.t.Fatal(err)
	}
	l.wait("connected", time.Minute, connected)
}

func (l *liveRun) disconnect() {
	l.t.Helper()
	if _, err := l.manager.Disconnect(context.Background()); err != nil {
		l.t.Fatal(err)
	}
}

// renew is a sync that brings the same path and key with another end.
func (l *liveRun) renew() {
	l.months++
	l.sub.Store(&SubState{Paths: "key", Plan: strconv.Itoa(l.months), Valid: true, Synced: time.Now().Unix()})
	l.manager.SubscriptionsChanged()
}

// signIn is a network with a sign-in page: closed, opened by the person, closed by the time (while) or by the person (always),
// opened and closed by another network, opened again and closed by the sign-in. The packets of a flow that began while it was open must stop too (udp-old).
func (l *liveRun) signIn(srv *liveServer, login *atomic.Int64, kill string) {
	l.t.Helper()
	ctx := context.Background()
	turnKillSwitch(l.t, l.manager, l.store, kill)
	srv.up(true)
	l.connect()
	srv.silent()
	login.Store(int64(diag.LoginAsked))
	l.wait("the page is found", time.Minute, func(s Status) bool { return s.Portal != nil && s.Portal.State == "found" })
	var opened time.Time
	open := func(name string) {
		opened = time.Now()
		if status, err := l.manager.OpenLogin(ctx); err != nil || status.State != "sign_in" {
			l.t.Fatalf("not opened: %#v, %v", status, err)
		}
		l.eng.shutAgain()
		l.phase(name, "some", 3*time.Second)
	}
	// order: when the person gave it; 0: the service closes by itself, from its first try on
	closing := func(name string, order int64) {
		l.begin(name, "closing")
		if order == 0 {
			order = l.eng.asked.Load()
		}
		phase := &l.phases[len(l.phases)-1]
		phase.From, phase.Shut = order, l.eng.shut.Load()
	}
	l.begin("9a "+kill+": a sign-in page is found", "none")
	time.Sleep(2 * time.Second)
	// the real question gets out of the closed network: the machine of the check has the internet without a page
	if answer, _, _ := diag.AskLogin(ctx); answer != diag.LoginDone {
		l.t.Errorf("the real look through the closed network: %d", answer)
	}
	l.end()
	open("9b " + kill + ": opened for the sign-in")
	how, order := "by the time", int64(0)
	if kill == "always" {
		how, order = "by the person", time.Now().UnixNano()
		if _, err := l.manager.CloseLogin(ctx, false); err != nil {
			l.t.Fatal(err)
		}
	}
	l.wait("closed "+how, 15*time.Second, func(s Status) bool { return s.State != "sign_in" && s.Portal != nil && s.Portal.State == "closed" })
	closing("9c "+kill+": closed "+how, order)
	if order == 0 { // and the service's own order came in time: at the first tick after the end
		times := l.manager.loginTime()
		after := time.Unix(0, l.eng.asked.Load()).Sub(opened)
		l.t.Logf("%s: the service began to close %v after the opening, promised %v", kill, after, times.open)
		if after > times.open+times.tick+500*time.Millisecond {
			l.t.Errorf("%s: too late", kill)
		}
	}
	time.Sleep(3 * time.Second)
	l.end()
	// the PC is in another network: the machine of the check has one, so its name is what changes here
	open("9f " + kill + ": opened, before the network changes")
	order = 0
	l.network.Store("another, " + kill)
	if kill == "always" { // Windows tells of it; with "while" the service sees it for itself
		order = time.Now().UnixNano()
		l.manager.NetworkChanged("network", 0)
	}
	l.wait("closed by the change", 5*time.Second, func(s Status) bool { return s.State != "sign_in" })
	closing("9g "+kill+": another network", order)
	time.Sleep(3 * time.Second)
	l.end()
	l.wait("the page is found there", time.Minute, func(s Status) bool { return s.Portal != nil && s.Portal.State == "found" })
	open("9d " + kill + ": opened again")
	srv.up(true)
	login.Store(int64(diag.LoginDone))
	l.wait("closed by the sign-in", 5*time.Second, func(s Status) bool { return s.State != "sign_in" })
	closing("9e "+kill+": signed in, connecting, up", 0)
	l.wait("connected", time.Minute, connected)
	time.Sleep(2 * time.Second)
	if kill == "always" { // disconnect keeps it closed
		l.disconnect()
	}
	l.end()
	login.Store(int64(diag.LoginUnknown))
	l.disconnect()
	turnKillSwitch(l.t, l.manager, l.store, "while")
	l.wait("off", 10*time.Second, func(s Status) bool { return s.State == "off" })
}

// refused: Windows takes no new rules. What is closed stays closed through an attempt and a disconnect, what the person opens is
// open, and what cannot be closed is said to be open, and is closed when Windows takes them again.
func (l *liveRun) refused(srv *liveServer) {
	l.t.Helper()
	defer rules.Refuse(false)
	defer rules.Silence(false)
	held := func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" && !s.CannotClose }
	turnKillSwitch(l.t, l.manager, l.store, "always")
	l.wait("held", 10*time.Second, held)
	srv.up(true)
	l.begin("10a always: held, new rules refused, connect, disconnect, taken again, up", "none")
	time.Sleep(time.Second)
	rules.Refuse(true)
	if _, err := l.manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		l.t.Fatal(err)
	}
	l.wait("the rules of the tunnel are refused", 30*time.Second, func(s Status) bool { return s.State == "reconnecting" && s.Error == "tunnel_failed" && !s.CannotClose })
	l.attempts(2, 30*time.Second)
	l.disconnect()
	l.wait("held by the rules before", time.Second, held)
	time.Sleep(3 * time.Second)
	rules.Refuse(false)
	l.connect()
	time.Sleep(2 * time.Second)
	l.disconnect()
	l.wait("held", 10*time.Second, held)
	rules.Refuse(true)
	time.Sleep(time.Second)
	l.end()
	turnKillSwitch(l.t, l.manager, l.store, "while")
	l.wait("off", 10*time.Second, func(s Status) bool { return s.State == "off" })
	l.phase("10b always turned down, new rules refused", "some", 3*time.Second)
	turnKillSwitch(l.t, l.manager, l.store, "always")
	l.wait("said to be open", time.Second, func(s Status) bool { return s.State == "off" && s.CannotClose && !s.PerhapsClosed })
	l.phase("10c always, and it cannot be closed", "some", 5*time.Second)
	rules.Refuse(false)
	l.wait("closed at last", 5*time.Second, held)
	l.phase("10d closed at last", "none", 3*time.Second)
	l.begin("10e always, and Windows does not say whether it still has the rules: connect, disconnect", "none")
	perhaps := func(s Status) bool { return s.State == "off" && s.CannotClose && s.PerhapsClosed }
	rules.Refuse(true)
	rules.Silence(true)
	if _, err := l.manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		l.t.Fatal(err)
	}
	l.attempts(1, 30*time.Second)
	l.disconnect()
	l.wait("not said to be closed", time.Second, perhaps)
	time.Sleep(5 * time.Second) // two more tries
	l.end()
	turnKillSwitch(l.t, l.manager, l.store, "off")
	l.wait("off", time.Second, func(s Status) bool { return s.State == "off" && !s.CannotClose })
	l.phase("10f off opens it all the same", "some", 3*time.Second)
	turnKillSwitch(l.t, l.manager, l.store, "while")
	rules.Silence(false)
	rules.Refuse(false)
	l.wait("off", 10*time.Second, func(s Status) bool { return s.State == "off" })
}

func TestLiveFirewall(t *testing.T) {
	if *liveDir == "" {
		t.Skip("only by .github/workflows/live-firewall.yml")
	}
	srv := newLiveServer(t)
	here := []profile.Profile{{ID: "p1", Name: "stand", Sub: "sub", Protocol: "hysteria2",
		Hy2: &profile.Hy2{Auth: "key", Host: srv.addr.IP.String(), Port: uint16(srv.addr.Port), ServerName: "stand.test", Obfs: "none", Insecure: true}}}
	var profiles atomic.Pointer[[]profile.Profile]
	profiles.Store(&here)
	geoStore, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l := &liveRun{t: t, store: testSettings(t, "while")}
	defer l.save()
	leftOn(t, l.store, true)
	l.eng = &liveEngine{Real: engine.NewReal(func() ([]profile.Profile, error) { return *profiles.Load(), nil }, l.store.Get, geoStore)}
	timing := defaultManagerTiming()
	timing.probeInterval, timing.probeRetryInterval, timing.probeFailureWindow = 2*time.Second, time.Second, 3*time.Second
	timing.refusalPatience = 10 * time.Second // 10 minutes in the app: too long for a machine that must call home
	l.manager = newManagerWithTimings(l.eng, l.store.Get, timing, []time.Duration{time.Second})
	defer l.manager.Close()
	l.sub.Store(&SubState{Paths: "key", Plan: "0", Valid: true, Synced: 1})
	l.manager.SubState = func(engine.Target) SubState { return *l.sub.Load() }
	l.network.Store("live")
	var login atomic.Int64 // what the network says when it is asked: nothing at first
	l.manager.Portal = &Portal{NetworkKey: func() string { return l.network.Load().(string) }, Ask: func(context.Context) (diag.Login, time.Duration, bool) { return diag.Login(login.Load()), 0, false }}
	l.manager.loginTimes = &loginTiming{open: 8 * time.Second, tick: 500 * time.Millisecond, asleep: 5 * time.Second, again: time.Second, afterDone: time.Minute}
	refused := func(s Status) bool { return s.State == "blocked" && s.Error == "auth_rejected" }
	held := func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" }
	back := func(s Status) bool { return s.State == "connected" && s.RenewedUnix != 0 }

	l.phase("0 VPN off", "some", 5*time.Second)

	srv.up(true)
	l.connect()
	l.begin("1 while: up, refused, renewed, 5 attempts without an answer, up", "none")
	time.Sleep(2 * time.Second)
	srv.up(false)
	l.wait("refused for good", 90*time.Second, refused)
	srv.silent()
	l.renew()
	l.attempts(6, 2*time.Minute) // the sixth begins when five have had no answer
	srv.up(true)
	l.wait("came back", time.Minute, back)
	time.Sleep(2 * time.Second)
	l.end()

	l.begin("2 while: refused, renewed, DNS changed during the return, refused", "none")
	srv.up(false)
	l.wait("refused for good", 90*time.Second, refused)
	srv.silent()
	l.renew()
	l.attempts(1, 30*time.Second)
	time.Sleep(500 * time.Millisecond)
	if _, err := l.store.Set(map[string]json.RawMessage{"dns": json.RawMessage(`"9.9.9.9"`)}); err != nil {
		t.Fatal(err)
	}
	l.manager.SettingsChanged()
	l.attempts(1, 3*time.Second) // at once: the attempt under way would have run into its next only after 5 seconds
	srv.up(false)
	l.wait("refused again", time.Minute, refused)
	time.Sleep(2 * time.Second)
	l.end()

	l.disconnect() // "Unblock"
	l.wait("unblocked", 10*time.Second, func(s Status) bool { return s.State == "off" })
	l.phase("5 while: unblocked", "some", 5*time.Second)

	leftOn(t, l.store, true)
	turnKillSwitch(t, l.manager, l.store, "always")
	l.wait("held", 10*time.Second, held)
	time.Sleep(300 * time.Millisecond)
	l.begin("3 always: held, up, off, up, refused, renewed, 5 attempts without answer", "none")
	time.Sleep(2 * time.Second)
	srv.up(true)
	l.connect()
	time.Sleep(2 * time.Second)
	l.disconnect()
	l.wait("held", 10*time.Second, held)
	time.Sleep(2 * time.Second)
	l.connect()
	time.Sleep(2 * time.Second)
	srv.up(false)
	l.wait("refused", 90*time.Second, refused)
	srv.silent()
	l.renew()
	l.attempts(6, 2*time.Minute) // the sixth begins when five have had no answer
	srv.up(true)
	l.wait("came back", time.Minute, back)
	time.Sleep(2 * time.Second)
	l.end()

	l.begin("4a always: the subscription is gone", "none")
	profiles.Store(&[]profile.Profile{})
	l.manager.SubscriptionsChanged()
	l.wait("no subscription", 30*time.Second, func(s Status) bool { return s.State == "blocked" && s.Error == "no_subscription" })
	time.Sleep(3 * time.Second)
	l.end()
	turnKillSwitch(t, l.manager, l.store, "while")
	time.Sleep(time.Second)
	l.phase("4b always turned down", "some", 5*time.Second)
	l.disconnect()

	profiles.Store(&here)
	leftOn(t, l.store, true)
	turnKillSwitch(t, l.manager, l.store, "off")
	srv.up(true)
	l.connect()
	l.phase("6a off: up", "", 3*time.Second)
	srv.up(false)
	l.wait("refused for good", 90*time.Second, func(s Status) bool { return s.State == "error" && s.Error == "auth_rejected" })
	l.phase("6b off: refused", "some", 5*time.Second)
	srv.up(true)
	l.renew()
	l.wait("came back", time.Minute, back)
	l.disconnect()

	// "always" turned on during a first connect: closed at once, not when the attempt ends
	turnKillSwitch(t, l.manager, l.store, "while")
	time.Sleep(time.Second)
	srv.silent()
	if _, err := l.manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	l.phase("7a while: a first connect without an answer", "some", time.Second)
	turnKillSwitch(t, l.manager, l.store, "always")
	time.Sleep(300 * time.Millisecond)
	l.begin("7b always came during that attempt", "none")
	time.Sleep(2 * time.Second)
	if status, _ := l.manager.Status(context.Background()); status.State != "connecting" {
		t.Errorf("the attempt is over, the phase says nothing: %#v", status)
	}
	srv.up(true)
	l.wait("connected", time.Minute, connected)
	l.disconnect()
	l.wait("held", 10*time.Second, held)
	l.end()
	turnKillSwitch(t, l.manager, l.store, "while")
	l.wait("off", 10*time.Second, func(s Status) bool { return s.State == "off" })

	// the same at the last step, when the tunnel has set the rules by the kill switch as it was: a first connect, then an
	// attempt that another DNS began, held, and that "off" has opened
	verifying := func(s Status) bool { return s.Step == string(engine.StepVerify) }
	stays := func() {
		if status, _ := l.manager.Status(context.Background()); !verifying(status) {
			t.Errorf("the attempt is not at its last step, the phase says nothing: %#v", status)
		}
	}
	liveDeaf.Store(true)
	if _, err := l.manager.Connect(context.Background(), engine.Target{Server: "p1", Sub: "sub"}); err != nil {
		t.Fatal(err)
	}
	l.wait("its last step", 20*time.Second, verifying)
	l.begin("8a while, at the last step, then always", "none")
	time.Sleep(500 * time.Millisecond)
	stays()
	turnKillSwitch(t, l.manager, l.store, "always")
	time.Sleep(2 * time.Second)
	liveDeaf.Store(false)
	l.wait("connected", time.Minute, connected)
	l.disconnect()
	l.wait("held", 10*time.Second, held)
	l.end()
	turnKillSwitch(t, l.manager, l.store, "off")
	l.wait("off", 10*time.Second, func(s Status) bool { return s.State == "off" })
	l.connect()
	liveDeaf.Store(true)
	if _, err := l.store.Set(map[string]json.RawMessage{"dns": json.RawMessage(`"1.1.1.1"`)}); err != nil {
		t.Fatal(err)
	}
	l.manager.SettingsChanged()
	l.wait("its last step", 20*time.Second, verifying)
	l.phase("8b off: another DNS, at the last step", "", time.Second)
	turnKillSwitch(t, l.manager, l.store, "always")
	stays() // answered after the change: the network is closed from here on
	l.begin("8c always came at that step", "none")
	time.Sleep(time.Second)
	liveDeaf.Store(false)
	l.wait("connected", time.Minute, connected)
	time.Sleep(2 * time.Second)
	l.disconnect()
	l.wait("held", 10*time.Second, held)
	l.end()
	turnKillSwitch(t, l.manager, l.store, "while")
	l.wait("off", 10*time.Second, func(s Status) bool { return s.State == "off" })

	for _, kill := range []string{"while", "always"} {
		l.signIn(srv, &login, kill)
	}
	l.refused(srv)

	awg := newLiveAWG(t)
	for _, mode := range []string{"plain", "stack"} {
		l.awg(awg, &profiles, mode)
	}
}

// liveKinds are what the probe sends, each 20 times a second (udp-old about every millisecond, so that a short hole is
// seen too), and how the count knows it.
var liveKinds = []string{"tcp", "udp", "udp-old", "dns", "icmp", "ipv6"}

func TestLiveProbe(t *testing.T) {
	if *liveDir == "" {
		t.Skip("only by .github/workflows/live-firewall.yml")
	}
	once := func(network, address string, payload []byte) error {
		conn, err := net.Dial(network, address)
		if err != nil {
			return err
		}
		defer conn.Close()
		_, err = conn.Write(payload)
		return err
	}
	// a flow from before the VPN: it keeps the address of the network card
	old, err := net.Dial("udp4", liveV4+":4001")
	if err != nil {
		t.Fatal(err)
	}
	ping, err := net.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		t.Fatal(err)
	}
	echo := []byte{8, 0, 0, 0, 0x4d, 0x47, 0, 1}
	var sum uint32
	for i := 0; i < len(echo); i += 2 {
		sum += uint32(echo[i])<<8 | uint32(echo[i+1])
	}
	sum = sum>>16 + sum&0xffff
	binary.BigEndian.PutUint16(echo[2:], ^uint16(sum))
	question := []byte("\x4d\x47\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x04live\x04test\x00\x00\x01\x00\x01")
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
				_, _ = old.Write([]byte("old"))
			}
		}
	}()
	// each round, when it began and how its packets fared: the count must know that the probe went on while nothing was seen
	log, err := os.Create(filepath.Join(*liveDir, "rounds.log"))
	if err != nil {
		t.Fatal(err)
	}
	// The disk is not touched between the rounds: twice in nine runs the rounds stood still for seconds while the flow above,
	// which has nothing to do with the disk, went on.
	lines, written, ended := make(chan string, 1<<16), make(chan struct{}), atomic.Bool{}
	go func() {
		defer close(written)
		defer log.Close()
		slow := time.Duration(0)
		timed := func(what func()) {
			began := time.Now()
			what()
			slow = max(slow, time.Since(began))
		}
		for line := range lines {
			timed(func() {
				if _, err := log.WriteString(line); err != nil {
					t.Error(err)
				}
			})
			timed(func() {
				if _, err := os.Stat(filepath.Join(*liveDir, "stop")); err == nil {
					ended.Store(true)
				}
			})
		}
		t.Logf("the disk took %v at most", slow)
	}()
	rounds := 0
	for deadline := time.Now().Add(25 * time.Minute); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ended.Load() {
			break
		}
		rounds++
		at := time.Now().UnixNano()
		_, pinged := ping.WriteTo(echo, &net.IPAddr{IP: net.ParseIP(liveV4)})
		forbidden, failed := 0, 0
		for _, err := range []error{
			once("udp4", liveV4+":4002", []byte("new")),
			once("udp4", liveV4+":53", question),
			once("udp6", "["+liveV6+"]:4002", []byte("new")),
			pinged,
		} {
			if errors.Is(err, windows.WSAEACCES) {
				forbidden++
			} else if err != nil {
				failed++
			}
		}
		lines <- fmt.Sprintln(at, forbidden, failed)
		go func() {
			dialer := net.Dialer{Timeout: 400 * time.Millisecond}
			if conn, err := dialer.Dial("tcp4", liveV4+":443"); err == nil {
				_ = conn.Close()
			}
		}()
	}
	close(lines)
	<-written
	t.Logf("%d rounds", rounds)
}

func TestLiveCount(t *testing.T) {
	if *liveDir == "" {
		t.Skip("only by .github/workflows/live-firewall.yml")
	}
	var phases []livePhase
	data, err := os.ReadFile(filepath.Join(*liveDir, "phases.json"))
	if err != nil || json.Unmarshal(data, &phases) != nil || len(phases) == 0 {
		t.Fatal("no phases: ", err)
	}
	wants := map[string]int{}
	for _, phase := range phases {
		wants[phase.Want]++
	}
	if wants["none"] != 16 || wants["closing"] != 6 || wants["some"] != 18 || wants[""] != 2 {
		t.Fatalf("the phases are not those of TestLiveFirewall: %v", wants)
	}
	packets := readLivePackets(t, filepath.Join(*liveDir, "leak.pcapng"))
	rounds := readLiveRounds(t, filepath.Join(*liveDir, "rounds.log"))
	if len(packets) == 0 {
		t.Fatal("no packet was seen at all")
	}
	// the network is open when the probe starts: its first packet is on the card at once, unless the two clocks differ
	if apart := packets[0].at.Sub(time.Unix(0, rounds[0].at)).Abs(); apart > time.Second {
		t.Fatalf("the first packet and the first round are %v apart: the times of pktmon and of the phases cannot be compared", apart)
	}
	liveDrift(t, phases, packets, rounds)
	t.Logf("%-72s %8s %7s %9s %7s  %v", "phase", "seconds", "rounds", "forbidden", "failed", liveKinds)
	for _, phase := range phases {
		if phase.To == 0 {
			t.Errorf("%s: did not end", phase.Name)
			continue
		}
		counts, total := map[string]int{}, 0
		var first time.Time
		for _, packet := range packets {
			if at := packet.at.UnixNano(); at >= phase.From && at < phase.To {
				if total == 0 {
					first = packet.at
				}
				counts[packet.kind]++
				total++
			}
		}
		var sum liveRound
		sent, last, quiet := 0, phase.From, int64(0)
		for _, round := range rounds {
			if round.at >= phase.From && round.at < phase.To {
				quiet, last = max(quiet, round.at-last), round.at
				sent, sum.forbidden, sum.failed = sent+1, sum.forbidden+round.forbidden, sum.failed+round.failed
			}
		}
		if quiet = max(quiet, phase.To-last); quiet > int64(time.Second) {
			t.Errorf("%s: the probe was silent for %v: nothing seen then proves nothing", phase.Name, time.Duration(quiet))
		}
		row := ""
		for _, kind := range liveKinds {
			row += fmt.Sprintf("%7d", counts[kind])
		}
		t.Logf("%-72s %8.1f %7d %9d %7d %s  want %q", phase.Name, float64(phase.To-phase.From)/1e9, sent, sum.forbidden, sum.failed, row, phase.Want)
		switch {
		case phase.Want == "closing":
			countClosing(t, phase, packets)
		case phase.Want == "none" && total != 0:
			t.Errorf("%s: %d packets left the network card, the first %.3f s after its start", phase.Name, total, float64(first.UnixNano()-phase.From)/1e9)
		case phase.Want == "some":
			for _, kind := range liveKinds {
				if counts[kind] == 0 {
					t.Errorf("%s: no %s was seen: an empty phase would prove nothing about it", phase.Name, kind)
				}
			}
		}
	}
}

// countClosing says in every run how long the closing took, and that nothing left after it, new or under way.
func countClosing(t *testing.T, phase livePhase, packets []livePacket) {
	t.Helper()
	if phase.Shut < phase.From || phase.Shut >= phase.To {
		t.Errorf("%s: the times of the closing are wrong: %+v", phase.Name, phase)
		return
	}
	after, last := 0, int64(0)
	for _, packet := range packets {
		if at := packet.at.UnixNano(); at >= phase.From && at < phase.To {
			last = at
			if at >= phase.Shut+int64(liveClock) {
				after++
			}
		}
	}
	said := "no packet after the order"
	if last != 0 {
		said = fmt.Sprintf("the last packet %.2f ms after the order", float64(last-phase.From)/1e6)
	}
	t.Logf("%s: closed %.2f ms after the order, %s, %d packets after it was closed", phase.Name, float64(phase.Shut-phase.From)/1e6, said, after)
	if after != 0 {
		t.Errorf("%s: %d packets left the network card after it was closed", phase.Name, after)
	}
	if took := time.Duration(phase.Shut - phase.From); took > liveClosing {
		t.Errorf("%s: closed only %v after the order", phase.Name, took)
	}
}

// liveDrift brings the times of the packets to the clock of the phases. pktmon's own clock runs away from it, by up to 5 ms
// in 7 minutes on some machines, and the other way on others: packets seemed to leave after the network was closed, or before
// they were sent. The probe has noted when it sent each ping, so every open phase tells how far apart the two are then. Only
// those pings count, not what is near a closing: that is what is to be judged. Where they do not agree within liveClock, or
// the clock does not run evenly from one open phase to the next, nothing is proved, and the check fails.
func liveDrift(t *testing.T, phases []livePhase, packets []livePacket, rounds []liveRound) {
	t.Helper()
	var pings []int64
	for _, packet := range packets {
		if packet.kind == "icmp" {
			pings = append(pings, packet.at.UnixNano())
		}
	}
	const near = int64(20 * time.Millisecond) // a round is 50 ms
	type point struct {
		at, apart int64
		name      string
	}
	between := func(a, b point, at int64) int64 {
		return a.apart + int64(float64(at-a.at)/float64(b.at-a.at)*float64(b.apart-a.apart))
	}
	var points []point
	spread := int64(0) // nine pings of ten are nearer than this to their phase's middle one; a late one now and then is the machine's
	for _, phase := range phases {
		if phase.Want != "some" {
			continue
		}
		var apart []int64
		for _, round := range rounds {
			if round.at < phase.From+3*near || round.at >= phase.To-3*near {
				continue
			}
			if i := sort.Search(len(pings), func(i int) bool { return pings[i] >= round.at-near }); i < len(pings) && pings[i] < round.at+near {
				apart = append(apart, pings[i]-round.at)
			}
		}
		if len(apart) < 10 {
			t.Fatalf("%s: only %d pings to compare the clocks by", phase.Name, len(apart))
		}
		sort.Slice(apart, func(i, j int) bool { return apart[i] < apart[j] })
		middle, n := apart[len(apart)/2], len(apart)
		wide := max(middle-apart[n/20], apart[n-1-n/20]-middle)
		if spread = max(spread, wide); wide > int64(liveClock) {
			t.Errorf("%s: the pings are %.2f ms apart in time: the clocks cannot be compared", phase.Name, float64(wide)/1e6)
		}
		points = append(points, point{(phase.From + phase.To) / 2, middle, phase.Name})
	}
	if len(points) < 3 {
		t.Fatal("too few open phases to compare the clocks by")
	}
	uneven := int64(0)
	for i := 1; i < len(points)-1; i++ {
		off := points[i].apart - between(points[i-1], points[i+1], points[i].at)
		if uneven = max(uneven, off, -off); max(off, -off) > int64(liveClock) {
			t.Errorf("%s: pktmon's clock is %.2f ms off the line between its neighbours: the clocks cannot be compared", points[i].name, float64(off)/1e6)
		}
	}
	first, last := points[0], points[len(points)-1]
	t.Logf("pktmon's clock against ours: %+.2f ms at the start, %+.2f ms at the end; pings within %.2f ms, off the line by %.2f ms at most",
		float64(first.apart)/1e6, float64(last.apart)/1e6, float64(spread)/1e6, float64(uneven)/1e6)
	for i := range packets {
		at := packets[i].at.UnixNano()
		k := min(max(sort.Search(len(points), func(k int) bool { return points[k].at >= at }), 1), len(points)-1)
		packets[i].at = packets[i].at.Add(-time.Duration(between(points[k-1], points[k], min(max(at, first.at), last.at))))
	}
}

type livePacket struct {
	at   time.Time
	kind string
}

// liveRound is one round of the probe: when it began (unix nanoseconds), how many of its packets were refused with the
// firewall's error and how many failed for another reason (tcp and udp-old are not in these two). Only for the record. As a
// rule Windows says nothing: what the firewall drops is sent, for the sender. So a closed phase with neither, and nothing
// on the card, is the firewall's work. While the VPN is up one in each round fails: dns or ipv6.
type liveRound struct {
	at                int64
	forbidden, failed int
}

func readLiveRounds(t *testing.T, path string) []liveRound {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rounds []liveRound
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var round liveRound
		if _, err := fmt.Sscan(line, &round.at, &round.forbidden, &round.failed); err != nil {
			t.Fatalf("rounds.log: %q: %v", line, err)
		}
		rounds = append(rounds, round)
	}
	return rounds
}

// readLivePackets reads what pktmon wrote (pcapng) and keeps what went to the probe's addresses by an Ethernet card.
// What goes into the tunnel's own adapter is no leak: pktmon writes it as a bare IP packet, under the same interface,
// and the two bytes where an Ethernet frame has its type are then a part of the sender's address.
func readLivePackets(t *testing.T, path string) []livePacket {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	type card struct {
		name  string
		link  uint16
		tick  float64 // seconds
		count int
	}
	var cards []*card
	var all []*card
	var packets []livePacket
	le := binary.LittleEndian
	for len(data) >= 12 {
		kind, length := le.Uint32(data), int(le.Uint32(data[4:]))
		if length < 12 || length > len(data) {
			t.Fatalf("a block of %d bytes in %d", length, len(data))
		}
		body := data[8 : length-4]
		data = data[length:]
		switch kind {
		case 0x0A0D0D0A: // a section
			if le.Uint32(body) != 0x1A2B3C4D {
				t.Fatal("not a little-endian pcapng")
			}
			cards = nil
		case 1: // an interface
			c := &card{link: le.Uint16(body), tick: 1e-6}
			for options := body[8:]; len(options) >= 4; {
				code, size := le.Uint16(options), int(le.Uint16(options[2:]))
				if code == 0 || 4+size > len(options) {
					break
				}
				value := options[4 : 4+size]
				switch {
				case code == 2:
					c.name = string(value)
				case code == 9 && size == 1 && value[0]&0x80 == 0:
					c.tick = math.Pow(10, -float64(value[0]))
				case code == 9 && size == 1:
					c.tick = math.Pow(2, -float64(value[0]&0x7f))
				}
				options = options[min(len(options), 4+(size+3)/4*4):]
			}
			cards, all = append(cards, c), append(all, c)
		case 6: // a packet
			index, captured := int(le.Uint32(body)), int(le.Uint32(body[12:]))
			if index >= len(cards) || 20+captured > len(body) {
				t.Fatal("a packet of no interface")
			}
			c, frame := cards[index], body[20:20+captured]
			ticks := uint64(le.Uint32(body[4:]))<<32 | uint64(le.Uint32(body[8:]))
			if c.link != 1 || len(frame) < 14 {
				continue
			}
			if what := liveKind(binary.BigEndian.Uint16(frame[12:]), frame[14:]); what != "" {
				c.count++
				seconds := float64(ticks) * c.tick
				whole := math.Floor(seconds)
				packets = append(packets, livePacket{time.Unix(int64(whole), int64((seconds-whole)*1e9)), what})
			}
		}
	}
	for _, c := range all {
		if c.count != 0 {
			t.Logf("interface %q link %d: %d packets", c.name, c.link, c.count)
		}
	}
	sort.Slice(packets, func(i, j int) bool { return packets[i].at.Before(packets[j].at) })
	return packets
}

// liveKind names a packet to the probe's addresses; "" for any other.
func liveKind(ethertype uint16, packet []byte) string {
	switch {
	case ethertype == 0x86dd && len(packet) >= 40 && netip.AddrFrom16([16]byte(packet[24:40])).String() == liveV6:
		return "ipv6"
	case ethertype != 0x0800 || len(packet) < 20 || netip.AddrFrom4([4]byte(packet[16:20])).String() != liveV4:
		return ""
	}
	header := int(packet[0]&15) * 4
	port := uint16(0)
	if len(packet) >= header+4 {
		port = binary.BigEndian.Uint16(packet[header+2:])
	}
	switch {
	case packet[9] == 1:
		return "icmp"
	case packet[9] == 6:
		return "tcp"
	case packet[9] == 17 && port == 53:
		return "dns"
	case packet[9] == 17 && port == 4001:
		return "udp-old"
	}
	return "udp"
}
