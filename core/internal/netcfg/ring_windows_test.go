package netcfg

import (
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
	"golang.org/x/sys/windows"
)

// fakeRing is Wintun 0.14.1's ring: packets come back in order, but their heads may be written late and in the wrong order.
type fakeRing struct {
	capacity, head, tail uint32
	held                 []uint32 // sizes of the packets Windows still holds
	holds                uint32
	late                 []uint32 // heads taken under the lock and not written yet
	asleep               uint32   // one more of them, whose processor writes it much later
	wakes                int
}

// take is the library's own check and the write after it; it reports a packet written over one still held.
func (r *fakeRing) take(size uint32) (taken, over bool) {
	if size > (r.head-r.tail-4)&(r.capacity-1) {
		return false, false
	}
	r.tail = (r.tail + size) & (r.capacity - 1)
	r.held = append(r.held, size)
	r.holds += size
	return true, r.holds > r.capacity-4
}

func (r *fakeRing) giveBack(random *rand.Rand) {
	if len(r.held) > 0 {
		first := (r.tail - r.holds) & (r.capacity - 1)
		r.late = append(r.late, (first+r.held[0])&(r.capacity-1))
		r.holds -= r.held[0]
		r.held = r.held[1:]
		if r.wakes == 0 {
			r.asleep, r.wakes = r.late[len(r.late)-1], 20+random.IntN(400)
			r.late = r.late[:len(r.late)-1]
		}
	}
	for len(r.late) > 0 && (len(r.late) > 8 || random.IntN(2) == 0) {
		i := random.IntN(len(r.late))
		r.head = r.late[i]
		r.late = append(r.late[:i], r.late[i+1:]...)
	}
	if r.wakes--; r.wakes == 0 {
		r.head = r.asleep
	}
}

func fillFakeRing(guard *ringGuard) (over, taken int) {
	random := rand.New(rand.NewPCG(1, 2))
	ring := &fakeRing{capacity: 1 << 17}
	now := time.Unix(0, 0)
	for range 400_000 {
		now = now.Add(time.Microsecond)
		if random.IntN(5) < 2 { // Windows is slower than we are: the ring is always as full as it may be
			ring.giveBack(random)
			continue
		}
		size := ringSize(40 + random.IntN(1400))
		if guard != nil && !guard.fits(ring.head, size, func() time.Time { return now }) {
			continue
		}
		in, spoilt := ring.take(size)
		if spoilt {
			return over + 1, taken
		}
		if in {
			taken++
			if guard != nil {
				guard.sent(size)
			}
		}
	}
	return over, taken
}

func TestRingGuardKeepsPacketsWindowsStillReads(t *testing.T) {
	if over, _ := fillFakeRing(nil); over == 0 {
		t.Fatal("the fake ring is not spoilt without the guard: the test proves nothing")
	}
	over, taken := fillFakeRing(&ringGuard{capacity: 1 << 17})
	if over != 0 {
		t.Fatalf("a packet went over one Windows still holds, after %d packets", taken)
	}
	if taken < 100_000 {
		t.Fatalf("only %d packets went in", taken)
	}
}

func TestRingGuardGetsOutWhenTheLastHeadIsAnOldOne(t *testing.T) {
	ring := &fakeRing{capacity: 1 << 17}
	guard := &ringGuard{capacity: ring.capacity}
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	const size = 1024
	send := func() bool {
		if !guard.fits(ring.head, size, clock) {
			return false
		}
		if in, over := ring.take(size); !in || over {
			t.Fatalf("taken %v, over another %v", in, over)
		}
		guard.sent(size)
		return true
	}
	for send() {
	}
	old := ring.head + size
	ring.held, ring.holds, ring.head = nil, 0, old // everything came back, and the first head was written last
	if sent := send() && send(); sent {
		t.Fatal("an old head was taken for an empty ring")
	}
	now = now.Add(ringStuck)
	if !send() {
		t.Fatal("nothing goes in any more")
	}
	ring.held, ring.holds, ring.head = nil, 0, ring.tail
	for range ring.capacity / 2 / size {
		if !send() {
			t.Fatal("the ring is empty again, and packets do not go in")
		}
	}
}

