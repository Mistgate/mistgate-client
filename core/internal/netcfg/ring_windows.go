package netcfg

import (
	"cmp"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wintun"
)

const (
	ringCapacity = 16 << 20 // a power of two, one ring each way
	ringStuck    = 100 * time.Millisecond
	ringPacket   = 0xffff  // the longest packet
	ringSpare    = 8 << 10 // more than two packets of any MTU the adapter gets

	// As in amneziawg-go: above 800 Mbit/s both ways together an empty ring is looked at again for a while before the reader
	// sleeps, which costs more than the wait. Go's clock on Windows moves by half a millisecond or more, so the while is up to that.
	ringFast   = 100_000_000 // bytes a second
	ringWindow = time.Second / 2
	ringSpin   = 12500 * time.Nanosecond
)

// ringGuard is our own count of what lies in the ring of packets for Windows.
//
// Wintun 0.14.1 hands Windows the ring's memory itself and moves the ring's head when Windows gives a packet back, but writes
// the head after leaving its lock. Two processors may write it in the wrong order: the head goes back, a nearly full ring
// looks nearly empty, and new packets are written over those Windows still reads. The fix (WireGuard/wintun dd050927f4) is
// in no release yet.
type ringGuard struct {
	capacity uint32
	seen     uint32   // the furthest head so far
	tail     uint32   // where the next packet goes
	ends     []uint32 // where the packets from seen to tail end: the only places a new head can be at
	stuck    time.Time
	asked    uint32 // the head when a packet last went in over the limit
}

func (g *ringGuard) from(place uint32) uint32 { return (place - g.seen) & (g.capacity - 1) }

func (g *ringGuard) sent(size uint32) {
	g.tail = (g.tail + size) & (g.capacity - 1)
	g.ends = append(g.ends, g.tail)
}

// fits takes the head as it is in the ring now and says whether size more bytes may go in.
func (g *ringGuard) fits(head, size uint32, now func() time.Time) bool {
	if head >= g.capacity {
		return true // the driver has closed the ring: the library says so itself
	}
	// A head can be late by nearly the whole ring, and then looks like one ahead. So it has to be the end of a packet that
	// is still out, not only to lie between seen and tail. An old head may still be at such a place by chance. Therefore a
	// little less than half the ring is in use: after one such head Windows holds as much again as we count, and that fits too.
	if i, found := slices.BinarySearchFunc(g.ends, g.from(head), func(end, at uint32) int { return cmp.Compare(g.from(end), at) }); found {
		g.seen, g.ends, g.stuck, g.asked = head, g.ends[i+1:], time.Time{}, g.capacity
	}
	used := g.from(g.tail)
	if used+size <= g.capacity/2-ringSpare {
		return true
	}
	if used+size > g.capacity-4 {
		return false
	}
	// If the last head written was an old one, it stays: with nothing going in, nothing comes back to move it. One packet into
	// the other half overwrites nothing, and its return brings a new head. Until the head moves Windows may hold all of it, and
	// a second one could.
	switch t := now(); {
	case g.stuck.IsZero():
		g.stuck = t
		return false
	case t.Sub(g.stuck) < ringStuck || head == g.asked:
		return false
	default:
		g.stuck, g.asked = t, head
		return true
	}
}

// ringSize is what a packet takes in the ring: its size, itself, up to a multiple of 4.
func ringSize(packet int) uint32 { return uint32(4+packet+3) &^ 3 }

// ringMemory is a ring of Wintun 0.14 as it lies in memory. A packet has its size before it and does not wrap: the ring goes
// on for one longest packet beyond its end.
type ringMemory struct {
	head, tail, flag uint32
	data             [ringCapacity + ringPacket + 1]byte
}

// ringSession is what the device uses of a wintun.Session.
type ringSession interface {
	AllocateSendPacket(size int) ([]byte, error)
	SendPacket(packet []byte)
	ReceivePacket() ([]byte, error)
	ReleaseReceivePacket(packet []byte)
	ReadWaitEvent() windows.Handle
	End()
}

// ringDevice is the Wintun adapter, in place of amneziawg-go's NativeTun. What it has over that one: twice the ring, ringGuard
// before every write, the oldest packets dropped from a crowded ring, and a spoilt place in a ring passed by.
//
// The session lives as long as the adapter. To end it and start another while programs send takes Windows down: a bugcheck
// 0x50 in wintun.sys, which writes the first packet to a ring that is not there.
type ringDevice struct {
	adapter *wintun.Adapter
	session ringSession
	guarded atomic.Bool
	events  chan tun.Event
	mtu     int
	closed  chan struct{}
	once    sync.Once
	moved   atomic.Uint64 // bytes both ways since measured

	mu    sync.Mutex // what send keeps
	guard ringGuard
	head  *uint32 // the ring's own head, shared with the driver; nil until the first packet

	reading sync.Mutex // held while a packet is awaited or taken, so that Close ends no session in use

	// Of the ring of packets from Windows, for who holds reading.
	theirs   *ringMemory // nil until the first packet, and for good when the ring is not as we know it
	looked   bool        // for theirs
	read     uint32      // where the next packet is
	told     time.Time   // of a spoilt ring
	measured time.Time
	fast     bool
}

