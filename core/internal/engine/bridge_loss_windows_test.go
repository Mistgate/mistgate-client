package engine

import (
	"bytes"
	"context"
	"io"
	"math/rand/v2"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

// pausingTun is the adapter that takes no packets for a moment after every 32 MB, as Windows does under load.
type pausingTun struct {
	*appTun
	taken int
}

func (p *pausingTun) Write(bufs [][]byte, offset int) (int, error) {
	for _, data := range bufs {
		p.taken += len(data)
	}
	if p.taken > 32<<20 {
		p.taken = 0
		time.Sleep(250 * time.Millisecond)
	}
	return p.appTun.Write(bufs, offset)
}

// lossStream is the bytes of one download: no two are alike, and no part of one is like another part.
func lossStream(number byte, size int) []byte {
	stream := make([]byte, size)
	_, _ = rand.NewChaCha8([32]byte{number}).Read(stream)
	return stream
}

// Fast downloads over an adapter that pauses must all arrive as they were sent, and without most of their packets going out
// again: a packet sent too many times ends its connection. How often one breaks is luck, how much is sent again is not.
func TestFastDownloadsSurviveAnAdaptersPauses(t *testing.T) {
	const flows, size = 4, 64 << 20
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var number [1]byte
				if _, err := io.ReadFull(conn, number[:]); err == nil {
					_, _ = conn.Write(lossStream(number[0], size))
				}
			}()
		}
	}()
	device := &pausingTun{appTun: newAppTun(t)}
	bridge, err := newGvisorBridge(context.Background(), device, 1500, portsTo(ln.Addr().String()), nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	var recovery tcpip.TCPRecovery
	if err := bridge.stack.TransportProtocolOption(tcp.ProtocolNumber, &recovery); err != nil || recovery != 0 {
		t.Errorf("RACK is on: %v, %v", recovery, err)
	}
	if runtime.GOMAXPROCS(0) < 4 {
		t.Skip("fewer than 4 processors do not send fast enough to show what RACK does")
	}
	var all sync.WaitGroup
	for i := range byte(flows) {
		all.Go(func() {
			conn, err := gonet.DialTCP(device.stack, tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte{192, 0, 2, i}), Port: 4443}, ipv4.ProtocolNumber)
			if err != nil {
				t.Errorf("download %d: %v", i, err)
				return
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Minute))
			if _, err := conn.Write([]byte{i}); err != nil {
				t.Errorf("download %d: %v", i, err)
				return
			}
			got, err := io.ReadAll(conn)
			if err != nil || len(got) != size {
				t.Errorf("download %d ended after %d of %d bytes: %v", i, len(got), size, err)
			}
			if !bytes.HasPrefix(lossStream(i, size), got) {
				t.Errorf("download %d brought other bytes than were sent", i)
			}
		})
	}
	all.Wait()
	stats := bridge.stack.Stats().TCP
	sent, again := stats.SegmentsSent.Value(), stats.Retransmits.Value()
	t.Logf("%d segments sent, %d of them again, %d connections given up", sent, again, stats.EstablishedTimedout.Value())
	if again > sent/2 { // 3-5 % without RACK, over 80 % with it
		t.Errorf("%d of %d segments were sent again", again, sent)
	}
}
