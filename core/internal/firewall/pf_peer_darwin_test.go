package firewall

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// peer is the other side of a utun of our own: every packet that comes to the Mac over it, and every number in it, is the
// test's. To the rules it is any other interface.
type peer struct {
	t    *testing.T
	file *os.File
	got  chan packet
	port uint16 // the last one given out
	cut  int    // what goes to the Mac goes in pieces of so many bytes, if not 0: a multiple of 8

	pieces uint16 // the number of the last packet that went so
}

// side is an address of the peer and the Mac's on the same net.
type side struct {
	peer, mac netip.Addr
	through6  bool // a program of the Mac speaks IPv4 over an IPv6 socket
}

func (s side) String() string {
	if s.through6 {
		return s.peer.String() + " over an IPv6 socket"
	}
	return s.peer.String()
}

var (
	far4  = side{netip.MustParseAddr("198.51.100.2"), netip.MustParseAddr("198.51.100.1"), false}
	far6  = side{netip.MustParseAddr("2001:db8:4d::2"), netip.MustParseAddr("2001:db8:4d::1"), false}
	home4 = side{netip.MustParseAddr("10.77.0.2"), netip.MustParseAddr("10.77.0.1"), false}
	home6 = side{netip.MustParseAddr("fd77::2"), netip.MustParseAddr("fd77::1"), false}
	far   = []side{far4, far6}
	home  = []side{home4, home6}
	ways  = []side{far4, far6, {far4.peer, far4.mac, true}} // of a connection that the Mac opens
)

const (
	fin = 1
	syn = 2
	rst = 4
	ack = 16
)

type packet struct {
	from, to         netip.Addr
	proto            byte
	fromPort, toPort uint16
	seq, ack         uint32
	flags            byte
	data             []byte
	whole            []byte // with the IP header
}

func (p packet) String() string {
	return fmt.Sprintf("%v:%d > %v:%d proto %d flags %#x seq %d ack %d, %d bytes", p.from, p.fromPort, p.to, p.toPort, p.proto, p.flags, p.seq, p.ack, len(p.data))
}

func newPeer(t *testing.T) *peer {
	t.Helper()
	const control, nameOption = 2, 2 // SYSPROTO_CONTROL, UTUN_OPT_IFNAME
	fd, err := unix.Socket(unix.AF_SYSTEM, unix.SOCK_DGRAM, control)
	if err != nil {
		t.Fatal(err)
	}
	unix.CloseOnExec(fd)
	info := &unix.CtlInfo{}
	copy(info.Name[:], "com.apple.net.utun_control")
	err = unix.IoctlCtlInfo(fd, info)
	if err == nil {
		err = unix.Connect(fd, &unix.SockaddrCtl{ID: info.Id})
	}
	if err == nil {
		err = unix.SetNonblock(fd, true)
	}
	name, nameErr := unix.GetsockoptString(fd, control, nameOption)
	if err = errors.Join(err, nameErr); err != nil {
		t.Fatal(err)
	}
	p := &peer{t: t, file: os.NewFile(uintptr(fd), name), got: make(chan packet, 4096), port: 40000}
	t.Cleanup(func() { p.file.Close() })
	for _, args := range [][]string{
		{"inet", far4.mac.String(), far4.peer.String(), "netmask", "255.255.255.255", "mtu", "1500", "up"},
		{"inet", home4.mac.String(), home4.peer.String(), "netmask", "255.255.255.255", "alias"},
		{"inet6", far6.mac.String(), "prefixlen", "64"},
		{"inet6", home6.mac.String(), "prefixlen", "64"},
	} {
		if out, err := exec.Command("/sbin/ifconfig", append([]string{name}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("ifconfig %v: %v: %s", args, err, out)
		}
	}
	go p.read()
	for _, s := range []side{far4, far6, home4, home6} { // an IPv6 address is not ready at once
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			l, err := net.Listen("tcp", netip.AddrPortFrom(s.mac, 0).String())
			if err == nil {
				l.Close()
				break
			}
			if time.Now().After(deadline) {
				t.Fatal(err)
			}
		}
	}
	return p
}

