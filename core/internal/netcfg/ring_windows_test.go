package netcfg

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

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
	for range (ring.capacity/2 - ringSpare) / size {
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

func TestRingGuardAsksAgainAtTheSamePlaceALapLater(t *testing.T) {
	const size = 1024 // the ring is a whole number of them: the places of one lap are those of the next
	guard := &ringGuard{capacity: 1 << 17}
	now := time.Unix(0, 0)
	head := uint32(0)
	send := func() bool {
		if !guard.fits(head, size, func() time.Time { return now }) {
			return false
		}
		guard.sent(size)
		return true
	}
	for lap := range 2 {
		for head = guard.tail; head != size; head = guard.tail {
			if !send() {
				t.Fatal("the ring is empty, and a packet does not go in")
			}
		}
		for send() {
		}
		now = now.Add(ringStuck)
		if !send() {
			t.Fatalf("lap %d: nothing goes in any more", lap)
		}
	}
}

func TestRingGuardWaitsWhileWindowsGivesNothingBack(t *testing.T) {
	const size = 1000
	guard := &ringGuard{capacity: 1 << 17}
	now := time.Unix(0, 0)
	head, held := uint32(0), uint32(0)
	fill := func() {
		for range 1000 { // a hundred seconds
			for guard.fits(head, size, func() time.Time { return now }) {
				guard.sent(size)
				if held += size; held > guard.capacity-4 {
					t.Fatalf("Windows holds %d bytes, the ring has %d", held, guard.capacity)
				}
			}
			now = now.Add(ringStuck)
		}
	}
	guard.sent(size)
	head = size // the first one came back
	fill()
	head = guard.tail // of the lap before, and by chance where our last packet ends
	fill()
	if held <= guard.capacity/2 {
		t.Fatalf("only %d bytes went in, half the ring is %d", held, guard.capacity/2)
	}
}

// fakeSession is a session with Windows' side of it: the ring of packets from Windows is as the driver fills it, the other one
// has only its beginning.
type fakeSession struct {
	t       *testing.T
	memory  []uint32 // of the ring for Windows: head, tail, flag, then its packets
	event   windows.Handle
	theirs  *ringMemory
	read    uint32 // the library's own place in it
	holds   bool   // Windows gives no packet back
	full    bool   // the library finds no room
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
	if s.full {
		return nil, windows.ERROR_BUFFER_OVERFLOW
	}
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
	if s.read == atomic.LoadUint32(&s.theirs.tail) {
		return nil, windows.ERROR_NO_MORE_ITEMS
	}
	size := *(*uint32)(unsafe.Pointer(&s.theirs.data[s.read]))
	packet := s.theirs.data[s.read+4:][:size]
	s.read = (s.read + ringSize(int(size))) & (ringCapacity - 1)
	return packet, nil
}

func (s *fakeSession) ReleaseReceivePacket(packet []byte) {
	s.alive()
	_ = packet[0] // as the library does
	atomic.StoreUint32(&s.theirs.head, s.read)
}

func (s *fakeSession) ReadWaitEvent() windows.Handle { return s.event }
func (s *fakeSession) End()                          { s.alive(); s.ended.Store(true) }

// put lays packets into the ring as the driver does, without a look at what is not read yet.
func (s *fakeSession) put(packets ...string) {
	tail := atomic.LoadUint32(&s.theirs.tail)
	for _, packet := range packets {
		*(*uint32)(unsafe.Pointer(&s.theirs.data[tail])) = uint32(len(packet))
		copy(s.theirs.data[tail+4:], packet)
		tail = (tail + ringSize(len(packet))) & (ringCapacity - 1)
	}
	atomic.StoreUint32(&s.theirs.tail, tail)
	_ = windows.SetEvent(s.event)
}

func newFakeDevice(t *testing.T) (*ringDevice, *fakeSession) {
	t.Helper()
	event, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	session := &fakeSession{t: t, memory: make([]uint32, 1024), event: event, theirs: new(ringMemory)}
	d := newRingDeviceOn(session, 1500, true)
	t.Cleanup(func() {
		_ = d.Close()
		_ = windows.CloseHandle(event)
	})
	return d, session
}

// readFake reads the next packet, and fails when there is none in 5 seconds.
func readFake(t *testing.T, d *ringDevice) string {
	t.Helper()
	bufs, sizes, got := [][]byte{make([]byte, 65536)}, make([]int, 1), make(chan error, 1)
	go func() {
		_, err := d.Read(bufs, sizes, 0)
		got <- err
	}()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no packet")
	}
	return string(bufs[0][:sizes[0]])
}