func TestRingGuardTakesOnlyTheEndOfAPacketForAHead(t *testing.T) {
	const size = 1024
	guard := &ringGuard{capacity: 1 << 17}
	fits := func(head uint32) bool { return guard.fits(head, size, func() time.Time { return time.Unix(0, 0) }) }
	for fits(0) {
		guard.sent(size)
	}
	if fits(size + 4) { // from a packet of the lap before
		t.Fatal("a head inside a packet was taken")
	}
	if !fits(size) {
		t.Fatal("the end of the first packet was not taken")
	}
}

func TestRingGuardStandsOneOldHeadThatLooksNew(t *testing.T) {
	const size = 1000
	guard := &ringGuard{capacity: 1 << 17}
	head, held := uint32(0), uint32(0) // Windows gives nothing back
	for range 2 {
		for guard.fits(head, size, func() time.Time { return time.Unix(0, 0) }) {
			guard.sent(size)
			held += size
		}
		head = guard.tail // of the lap before, and by chance where our last packet ends
	}
	if held <= guard.capacity/2 || held > guard.capacity {
		t.Fatalf("%d bytes went in, the ring has %d", held, guard.capacity)
	}
}

// fakeSession is a session with Windows' side of it: what comes out of the ring is what the test puts in, and a packet may
// have any length, as in a spoilt ring.
type fakeSession struct {
	t       *testing.T
	memory  []uint32 // head, tail, flag, then the ring
	event   windows.Handle
	in      chan []byte // nil: the library finds the ring spoilt
	holds   bool        // Windows gives no packet back
	born    time.Time
	written atomic.Int64
	ended   atomic.Bool
}

func (s *fakeSession) alive() {
	if s.ended.Load() {
		s.t.Error("the session is used after its end")
	}
}

func (s *fakeSession) AllocateSendPacket(size int) ([]byte, error) {
	s.alive()
	return unsafe.Slice((*byte)(unsafe.Pointer(&s.memory[4])), size), nil // always the first place: only its being there matters
}

func (s *fakeSession) SendPacket(packet []byte) {
	s.alive()
	s.written.Add(1)
	end := (atomic.LoadUint32(&s.memory[1]) + ringSize(len(packet))) & (ringCapacity - 1)
	atomic.StoreUint32(&s.memory[1], end)
	if !s.holds {
		atomic.StoreUint32(&s.memory[0], end) // Windows gives it back at once
	}
}

func (s *fakeSession) ReceivePacket() ([]byte, error) {
	s.alive()
	select {
	case packet := <-s.in:
		if packet == nil {
			return nil, windows.ERROR_INVALID_DATA
		}
		return packet, nil
	default:
		return nil, windows.ERROR_NO_MORE_ITEMS
	}
}

func (s *fakeSession) ReleaseReceivePacket(packet []byte) { s.alive(); _ = packet[0] }
func (s *fakeSession) ReadWaitEvent() windows.Handle      { return s.event }
func (s *fakeSession) End()                               { s.alive(); s.ended.Store(true) }

func (s *fakeSession) put(packet []byte) {
	s.in <- packet
	_ = windows.SetEvent(s.event)
}