func (p *peer) read() {
	buf := make([]byte, 65536)
	for {
		n, err := p.file.Read(buf)
		if err != nil {
			close(p.got)
			return
		}
		if n < 4 {
			continue
		}
		b := bytes.Clone(buf[4:n]) // the address family goes first
		var k packet
		var body []byte
		switch {
		case len(b) >= 20 && b[0]>>4 == 4:
			k.from, k.to = netip.AddrFrom4([4]byte(b[12:16])), netip.AddrFrom4([4]byte(b[16:20]))
			k.proto, body = b[9], b[int(b[0]&15)*4:]
		case len(b) >= 40 && b[0]>>4 == 6:
			k.from, k.to = netip.AddrFrom16([16]byte(b[8:24])), netip.AddrFrom16([16]byte(b[24:40]))
			k.proto, body = b[6], b[40:]
		}
		k.whole = b
		if len(body) < 8 {
			continue
		}
		switch k.proto {
		case unix.IPPROTO_TCP:
			k.seq, k.ack, k.flags = binary.BigEndian.Uint32(body[4:]), binary.BigEndian.Uint32(body[8:]), body[13]
			k.data = body[int(body[12]>>4)*4:]
			fallthrough
		case unix.IPPROTO_UDP:
			k.fromPort, k.toPort = binary.BigEndian.Uint16(body), binary.BigEndian.Uint16(body[2:])
			if k.proto == unix.IPPROTO_UDP {
				k.data = body[8:]
			}
		default:
			k.data = body
		}
		p.got <- k
	}
}

// next is the first packet of the Mac that fits; those before it are thrown away.
func (p *peer) next(wait time.Duration, fits func(packet) bool) (packet, bool) {
	end := time.After(wait)
	for {
		select {
		case k, ok := <-p.got:
			if !ok {
				p.t.Fatal("the interface is gone")
			}
			if fits(k) {
				return k, true
			}
		case <-end:
			return packet{}, false
		}
	}
}

func (p *peer) newPort() uint16 { p.port++; return p.port }

func ones(sum uint32, b []byte) uint32 {
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(b[i])<<8 | uint32(b[i+1])
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	return sum
}

// put sends body to the Mac with an IP header before it; its checksum goes to body[at:].
func (p *peer) put(s side, proto byte, body []byte, at int) {
	p.t.Helper()
	sum := uint32(0)
	if proto != unix.IPPROTO_ICMP {
		sum = ones(ones(uint32(proto)+uint32(len(body)), s.peer.AsSlice()), s.mac.AsSlice())
	}
	binary.BigEndian.PutUint16(body[at:], 0)
	binary.BigEndian.PutUint16(body[at:], ^uint16(ones(sum, body)))
	if p.cut == 0 || len(body) <= p.cut {
		p.ip(s, proto, body, 0, false)
		return
	}
	p.pieces++
	for at := 0; at < len(body); at += p.cut {
		end := min(at+p.cut, len(body))
		p.ip(s, proto, body[at:end], at, end < len(body))
	}
}

// ip sends one packet, or the piece of one that begins at this byte.
func (p *peer) ip(s side, proto byte, body []byte, at int, more bool) {
	p.t.Helper()
	frame := []byte{0, 0, 0, unix.AF_INET6}
	if s.mac.Is4() {
		frame[3] = unix.AF_INET
		h := append([]byte{0x45, 0, 0, 0, 0, 0, 0, 0, 64, proto, 0, 0}, append(s.peer.AsSlice(), s.mac.AsSlice()...)...)
		binary.BigEndian.PutUint16(h[2:], uint16(20+len(body)))
		if place := uint16(at / 8); more || at > 0 {
			if more {
				place |= 0x2000
			}
			binary.BigEndian.PutUint16(h[4:], p.pieces)
			binary.BigEndian.PutUint16(h[6:], place)
		}
		binary.BigEndian.PutUint16(h[10:], ^uint16(ones(0, h)))
		frame = append(frame, h...)
	} else {
		if more || at > 0 {
			place := uint16(at)
			if more {
				place |= 1
			}
			h := binary.BigEndian.AppendUint16([]byte{proto, 0}, place)
			body = append(binary.BigEndian.AppendUint32(h, uint32(p.pieces)), body...)
			proto = unix.IPPROTO_FRAGMENT
		}
		h := []byte{0x60, 0, 0, 0, byte(len(body) >> 8), byte(len(body)), proto, 64}
		frame = append(append(append(frame, h...), s.peer.AsSlice()...), s.mac.AsSlice()...)
	}
	if _, err := p.file.Write(append(frame, body...)); err != nil {
		p.t.Fatal(err)
	}
}

func (p *peer) tcp(s side, from, to uint16, flags byte, seq, acked uint32, data []byte) {
	p.t.Helper()
	var options []byte
	if flags&syn != 0 {
		options = []byte{2, 4, 1400 >> 8, 1400 & 255, 1, 3, 3, 7} // the segment's size, the window's scale
	}
	b := make([]byte, 20, 20+len(options)+len(data))
	binary.BigEndian.PutUint16(b, from)
	binary.BigEndian.PutUint16(b[2:], to)
	binary.BigEndian.PutUint32(b[4:], seq)
	binary.BigEndian.PutUint32(b[8:], acked)
	b[12], b[13] = byte(20+len(options))/4<<4, flags
	binary.BigEndian.PutUint16(b[14:], 0xffff)
	p.put(s, unix.IPPROTO_TCP, append(append(b, options...), data...), 16)
}