func TestDeviceReadsLapAfterLap(t *testing.T) {
	d, session := newFakeDevice(t)
	random := rand.New(rand.NewPCG(1, 2))
	var all uint64
	for number := range 3 * ringCapacity / 30_000 {
		packets := []string{fmt.Sprint(number), strings.Repeat(string(rune('a'+number%26)), 1+random.IntN(ringPacket))}
		session.put(packets...)
		for _, want := range packets {
			if got := readFake(t, d); got != want {
				t.Fatalf("pair %d: read %d bytes, not the %d that were sent", number, len(got), len(want))
			}
			all += uint64(len(want))
		}
		if head := atomic.LoadUint32(&session.theirs.head); head != session.theirs.tail {
			t.Fatalf("pair %d: everything is read, and the place is not given back: %d of %d", number, head, session.theirs.tail)
		}
	}
	if d.moved.Load() != all {
		t.Fatalf("%d bytes counted, %d read", d.moved.Load(), all)
	}
}

func TestCrowdedRingLosesItsOldestPackets(t *testing.T) {
	d, session := newFakeDevice(t)
	session.put("first")
	readFake(t, d)
	packets := make([]string, ringCapacity/2/ringSize(1000)+3)
	for i := range packets {
		packets[i] = fmt.Sprintf("%-1000d", i)
	}
	session.put(packets...)
	if got := readFake(t, d); got != packets[3] {
		t.Fatalf("read packet %s, the 3 oldest were to go", strings.TrimSpace(got))
	}
}

func TestSpoiltPlaceIsPassedBy(t *testing.T) {
	for name, size := range map[string]uint32{"an empty packet": 0, "longer than any": 70_000, "longer than a number holds": 0xffff_ffff, "longer than what waits": 5000} {
		t.Run(name, func(t *testing.T) {
			d, session := newFakeDevice(t)
			session.put("before")
			readFake(t, d)
			bad := session.theirs.tail
			waits := []string{"bad", "lost with it"}
			if size == 70_000 {
				waits = append(waits, strings.Repeat("x", ringPacket), strings.Repeat("x", ringPacket))
			}
			session.put(waits...)
			*(*uint32)(unsafe.Pointer(&session.theirs.data[bad])) = size
			go func() {
				for atomic.LoadUint32(&session.theirs.head) != atomic.LoadUint32(&session.theirs.tail) && !session.ended.Load() {
					time.Sleep(time.Millisecond) // until the spoilt place is passed
				}
				session.put("after", "and on")
			}()
			for _, want := range []string{"after", "and on"} {
				if got := readFake(t, d); got != want {
					t.Fatalf("read %q, not %q", got, want)
				}
			}
			if session.ended.Load() {
				t.Fatal("the session was ended: under load that takes Windows down")
			}
		})
	}
}

func TestDeviceGoesOnAfterPacketsWrittenOverOthers(t *testing.T) {
	d, session := newFakeDevice(t)
	session.put("first")
	readFake(t, d)
	random := rand.New(rand.NewPCG(3, 4))
	noise := make([]byte, 1400)
	for range 200 {
		for i := range noise {
			noise[i] = byte(random.IntN(256))
		}
		packets := make([]string, 1+random.IntN(40))
		for i := range packets {
			packets[i] = string(noise[:1+random.IntN(len(noise))])
		}
		session.put(packets...)
		// The driver was a lap ahead: we stand somewhere inside a packet.
		d.read = (d.read + 4*uint32(random.IntN(300))) & (ringCapacity - 1)
		into := make([]byte, 65536)
		for reads := 0; ; reads++ {
			if _, err := d.receive(into); err == windows.ERROR_NO_MORE_ITEMS {
				break
			} else if err != nil || reads > 1000 {
				t.Fatalf("after %d reads: %v", reads, err)
			}
		}
		session.put("good")
		if got := readFake(t, d); got != "good" {
			t.Fatalf("read %d bytes that nobody sent", len(got))
		}
	}
}