func newFakeDevice(t *testing.T) (*ringDevice, chan *fakeSession) {
	t.Helper()
	sessions := make(chan *fakeSession, 16)
	var events []windows.Handle
	t.Cleanup(func() { // after the device's Close, which needs them
		for _, event := range events {
			_ = windows.CloseHandle(event)
		}
	})
	d := &ringDevice{events: make(chan tun.Event, 1), closed: make(chan struct{}), start: func() (ringSession, error) {
		event, err := windows.CreateEvent(nil, 0, 0, nil)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
		s := &fakeSession{t: t, memory: make([]uint32, 1024), event: event, in: make(chan []byte, 16), born: time.Now()}
		sessions <- s
		return s, nil
	}}
	d.guarded.Store(true)
	if err := d.renew(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, sessions
}

func readFakeDevice(d *ringDevice) chan string {
	got := make(chan string, 16)
	go func() {
		defer close(got)
		bufs, sizes := [][]byte{make([]byte, 65536)}, make([]int, 1)
		for {
			if _, err := d.Read(bufs, sizes, 0); err != nil {
				return
			}
			got <- string(bufs[0][:sizes[0]])
		}
	}()
	return got
}

func fakePacket(text string) []byte { // with the ring's head, tail and flag and its size before it, as the first one has
	memory := make([]uint32, 4+len(text))
	memory[1] = ringSize(len(text))
	packet := unsafe.Slice((*byte)(unsafe.Pointer(&memory[4])), len(text))
	copy(packet, text)
	return packet
}

func TestCrowdedRingIsThinnedAndASpoiltPacketInItIsNotLost(t *testing.T) {
	d, sessions := newFakeDevice(t)
	session := <-sessions
	first := fakePacket("first")
	tail := (*uint32)(unsafe.Add(unsafe.Pointer(&first[0]), -12))
	session.put(first)
	bufs, sizes := [][]byte{make([]byte, 65536)}, make([]int, 1)
	read := func() string {
		if _, err := d.Read(bufs, sizes, 0); err != nil {
			t.Fatal(err)
		}
		return string(bufs[0][:sizes[0]])
	}
	read()
	*tail += ringCapacity/2 + 2*ringSize(1000)
	for range 3 {
		session.put(make([]byte, 1000))
	}
	session.put([]byte("newest"))
	if read(); sizes[0] != 1000 || len(session.in) != 1 {
		t.Fatalf("read %d bytes, %d packets left: two old ones were to go", sizes[0], len(session.in))
	}
	if text := read(); text != "newest" {
		t.Fatalf("read %q", text)
	}
	*tail += ringCapacity / 2
	session.put([]byte{}) // thin meets it, not Read
	go func() { (<-sessions).put(fakePacket("new ring")) }()
	if text := read(); text != "new ring" {
		t.Fatalf("read %q", text)
	}
}

func TestSpoiltRingIsReplacedAndPacketsGoOn(t *testing.T) {
	for name, bad := range map[string][]byte{"an empty packet": {}, "a wrong length": nil} {
		t.Run(name, func(t *testing.T) {
			d, sessions := newFakeDevice(t)
			got := readFakeDevice(d)
			stop := make(chan struct{})
			var writers sync.WaitGroup
			for range 4 {
				writers.Go(func() {
					for {
						select {
						case <-stop:
							return
						default:
						}
						if _, err := d.Write([][]byte{make([]byte, 100)}, 0); err != nil {
							t.Errorf("a write during the change: %v", err)
							return
						}
					}
				})
			}
			defer writers.Wait()
			defer close(stop)
			first := <-sessions
			first.put(fakePacket("before"))
			if text := <-got; text != "before" {
				t.Fatalf("read %q", text)
			}
			first.put(bad)
			for number := range 2 { // spoilt again and again: a new ring each time, with a rest between them
				var next *fakeSession
				select {
				case next = <-sessions:
				case <-time.After(5 * time.Second):
					t.Fatal("no new ring")
				}
				if rest := next.born.Sub(first.born); number > 0 && rest < ringRest/2 {
					t.Fatalf("the next new ring came after %v", rest)
				}
				if !first.ended.Load() {
					t.Fatal("the old session goes on")
				}
				next.put(fakePacket("after"))
				if text := <-got; text != "after" {
					t.Fatalf("read %q", text)
				}
				for deadline := time.Now().Add(5 * time.Second); next.written.Load() == 0; time.Sleep(time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("nothing is written to the new ring")
					}
				}
				first = next
				next.put(bad)
			}
		})
	}
}