func (p *peer) udp(s side, from, to uint16, data string) {
	p.t.Helper()
	b := binary.BigEndian.AppendUint16(nil, from)
	b = binary.BigEndian.AppendUint16(b, to)
	b = binary.BigEndian.AppendUint16(b, uint16(8+len(data)))
	p.put(s, unix.IPPROTO_UDP, append(append(b, 0, 0), data...), 6)
}

// icmp: rest is the four bytes after the checksum.
func (p *peer) icmp(s side, kind, code byte, rest uint32, data []byte) {
	p.t.Helper()
	proto := byte(unix.IPPROTO_ICMP)
	if s.mac.Is6() {
		proto = unix.IPPROTO_ICMPV6
	}
	p.put(s, proto, append(binary.BigEndian.AppendUint32([]byte{kind, code, 0, 0}, rest), data...), 2)
}

// asGroup: PF asks for the group a socket was made with.
func asGroup(t *testing.T, gid uint32, do func()) {
	t.Helper()
	if err := syscall.Setegid(int(gid)); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := syscall.Setegid(0); err != nil {
			t.Fatal(err)
		}
	}()
	do()
}

// talk is a connection between a program of the Mac and the peer.
type talk struct {
	*peer
	side
	conn        net.Conn
	mine, macs  uint16 // ports
	seq, expect uint32 // the peer's next number and the Mac's
	last        packet // of the handshake
}

// dialThrough6: Go itself takes an IPv4 socket for an IPv4 address.
func dialThrough6(to netip.AddrPort) (net.Conn, error) {
	fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "through6")
	defer file.Close()
	if err := errors.Join(unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 0), unix.SetNonblock(fd, true)); err != nil {
		return nil, err
	}
	if err := unix.Connect(fd, &unix.SockaddrInet6{Port: int(to.Port()), Addr: to.Addr().As16()}); err != nil && err != unix.EINPROGRESS {
		return nil, err
	}
	ready := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
	n, err := unix.Poll(ready, 2000)
	for end := time.Now().Add(2 * time.Second); err == unix.EINTR && time.Now().Before(end); { // a signal to the test is no answer
		n, err = unix.Poll(ready, 2000)
	}
	if err != nil || n == 0 {
		return nil, errors.Join(err, os.ErrDeadlineExceeded)
	}
	if code, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR); err != nil || code != 0 {
		return nil, errors.Join(err, syscall.Errno(code))
	}
	return net.FileConn(file)
}

// dial opens a connection of a program of this group; first is the peer's first number after the handshake.
func (p *peer) dial(s side, gid, first uint32) (*talk, error) {
	p.t.Helper()
	k := &talk{peer: p, side: s, mine: p.newPort(), seq: first}
	var err error
	asGroup(p.t, gid, func() {
		done := make(chan struct{})
		go func() {
			defer close(done)
			if s.through6 {
				k.conn, err = dialThrough6(netip.AddrPortFrom(s.peer, k.mine))
			} else {
				k.conn, err = net.DialTimeout("tcp", netip.AddrPortFrom(s.peer, k.mine).String(), 2*time.Second)
			}
		}()
		if hello, ok := p.next(2*time.Second, func(g packet) bool { return g.toPort == k.mine && g.flags&^0xc0 == syn }); ok {
			k.macs, k.expect = hello.fromPort, hello.seq+1
			p.tcp(s, k.mine, k.macs, syn|ack, first-1, k.expect, nil)
		}
		<-done
	})
	if err == nil {
		p.t.Cleanup(func() { k.conn.Close() })
		k.last, _ = k.next(time.Second, func(g packet) bool { return k.of(g) && g.flags == ack })
	}
	return k, err
}

func (k *talk) of(g packet) bool {
	return g.proto == unix.IPPROTO_TCP && g.toPort == k.mine && g.fromPort == k.macs
}

func (k *talk) send(flags byte, data string) {
	k.t.Helper()
	k.tcp(k.side, k.mine, k.macs, flags, k.seq, k.expect, []byte(data))
	k.seq += uint32(len(data))
}

// hears: what the peer sends reaches the program. A failure ends the test: the machine is not to stay closed for long.
func (k *talk) hears(when string) {
	k.t.Helper()
	word := "from the peer " + when
	k.send(ack, word)
	_ = k.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	b := make([]byte, len(word))
	if _, err := io.ReadFull(k.conn, b); err != nil || string(b) != word {
		k.t.Fatalf("%v, %s: the program does not get what the peer sends: %q, %v", k.peerAddr(), when, b, err)
	}
}

func (k *talk) peerAddr() side { return k.side }

