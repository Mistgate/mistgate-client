//go:build windows

package diag

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"github.com/amnezia-vpn/amneziawg-go/v3/device"
	"github.com/amnezia-vpn/amneziawg-go/v3/tun/netstack"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// awgTestServer is an AmneziaWG server on loopback, and the profile of its one client.
func awgTestServer(t *testing.T) (*profile.AWG, netip.AddrPort) {
	t.Helper()
	var keys [2]*ecdh.PrivateKey
	for i := range keys {
		var err error
		if keys[i], err = ecdh.X25519().GenerateKey(rand.Reader); err != nil {
			t.Fatal(err)
		}
	}
	server, user := keys[0], keys[1]
	tunnel, _, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr("10.0.0.1")}, nil, 1280)
	if err != nil {
		t.Fatal(err)
	}
	d := device.NewDevice(tunnel, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	t.Cleanup(d.Close)
	if err := d.IpcSet(fmt.Sprintf("private_key=%x\npublic_key=%x\nallowed_ip=10.0.0.2/32\n", server.Bytes(), user.PublicKey().Bytes())); err != nil {
		t.Fatal(err)
	}
	if err := d.Up(); err != nil {
		t.Fatal(err)
	}
	state, err := d.IpcGet()
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(state, "listen_port=")
	port, _, _ := strings.Cut(rest, "\n")
	endpoint, err := netip.ParseAddrPort("127.0.0.1:" + port)
	if err != nil {
		t.Fatal(err)
	}
	p, err := profile.ParseAWG("[Interface]\nAddress = 10.0.0.2/32\nPrivateKey = " + base64.StdEncoding.EncodeToString(user.Bytes()) +
		"\n[Peer]\nPublicKey = " + base64.StdEncoding.EncodeToString(server.PublicKey().Bytes()) +
		"\nAllowedIPs = 0.0.0.0/0\nEndpoint = " + endpoint.String() + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if p.ServerKey != hex.EncodeToString(server.PublicKey().Bytes()) {
		t.Fatal("the profile has another key")
	}
	return p, endpoint
}

// The clock stands still, as it does within one tick of Windows: a server that answered has a round trip all the same, of
// a millisecond, for zero milliseconds are read as none. The clock is ahead, so that a measure by another one shows.
func TestRoundTripWithinOneTick(t *testing.T) {
	now := time.Now().Add(time.Hour)
	clock = func() time.Time { return now }
	defer func() { clock = time.Now }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	physical := loopbackInterface(t)

	t.Run("awg", func(t *testing.T) {
		p, endpoint := awgTestServer(t)
		if rtt, err := attemptAWG(ctx, p, endpoint, physical, 10*time.Second); err != nil || rtt != time.Millisecond {
			t.Errorf("%v, %v", rtt, err)
		}
	})
	t.Run("hysteria2", func(t *testing.T) {
		p := hy2TestServer(t, "none")
		endpoint := netip.AddrPortFrom(netip.MustParseAddr(p.Host), p.Port)
		if rtt, err := attemptHy2(ctx, p, endpoint, physical); err != nil || rtt != time.Millisecond {
			t.Errorf("%v, %v", rtt, err)
		}
	})
	l, err := net.Listen("tcp4", "127.0.0.1:0") // a TCP connect is all that Latency asks of these three
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := uint16(l.Addr().(*net.TCPAddr).Port)
	for _, p := range []profile.Profile{
		{Protocol: "vless", VLESS: &profile.VLESS{Host: "127.0.0.1", Port: port}},
		{Protocol: "trusttunnel", TT: &profile.TrustTunnel{Addresses: []string{l.Addr().String()}}},
		{Protocol: "mist", Mist: &profile.Mist{Paths: []profile.MistPath{{Host: "127.0.0.1", Port: port}}}},
	} {
		t.Run(p.Protocol, func(t *testing.T) {
			if rtt, err := Latency(ctx, p, 10*time.Second); err != nil || rtt != time.Millisecond {
				t.Errorf("%v, %v", rtt, err)
			}
		})
	}
}
