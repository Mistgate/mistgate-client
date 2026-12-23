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
	ringRest     = time.Second // between two new rings

	// As in amneziawg-go: above 800 Mbit/s both ways together an empty ring is looked at again for a while before the reader
	// sleeps, which costs more than the wait. Go's clock on Windows moves every half a millisecond, so the while is up to that.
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
	// is still out, not only to lie between seen and tail. An old head may still be at such a place by chance. Therefore half
	// the ring at most is in use: after one such head Windows holds up to a half more than we count, and that fits too.
	if i, found := slices.BinarySearchFunc(g.ends, g.from(head), func(end, at uint32) int { return cmp.Compare(g.from(end), at) }); found {
		g.seen, g.ends, g.stuck = head, g.ends[i+1:], time.Time{}
	}
	used := g.from(g.tail)
	if used+size <= g.capacity/2 {
		return true
	}
	if used+size > g.capacity-4 {
		return false
	}
	// If the last head written was an old one, it stays: with nothing going in, nothing comes back to move it. A packet into
	// the other half overwrites nothing, and its return brings a new head.
	switch t := now(); {
	case g.stuck.IsZero():
		g.stuck = t
		return false
	case t.Sub(g.stuck) < ringStuck:
		return false
	default:
		g.stuck = t
		return true
	}
}

// ringSize is what a packet takes in the ring: its size, itself, up to a multiple of 4.
func ringSize(packet int) uint32 { return uint32(4+packet+3) &^ 3 }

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
// before every write, the oldest packets dropped from a crowded ring, and a new session when a ring is spoilt.
type ringDevice struct {
	adapter *wintun.Adapter
	start   func() (ringSession, error)
	guarded atomic.Bool
	events  chan tun.Event
	mtu     int
	closed  chan struct{}
	once    sync.Once
	moved   atomic.Uint64 // bytes both ways since measured

	mu      sync.Mutex  // the session, which only the reading goroutine changes, and what send keeps
	session ringSession // nil while there is none
	guard   ringGuard
	head    *uint32 // the ring's own head, shared with the driver; nil until the first packet

	reading sync.Mutex // held while a packet is awaited or taken, so that Close ends no session in use

	// Of the ring of packets from Windows, for the reading goroutine only.
	theirTail *uint32 // the ring's own, nil until the first packet
	read      uint32  // where the next packet is
	spoilt    bool
	started   time.Time
	measured  time.Time
	fast      bool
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
	// Only 0.14 is known to need the guard and to have the ring as send expects it; the next release has the fix.
	version, err := wintun.RunningVersion()
	d := &ringDevice{adapter: adapter, mtu: mtu, events: make(chan tun.Event, 1), closed: make(chan struct{}),
		start: func() (ringSession, error) { return adapter.StartSession(ringCapacity) }}
	d.guarded.Store(err == nil && version == 14)
	if !d.guarded.Load() {
		slog.Warn("netcfg: not Wintun 0.14, its ring is left without our guard", "version", fmt.Sprintf("%d.%d", version>>16, version&0xffff), "error", err)
	}
	if err := d.renew(); err != nil {
		_ = adapter.Close()
		return nil, err
	}
	return d, nil
}

// renew ends the session, if there is one, and starts another with empty rings.
func (d *ringDevice) renew() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.session != nil {
		d.session.End()
		d.session = nil
	}
	d.started = time.Now()
	session, err := d.start()
	if err != nil {
		return fmt.Errorf("start the session: %w", err)
	}
	d.session = session
	d.head, d.guard = nil, ringGuard{capacity: ringCapacity}
	d.theirTail, d.read, d.spoilt = nil, 0, false
	return nil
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
		d.mu.Lock()
		if d.session != nil {
			_ = windows.SetEvent(d.session.ReadWaitEvent())
		}
		d.mu.Unlock()
		d.reading.Lock()
		defer d.reading.Unlock()
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.session != nil {
			d.session.End()
			d.session = nil
		}
		if d.adapter != nil { // a test has none
			_ = d.adapter.Close()
		}
		close(d.events)
	})
	return nil
}

// receive takes one packet from Windows out of the ring; the packet is to be released.
func (d *ringDevice) receive() ([]byte, error) {
	if d.spoilt {
		return nil, windows.ERROR_INVALID_DATA
	}
	packet, err := d.session.ReceivePacket()
	// The driver never sends an empty packet, and the library cannot release it: it panics.
	if d.spoilt = err == windows.ERROR_INVALID_DATA || err == nil && len(packet) == 0; d.spoilt {
		return nil, windows.ERROR_INVALID_DATA
	}
	if err != nil {
		return nil, err
	}
	if d.guarded.Load() && d.read == 0 && d.theirTail == nil {
		// As in send: the first packet lies right after the ring's head, tail and flag and its own size.
		if *(*uint32)(unsafe.Add(unsafe.Pointer(&packet[0]), -16)) == 0 {
			d.theirTail = (*uint32)(unsafe.Add(unsafe.Pointer(&packet[0]), -12))
		}
	}
	d.read = (d.read + ringSize(len(packet))) & (ringCapacity - 1)
	return packet, nil
}

// crowded says that more than half of the ring of packets from Windows is waiting.
func (d *ringDevice) crowded() bool {
	if d.theirTail == nil {
		return false
	}
	tail := atomic.LoadUint32(d.theirTail)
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
		packet, err := d.receive()
		if err != nil {
			return // Read will meet it too
		}
		d.session.ReleaseReceivePacket(packet)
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
		packet, err := d.receive()
		switch err {
		case nil:
			sizes[0] = copy(bufs[0][offset:], packet)
			d.session.ReleaseReceivePacket(packet)
			d.moved.Add(uint64(sizes[0]))
			return 1, nil
		case windows.ERROR_NO_MORE_ITEMS:
			if now := time.Now(); d.busy(now) && now.Sub(began) < ringSpin {
				continue
			}
			_, _ = windows.WaitForSingleObject(d.session.ReadWaitEvent(), windows.INFINITE)
			began = time.Now()
		case windows.ERROR_HANDLE_EOF:
			return 0, os.ErrClosed
		case windows.ERROR_INVALID_DATA:
			// Spoilt all the same. It stays so, and the VPN would take nothing more: new rings instead, but not one after
			// another without a rest.
			slog.Warn("netcfg: Wintun's ring of outgoing packets is spoilt, starting a new one")
			for {
				select {
				case <-d.closed:
					return 0, os.ErrClosed
				case <-time.After(ringRest - time.Since(d.started)):
				}
				if err := d.renew(); err == nil {
					break
				} else {
					slog.Error("netcfg: no new ring yet", "error", err)
				}
			}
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
		if d.session == nil || len(buf) <= offset {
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