// busy says whether so much goes through that a sleep is not worth it.
func (d *ringDevice) busy(now time.Time) bool {
	if past := now.Sub(d.measured); past >= ringWindow {
		d.fast = float64(d.moved.Swap(0)) >= ringFast*past.Seconds()
		d.measured = now
	}
	return d.fast
}

func newRingDevice(name string, guid *windows.GUID, mtu int) (*ringDevice, error) {
	adapter, err := wintun.CreateAdapter(name, tun.WintunTunnelType, guid)
	if err != nil {
		return nil, fmt.Errorf("create the adapter: %w", err)
	}
	session, err := adapter.StartSession(ringCapacity)
	if err != nil {
		_ = adapter.Close()
		return nil, fmt.Errorf("start the session: %w", err)
	}
	// Only 0.14 is known to need the guard and to have its rings as we expect them; the next release has the fix.
	version, err := wintun.RunningVersion()
	d := newRingDeviceOn(session, mtu, err == nil && version == 14)
	d.adapter = adapter
	if !d.guarded.Load() {
		slog.Warn("netcfg: not Wintun 0.14, its ring is left without our guard", "version", fmt.Sprintf("%d.%d", version>>16, version&0xffff), "error", err)
	}
	return d, nil
}

func newRingDeviceOn(session ringSession, mtu int, guarded bool) *ringDevice {
	d := &ringDevice{session: session, mtu: mtu, events: make(chan tun.Event, 1), closed: make(chan struct{}), guard: ringGuard{capacity: ringCapacity}}
	d.guarded.Store(guarded)
	return d
}

func (d *ringDevice) isClosed() bool {
	select {
	case <-d.closed:
		return true
	default:
		return false
	}
}

func (d *ringDevice) LUID() uint64             { return d.adapter.LUID() }
func (d *ringDevice) File() *os.File           { return nil }
func (d *ringDevice) MTU() (int, error)        { return d.mtu, nil }
func (d *ringDevice) Name() (string, error)    { return "Mistgate", nil }
func (d *ringDevice) Events() <-chan tun.Event { return d.events }
func (d *ringDevice) BatchSize() int           { return 1 }

func (d *ringDevice) Close() error {
	d.once.Do(func() {
		close(d.closed)
		_ = windows.SetEvent(d.session.ReadWaitEvent())
		d.reading.Lock()
		defer d.reading.Unlock()
		d.mu.Lock()
		defer d.mu.Unlock()
		d.session.End()
		if d.adapter != nil { // a test has none
			_ = d.adapter.Close()
		}
		close(d.events)
	})
	return nil
}

// receive copies the next packet from Windows and gives its place back. It reads the ring itself: the library stops for good at
// a spoilt place, and panics at an empty packet.
func (d *ringDevice) receive(into []byte) (int, error) {
	if d.theirs == nil {
		return d.receiveByLibrary(into)
	}
	for {
		tail := atomic.LoadUint32(&d.theirs.tail)
		if tail >= ringCapacity {
			return 0, windows.ERROR_HANDLE_EOF
		}
		if tail == d.read {
			return 0, windows.ERROR_NO_MORE_ITEMS
		}
		size := *(*uint32)(unsafe.Pointer(&d.theirs.data[d.read]))
		if size == 0 || size > ringPacket || ringSize(int(size)) > (tail-d.read)&(ringCapacity-1) {
			// The driver wrote over packets that were not read. A packet always begins at the tail, so what is before it goes.
			if now := time.Now(); now.Sub(d.told) > time.Minute {
				d.told = now
				slog.Warn("netcfg: Wintun's ring of outgoing packets was spoilt, some are lost")
			}
			d.giveBack(tail)
			continue
		}
		n := copy(into, d.theirs.data[d.read+4:][:size])
		d.giveBack((d.read + ringSize(int(size))) & (ringCapacity - 1))
		return n, nil
	}
}

func (d *ringDevice) giveBack(to uint32) {
	d.read = to
	atomic.StoreUint32(&d.theirs.head, to)
}

