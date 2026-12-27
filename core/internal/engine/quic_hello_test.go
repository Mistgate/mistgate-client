package engine

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"math/rand"
	"runtime"
	"testing"
)

// The keys of RFC 9001 and RFC 9369, appendix A.1 of each.
func TestQUICInitialKeysOfTheStandards(t *testing.T) {
	dcid, _ := hex.DecodeString("8394c8f03e515708")
	for version, want := range map[uint32][3]string{
		quicV1: {"1f369613dd76d5467730efcbe3b1a22d", "fa044b2f42a3fd3b46fb255c", "9f50449e04a0e810283a1e9933adedd2"},
		quicV2: {"8b1a0bc121284290a29e0971b5cd045d", "91f73e2351d8fa91660e909f", "45b95e15235d6f45a6b19cbcb0294ba9"},
	} {
		key, iv, hp, err := quicSecrets(version, dcid)
		if err != nil {
			t.Fatal(err)
		}
		for i, got := range [][]byte{key, iv, hp} {
			if hex.EncodeToString(got) != want[i] {
				t.Errorf("version %x: %x, want %s", version, got, want[i])
			}
		}
	}
}

var testDCID = []byte{1, 2, 3, 4, 5, 6, 7, 8}

// sealInitial is the client's side of quicKeys.open, for a packet of these frames, filled to size.
func sealInitial(version uint32, dcid []byte, number uint32, frames []byte, size int) []byte {
	first := byte(0xc3)
	if version == quicV2 {
		first = 0xd3
	}
	return sealInitialAs(first, version, dcid, number, frames, size)
}

func sealInitialAs(first byte, version uint32, dcid []byte, number uint32, frames []byte, size int) []byte {
	key, iv, hp, _ := quicSecrets(version, dcid)
	head := []byte{first}
	head = binary.BigEndian.AppendUint32(head, version)
	head = append(append(append(head, byte(len(dcid))), dcid...), 0, 0) // no source id, no token
	frames = append(bytes.Clone(frames), make([]byte, max(4, size-len(head)-2-4-16-len(frames)))...)
	head = binary.BigEndian.AppendUint16(head, 0x4000|uint16(4+len(frames)+16))
	at := len(head)
	head = binary.BigEndian.AppendUint32(head, number)
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	for i := range 4 {
		iv[8+i] ^= head[at+i]
	}
	packet := aead.Seal(bytes.Clone(head), iv, frames, head)
	mask := make([]byte, 16)
	protect, _ := aes.NewCipher(hp)
	protect.Encrypt(mask, packet[at+4:at+20])
	packet[0] ^= mask[0] & 0x0f
	for i := range 4 {
		packet[at+i] ^= mask[1+i]
	}
	return packet
}

func cryptoFrame(hello []byte, from, to int) []byte {
	frame := binary.BigEndian.AppendUint16([]byte{6}, 0x4000|uint16(from))
	frame = binary.BigEndian.AppendUint16(frame, 0x4000|uint16(to-from))
	return append(frame, hello[from:to]...)
}

func readHello(datagrams ...[]byte) (name string, state quicState, used int) {
	h := &quicHello{keys: newQUICKeys(quicV1, testDCID)}
	for i, p := range datagrams {
		before := bytes.Clone(p)
		if name, state = h.add(p); state != quicMore {
			return name, state, i + 1
		}
		if !bytes.Equal(before, p) {
			panic("the datagram was changed")
		}
	}
	return name, state, len(datagrams)
}

func TestQUICHelloComesInPieces(t *testing.T) {
	hello := captureClientHello(t, "pieces.example")[5:]
	var pieces [][]byte
	for from := 0; from < len(hello); from += 7 {
		pieces = append(pieces, cryptoFrame(hello, from, min(from+7, len(hello))))
	}
	rand.Shuffle(len(pieces), func(i, j int) { pieces[i], pieces[j] = pieces[j], pieces[i] })
	half := len(pieces) / 2
	seal := func(number uint32, pieces ...[]byte) []byte {
		frames := []byte{1, 2, 5, 0, 0, 0, 0} // PING, ACK of one packet, PADDING
		return sealInitial(quicV1, testDCID, number, append(frames, bytes.Join(pieces, []byte{0, 0})...), 1200)
	}
	one, two := seal(0, pieces[:half]...), seal(1, pieces[half:]...)
	small := func(number uint32, pieces ...[]byte) []byte {
		return sealInitial(quicV1, testDCID, number, bytes.Join(pieces, nil), 0)
	}
	for name, datagrams := range map[string][][]byte{
		"in order":                  {one, two},
		"the other way round":       {two, one},
		"one twice":                 {one, one, two},
		"another packet between":    {one, append([]byte{0xe3, 0, 0, 0, 1, 0}, make([]byte, 1300)...), two},
		"two packets in a datagram": {append(small(0, pieces[:half]...), small(1, pieces[half:]...)...)},
	} {
		h := &quicHello{keys: newQUICKeys(quicV1, testDCID)}
		got := ""
		for i, p := range datagrams {
			found, state := h.add(p)
			if last := i == len(datagrams)-1; (state == quicDone) != last {
				t.Errorf("%s: datagram %d: state %d", name, i, state)
			}
			got = found
		}
		if got != "pieces.example" {
			t.Errorf("%s: the name is %q", name, got)
		}
	}
	if name, state, _ := readHello(one); name != "" || state != quicMore {
		t.Errorf("half a hello: %q, state %d", name, state)
	}
}

