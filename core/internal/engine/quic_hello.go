package engine

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
)

// The first packets of a QUIC connection (Initial) carry its ClientHello, as TLS does over TCP, and with it the site's
// name. They are encrypted with keys that anyone can work out from the packet itself (RFC 9001, section 5.2), so the
// name can be read, as from TLS. The hello may take several packets, in any order.

const (
	quicV1 = 0x00000001 // RFC 9000
	quicV2 = 0x6b3343cf // RFC 9369

	quicInitialMin = 1200    // a client fills every datagram with an Initial up to this (RFC 9000, section 14.1)
	quicHelloMax   = 8 << 10 // a hello with a post-quantum key takes about 2 KB
	quicMaxCID     = 20
)

type quicKind uint8

const (
	quicNot     quicKind = iota // the start of something that cannot be read: a version that is not known here, a bad header
	quicInitial                 // may carry the hello; dcid is set
	quicEarly                   // 0-RTT: comes with the hello, and may overtake it
	quicLater                   // of a connection that began earlier
)

// quicPacket says what a packet of a client looks like, by the part that is not encrypted. The version is told for a
// quicInitial only.
func quicPacket(p []byte) (kind quicKind, version uint32, dcid []byte) {
	// The fixed bit (0x40) is not asked for: a client that knows the server may leave it out, in its first packet too
	// (RFC 9287). So any other datagram with a clear top bit is a quicLater, which matters only to a known connection.
	if len(p) < 21 || p[0]&0x80 == 0 { // 21: the shortest packet that can be decrypted
		return quicLater, 0, nil
	}
	version = binary.BigEndian.Uint32(p[1:])
	initial, early := byte(0), byte(1)
	switch version {
	case quicV1:
	case quicV2:
		initial, early = 1, 2
	default:
		return quicNot, 0, nil
	}
	switch p[0] >> 4 & 3 {
	case initial:
		n := int(p[5])
		if n > quicMaxCID || len(p) <= 6+n {
			return quicNot, 0, nil
		}
		return quicInitial, version, p[6 : 6+n]
	case early:
		return quicEarly, 0, nil
	}
	return quicLater, 0, nil
}

// quicKeys open the Initial packets a client sends to dcid, the connection id it chose for its first one.
type quicKeys struct {
	version uint32
	aead    cipher.AEAD
	iv      []byte
	hp      cipher.Block
}

var (
	quicSaltV1 = []byte{0x38, 0x76, 0x2c, 0xf7, 0xf5, 0x59, 0x34, 0xb3, 0x4d, 0x17, 0x9a, 0xe6, 0xa4, 0xc8, 0x0c, 0xad, 0xcc, 0xbb, 0x7f, 0x0a}
	quicSaltV2 = []byte{0x0d, 0xed, 0xe3, 0xde, 0xf7, 0x00, 0xa6, 0xdb, 0x81, 0x93, 0x81, 0xbe, 0x6e, 0x26, 0x9d, 0xcb, 0xf9, 0xbd, 0x2e, 0xd9}
)

func quicSecrets(version uint32, dcid []byte) (key, iv, hp []byte, err error) {
	salt, prefix := quicSaltV1, "quic "
	if version == quicV2 {
		salt, prefix = quicSaltV2, "quicv2 "
	}
	expand := func(secret []byte, label string, n int) []byte {
		if err != nil {
			return nil
		}
		label = "tls13 " + label
		info := append([]byte{0, byte(n), byte(len(label))}, label...)
		var out []byte
		out, err = hkdf.Expand(sha256.New, secret, string(append(info, 0)), n)
		return out
	}
	initial, err := hkdf.Extract(sha256.New, dcid, salt)
	client := expand(initial, "client in", sha256.Size)
	key, iv, hp = expand(client, prefix+"key", 16), expand(client, prefix+"iv", 12), expand(client, prefix+"hp", 16)
	return key, iv, hp, err
}

