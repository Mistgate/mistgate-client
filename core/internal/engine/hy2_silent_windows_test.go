//go:build windows

package engine

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/server"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

type anyHy2User struct{}

func (anyHy2User) Authenticate(net.Addr, string, uint64) (bool, string) { return true, "u" }

// A server that went silent under load must not hold the end of a run: the library redials for each waiting UDP flow,
// one whole handshake after another.
func TestSilentHy2ServerDoesNotHoldTheClose(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	address := socket.LocalAddr().(*net.UDPAddr)
	srv, err := server.NewServer(&server.Config{
		TLSConfig:  server.TLSConfig{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}},
		QUICConfig: server.QUICConfig{MaxIdleTimeout: 4 * time.Second}, // the client sees the silence sooner
		Conn:       socket, Authenticator: anyHy2User{},
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hy2, err := startHy2(ctx, &profile.Hy2{Host: "127.0.0.1", Port: uint16(address.Port), Obfs: "none", ServerName: "test", Insecure: true}, address.AddrPort())
	if err != nil {
		t.Fatal(err)
	}
	device := newPacketTun()
	bridge, err := newGvisorBridge(ctx, device, 1500, hy2Outbound{client: hy2}, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	_ = srv.Close()
	_ = socket.Close()
	silent, err := net.ListenUDP("udp4", address) // takes the packets and never answers
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		conn, err := hy2.UDP()
		if err != nil {
			break // the client knows now, and redials at the next flow
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("the client never noticed that the server is gone")
		}
	}
	target := netip.MustParseAddrPort("203.0.113.7:4000")
	for port := uint16(50000); port < 50006; port++ {
		device.in <- udpPacket(netip.AddrPortFrom(netip.MustParseAddr("198.18.0.1"), port), target, []byte("x"))
	}
	time.Sleep(500 * time.Millisecond) // the flows wait for the client by now

	start := time.Now()
	cancel()
	bridge.Close()
	took := time.Since(start)
	t.Logf("close took %v", took)
	if took > 2*time.Second {
		t.Fatalf("a silent server held the close for %v", took)
	}
	// Nothing is left dialing behind the closed run either: only the handshake that was already under way.
	start = time.Now()
	_ = hy2.Close()
	t.Logf("client close took %v", time.Since(start))
	if took := time.Since(start); took > 12*time.Second {
		t.Fatalf("the client went on dialing for %v after the end", took)
	}
}