// tries: the program writes to a connection that PF closes. Only what leaves the Mac counts. Over IPv6 the system tells such a
// program nonsense: a write takes more bytes than it was given, a connection that nobody answered is there. Go's own Write
// panics at the first.
func (k *talk) tries(data string) {
	k.t.Helper()
	raw, err := k.conn.(*net.TCPConn).SyscallConn()
	if err == nil {
		err = raw.Write(func(fd uintptr) bool { _, _ = unix.Write(int(fd), []byte(data)); return true })
	}
	if err != nil {
		k.t.Fatalf("%v: nothing was written, this proves nothing: %v", k.peerAddr(), err)
	}
}

// says: what the program sends reaches the peer, who does not confirm it yet.
func (k *talk) says(when string) {
	k.t.Helper()
	word := "from the program " + when
	if _, err := io.WriteString(k.conn, word); err != nil {
		k.t.Fatalf("%v, %s: %v", k.peerAddr(), when, err)
	}
	g, ok := k.next(3*time.Second, func(g packet) bool { return k.of(g) && (g.flags&rst != 0 || g.seq == k.expect && len(g.data) > 0) })
	if !ok || string(g.data) != word {
		k.t.Fatalf("%v, %s: the peer does not get what the program sends: %v", k.peerAddr(), when, g)
	}
	k.expect += uint32(len(word))
}

// ends: the service has closed the connection whole. Its end goes out, and the peer's is confirmed.
func (k *talk) ends(when string) {
	k.t.Helper()
	g, ok := k.next(3*time.Second, func(g packet) bool { return k.of(g) && g.flags&(fin|rst) != 0 })
	if !ok || g.flags&rst != 0 || g.seq != k.expect {
		k.t.Errorf("%v, %s: no end: %v", k.peerAddr(), when, g)
		return
	}
	k.expect++
	for _, try := range []string{"the peer's end", "the same once more, as if the answer were lost"} {
		k.send(fin|ack, "")
		if g, ok := k.next(3*time.Second, func(g packet) bool { return k.of(g) && g.ack == k.seq+1 }); !ok || g.flags&rst != 0 {
			k.t.Errorf("%v, %s: %s is not confirmed: %v", k.peerAddr(), when, try, g)
		}
	}
}

func mustApply(t *testing.T, g *PFGuard, c PFConfig) {
	t.Helper()
	if err := g.Apply(c); err != nil {
		t.Fatal(err)
	}
}

// withPeer: PF is on before the rules, held by somebody else, so that it had its chance to make states.
func withPeer(t *testing.T) (uint32, *peer, *PFGuard) {
	gid := livePF(t, "run")
	others := newPFGuard(execPFRunner{}, &memStore{})
	if err := others.enable(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = others.giveBack() })
	p := newPeer(t)
	g := newPFGuard(execPFRunner{}, &memStore{})
	t.Cleanup(func() { _ = g.Remove() })
	return gid, p, g
}

// The rules come while the service only waits, and the server is the first to speak. Then they come and go in the middle.
func TestPFLiveServerSpeaksFirst(t *testing.T) {
	gid, p, g := withPeer(t)
	hold := PFConfig{GID: gid}
	for _, s := range ways {
		k, err := p.dial(s, gid, 1000)
		if err != nil {
			t.Fatal(err)
		}
		dead, err := p.dial(s, gid, 1000)
		if err != nil {
			t.Fatal(err)
		}
		mustApply(t, g, hold)
		k.hears("after the rules")
		k.says("after the rules")
		mustApply(t, g, PFConfig{GID: gid, Tunnel: "utun77", DNS: addrs("10.0.0.1")})
		k.hears("after other rules")
		k.says("after other rules")
		if err := g.Remove(); err != nil {
			t.Fatal(err)
		}
		k.hears("without rules")
		k.says("without rules")
		mustApply(t, g, hold)
		k.hears("after rules once more")
		k.says("after rules once more")
		if fresh, err := p.dial(s, gid, 1000); err != nil {
			t.Errorf("%v: the service gets no new connection: %v", s, err)
		} else {
			fresh.hears("on a new connection")
			fresh.conn.Close()
			fresh.ends("the service closes")
		}

		_ = k.conn.(*net.TCPConn).CloseWrite()
		if g, ok := k.next(3*time.Second, func(g packet) bool { return k.of(g) && g.flags&fin != 0 }); !ok || g.seq != k.expect {
			t.Errorf("%v: the service's end does not go out: %v", s, g)
		}
		k.expect++
		k.hears("after the service's end")
		k.send(fin|ack, "")
		_ = k.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		if _, err := k.conn.Read(make([]byte, 1)); err != io.EOF {
			t.Errorf("%v: the server's end does not come through: %v", s, err)
		}
		dead.tcp(s, dead.mine, dead.macs, rst, dead.seq, 0, nil) // as a server that was restarted answers
		_ = dead.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		if _, err := dead.conn.Read(make([]byte, 1)); !errors.Is(err, syscall.ECONNRESET) {
			t.Errorf("%v: the server's refusal does not come through: %v", s, err)
		}
		states := pfctlOut(t, "", "-s", "states")
		for _, c := range []*talk{k, dead} {
			if strings.Contains(states, strconv.Itoa(int(c.macs))) {
				t.Errorf("%v: PF has a state for a connection of the service:\n%s", s, states)
			}
		}
		if err := g.Remove(); err != nil {
			t.Fatal(err)
		}
	}
}

