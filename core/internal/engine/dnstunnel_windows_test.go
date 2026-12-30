//go:build windows

package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/bits"
	"net"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	mgdns "masterdnsvpn-go"

	"github.com/mistgate/mistgate-client/core/internal/netcfg"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/windows"
)

const (
	dnstTestZone = "v.example.com"
	// test values only: a device id and key, a second device the server does not know, the server's static key
	dnstTestCredential = "0102030405060708.000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	dnstTestStranger   = "1112131415161718.101112131415161718191a1b1c1d1e1f202122232425262728292a2b2c2d2e2f"
	dnstTestPrivate    = "606162636465666768696a6b6c6d6e6f707172737475767778797a7b7c7d7e7f"
	dnstTestTarget     = "192.0.2.1:7007" // what the test server's Dial hook connects to the echo listener
)

// captureLog sends every log line of the test, debug included, to a buffer.
func captureLog(t *testing.T) *lockedBuffer {
	t.Helper()
	sink := &lockedBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(sink, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return sink
}

// noSecret fails when text holds the credential or either half of it.
func noSecret(t *testing.T, what, text, credential string) {
	t.Helper()
	kid, key, _ := strings.Cut(credential, ".")
	for _, secret := range []string{credential, kid, key} {
		if strings.Contains(text, secret) {
			t.Fatalf("%s carries the credential: %q", what, text)
		}
	}
}

// dnstRig is a DNS tunnel server in this process behind a UDP socket that stands for the network's resolver, and an
// echo listener the server's Dial hook connects to.
type dnstRig struct {
	resolver netip.AddrPort
	public   string
}

func newDNSTRig(t *testing.T) *dnstRig {
	t.Helper()
	echo, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); _, _ = io.Copy(conn, conn) }()
		}
	}()
	public, err := mgdns.ServerPublicKey(dnstTestPrivate)
	if err != nil {
		t.Fatal(err)
	}
	server, err := mgdns.NewServer(mgdns.ServerConfig{
		Domains:    []string{dnstTestZone},
		PrivateKey: dnstTestPrivate,
		Dial: func(ctx context.Context, _, _, address string) (net.Conn, error) {
			if address == dnstTestTarget || address == "echo.test:7007" {
				return (&net.Dialer{}).DialContext(ctx, "tcp4", echo.Addr().String())
			}
			return nil, fmt.Errorf("unexpected target %q", address)
		},
		ResolveDNS: func(_ context.Context, _ string, query []byte) ([]byte, error) {
			return dnstTestAnswer(query), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	credential, err := mgdns.ParseCredential(dnstTestCredential)
	if err != nil {
		t.Fatal(err)
	}
	index, err := mgdns.NewCredentialIndex(credential)
	if err != nil {
		t.Fatal(err)
	}
	server.SetCredentialIndex(index)
	ctx, cancel := context.WithCancel(context.Background())
	server.Start(ctx)

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	source := netip.MustParseAddrPort("198.51.100.7:53000")
	go func() {
		buf := make([]byte, 65535)
		for {
			n, peer, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			query := dnstTestEDNS(buf[:n])
			go func() {
				answer := server.HandleQuery(source, query, 0, false)
				if len(answer) >= 12 && answer[2]&0x02 != 0 { // truncated: a resolver asks again over TCP
					answer = server.HandleQuery(source, query, 0, true)
				}
				if len(answer) != 0 {
					_, _ = conn.WriteToUDP(answer, peer)
				}
			}()
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = conn.Close()
		_ = echo.Close()
	})
	return &dnstRig{resolver: conn.LocalAddr().(*net.UDPAddr).AddrPort(), public: public}
}

// dnstTestEDNS rewrites a query's OPT record the way a resolver does: its own size, 1232.
func dnstTestEDNS(query []byte) []byte {
	offset := 12
	for offset < len(query) && query[offset] != 0 {
		offset += int(query[offset]) + 1
	}
	end := offset + 5
	if end > len(query) {
		return append([]byte(nil), query...)
	}
	out := append([]byte(nil), query[:end]...)
	binary.BigEndian.PutUint16(out[10:12], 1)
	return append(out, 0, 0, 41, 0x04, 0xD0, 0, 0, 0, 0, 0, 0)
}

// dnstTestAnswer answers any question with one A record, 192.0.2.77, and the id 0 (the asker must put the id back).
func dnstTestAnswer(query []byte) []byte {
	offset := 12
	for offset < len(query) && query[offset] != 0 {
		offset += int(query[offset]) + 1
	}
	answer := append([]byte(nil), query[:offset+5]...)
	answer[0], answer[1], answer[2], answer[3] = 0, 0, 0x81, 0x80
	binary.BigEndian.PutUint16(answer[6:8], 1)
	binary.BigEndian.PutUint16(answer[8:10], 0)
	binary.BigEndian.PutUint16(answer[10:12], 0)
	return append(answer, 0xC0, 0x0C, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 192, 0, 2, 77)
}

func (r *dnstRig) path(credential string) profile.Profile {
	return profile.Profile{
		ID: "pth_dns", Protocol: "dnstunnel", Purpose: profile.PurposeWhitelist,
		DNST:      &profile.DNSTunnel{V: profile.DNSTunnelVersion, Domain: dnstTestZone, Key: credential, ServerKey: r.public},
		PanelDNST: &profile.DNSTunnelResolvers{Resolvers: []profile.DNSResolver{{Addr: r.resolver.String()}}},
	}
}

func oneNetwork() ([]netip.Addr, string) { return nil, "home" }

func startTestDNST(t *testing.T, p profile.Profile, network dnstNetwork) *dnstOutbound {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out, err := startDNST(ctx, p, network, nil) // no socket control: the resolver is on the loopback
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = out.Close()
		cancel()
	})
	return out
}

