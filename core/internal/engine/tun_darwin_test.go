//go:build darwin

package engine

import (
	"bytes"
	"os"
	"testing"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
)

type fakeUTunDevice struct {
	readPackets  [][]byte
	readOffset   int
	writePackets [][]byte
	writeOffset  int
}

func (f *fakeUTunDevice) File() *os.File              { return nil }
func (f *fakeUTunDevice) MTU() (int, error)           { return 1420, nil }
func (f *fakeUTunDevice) Name() (string, error)       { return "utun99", nil }
func (f *fakeUTunDevice) Events() <-chan tun.Event    { return nil }
func (f *fakeUTunDevice) Close() error                { return nil }
func (f *fakeUTunDevice) BatchSize() int              { return 1 }

func (f *fakeUTunDevice) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	f.readOffset = offset
	n := min(len(bufs), len(f.readPackets))
	for i := 0; i < n; i++ {
		copy(bufs[i][offset:], f.readPackets[i])
		sizes[i] = len(f.readPackets[i])
	}
	return n, nil
}

func (f *fakeUTunDevice) Write(bufs [][]byte, offset int) (int, error) {
	f.writeOffset = offset
	for _, b := range bufs {
		pkt := append([]byte(nil), b[offset:]...)
		f.writePackets = append(f.writePackets, pkt)
	}
	return len(bufs), nil
}

func TestPacketUTunTranslatesZeroOffset(t *testing.T) {
	pkt := []byte{0x45, 0x00, 0x00, 0x14, 0xaa, 0xbb}
	fake := &fakeUTunDevice{readPackets: [][]byte{pkt}}
	utun := newPacketUTun(fake)

	bufs := [][]byte{make([]byte, 64)}
	sizes := []int{0}
	n, err := utun.Read(bufs, sizes, 0)
	if err != nil || n != 1 || fake.readOffset != utunOffset {
		t.Fatalf("Read = (%d, %v) offset=%d, want (1, nil) offset=%d", n, err, fake.readOffset, utunOffset)
	}
	if !bytes.Equal(bufs[0][:sizes[0]], pkt) {
		t.Fatalf("Read payload = %x, want %x", bufs[0][:sizes[0]], pkt)
	}

	written, err := utun.Write([][]byte{pkt}, 0)
	if err != nil || written != 1 || fake.writeOffset != utunOffset {
		t.Fatalf("Write = (%d, %v) offset=%d, want (1, nil) offset=%d", written, err, fake.writeOffset, utunOffset)
	}
	if len(fake.writePackets) != 1 || !bytes.Equal(fake.writePackets[0], pkt) {
		t.Fatalf("Write payload = %x, want %x", fake.writePackets, pkt)
	}
}

func TestPacketUTunPassesThroughLargerOffset(t *testing.T) {
	pkt := []byte{0x60, 0x00, 0x00, 0x00}
	fake := &fakeUTunDevice{readPackets: [][]byte{pkt}}
	utun := newPacketUTun(fake)

	bufs := [][]byte{make([]byte, 64)}
	sizes := []int{0}
	n, err := utun.Read(bufs, sizes, 16)
	if err != nil || n != 1 || fake.readOffset != 16 {
		t.Fatalf("Read(16) = (%d, %v) offset=%d", n, err, fake.readOffset)
	}
	if !bytes.Equal(bufs[0][16:16+sizes[0]], pkt) {
		t.Fatalf("Read(16) payload = %x, want %x", bufs[0][16:16+sizes[0]], pkt)
	}
}