// Two packets of the service before the server's next one, with a number in the upper half: a state that PF made in the
// middle of the connection took that number for a wrong one, and PF reset the connection.
func TestPFLiveServiceSpeaksTwice(t *testing.T) {
	gid, p, g := withPeer(t)
	for _, s := range ways {
		k, err := p.dial(s, gid, 1<<31+1<<20)
		if err != nil {
			t.Fatal(err)
		}
		mustApply(t, g, PFConfig{GID: gid})
		k.says("once")
		k.says("twice")
		k.send(ack, "the answer")
		if back, ok := k.next(time.Second, func(g packet) bool { return k.of(g) && g.flags&rst != 0 }); ok {
			t.Errorf("%v: a reset goes to the server: %v", s, back)
		}
		k.seq -= uint32(len("the answer"))
		k.send(ack, "the answer")
		_ = k.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		b := make([]byte, 10)
		if _, err := io.ReadFull(k.conn, b); err != nil {
			t.Errorf("%v: no answer: %v", s, err)
		}
		if err := g.Remove(); err != nil {
			t.Fatal(err)
		}
	}
}

var pfPackets = regexp.MustCompile(`Packets: (\d+)`)

// letIn counts the packets of a protocol that rules of ours let in. ICMP of both kinds is "icmp".
func letIn(t *testing.T, proto string) (n int) {
	t.Helper()
	lines := strings.Split(pfctlOut(t, "", "-v", "-a", PFAnchor, "-s", "rules"), "\n")
	seen := 0
	for i, l := range lines[:len(lines)-1] {
		if !strings.HasPrefix(l, "pass in") || !strings.Contains(l, proto) {
			continue
		}
		m := pfPackets.FindStringSubmatch(lines[i+1])
		if m == nil {
			t.Fatalf("no count after %q: %q", l, lines[i+1])
		}
		c, _ := strconv.Atoi(m[1])
		n, seen = n+c, seen+1
	}
	if seen == 0 {
		t.Fatalf("no rule lets %s in", proto)
	}
	return n
}

// whoGotIn tells which rules of ours let packets in, and which TCP connections the machine has, but for those that only
// listen. A rule counts what comes to any socket of the service's group, one that an earlier test has left open too. What
// cannot be read is said and fails nothing: the failure itself is to be seen.
func whoGotIn() string {
	var b strings.Builder
	read := func(name string, args ...string) []string {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, name, args...).Output()
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", name, err)
		}
		return strings.Split(string(out), "\n")
	}
	rule := ""
	for _, l := range read("/sbin/pfctl", "-v", "-a", PFAnchor, "-s", "rules") {
		if m := pfPackets.FindStringSubmatch(l); m == nil {
			rule = l
		} else if strings.HasPrefix(rule, "pass in") && m[1] != "0" {
			fmt.Fprintf(&b, "%s packets by: %s\n", m[1], rule)
		}
	}
	for _, l := range read("/usr/sbin/netstat", "-anv", "-p", "tcp") {
		if l != "" && !strings.Contains(l, "LISTEN") {
			fmt.Fprintln(&b, l)
		}
	}
	return b.String()
}