func echoThrough(t *testing.T, conn net.Conn) {
	t.Helper()
	defer conn.Close()
	message := []byte("hello through the DNS tunnel")
	if _, err := conn.Write(message); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, len(message))
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	if _, err := io.ReadFull(conn, reply); err != nil || !bytes.Equal(reply, message) {
		t.Fatalf("echo %q, %v", reply, err)
	}
}

// The outbound against a real server of the library: the session comes up, TCP goes through by address and by name,
// a DNS question is answered through the tunnel with the asker's id, and UDP is refused.
func TestDNSTunnelOutboundCarriesTCPAndDNS(t *testing.T) {
	if testing.Short() {
		t.Skip("brings a DNS tunnel session up")
	}
	logs := captureLog(t)
	rig := newDNSTRig(t)
	out := startTestDNST(t, rig.path(dnstTestCredential), oneNetwork)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := out.up(ctx, dnstSessionWait); err != nil {
		t.Fatalf("the session did not come up: %v", err)
	}

	conn, err := out.DialTCP(ctx, netip.MustParseAddrPort(dnstTestTarget))
	if err != nil {
		t.Fatalf("DialTCP: %v", err)
	}
	echoThrough(t, conn)
	conn, err = dnstDialer(out)(ctx, "echo.test", 7007) // the proxy's way: the server resolves the name
	if err != nil {
		t.Fatalf("dial by name: %v", err)
	}
	echoThrough(t, conn)
	if _, err := out.DialTCP(ctx, netip.MustParseAddrPort("192.0.2.9:9")); err == nil {
		t.Fatal("a target the server cannot reach was dialed")
	}

	query := dnsQuery(t, 0x4D47, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	answer := dnstAsker{out}.ask(ctx, query)
	if len(answer) < 16 || !bytes.Equal(answer[:2], query[:2]) || !bytes.Equal(answer[len(answer)-4:], []byte{192, 0, 2, 77}) {
		t.Fatalf("DNS answer %x", answer)
	}

	if flow, err := out.ListenUDP(ctx); flow != nil || !errors.Is(err, errDNSTNoUDP) {
		t.Fatalf("ListenUDP = %v, %v; the tunnel carries no UDP", flow, err)
	}
	noSecret(t, "the log", logs.String(), dnstTestCredential)
}

// A server that does not know the device says nothing: the session does not come up, the failure is the one fixed
// error, and neither it nor the log names the credential.
func TestDNSTunnelSilenceIsNoSession(t *testing.T) {
	logs := captureLog(t)
	rig := newDNSTRig(t)
	out := startTestDNST(t, rig.path(dnstTestStranger), oneNetwork)
	started := time.Now()
	err := out.up(context.Background(), 2*time.Second)
	if !errors.Is(err, errDNSTSilent) {
		t.Fatalf("up = %v; want the silence error", err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("giving up took %s", took)
	}
	_, dialErr := func() (net.Conn, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return out.DialTCP(ctx, netip.MustParseAddrPort(dnstTestTarget))
	}()
	if dialErr == nil {
		t.Fatal("a dial went through a tunnel with no session")
	}
	if answer := (dnstAsker{out}).ask(func() context.Context {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		t.Cleanup(cancel)
		return ctx
	}(), dnsQuery(t, 1, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)); answer != nil {
		t.Fatalf("a DNS answer %x came through a tunnel with no session", answer)
	}
	noSecret(t, "the error", err.Error()+" "+dialErr.Error(), dnstTestStranger)
	noSecret(t, "the log", logs.String(), dnstTestStranger)

	// A cancelled connect is a cancel, not silence.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := out.up(ctx, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("up under a cancelled context = %v", err)
	}
}

// A network change while the session is coming up does not fail the connect: the wait goes on with the new client.
func TestDNSTunnelUpFollowsARenewedClient(t *testing.T) {
	if testing.Short() {
		t.Skip("brings a DNS tunnel session up")
	}
	rig := newDNSTRig(t)
	p := rig.path(dnstTestCredential)
	working := p.PanelDNST
	p.PanelDNST = &profile.DNSTunnelResolvers{Resolvers: []profile.DNSResolver{{Addr: "127.0.0.1:9"}}} // nobody answers there
	out := startTestDNST(t, p, oneNetwork)
	result := make(chan error, 1)
	go func() { result <- out.up(context.Background(), time.Minute) }()
	time.Sleep(300 * time.Millisecond)
	out.profile.PanelDNST = working // the new network's list; up does not read the profile
	if changed, err := out.renew(); !changed || err != nil {
		t.Fatalf("renew = %v, %v", changed, err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("up = %v; the session of the new client is up", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("up did not return")
	}
}

// The resolvers are the panel's list on this network: "system" is the physical interface's DNS, the entries of the
// person's own network come first, and a list with nothing usable is its own error.
func TestDNSTunnelConfigTakesThePanelsResolvers(t *testing.T) {
	rig := &dnstRig{public: strings.Repeat("ab", 32)}
	p := rig.path(dnstTestCredential)
	p.PanelDNST = &profile.DNSTunnelResolvers{ClientASN: 64496, Resolvers: []profile.DNSResolver{
		{Addr: "198.51.100.53:53"},
		{Addr: "system"},
		{Addr: "203.0.113.53:5353", ASN: []uint32{64496}},
		{Addr: "192.0.2.1:53"}, // the same as a system one: once
	}}
	system := []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::53")}
	config, err := dnstConfig(p, system, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.AddrPort{
		netip.MustParseAddrPort("203.0.113.53:5353"), netip.MustParseAddrPort("198.51.100.53:53"), netip.MustParseAddrPort("192.0.2.1:53"),
	}
	if fmt.Sprint(config.Resolvers) != fmt.Sprint(want) {
		t.Fatalf("resolvers %v; want %v", config.Resolvers, want)
	}
	if config.Credential != dnstTestCredential || config.ServerPublicKey != rig.public || len(config.Domains) != 1 || config.Domains[0] != dnstTestZone {
		t.Fatal("the key, the server's key or the zone did not reach the library as given")
	}
	if config.LogWriter != nil {
		t.Fatal("the library's log must be discarded")
	}
	// the ranking of one session is the next one's order
	config.SaveRanking(want[1:])
	if got := config.LoadRanking(); fmt.Sprint(got) != fmt.Sprint(want[1:]) {
		t.Fatalf("ranking %v", got)
	}

	for name, list := range map[string]*profile.DNSTunnelResolvers{
		"no block":             nil,
		"system on no network": {Resolvers: []profile.DNSResolver{{Addr: "system"}}},
	} {
		p.PanelDNST = list
		if _, err := dnstConfig(p, nil, nil); !errors.Is(err, errDNSTResolvers) {
			t.Fatalf("%s: %v; want the no-resolver error", name, err)
		}
		_, err := startDNST(context.Background(), p, oneNetwork, nil)
		if !errors.Is(err, errDNSTResolvers) {
			t.Fatalf("%s: startDNST = %v", name, err)
		}
		noSecret(t, "the error", err.Error(), dnstTestCredential)
	}
}

// What the library refuses (a credential or a server key it cannot use) is one fixed error that says nothing of either.
func TestDNSTunnelBadKeysAreAConfigurationError(t *testing.T) {
	logs := captureLog(t)
	rig := &dnstRig{resolver: netip.MustParseAddrPort("192.0.2.53:53"), public: strings.Repeat("ab", 32)}
	secret := "not-a-credential-0123456789abcdef"
	for name, change := range map[string]func(*profile.DNSTunnel){
		"credential": func(d *profile.DNSTunnel) { d.Key = secret },
		"server key": func(d *profile.DNSTunnel) { d.ServerKey = strings.Repeat("0", 64) }, // a low-order point
	} {
		p := rig.path(dnstTestCredential)
		change(p.DNST)
		_, err := startDNST(context.Background(), p, oneNetwork, nil)
		if !errors.Is(err, errDNSTConfig) {
			t.Fatalf("%s: %v; want the configuration error", name, err)
		}
		noSecret(t, "the error", err.Error(), dnstTestCredential)
		if strings.Contains(err.Error(), secret) || strings.Contains(logs.String(), secret) {
			t.Fatalf("%s: the credential is in the error or the log", name)
		}
	}
}

// Another network (other DNS servers, another interface or address) gets a new client; the same network keeps its own.
func TestDNSTunnelRenewsOnAnotherNetwork(t *testing.T) {
	rig := &dnstRig{resolver: netip.MustParseAddrPort("192.0.2.53:53"), public: strings.Repeat("ab", 32)}
	p := rig.path(dnstTestCredential)
	p.PanelDNST.Resolvers = append(p.PanelDNST.Resolvers, profile.DNSResolver{Addr: "system"})
	var mu sync.Mutex
	system, key := []netip.Addr{netip.MustParseAddr("192.0.2.1")}, "wifi"
	out := startTestDNST(t, p, func() ([]netip.Addr, string) {
		mu.Lock()
		defer mu.Unlock()
		return system, key
	})
	first := out.current()
	if changed, err := out.renew(); changed || err != nil || out.current() != first {
		t.Fatalf("the same network renewed the client: %v, %v", changed, err)
	}
	mu.Lock()
	system = []netip.Addr{netip.MustParseAddr("198.51.100.1")}
	mu.Unlock()
	if changed, err := out.renew(); !changed || err != nil || out.current() == first {
		t.Fatalf("other DNS servers did not renew the client: %v, %v", changed, err)
	}
	if got := out.resolvers[len(out.resolvers)-1]; got != netip.MustParseAddrPort("198.51.100.1:53") {
		t.Fatalf("the new network's resolver is %v", got)
	}
	second := out.current()
	mu.Lock()
	key = "ethernet"
	mu.Unlock()
	out.networkChanged()
	if out.current() == second {
		t.Fatal("another interface did not renew the client")
	}
	// No resolver on the new network: the client stays, the session's own check ends the run.
	third := out.current()
	mu.Lock()
	system = nil
	out.profile.PanelDNST = &profile.DNSTunnelResolvers{Resolvers: []profile.DNSResolver{{Addr: "system"}}}
	mu.Unlock()
	if changed, err := out.renew(); changed || !errors.Is(err, errDNSTResolvers) || out.current() != third {
		t.Fatalf("a network with no resolver: %v, %v", changed, err)
	}
	_ = out.Close()
	mu.Lock()
	system = []netip.Addr{netip.MustParseAddr("203.0.113.1")}
	mu.Unlock()
	if changed, err := out.renew(); changed || !errors.Is(err, errDNSTClosed) || out.current() != nil {
		t.Fatalf("a closed outbound renewed: %v, %v", changed, err)
	}
	if _, err := out.DialTCP(context.Background(), netip.MustParseAddrPort(dnstTestTarget)); !errors.Is(err, errDNSTClosed) {
		t.Fatalf("a closed outbound dialed: %v", err)
	}
}

// fixedAsker answers every question with the test answer and counts them.
type fixedAsker struct{ asked chan []byte }

func (fixedAsker) ready() bool { return true }
func (fixedAsker) rest()       {}
func (fixedAsker) close()      {}
func (a fixedAsker) ask(_ context.Context, query []byte) []byte {
	a.asked <- query
	answer := dnstTestAnswer(query)
	copy(answer[:2], query[:2])
	return answer
}

// In the bridge a DNS flow lives although the path refuses UDP: its questions are answered by the tunnel's resolver.
// Any other UDP flow is turned away.
func TestBridgeAnswersDNSOverAPathWithoutUDP(t *testing.T) {
	asker := fixedAsker{asked: make(chan []byte, 4)}
	bridge, err := newGvisorBridge(context.Background(), newPacketTun(), 1500, &dnstOutbound{}, nil, nil, nil, nil, nil, nil, asker)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()

	app, local := net.Pipe()
	defer app.Close()
	go bridge.runUDP(local, netip.AddrPort{}, netip.MustParseAddrPort("10.0.0.2:53"), appNone)
	query := dnsQuery(t, 0x0D0E, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	_ = app.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := app.Write(query); err != nil {
		t.Fatalf("the DNS flow was not accepted: %v", err)
	}
	buf := make([]byte, 512)
	n, err := app.Read(buf)
	if err != nil || !bytes.Equal(buf[:2], query[:2]) || !bytes.Equal(buf[n-4:n], []byte{192, 0, 2, 77}) {
		t.Fatalf("answer %x, %v", buf[:n], err)
	}
	if got := <-asker.asked; !bytes.Equal(got, query) {
		t.Fatal("the question did not reach the tunnel's resolver as it was")
	}

	other, otherLocal := net.Pipe()
	defer other.Close()
	done := make(chan struct{})
	go func() {
		bridge.runUDP(otherLocal, netip.AddrPort{}, netip.MustParseAddrPort("203.0.113.7:443"), appNone)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a UDP flow that is not DNS was kept on a path without UDP")
	}
	_ = other.SetDeadline(time.Now().Add(time.Second))
	if _, err := other.Write([]byte("quic")); err == nil {
		t.Fatal("a UDP flow that is not DNS was accepted")
	}
}

// The socket hook binds a connected socket and an unconnected one to the physical interface. The unconnected one is
// what the library opens for the tunnel's datagrams: "udp" on 0.0.0.0, which Go makes an IPv6 socket that carries IPv4
// too. Its IPv4 side must be bound as well, or the queries would follow the routes into the adapter.
func TestDNSTunnelControlBindsToThePhysicalInterface(t *testing.T) {
	index, err := netcfg.PhysicalInterfaceIndex4()
	if err != nil {
		t.Skip("no network on this machine")
	}
	boundTo := func(conn syscall.Conn) uint32 {
		t.Helper()
		raw, err := conn.SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		var value int
		var optErr error
		if err := raw.Control(func(fd uintptr) {
			value, optErr = windows.GetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, 31) // IP_UNICAST_IF
		}); err != nil || optErr != nil {
			t.Fatalf("read IP_UNICAST_IF: %v, %v", err, optErr)
		}
		if uint32(value) > 0xFFFF { // set in network byte order; some Windows versions read it back that way too
			return bits.ReverseBytes32(uint32(value))
		}
		return uint32(value)
	}
	listen := net.ListenConfig{Control: dnstControl}
	conn, err := listen.ListenPacket(context.Background(), "udp", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("an unconnected socket: %v", err)
	}
	defer conn.Close()
	if got := boundTo(conn.(*net.UDPConn)); got != index {
		t.Fatalf("the unconnected socket's IPv4 side is bound to interface %d; want %d", got, index)
	}
	dialer := net.Dialer{Control: dnstControl}
	connected, err := dialer.Dial("udp", "192.0.2.53:53")
	if err != nil {
		t.Fatalf("a connected socket: %v", err)
	}
	defer connected.Close()
	want, err := netcfg.PhysicalInterfaceIndexFor(netip.MustParseAddr("192.0.2.53"))
	if err != nil {
		t.Fatal(err)
	}
	if got := boundTo(connected.(*net.UDPConn)); got != want {
		t.Fatalf("the connected socket is bound to interface %d; want %d", got, want)
	}
}
