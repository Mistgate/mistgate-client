//go:build darwin

package engine

import (
	"errors"
	"sync"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
)

const utunOffset = 4

// packetUTun wraps a Darwin utun Device so callers like gvisorBridge can read
// and write IP packets at offset 0 while NativeTun receives the 4-byte
// BSD utun header headroom it requires, without per-packet heap allocations.
type packetUTun struct {
	tun.Device
	batch    int
	readMu   sync.Mutex
	readBuf  [][]byte
	writeMu  sync.Mutex
	writeBuf [][]byte
}

func newPacketUTun(dev tun.Device) *packetUTun {
	batch := max(dev.BatchSize(), 1)
	return &packetUTun{Device: dev, batch: batch}
}

func (p *packetUTun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	if offset < 0 {
		return 0, errors.New("negative utun offset")
	}
	if offset >= utunOffset {
		return p.Device.Read(bufs, sizes, offset)
	}
	count := min(len(bufs), p.batch)
	if count == 0 {
		return 0, nil
	}
	if len(sizes) < count {
		return 0, errors.New("utun sizes slice too small")
	}
	p.readMu.Lock()
	defer p.readMu.Unlock()
	if cap(p.readBuf) < count {
		p.readBuf = make([][]byte, count)
	}
	shifted := p.readBuf[:count]
	for i := 0; i < count; i++ {
		if len(bufs[i]) <= offset {
			return 0, errors.New("utun read buffer too small")
		}
		need := utunOffset + len(bufs[i]) - offset
		if cap(shifted[i]) < need {
			shifted[i] = make([]byte, need)
		} else {
			shifted[i] = shifted[i][:need]
		}
	}
	n, err := p.Device.Read(shifted, sizes, utunOffset)
	for i := 0; i < n && i < count; i++ {
		if sizes[i] > 0 {
			maxCopy := min(sizes[i], len(shifted[i])-utunOffset)
			sizes[i] = copy(bufs[i][offset:], shifted[i][utunOffset:utunOffset+maxCopy])
		}
	}
	return n, err
}

func (p *packetUTun) Write(bufs [][]byte, offset int) (int, error) {
	if offset < 0 {
		return 0, errors.New("negative utun offset")
	}
	if offset >= utunOffset {
		return p.Device.Write(bufs, offset)
	}
	if len(bufs) == 0 {
		return 0, nil
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if cap(p.writeBuf) < len(bufs) {
		p.writeBuf = make([][]byte, len(bufs))
	}
	shifted := p.writeBuf[:len(bufs)]
	for i, b := range bufs {
		if len(b) <= offset {
			return 0, errors.New("utun write buffer empty or smaller than offset")
		}
		need := utunOffset + len(b) - offset
		if cap(shifted[i]) < need {
			shifted[i] = make([]byte, need)
		} else {
			shifted[i] = shifted[i][:need]
		}
		copy(shifted[i][utunOffset:], b[offset:])
	}
	return p.Device.Write(shifted, utunOffset)
}