// Whatever a stranger sends, to a port where nobody listens, to another program or to the service itself, is dropped without
// an answer. A connection of another program is closed both ways, old or new.
func TestPFLiveStrangers(t *testing.T) {
	gid, p, g := withPeer(t)
	listen := func(gid uint32, network, address string) net.Listener {
		var l net.Listener
		var err error
		asGroup(t, gid, func() { l, err = net.Listen(network, address) })
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	data := make([]byte, 1300)
	portOf := func(l net.Listener) uint16 { return uint16(l.Addr().(*net.TCPAddr).Port) }
	nobody := listen(0, "tcp", ":0")
	closed := portOf(nobody)
	nobody.Close()
	// as the service opens it, and one socket for IPv4 and IPv6
	proxies := []net.Listener{listen(gid, "tcp4", "0.0.0.0:0"), listen(gid, "tcp", ":0")}
	for i, want := range []int{unix.AF_INET, unix.AF_INET6} {
		if family, err := familyOf(proxies[i]); err != nil || family != want {
			t.Fatalf("proxy %d: a socket of family %d, %v", i, family, err)
		}
	}
	proxy, both := portOf(proxies[0]), portOf(proxies[1])
	ports := map[uint16]string{
		closed: "a closed port", portOf(listen(0, "tcp", ":0")): "another program",
		portOf(listen(gid, "tcp4", "127.0.0.1:0")): "the service on this Mac alone",
		proxy: "the proxy", both: "the proxy for IPv4 and IPv6",
	}
	knock := func(sides []side, wait time.Duration) (answers []string) {
		before := p.port
		for _, s := range sides {
			for port := range ports {
				for _, flags := range []byte{syn, ack, rst, fin, 0, syn | ack, fin | ack, rst | ack} {
					p.tcp(s, p.newPort(), port, flags, 5000, 5000, data)
				}
			}
		}
		for {
			a, ok := p.next(wait, func(k packet) bool {
				return k.proto == unix.IPPROTO_TCP && ports[k.fromPort] != "" && k.toPort > before
			})
			if !ok {
				return answers
			}
			answers = append(answers, fmt.Sprintf("%s: %v", ports[a.fromPort], a))
		}
	}
	const pieces = 1200
	for _, s := range far { // one by one: the system refuses only so many in a second
		for port, name := range ports {
			for _, p.cut = range []int{pieces, 0} {
				answered := false
				for try := 0; try < 20 && !answered; try++ {
					from := p.newPort()
					p.tcp(s, from, port, syn, 5000, 0, data)
					var a packet
					if a, answered = p.next(200*time.Millisecond, func(k packet) bool { return k.toPort == from }); a.flags&syn != 0 {
						p.tcp(s, from, port, rst, 5001, 0, nil) // or it goes on answering
					}
				}
				if !answered {
					t.Fatalf("without rules %s does not answer %v (pieces of %d), this proves nothing", name, s, p.cut)
				}
			}
		}
	}
	old := map[side]*talk{}
	for _, s := range ways {
		var err error
		if old[s], err = p.dial(s, 0, 1000); err != nil {
			t.Fatal(err)
		}
		old[s].hears("before the rules")
	}
	own := map[side]*talk{} // a stranger on the port of a connection of the service is a stranger still
	for _, s := range ways {
		var err error
		if own[s], err = p.dial(s, gid, 1000); err != nil {
			t.Fatal(err)
		}
		ports[own[s].macs] = "a connection of the service"
	}

	mustApply(t, g, PFConfig{GID: gid}) // the proxy is not opened to anybody
	for _, s := range slices.Concat(far, home) {
		p.tcp(s, p.newPort(), proxy, syn, 5000, 0, nil)
		p.tcp(s, p.newPort(), both, syn, 5000, 0, nil)
	}
	if a, ok := p.next(300*time.Millisecond, func(k packet) bool { return k.fromPort == proxy || k.fromPort == both }); ok || letIn(t, "tcp") != 0 {
		t.Errorf("a socket of the service takes a new connection: %v\n%s", a, whoGotIn())
	}
	mustApply(t, g, PFConfig{GID: gid, ProxyPorts: []int{int(proxy), int(both)}, DNS: addrs("10.0.0.1")})
	for _, p.cut = range []int{pieces, 0} {
		if answers := knock(far, 700*time.Millisecond); len(answers) > 0 {
			t.Errorf("a stranger is answered (pieces of %d):\n%s", p.cut, strings.Join(answers, "\n"))
		}
	}
	for _, s := range ways {
		k := old[s]
		k.send(ack, "from the peer")
		_ = k.conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		if n, err := k.conn.Read(make([]byte, 100)); n > 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("%v: an old connection of another program: %d bytes come in, %v", s, n, err)
		}
		k.tries("from the program")
		port, tried := p.newPort(), make(chan struct{})
		go func() {
			defer close(tried)
			if c, err := net.DialTimeout("tcp", netip.AddrPortFrom(s.peer, port).String(), 500*time.Millisecond); err == nil {
				c.Close()
			}
		}()
		if out, ok := p.next(600*time.Millisecond, func(g packet) bool { return k.of(g) || g.toPort == port }); ok {
			t.Errorf("%v: another program goes out: %v", s, out)
		}
		<-tried
	}
	if n := letIn(t, "tcp"); n != 0 {
		t.Errorf("%d packets of strangers were let in\n%s", n, whoGotIn())
	}
	for _, s := range ways {
		own[s].hears("after the strangers")
		own[s].says("after the strangers")
	}

	// the home network reaches the proxy, and nothing else
	for _, a := range knock(home, 500*time.Millisecond) {
		if !strings.HasPrefix(a, "the proxy") {
			t.Errorf("the home network is answered by %s", a)
		}
	}
	if letIn(t, "tcp") == 0 {
		t.Error("nothing was counted")
	}
	t.Logf("of the home network and the service, as it should be:\n%s", whoGotIn())
	for _, way := range []struct {
		side
		to net.Listener
	}{{home4, proxies[0]}, {home4, proxies[1]}, {home6, proxies[1]}} {
		s, port, from := way.side, portOf(way.to), p.newPort()
		p.tcp(s, from, port, syn, 5000, 0, nil)
		a, ok := p.next(time.Second, func(k packet) bool { return k.toPort == from })
		if !ok || a.flags&^0xc0 != syn|ack {
			t.Errorf("%v: %s is not reached: %v", s, ports[port], a)
			continue
		}
		k := &talk{peer: p, side: s, mine: from, macs: port, seq: 5001, expect: a.seq + 1}
		k.send(ack, "")
		_ = way.to.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
		for k.conn == nil {
			c, err := way.to.Accept()
			if err != nil {
				t.Fatal(err)
			}
			if c.RemoteAddr().(*net.TCPAddr).Port == int(from) {
				k.conn = c
			}
			defer c.Close()
		}
		k.hears("to the proxy")
		k.says("from the proxy")
	}
}