// receiveByLibrary takes the first packet, which shows where the ring is, and all of them when the ring is not as we know it.
func (d *ringDevice) receiveByLibrary(into []byte) (int, error) {
	packet, err := d.session.ReceivePacket()
	if err != nil {
		return 0, err
	}
	if len(packet) == 0 {
		return 0, windows.ERROR_INVALID_DATA
	}
	var ring *ringMemory
	if d.guarded.Load() && !d.looked {
		// The first packet lies at the ring's beginning, right after its head, tail and flag and its own size.
		if ring = (*ringMemory)(unsafe.Add(unsafe.Pointer(&packet[0]), -16)); atomic.LoadUint32(&ring.head) != 0 {
			ring = nil
			slog.Warn("netcfg: Wintun's ring of outgoing packets is not where it is expected, the library reads it")
		}
	}
	d.looked = true
	n, size := copy(into, packet), ringSize(len(packet))
	d.session.ReleaseReceivePacket(packet)
	d.theirs, d.read = ring, size
	return n, nil
}

// crowded says that more than half of the ring of packets from Windows is waiting.
func (d *ringDevice) crowded() bool {
	if d.theirs == nil {
		return false
	}
	tail := atomic.LoadUint32(&d.theirs.tail)
	return tail < ringCapacity && (tail-d.read)&(ringCapacity-1) > ringCapacity/2
}

// thin drops the oldest packets from Windows while they take more than half the ring. The driver would drop the newest ones
// from a full ring itself, but it reads the ring's head outside its lock: when several processors send at once into a nearly
// full ring, they write over packets that are not read yet, and the ring is spoilt.
func (d *ringDevice) thin() {
	d.reading.Lock()
	defer d.reading.Unlock()
	d.drop()
}

// drop is thin for who holds reading.
func (d *ringDevice) drop() {
	for !d.isClosed() && d.crowded() {
		if _, err := d.receive(nil); err != nil {
			return // Read will meet it too
		}
	}
}

// Read is called by one goroutine.
func (d *ringDevice) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	d.reading.Lock()
	defer d.reading.Unlock()
	began := time.Now()
	for {
		if d.isClosed() {
			return 0, os.ErrClosed
		}
		d.drop()
		n, err := d.receive(bufs[0][offset:])
		switch err {
		case nil:
			sizes[0] = n
			d.moved.Add(uint64(n))
			return 1, nil
		case windows.ERROR_NO_MORE_ITEMS:
			if now := time.Now(); d.busy(now) && now.Sub(began) < ringSpin {
				continue
			}
			_, _ = windows.WaitForSingleObject(d.session.ReadWaitEvent(), windows.INFINITE)
			began = time.Now()
		case windows.ERROR_HANDLE_EOF:
			return 0, os.ErrClosed
		default:
			return 0, fmt.Errorf("read from Wintun: %w", err)
		}
	}
}

func (d *ringDevice) Write(bufs [][]byte, offset int) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, buf := range bufs {
		if d.isClosed() {
			return i, os.ErrClosed
		}
		if len(buf) <= offset {
			continue
		}
		if err := d.send(buf[offset:]); err != nil {
			return i, err
		}
	}
	return len(bufs), nil
}

// send drops the packet when the ring is full.
func (d *ringDevice) send(data []byte) error {
	size := ringSize(len(data))
	if d.head != nil && !d.guard.fits(atomic.LoadUint32(d.head), size, time.Now) {
		return nil
	}
	packet, err := d.session.AllocateSendPacket(len(data))
	switch err {
	case nil:
	case windows.ERROR_BUFFER_OVERFLOW:
		d.guard.asked = d.guard.capacity // it did not go in, a shorter one may
		return nil
	case windows.ERROR_HANDLE_EOF:
		return os.ErrClosed
	default:
		return fmt.Errorf("write to Wintun: %w", err)
	}
	copy(packet, data)
	d.moved.Add(uint64(len(data)))
	if d.guarded.Load() && d.head == nil {
		// The first packet of a session lies at the ring's beginning, right after its head, tail and flag and its own size.
		head := (*uint32)(unsafe.Add(unsafe.Pointer(&packet[0]), -16))
		tail := (*uint32)(unsafe.Add(unsafe.Pointer(&packet[0]), -12))
		empty := atomic.LoadUint32(head) == 0 && atomic.LoadUint32(tail) == 0
		d.session.SendPacket(packet)
		if !empty || atomic.LoadUint32(tail) != size {
			d.guarded.Store(false)
			slog.Warn("netcfg: Wintun's ring is not where it is expected, it is left without our guard")
			return nil
		}
		d.head = head
	} else {
		d.session.SendPacket(packet)
	}
	if d.head != nil { // or nobody takes what is sent out of the guard again
		d.guard.sent(size)
	}
	return nil
}
