//go:build windows

package engine

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/checksum"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

// silentTCP never answers a dial, as an address nobody has; live is one that does.
type silentTCP struct {
	failingOutbound
	live   netip.AddrPort
	dialed chan struct{}
	once   sync.Once
}

func (o *silentTCP) DialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	if target == o.live {
		o.once.Do(func() { close(o.dialed) }) // the first packet is repeated
		return nil, net.ErrClosed
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// synPacket is the first packet of a TCP connection.
func synPacket(src, dst netip.AddrPort) []byte {
	packet := make([]byte, header.IPv4MinimumSize+header.TCPMinimumSize)
	from, to := tcpip.AddrFrom4(src.Addr().As4()), tcpip.AddrFrom4(dst.Addr().As4())
	ip := header.IPv4(packet)
	ip.Encode(&header.IPv4Fields{TotalLength: uint16(len(packet)), TTL: 64, Protocol: uint8(tcp.ProtocolNumber), SrcAddr: from, DstAddr: to})
	ip.SetChecksum(^ip.CalculateChecksum())
	t := header.TCP(packet[header.IPv4MinimumSize:])
	t.Encode(&header.TCPFields{SrcPort: src.Port(), DstPort: dst.Port(), SeqNum: 1, DataOffset: header.TCPMinimumSize, Flags: header.TCPFlagSyn, WindowSize: 65535})
	t.SetChecksum(^t.CalculateChecksum(checksum.Combine(header.PseudoHeaderChecksum(tcp.ProtocolNumber, from, to, header.TCPMinimumSize), 0)))
	return packet
}

// A program that tries more dead addresses than the stack has places for must not stop the connections of the others.
func TestDeadAddressesDoNotStopNewConnections(t *testing.T) {
	was := tcpDialTimeout
	tcpDialTimeout = 200 * time.Millisecond
	vpn := &silentTCP{live: netip.MustParseAddrPort("203.0.113.8:4000"), dialed: make(chan struct{})}
	device := newPacketTun()
	bridge, err := newGvisorBridge(context.Background(), device, 1500, vpn, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bridge.Close(); tcpDialTimeout = was })
	app := netip.MustParseAddr("198.18.0.1")
	for port := uint16(10000); port < 10000+1100; port++ {
		device.in <- synPacket(netip.AddrPortFrom(app, port), netip.MustParseAddrPort("203.0.113.7:4000"))
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); { // the program repeats its SYN
		device.in <- synPacket(netip.AddrPortFrom(app, 9000), vpn.live)
		select {
		case <-vpn.dialed:
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatal("a connection to a live address is not even tried")
}

// The time given for opening ends with the opening: a DNS connection of a run with no server goes on after it.
func TestTheDialTimeDoesNotEndTheConnection(t *testing.T) {
	was := tcpDialTimeout
	tcpDialTimeout = 50 * time.Millisecond
	defer func() { tcpDialTimeout = was }()
	run, stop := context.WithCancel(context.Background())
	defer stop()
	chain := &dnsChain{steps: []dnsStep{answeringStep{t}}, sticky: 1}
	bridge := &gvisorBridge{vpn: noTunnelOutbound{chain: chain, run: run}}
	conn, _, err := bridge.dialTCPName(run, netip.MustParseAddrPort("198.18.0.2:53"), "", appNone)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	time.Sleep(100 * time.Millisecond)
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	query := dnsQuery(t, 7, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	if _, err := conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(query))), query...)); err != nil {
		t.Fatal(err)
	}
	var size [2]byte
	if _, err := io.ReadFull(conn, size[:]); err != nil {
		t.Fatal(err)
	}
	answer := make([]byte, binary.BigEndian.Uint16(size[:]))
	if _, err := io.ReadFull(conn, answer); err != nil || gradeAnswer(answer) != dnsGood {
		t.Fatalf("grade %d, %v", gradeAnswer(answer), err)
	}
}

type answeringStep struct{ t *testing.T }

func (s answeringStep) ask(ctx context.Context, query []byte) []byte {
	if ctx.Err() != nil {
		return nil
	}
	return replyFor(s.t, query, 7, [4]byte{93, 184, 215, 14}) // a public address: a reserved one counts as a stub
}