func newQUICKeys(version uint32, dcid []byte) *quicKeys {
	key, iv, hp, err := quicSecrets(version, dcid)
	if err != nil {
		return nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	mask, err := aes.NewCipher(hp)
	if err != nil {
		return nil
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil
	}
	return &quicKeys{version: version, aead: aead, iv: iv, hp: mask}
}

func quicVarint(p []byte) (value uint64, rest []byte, ok bool) {
	if len(p) == 0 {
		return 0, nil, false
	}
	n := 1 << (p[0] >> 6)
	if len(p) < n {
		return 0, nil, false
	}
	value = uint64(p[0] & 0x3f)
	for _, b := range p[1:n] {
		value = value<<8 | uint64(b)
	}
	return value, p[n:], true
}

// open decrypts the Initial at the start of p, which it leaves as it is. rest is what follows in the datagram.
func (k *quicKeys) open(p []byte) (frames, rest []byte, ok bool) {
	kind, version, dcid := quicPacket(p)
	if kind != quicInitial || version != k.version {
		return nil, nil, false
	}
	after := p[6+len(dcid):]
	if n := int(after[0]); n > quicMaxCID || len(after) < 1+n {
		return nil, nil, false
	} else {
		after = after[1+n:]
	}
	token, after, ok := quicVarint(after)
	if !ok || token > uint64(len(after)) {
		return nil, nil, false
	}
	length, after, ok := quicVarint(after[token:])
	if !ok || length > uint64(len(after)) || length < 4+aes.BlockSize {
		return nil, nil, false
	}
	at := len(p) - len(after) // the packet number, 1 to 4 bytes
	var mask [aes.BlockSize]byte
	k.hp.Encrypt(mask[:], after[4:4+aes.BlockSize])
	first := p[0] ^ mask[0]&0x0f
	numberLen := int(first&3) + 1
	head := bytes.Clone(p[:at+numberLen])
	head[0] = first
	nonce := bytes.Clone(k.iv)
	for i := range numberLen {
		head[at+i] ^= mask[1+i]
		nonce[len(nonce)-numberLen+i] ^= head[at+i] // the first packets of a connection: the number is all there
	}
	frames, err := k.aead.Open(nil, nonce, after[numberLen:length], head)
	return frames, after[length:], err == nil
}

// quicHello puts a ClientHello together from the Initial packets of one connection.
type quicHello struct {
	keys *quicKeys
	data []byte                 // up to quicHelloMax
	have [quicHelloMax / 8]byte // a bit for each byte of data that came
	next int                    // all before it came
}

type quicState uint8

const (
	quicMore quicState = iota // the hello is not whole
	quicDone                  // it is, or never will be; the name may be ""
	quicBad                   // not an Initial of this connection
)

// add takes the next datagram.
func (h *quicHello) add(p []byte) (name string, state quicState) {
	state = quicBad
	for len(p) > 0 {
		frames, rest, ok := h.keys.open(p)
		if !ok {
			break // another kind of packet may follow in the datagram
		}
		if name, state = h.frames(frames); state == quicDone {
			return name, state
		}
		p = rest
	}
	return "", state
}

// frames takes the frames of one packet.
func (h *quicHello) frames(p []byte) (name string, state quicState) {
	for len(p) > 0 {
		kind := p[0]
		p = p[1:]
		var ok bool
		switch kind {
		case 0x00, 0x01: // PADDING, PING
		case 0x02, 0x03: // ACK
			var numbers [4]uint64 // largest, delay, how many ranges, the first range
			for i := range numbers {
				if numbers[i], p, ok = quicVarint(p); !ok {
					return "", quicDone
				}
			}
			more := min(numbers[2], quicHelloMax) * 2
			if kind == 0x03 {
				more += 3 // ECN counts
			}
			for range more {
				if _, p, ok = quicVarint(p); !ok {
					return "", quicDone
				}
			}
		case 0x06: // CRYPTO
			var offset, length uint64
			if offset, p, ok = quicVarint(p); !ok {
				return "", quicDone
			}
			if length, p, ok = quicVarint(p); !ok || length > uint64(len(p)) || offset > quicHelloMax || offset+length > quicHelloMax {
				return "", quicDone
			}
			h.put(int(offset), p[:length])
			p = p[length:]
		default: // CONNECTION_CLOSE, or nothing an Initial may hold
			return "", quicDone
		}
	}
	if h.next < 4 {
		return "", quicMore
	}
	size := 4 + int(h.data[1])<<16 + int(h.data[2])<<8 + int(h.data[3])
	if h.data[0] != 1 || size > quicHelloMax {
		return "", quicDone
	}
	if h.next < size {
		return "", quicMore
	}
	name, _ = parseClientHello(h.data[4:size])
	return name, quicDone
}

func (h *quicHello) put(offset int, p []byte) {
	if end := offset + len(p); end > len(h.data) {
		h.data = append(h.data, make([]byte, end-len(h.data))...)
	}
	copy(h.data[offset:], p)
	for i := offset; i < offset+len(p); i++ {
		h.have[i/8] |= 1 << (i % 8)
	}
	for h.next < len(h.data) && h.have[h.next/8]>>(h.next%8)&1 == 1 {
		h.next++
	}
}