func TestDeviceClosesWhileItWaitsForANewRing(t *testing.T) {
	d, sessions := newFakeDevice(t)
	got := readFakeDevice(d)
	(<-sessions).put([]byte{})
	time.Sleep(50 * time.Millisecond)
	began := time.Now()
	_ = d.Close()
	if took := time.Since(began); took > ringRest/2 {
		t.Fatalf("Close took %v", took)
	}
	if _, more := <-got; more {
		t.Fatal("a packet from nowhere")
	}
}

func writeFakeDevice(t *testing.T, d *ringDevice, packets int) {
	t.Helper()
	packet := make([]byte, 1000)
	for range packets {
		if _, err := d.Write([][]byte{packet}, 0); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeviceWritesNoMoreThanHalfARingWindowsHolds(t *testing.T) {
	d, sessions := newFakeDevice(t)
	half := int64(ringCapacity / 2 / ringSize(1000))
	for range 2 { // and as much again into a new ring
		session := <-sessions
		session.holds = true
		began := time.Now()
		writeFakeDevice(t, d, int(half)*3/2)
		odd := int64(time.Since(began)/ringStuck) + 1 // go in to move the head
		if got := session.written.Load(); got < half || got > half+odd {
			t.Fatalf("%d packets written, half the ring is %d and %d", got, half, odd)
		}
		if err := d.renew(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeviceWithoutTheGuardWritesOnAndKeepsNothing(t *testing.T) {
	for name, prepare := range map[string]func(*ringDevice, *fakeSession){
		"another driver": func(d *ringDevice, _ *fakeSession) { d.guarded.Store(false) },
		"another ring":   func(_ *ringDevice, s *fakeSession) { s.memory[1] = 4 },
	} {
		t.Run(name, func(t *testing.T) {
			d, sessions := newFakeDevice(t)
			session := <-sessions
			session.holds = true
			prepare(d, session)
			packets := int(ringCapacity / ringSize(1000))
			writeFakeDevice(t, d, packets)
			if got := session.written.Load(); got != int64(packets) {
				t.Fatalf("%d of %d packets written", got, packets)
			}
			if len(d.guard.ends) != 0 {
				t.Fatalf("%d places kept for a guard that does not look at them", len(d.guard.ends))
			}
		})
	}
}

func TestPumpThinsTheRingWhileNobodyReads(t *testing.T) {
	d, sessions := newFakeDevice(t)
	session := <-sessions
	pump := newDevicePump(d)
	reader := pump.newSession(1500)
	defer func() { _ = reader.Close() }()
	first := fakePacket("first")
	*(*uint32)(unsafe.Add(unsafe.Pointer(&first[0]), -12)) = ringCapacity/2 + 2*ringSize(1000)
	session.put(first)
	waitPacketPending(t, reader)
	for range 3 {
		session.in <- make([]byte, 1000)
	}
	for deadline := time.Now().Add(5 * time.Second); len(session.in) != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d packets wait behind the one nobody takes, 1 fits into half the ring", len(session.in))
		}
	}
}

func TestDeviceIsBusyOnlyWhileMuchGoesThrough(t *testing.T) {
	now := time.Unix(100, 0)
	d := &ringDevice{measured: now}
	for _, step := range []struct {
		after time.Duration
		bytes uint64
		want  bool
	}{
		{time.Second / 10, 60_000_000, false}, // too early to say
		{time.Second * 4 / 10, 0, true},
		{time.Second / 10, 0, true},
		{time.Second * 4 / 10, 0, false},
		{time.Second, 90_000_000, false},
		{time.Second, 110_000_000, true},
		{time.Hour, 110_000_000, false},
	} {
		now = now.Add(step.after)
		d.moved.Add(step.bytes)
		if got := d.busy(now); got != step.want {
			t.Fatalf("%v later and %d bytes more: busy is %v", step.after, step.bytes, got)
		}
	}
}
