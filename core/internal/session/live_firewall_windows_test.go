//go:build windows && livefw

// The kill switch on the real Windows firewall, counted in packets: .github/workflows/live-firewall.yml. Never on a
// person's PC: it closes the network of the whole machine again and again, installs a driver and runs as a service.
//
// Three parts of one program, each a test of its own:
//   - TestLiveFirewall runs as a Windows service (only a service is let through by the firewall rules, as the real one):
//     the real session and engine, with a Hysteria2 server of its own that takes the key, refuses it or is silent;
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
	"sync/atomic"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/server"
	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/settings"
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

// livePhase is a stretch of time and what may leave the network card in it: "none", "some", or "" for the record only.
type livePhase struct {
	Name     string
	Want     string
	From, To int64 // unix nanoseconds
}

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

func (liveSink) TCP(string) (net.Conn, error) {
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

// liveEngine is the real engine and a count of its attempts.
type liveEngine struct {
	*engine.Real
	starts atomic.Int64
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
	phases  []livePhase
}

func (l *liveRun) save() {
	data, _ := json.MarshalIndent(l.phases, "", " ")
	_ = os.WriteFile(filepath.Join(*liveDir, "phases.json"), data, 0600)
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
	refused := func(s Status) bool { return s.State == "blocked" && s.Error == "auth_rejected" }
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
	l.attempts(5, 2*time.Minute)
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
	l.attempts(1, 30*time.Second)
	srv.up(false)
	l.wait("refused again", time.Minute, refused)
	time.Sleep(2 * time.Second)
	l.end()

	l.disconnect() // "Unblock"
	l.wait("unblocked", 10*time.Second, func(s Status) bool { return s.State == "off" })
	l.phase("5 while: unblocked", "some", 5*time.Second)

	leftOn(t, l.store, true)
	turnKillSwitch(t, l.manager, l.store, "always")
	l.wait("held", 10*time.Second, func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" })
	time.Sleep(300 * time.Millisecond)
	l.begin("3 always: held, up, refused, renewed, 5 attempts without an answer, up", "none")
	srv.up(true)
	l.connect()
	time.Sleep(2 * time.Second)
	srv.up(false)
	l.wait("refused", 90*time.Second, refused)
	srv.silent()
	l.renew()
	l.attempts(5, 2*time.Minute)
	srv.up(true)
	l.wait("came back", time.Minute, back)
	time.Sleep(2 * time.Second)
	l.end()

	l.begin("4a always: the subscription is gone", "none")
	profiles.Store(&[]profile.Profile{})
	l.manager.SubscriptionsChanged()
	l.wait("no subscription", 30*time.Second, func(s Status) bool { return s.State == "error" && s.Error == "no_subscription" })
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
	l.wait("refused for good", 90*time.Second, refused)
	l.phase("6b off: refused", "some", 5*time.Second)
	srv.up(true)
	l.renew()
	l.wait("came back", time.Minute, back)
	l.disconnect()
}

// liveKinds are what the probe sends, each 20 times a second, and how the count knows it.
var liveKinds = []string{"tcp", "udp", "udp-old", "dns", "icmp", "ipv6"}

func TestLiveProbe(t *testing.T) {
	if *liveDir == "" {
		t.Skip("only by .github/workflows/live-firewall.yml")
	}
	once := func(network, address string, payload []byte) {
		if conn, err := net.Dial(network, address); err == nil {
			_, _ = conn.Write(payload)
			_ = conn.Close()
		}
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
	rounds := 0
	for deadline := time.Now().Add(25 * time.Minute); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(*liveDir, "stop")); err == nil {
			break
		}
		rounds++
		_, _ = old.Write([]byte("old"))
		once("udp4", liveV4+":4002", []byte("new"))
		once("udp4", liveV4+":53", question)
		once("udp6", "["+liveV6+"]:4002", []byte("new"))
		_, _ = ping.WriteTo(echo, &net.IPAddr{IP: net.ParseIP(liveV4)})
		go func() {
			dialer := net.Dialer{Timeout: 400 * time.Millisecond}
			if conn, err := dialer.Dial("tcp4", liveV4+":443"); err == nil {
				_ = conn.Close()
			}
		}()
	}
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
	packets := readLivePackets(t, filepath.Join(*liveDir, "leak.pcapng"))
	t.Logf("%-72s %8s  %v", "phase", "seconds", liveKinds)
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
		row := ""
		for _, kind := range liveKinds {
			row += fmt.Sprintf("%7d", counts[kind])
		}
		t.Logf("%-72s %8.1f %s  want %q", phase.Name, float64(phase.To-phase.From)/1e9, row, phase.Want)
		switch {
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

type livePacket struct {
	at   time.Time
	kind string
}

// readLivePackets reads what pktmon wrote (pcapng) and keeps what went to the probe's addresses by an Ethernet card. The
// tunnel's own adapter has no Ethernet header: what goes into it is no leak.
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