// familyOf is the family of the socket.
func familyOf(l net.Listener) (family int, err error) {
	raw, err := l.(*net.TCPListener).SyscallConn()
	if err != nil {
		return 0, err
	}
	var name unix.Sockaddr
	if e := raw.Control(func(fd uintptr) { name, err = unix.Getsockname(int(fd)) }); e != nil || err != nil {
		return 0, errors.Join(e, err)
	}
	if _, ok := name.(*unix.SockaddrInet6); ok {
		return unix.AF_INET6, nil
	}
	return unix.AF_INET, nil
}

func TestPFLiveServiceDatagrams(t *testing.T) {
	gid, p, g := withPeer(t)
	open := func(gid uint32) (c *net.UDPConn, port uint16) {
		var err error
		asGroup(t, gid, func() { c, err = net.ListenUDP("udp", nil) })
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c, uint16(c.LocalAddr().(*net.UDPAddr).Port)
	}
	hears := func(c *net.UDPConn) string {
		b := make([]byte, 4000)
		_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, _, _ := c.ReadFromUDPAddrPort(b)
		return string(b[:n])
	}
	service, servicePort := open(gid)
	other, otherPort := open(0)
	long := strings.Repeat("a long answer ", 200) // three pieces
	inPieces := func(s side, from, to uint16) {
		p.cut = 1200
		p.udp(s, from, to, long)
		p.cut = 0
	}
	for _, s := range far {
		inPieces(s, p.newPort(), otherPort)
		if hears(other) != long {
			t.Fatalf("%v: without rules a datagram in pieces is not heard, this proves nothing", s)
		}
	}
	mustApply(t, g, PFConfig{GID: gid})
	for _, s := range far {
		server := p.newPort()
		of := func(k packet) bool { return k.proto == unix.IPPROTO_UDP && k.toPort == server }
		p.udp(s, server, servicePort, "too early")
		if got := hears(service); got != "" {
			t.Errorf("%v: the service hears %q from one it did not speak to", s.peer, got)
		}
		_, _ = service.WriteToUDPAddrPort([]byte("question"), netip.AddrPortFrom(s.peer, server))
		if k, ok := p.next(time.Second, of); !ok || string(k.data) != "question" {
			t.Errorf("%v: a datagram of the service does not go out", s.peer)
		}
		p.udp(s, p.newPort(), servicePort, "stranger")
		p.udp(s, server, servicePort, "answer")
		if got := hears(service); got != "answer" {
			t.Errorf("%v: the service hears %q", s.peer, got)
		}
		_, _ = other.WriteToUDPAddrPort([]byte("question"), netip.AddrPortFrom(s.peer, server))
		if k, ok := p.next(500*time.Millisecond, of); ok {
			t.Errorf("%v: a datagram of another program goes out: %v", s.peer, k)
		}
		p.udp(s, server, otherPort, "answer")
		if got := hears(other); got != "" {
			t.Errorf("%v: another program hears %q", s.peer, got)
		}
		inPieces(s, server, otherPort)
		if got := hears(other); got != "" {
			t.Errorf("%v: another program hears %d bytes in pieces", s, len(got))
		}
	}
}

