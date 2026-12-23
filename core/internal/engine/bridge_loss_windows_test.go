package engine

import (
	"context"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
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

// Fast downloads over an adapter that pauses must all arrive, and without most of their packets going out again: a packet
// sent too many times ends its connection. How often one breaks is luck, how much is sent again is not.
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
				_, _ = conn.Write(make([]byte, size))
			}()
		}
	}()
	device := &pausingTun{appTun: newAppTun(t)}
	bridge, err := newGvisorBridge(context.Background(), device, 1500, portsTo(ln.Addr().String()), nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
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
			if n, err := io.Copy(io.Discard, conn); err != nil || n != size {
				t.Errorf("download %d ended after %d of %d bytes: %v", i, n, size, err)
			}
		})
	}
	all.Wait()
	stats := bridge.stack.Stats().TCP
	sent, again := stats.SegmentsSent.Value(), stats.Retransmits.Value()
	t.Logf("%d segments sent, %d of them again, %d connections given up", sent, again, stats.EstablishedTimedout.Value())
	if again > sent/5 {
		t.Errorf("%d of %d segments were sent again", again, sent)
	}
}
