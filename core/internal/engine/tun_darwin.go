//go:build darwin

package engine

import (
	"errors"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
)

const utunOffset = 4

// packetUTun wraps a Darwin utun Device so callers like gvisorBridge can read
// and write IP packets at offset 0 while NativeTun receives the 4-byte
// BSD utun header headroom it requires.
type packetUTun struct {
	tun.Device
}

func newPacketUTun(dev tun.Device) *packetUTun {
	return &packetUTun{Device: dev}
}

func (p *packetUTun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	if offset >= utunOffset {
		return p.Device.Read(bufs, sizes, offset)
	}
	if len(bufs) == 0 {
		return 0, nil
	}
	shifted := make([][]byte, len(bufs))
	for i, b := range bufs {
		if len(b) <= offset {
			return 0, errors.New("utun read buffer too small")
		}
		shifted[i] = make([]byte, utunOffset+len(b)-offset)
	}
	n, err := p.Device.Read(shifted, sizes, utunOffset)
	for i := 0; i < n; i++ {
		if sizes[i] > 0 {
			copied := copy(bufs[i][offset:], shifted[i][utunOffset:utunOffset+sizes[i]])
			sizes[i] = copied
		}
	}
	return n, err
}

func (p *packetUTun) Write(bufs [][]byte, offset int) (int, error) {
	if offset >= utunOffset {
		return p.Device.Write(bufs, offset)
	}
	shifted := make([][]byte, len(bufs))
	for i, b := range bufs {
		if len(b) < offset {
			return 0, errors.New("utun write buffer smaller than offset")
		}
		buf := make([]byte, utunOffset+len(b)-offset)
		copy(buf[utunOffset:], b[offset:])
		shifted[i] = buf
	}
	return p.Device.Write(shifted, utunOffset)
}