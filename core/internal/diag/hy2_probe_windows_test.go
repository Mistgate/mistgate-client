//go:build windows

package diag

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/server"
	"github.com/apernet/hysteria/extras/v2/obfs"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

type hy2TestUser struct{}

func (hy2TestUser) Authenticate(_ net.Addr, auth string, _ uint64) (bool, string) {
	return auth == "user", "u"
}

// hy2TestServer is a Hysteria2 server on loopback behind the obfuscation named kind.
func hy2TestServer(t *testing.T, kind string) *profile.Hy2 {
	t.Helper()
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
	port := uint16(socket.LocalAddr().(*net.UDPAddr).Port)
	var conn net.PacketConn = socket
	switch kind {
	case "salamander":
		conn, err = obfs.WrapPacketConnSalamander(socket, []byte("password"))
	case "gecko":
		conn, err = obfs.WrapPacketConnGecko(socket, obfs.GeckoOptions{Password: []byte("password")})
	}
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.NewServer(&server.Config{
		TLSConfig: server.TLSConfig{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}},
		Conn:      conn, Authenticator: hy2TestUser{},
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Close(); _ = conn.Close() })
	p := &profile.Hy2{Host: "127.0.0.1", Port: port, Auth: "user", Obfs: kind, ServerName: "test", Insecure: true}
	if kind != "none" {
		p.ObfsPassword = "password"
	}
	return p
}

// The check that Auto and the server list go by: a server that works answers, whatever its obfuscation; one that
// refuses the user or is silent does not, and nothing of the check is left running.
func TestAttemptHy2(t *testing.T) {
	physical := loopbackInterface(t)
	silent, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	for _, kind := range []string{"none", "salamander", "gecko"} {
		t.Run(kind, func(t *testing.T) {
			p := hy2TestServer(t, kind)
			servers := 0 // the server's own Gecko socket; its goroutine may not have begun yet
			if kind == "gecko" {
				servers = 1
				for deadline := time.Now().Add(5 * time.Second); geckoSockets() != 1; time.Sleep(time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("%d Gecko sockets, want the server's one", geckoSockets())
					}
				}
			}
			attempt := func(p *profile.Hy2, port uint16, wait time.Duration) (time.Duration, error) {
				ctx, cancel := context.WithTimeout(context.Background(), wait)
				defer cancel()
				return attemptHy2(ctx, p, netip.AddrPortFrom(netip.MustParseAddr(p.Host), port), physical)
			}
			start := time.Now()
			if rtt, err := attempt(p, p.Port, 10*time.Second); err != nil || rtt <= 0 || rtt > time.Since(start)+time.Millisecond {
				t.Errorf("working server: %v, %v", rtt, err)
			}
			wrong := *p
			wrong.Auth = "nobody"
			if _, err := attempt(&wrong, p.Port, 10*time.Second); !errors.Is(err, errAuthRejected) {
				t.Errorf("unknown user: %v", err)
			}
			start = time.Now()
			if _, err := attempt(p, uint16(silent.LocalAddr().(*net.UDPAddr).Port), time.Second); !errors.Is(err, errNoAnswer) {
				t.Errorf("silent server: %v", err)
			}
			if took := time.Since(start); took < 900*time.Millisecond {
				t.Errorf("a silent server was given up after %v", took)
			}
			for deadline := time.Now().Add(5 * time.Second); geckoSockets() > servers; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("%d sockets of the check are left open", geckoSockets()-servers)
				}
			}
		})
	}
}

// geckoSockets counts the Gecko sockets that are not closed: each has a goroutine until then.
func geckoSockets() int {
	stacks := make([]byte, 1<<20)
	return strings.Count(string(stacks[:runtime.Stack(stacks, true)]), "geckoPacketConn).gcLoop(")
}