func TestQUICHelloThatCannotBeRead(t *testing.T) {
	hello := captureClientHello(t, "never.example")[5:]
	whole := cryptoFrame(hello, 0, len(hello))
	large := append([]byte{1, 0, 0x40, 0}, make([]byte, 100)...) // a hello of 16 KB
	far := append([]byte{6, 0x60, 0, 1}, 'x')                    // one byte at 8192
	other := bytes.Clone(whole)
	other[5] = 2 // a server's hello
	for name, c := range map[string]struct {
		packet []byte
		state  quicState
	}{
		"other keys":    {sealInitial(quicV1, []byte("another!"), 0, whole, 1200), quicBad},
		"too large":     {sealInitial(quicV1, testDCID, 0, cryptoFrame(large, 0, len(large)), 1200), quicDone},
		"too far":       {sealInitial(quicV1, testDCID, 0, far, 1200), quicDone},
		"not a hello":   {sealInitial(quicV1, testDCID, 0, other, 1200), quicDone},
		"closes":        {sealInitial(quicV1, testDCID, 0, []byte{0x1c, 0, 0, 0}, 1200), quicDone},
		"cut frame":     {sealInitial(quicV1, testDCID, 0, append(make([]byte, 1200), 6, 0), 0)[:1200], quicBad},
		"no name in it": {sealInitial(quicV1, testDCID, 0, cryptoFrame(captureClientHello(t, "")[5:], 0, len(captureClientHello(t, ""))-5), 1200), quicDone},
	} {
		if got, state, _ := readHello(c.packet); got != "" || state != c.state {
			t.Errorf("%s: %q, state %d, want %d", name, got, state, c.state)
		}
	}
}

// What a hello in pieces may hold in memory: 128 flows that have all they may have.
func TestQUICReadersMemory(t *testing.T) {
	const flows = 128
	filler := make([]byte, quicHelloMax)
	filler[0], filler[1], filler[2], filler[3] = 1, 0, 0x1f, 0xfc // whole at 8192, and its first byte never comes
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	held := make([]any, 0, flows)
	for range flows {
		h := &quicHello{keys: newQUICKeys(quicV1, testDCID)}
		var first [][]byte
		for i := range 8 {
			from := 1 + i*1000
			p := sealInitial(quicV1, testDCID, uint32(i), cryptoFrame(filler, from, from+1000), 1400)
			if i == 7 {
				p = sealInitial(quicV1, testDCID, uint32(i), cryptoFrame(filler, 7192, quicHelloMax), 1400)
			}
			if _, state := h.add(p); state != quicMore {
				t.Fatalf("state %d", state)
			}
			first = append(first, p)
		}
		held = append(held, h, first)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	total := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("%d KB for %d flows, %d KB for each", total>>10, flows, total/flows>>10)
	if total > 6<<20 {
		t.Fatalf("%d flows hold %d KB", flows, total>>10)
	}
	runtime.KeepAlive(held)
}

// The datagrams are written by strangers: nothing in them may stop the service or take more than the hello's limit.
func FuzzQUICDatagram(f *testing.F) {
	f.Add(sealInitial(quicV1, testDCID, 0, []byte{6, 0, 4, 1, 0, 0, 0}, 1200))
	f.Add(sealInitial(quicV2, testDCID, 0, []byte{1}, 1200))
	f.Add([]byte{0xc0, 0, 0, 0, 1, 20})
	f.Fuzz(func(t *testing.T, p []byte) {
		kind, version, dcid := quicPacket(p)
		if kind != quicInitial {
			return
		}
		if keys := newQUICKeys(version, dcid); keys != nil {
			h := &quicHello{keys: keys}
			h.add(p)
		}
	})
}

// The same behind the encryption, which a stranger can make as well.
func FuzzQUICFrames(f *testing.F) {
	f.Add([]byte{6, 0, 4, 1, 0, 0, 0}, []byte{2, 0, 0, 0, 0})
	f.Add([]byte{6, 0x5f, 0xff, 1, 9}, []byte{3, 0, 0, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0})
	f.Fuzz(func(t *testing.T, one, two []byte) {
		h := &quicHello{}
		for _, frames := range [][]byte{one, two} {
			if _, state := h.frames(frames); state == quicDone {
				break
			}
		}
		if len(h.data) > quicHelloMax || h.next > len(h.data) {
			t.Fatalf("%d bytes held, %d read", len(h.data), h.next)
		}
	})
}
