//go:build windows || darwin

package engine

import (
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/geo"
)

// A browser that encrypts its DNS leaves nothing in dnsMemory, so the first packets of a QUIC flow are read for the
// site's name before the flow gets its way, as those of a TLS one are (sniffTCPName).

const (
	quicReadWait   = 300 * time.Millisecond
	quicReadMax    = 8   // datagrams of a flow; a hello takes one to three
	quicReadersMax = 128 // flows that wait for the rest of a hello; the others go without a name

	quicPastKeep = 10 * time.Minute // after the flow's end; servers end a silent connection much sooner
	quicPastMax  = 1024
	// How long a closed connection's packets are refused unread, whatever they and the rules are by then. The first repeat
	// of a hello may come after a second (RFC 9002: three times 333 ms, the first guess at the round trip).
	quicRefuse = 3 * time.Second
)

// quicKey is a program's socket and where it sends. The adapter's address is left out: it may change with the server.
type quicKey struct {
	port   uint16
	target netip.AddrPort
}

// quicPast is what is known of a connection. It holds the names and not the way they led to: the way is worked out again
// for each flow, by the rules of that moment.
type quicPast struct {
	name       string
	remembered []string // the names DNS gave the address then
	dcid       string   // of its first packets
}

// quicMemory keeps the connections whose flow has ended. After a silence longer than udpIdleTimeout the program goes on
// with packets that carry no name. It lives in RAM only, and its names are never logged.
type quicMemory struct {
	mu   sync.Mutex
	past map[quicKey]quicEntry
}

type quicEntry struct {
	quicPast
	until   time.Time
	refused time.Time
}

// pastQUIC outlives a bridge: the connections of the programs go on after the VPN connects again.
var pastQUIC = &quicMemory{}

func (m *quicMemory) get(key quicKey) (quicPast, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.past[key]
	if !ok || !time.Now().Before(entry.until) {
		delete(m.past, key)
		return quicPast{}, false
	}
	return entry.quicPast, true
}

// put keeps a connection whose flow ends. refused: it was closed for its name, and its next packets are to be refused.
func (m *quicMemory) put(key quicKey, past quicPast, refused bool) {
	now := time.Now()
	entry := quicEntry{quicPast: past, until: now.Add(quicPastKeep)}
	if refused {
		entry.refused = now.Add(quicRefuse)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.past == nil {
		m.past = make(map[quicKey]quicEntry)
	}
	var oldest quicKey
	var until time.Time
	for k, e := range m.past {
		if !now.Before(e.until) {
			delete(m.past, k)
		} else if until.IsZero() || e.until.Before(until) {
			oldest, until = k, e.until
		}
	}
	if _, ok := m.past[key]; !ok && len(m.past) >= quicPastMax {
		delete(m.past, oldest)
	}
	m.past[key] = entry
}

func (m *quicMemory) drop(key quicKey) {
	m.mu.Lock()
	delete(m.past, key)
	m.mu.Unlock()
}

// refuses is asked on the packet pump: the program gets an ICMP unreachable and turns to TCP at once.
func (m *quicMemory) refuses(key quicKey) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.past[key]
	return ok && time.Now().Before(entry.refused)
}

// quicStart is what startQUIC read: the datagrams, which are still to be sent, and what they told.
type quicStart struct {
	quicPast
	key   quicKey
	first [][]byte
	buf   []byte // of the reads, for the flow to go on with
}

// readsQUICName says whether a name can change anything for the flow; see readsName.
func (b *gvisorBridge) readsQUICName(target netip.AddrPort, app appVerdict) bool {
	if target.Port() != 443 {
		return false
	}
	if app != appNone {
		return b.apps.blocks()
	}
	return b.hasSiteRules != nil && b.hasSiteRules()
}

// startQUIC reads the first datagrams of a flow until the site's name is known. What is not the start of a QUIC
// connection is let go after its first datagram, without a wait.
func (b *gvisorBridge) startQUIC(local net.Conn, key quicKey) quicStart {
	s := quicStart{key: key}
	past, known := b.quic.get(key)
	s.buf = make([]byte, 65535)
	defer func() { _ = local.SetReadDeadline(time.Time{}) }()
	if local.SetReadDeadline(time.Now().Add(quicReadWait)) != nil {
		return s
	}
	var hello *quicHello
	for len(s.first) < quicReadMax {
		if len(s.first) == 1 { // the first one is here already, only the others are waited for
			defer b.quicReaders.Add(-1)
			if b.quicReaders.Add(1) > quicReadersMax {
				return s
			}
		}
		n, err := local.Read(s.buf)
		if err != nil {
			return s
		}
		packet := append([]byte(nil), s.buf[:n]...)
		s.first = append(s.first, packet)
		kind, version, dcid := quicPacket(packet)
		if kind == quicInitial && n < quicInitialMin {
			kind = quicNot
		}
		if hello == nil {
			switch kind {
			case quicNot:
				b.quic.drop(key)
				return s
			case quicLater:
				s.quicPast = past
				return s
			case quicEarly:
				continue
			}
			if known && past.dcid == string(dcid) { // the same connection sends its first packets again
				s.quicPast = past
				return s
			}
			keys := newQUICKeys(version, dcid)
			if keys == nil {
				return s
			}
			hello = &quicHello{keys: keys}
			s.dcid = string(dcid)
			name, state := hello.add(packet)
			// Once the server has answered, the packets go to an id it chose. No other connection can begin like this:
			// the server cannot open such a packet either (RFC 9001, section 5.2).
			if state == quicBad {
				s.quicPast = past
				return s
			}
			b.quic.drop(key) // another connection
			if state == quicDone {
				s.learn(b, name)
				return s
			}
			continue
		}
		if kind != quicInitial {
			continue
		}
		if name, state := hello.add(packet); state == quicDone {
			s.learn(b, name)
			return s
		}
	}
	return s
}

func (s *quicStart) learn(b *gvisorBridge, name string) {
	s.name = name
	if name != "" && b.dns != nil {
		s.remembered = b.dns.lookupNames(s.key.target.Addr())
	}
}

// closesQUIC says whether the name ends the flow: it is blocked, or belongs into a VPN that carries no IPv6 (deadEnd6).
// The endpoint exists by now, so the program is told by silence, and by quicMemory.refuses at its next packet.
func (b *gvisorBridge) closesQUIC(target netip.AddrPort, app appVerdict, known quicPast) bool {
	if known.name == "" {
		return false
	}
	if b.names != nil {
		if block, _ := b.names(known.name); block {
			return true
		}
	}
	if !target.Addr().Is6() || !b.noVPN6.Load() {
		return false
	}
	_, route := b.routeUDP(target, app, known)
	return route == geo.ViaVPN
}

// directQUIC is shouldDirect for a flow whose name was read. Under encrypted hello the name may be a front of many sites,
// so it does not replace the names of DNS as over TCP: both must allow the direct way. A name that only the bypass sends
// direct does not: QUIC to it is turned away by the names of DNS alone (refusesQUIC), and would go out in the open here.
func (b *gvisorBridge) directQUIC(address netip.Addr, name string, remembered []string) bool {
	if len(remembered) > 0 && !b.shouldDirect(address, "", remembered) {
		return false
	}
	return b.shouldDirect(address, "", []string{name}) ||
		b.shouldDirect(address, name, nil) && b.shouldDirect(address, "", nil)
}
