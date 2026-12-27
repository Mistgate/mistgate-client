//go:build windows

package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/apernet/quic-go"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// firstFlight is a net.PacketConn that keeps what a QUIC client sends before any answer.
type firstFlight struct {
	sent   chan []byte
	closed chan struct{}
	once   sync.Once
}

func (f *firstFlight) WriteTo(p []byte, _ net.Addr) (int, error) {
	select {
	case f.sent <- bytes.Clone(p):
	default:
	}
	return len(p), nil
}
func (f *firstFlight) ReadFrom([]byte) (int, net.Addr, error) {
	<-f.closed
	return 0, nil, net.ErrClosed
}
func (f *firstFlight) Close() error { return nil }
func (f *firstFlight) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5000}
}
func (f *firstFlight) SetDeadline(time.Time) error { return nil }
func (f *firstFlight) SetReadDeadline(at time.Time) error { // how the client ends its reader
	if !at.IsZero() {
		f.once.Do(func() { close(f.closed) })
	}
	return nil
}
func (f *firstFlight) SetWriteDeadline(time.Time) error { return nil }

// quicHello is the first flight of a real QUIC client that opens name: with the post-quantum key it is several datagrams.
func quicHello(t *testing.T, name string) [][]byte {
	t.Helper()
	f := &firstFlight{sent: make(chan []byte, 16), closed: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond) // before the first repeat
	defer cancel()
	_, _ = quic.Dial(ctx, f, &net.UDPAddr{IP: net.IPv4(203, 0, 113, 7), Port: 443}, &tls.Config{ServerName: name, NextProtos: []string{"h3"}}, &quic.Config{})
	var flight [][]byte
	for len(f.sent) > 0 {
		if p := <-f.sent; len(p) >= 1200 { // an Initial is padded; the rest is the client giving up
			flight = append(flight, p)
		}
	}
	if len(flight) == 0 {
		t.Fatal("the client sent nothing")
	}
	return flight
}

// In "selected" a listed site goes through the VPN also over QUIC, whether or not the bridge saw its DNS answer.
func TestQUICToAListedSiteGoesThroughTheVPN(t *testing.T) {
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.SetRules(geo.Rules{VPN: geo.Selection{Sites: []string{"listed.example"}}}); err != nil {
		t.Fatal(err)
	}
	rules := portsRules{hasSiteRules: func() bool { return true }, shouldDirect: func(address netip.Addr, name string, remembered []string) bool {
		return directByRulesNames(address, name, remembered, "selected", nil, store.ActiveSiteRules())
	}}
	for _, test := range []struct {
		name, site string
		dnsSeen    bool
		vpn        bool
	}{
		{"a listed site, its DNS seen", "listed.example", true, true},
		{"a listed site, the browser encrypts DNS", "listed.example", false, true},
		{"another site, the browser encrypts DNS", "other.example", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newPortsRig(t, portsTo(""), portsTo(""), rules)
			if test.dnsSeen {
				r.remember(portsAddr, test.site)
			}
			flight := quicHello(t, test.site)
			t.Logf("%d datagrams of %d bytes", len(flight), len(flight[0]))
			conn, err := gonet.DialUDP(r.tun.stack, nil, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4(portsAddr.As4()), Port: 443}, ipv4.ProtocolNumber)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			for _, datagram := range flight {
				portsSend(t, conn, datagram)
			}
			select {
			case <-r.vpn.udp:
				if !test.vpn {
					t.Fatal("went through the VPN")
				}
			case <-r.direct.udp:
				if test.vpn {
					t.Fatal("went past the VPN")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("went nowhere")
			}
		})
	}
}