// A router on the way says that a packet was too big for it: smaller ones follow at once. Other messages stay out.
func TestPFLiveTooBig(t *testing.T) {
	gid, p, g := withPeer(t)
	echoed := func(s side) bool {
		ask, answer := byte(8), byte(0)
		if s.mac.Is6() {
			ask, answer = 128, 129
		}
		p.icmp(s, ask, 0, 7<<16|1, []byte("anybody?"))
		_, ok := p.next(500*time.Millisecond, func(k packet) bool {
			return (k.proto == unix.IPPROTO_ICMP || k.proto == unix.IPPROTO_ICMPV6) && len(k.data) > 0 && k.data[0] == answer && k.to == s.peer
		})
		return ok
	}
	for _, s := range far {
		if !echoed(s) {
			t.Errorf("%v: no echo without rules: this proves nothing", s.peer)
		}
	}
	for _, s := range far {
		k, err := p.dial(s, gid, 1000)
		if err != nil {
			t.Fatal(err)
		}
		mustApply(t, g, PFConfig{GID: gid})
		if echoed(s) {
			t.Errorf("%v: a stranger's echo is answered", s.peer)
		}
		for _, m := range map[bool][][2]byte{true: {{3, 1}, {3, 3}, {5, 1}, {11, 0}}, false: {{1, 0}, {1, 4}, {3, 0}, {4, 0}}}[s.mac.Is4()] {
			p.icmp(s, m[0], m[1], 0, k.last.whole[:min(len(k.last.whole), 48)])
		}
		time.Sleep(100 * time.Millisecond)
		if n := letIn(t, "icmp"); n != 0 {
			t.Errorf("%v: %d messages that say nothing of a size were let in", s.peer, n)
		}
		if _, err := k.conn.Write(make([]byte, 1380)); err != nil {
			t.Fatal(err)
		}
		big, ok := p.next(time.Second, func(g packet) bool { return k.of(g) && len(g.data) > 1300 })
		if !ok {
			t.Fatalf("%v: no big packet", s.peer)
		}
		const size = 1280
		if s.mac.Is4() {
			p.icmp(s, 3, 4, size, big.whole[:48])
		} else {
			p.icmp(s, 2, 0, size, big.whole[:1000])
		}
		small, ok := p.next(3*time.Second, func(g packet) bool { return k.of(g) && g.seq == k.expect && len(g.data) > 0 && len(g.whole) <= size })
		if !ok || len(small.whole) < 1000 { // what the system tries by itself after a while is not so exact
			t.Errorf("%v: no smaller packets follow: %v", s.peer, small)
		}
		if n := letIn(t, "icmp"); n != 1 {
			t.Errorf("%v: %d messages were let in, not the one about the size", s.peer, n)
		}
		t.Logf("%v: %d bytes, then %d", s.peer, len(big.whole), len(small.whole))
		if err := g.Remove(); err != nil {
			t.Fatal(err)
		}
	}
}

// Other programs ask the resolver of the tunnel, and nobody else. A state of PF begins with the connection or not at all.
func TestPFLiveTunnelDNS(t *testing.T) {
	gid, p, g := withPeer(t)
	ask := func(s side) (*talk, error) {
		p.port = 52 // the next one is 53
		return p.dial(s, 0, 1000)
	}
	c, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	question := func(s side) bool { // over UDP
		_, _ = c.WriteToUDPAddrPort([]byte("question"), netip.AddrPortFrom(s.peer, 53))
		k, ok := p.next(500*time.Millisecond, func(k packet) bool { return k.proto == unix.IPPROTO_UDP && k.to == s.peer && k.toPort == 53 })
		return ok && string(k.data) == "question"
	}
	for _, s := range slices.Concat(far, home) {
		if !question(s) {
			t.Fatalf("%v: no question goes out without rules, this proves nothing", s)
		}
	}
	old := map[side]*talk{}
	for _, s := range far {
		if old[s], err = ask(s); err != nil {
			t.Fatal(err)
		}
		old[s].says("before the rules") // what is written does go out
		old[s].send(ack, "")
	}
	mustApply(t, g, PFConfig{GID: gid, DoNotRestrict: true, Tunnel: p.file.Name(), DNS: []netip.Addr{far4.peer, far6.peer}})
	for _, s := range far {
		_ = old[s].conn.SetDeadline(time.Now().Add(time.Second))
		old[s].tries("question")
		if k, ok := p.next(300*time.Millisecond, old[s].of); ok {
			t.Errorf("a connection from before the rules goes on: %v", k)
		}
	}
	for _, s := range far {
		k, err := ask(s)
		if err != nil {
			t.Errorf("%v: the resolver is not reached: %v", s.peer, err)
			continue
		}
		k.says("to the resolver")
		k.hears("from the resolver")
	}
	for _, s := range home {
		if k, _ := ask(s); k.macs != 0 {
			t.Errorf("%v: a foreign resolver is asked", s.peer)
		}
		if question(s) {
			t.Errorf("%v: a foreign resolver is asked over UDP", s)
		}
	}
	for _, s := range far {
		if !question(s) {
			t.Errorf("%v: the resolver is not reached over UDP", s)
		}
		p.udp(s, 53, uint16(c.LocalAddr().(*net.UDPAddr).Port), "answer")
		b := make([]byte, 100)
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		if n, _, err := c.ReadFromUDPAddrPort(b); string(b[:n]) != "answer" {
			t.Errorf("%v: the resolver's answer over UDP does not come through: %q, %v", s, b[:n], err)
		}
	}
}