func TestLibraryReadsARingWeDoNotKnow(t *testing.T) {
	for name, prepare := range map[string]func(*ringDevice, *fakeSession){
		"another driver": func(d *ringDevice, _ *fakeSession) { d.guarded.Store(false) },
		"another ring":   func(_ *ringDevice, s *fakeSession) { s.theirs.head = 4 },
	} {
		t.Run(name, func(t *testing.T) {
			d, session := newFakeDevice(t)
			prepare(d, session)
			for _, want := range []string{"one", "two", "three"} {
				session.put(want)
				if got := readFake(t, d); got != want {
					t.Fatalf("read %q, not %q", got, want)
				}
			}
			if session.read != session.theirs.tail {
				t.Fatal("not the library read them")
			}
			session.put("")
			if _, err := d.Read([][]byte{make([]byte, 65536)}, make([]int, 1), 0); err == nil {
				t.Fatal("an empty packet, which the library cannot give back, was read")
			}
		})
	}
}

func TestDeviceClosesWhileItWaitsForAPacket(t *testing.T) {
	d, session := newFakeDevice(t)
	done := make(chan error, 1)
	go func() {
		_, err := d.Read([][]byte{make([]byte, 65536)}, make([]int, 1), 0)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	_ = d.Close()
	select {
	case err := <-done:
		if !errors.Is(err, os.ErrClosed) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Read goes on after Close")
	}
	if !session.ended.Load() {
		t.Fatal("the session goes on after Close")
	}
}

func TestCloseWaitsForWhoIsInTheRing(t *testing.T) {
	d, session := newFakeDevice(t)
	d.reading.Lock()
	closed := make(chan struct{})
	go func() {
		_ = d.Close()
		close(closed)
	}()
	time.Sleep(50 * time.Millisecond)
	early := session.ended.Load()
	d.reading.Unlock()
	<-closed
	if _, err := d.Write([][]byte{make([]byte, 100)}, 0); !errors.Is(err, os.ErrClosed) || session.written.Load() != 0 {
		t.Fatalf("a write after Close: %v, %d packets went into the ring", err, session.written.Load())
	}
	d.theirs = session.theirs
	session.theirs.tail = ringCapacity/2 + 8
	if d.thin(); d.read != 0 {
		t.Fatal("the ring is read after Close")
	}
	if early || !session.ended.Load() {
		t.Fatalf("the ring's memory went from under who reads it: %v; the session ended: %v", early, session.ended.Load())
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
	d, session := newFakeDevice(t)
	session.holds = true
	half := int64((ringCapacity/2 - ringSpare) / ringSize(1000))
	began := time.Now()
	writeFakeDevice(t, d, int(half)*3/2)
	odd := int64(time.Since(began)/ringStuck) + 1 // go in to move the head
	if got := session.written.Load(); got < half || got > half+odd {
		t.Fatalf("%d packets written, half the ring is %d and %d", got, half, odd)
	}
}

func TestDeviceAsksAgainAfterAPacketTheLibraryDidNotTake(t *testing.T) {
	d, session := newFakeDevice(t)
	writeFakeDevice(t, d, 1) // Windows gives it back
	session.holds = true
	writeFakeDevice(t, d, int((ringCapacity/2-ringSpare)/ringSize(1000)))
	before := session.written.Load()
	for _, session.full = range []bool{true, false} {
		d.guard.stuck = time.Unix(1, 0) // long ago
		writeFakeDevice(t, d, 1)
	}
	if got := session.written.Load(); got != before+1 {
		t.Fatalf("%d packets went in after one that did not, want 1", got-before)
	}
}

func TestDeviceWithoutTheGuardWritesOnAndKeepsNothing(t *testing.T) {
	for name, prepare := range map[string]func(*ringDevice, *fakeSession){
		"another driver": func(d *ringDevice, _ *fakeSession) { d.guarded.Store(false) },
		"another ring":   func(_ *ringDevice, s *fakeSession) { s.memory[1] = 4 },
	} {
		t.Run(name, func(t *testing.T) {
			d, session := newFakeDevice(t)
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
	d, session := newFakeDevice(t)
	pump := newDevicePump(d)
	reader := pump.newSession(1500)
	defer func() { _ = reader.Close() }()
	session.put("first")
	waitPacketPending(t, reader)
	packets := make([]string, ringCapacity/2/ringSize(1000)+100)
	for i := range packets {
		packets[i] = strings.Repeat("x", 1000)
	}
	session.put(packets...)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if waiting := (session.theirs.tail - atomic.LoadUint32(&session.theirs.head)) & (ringCapacity - 1); waiting <= ringCapacity/2 {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("%d bytes wait behind the packet nobody takes, half the ring is %d", waiting, ringCapacity/2)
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
