//go:build windows

package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/netcfg"
	"github.com/mistgate/mistgate-client/core/internal/safe"
)

// dnsChainStick is how long the step that gave the last real answer is asked first.
var dnsChainStick = 10 * time.Minute

// dnsStep is one way of asking: it returns the answer, or nil after its own wait.
type dnsStep interface {
	ask(ctx context.Context, query []byte) []byte
}

// dnsChain is where the questions of a run with no tunnel go: the steps in order, and an answer that only blocks
// (stubAnswer) counts as none. The step that answered is asked first for dnsChainStick, then the order starts over.
type dnsChain struct {
	steps []dnsStep
	mu    sync.Mutex
	first int
	until time.Time
}

// newDNSChain is the built-in order: DoH by address (no name to cut by), plain UDP to public resolvers (a path may
// forge it; stubs are dropped), the physical interface's own resolvers.
// ponytail: no DoH by name through a bypass strategy yet, and the order is not the set's; both come with the set (step 9).
func newDNSChain(ctx context.Context) *dnsChain {
	var steps []dnsStep
	for _, raw := range []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"} {
		if d := newDoH(ctx, raw, nil, directOutbound{}, netip.Addr{}); d != nil {
			steps = append(steps, dohStep{d})
		}
	}
	public := []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9")}
	steps = append(steps,
		udpStep{servers: func() []netip.Addr { return public }},
		udpStep{servers: netcfg.PhysicalDNS4},
	)
	return &dnsChain{steps: steps}
}

func (c *dnsChain) exchange(ctx context.Context, query []byte) []byte {
	if len(query) < 12 {
		return nil
	}
	c.mu.Lock()
	start := 0
	if time.Now().Before(c.until) {
		start = c.first
	}
	c.mu.Unlock()
	for i := range c.steps {
		step := (start + i) % len(c.steps)
		answer := c.steps[step].ask(ctx, query)
		if answer != nil && !stubAnswer(answer) {
			c.mu.Lock()
			c.first, c.until = step, time.Now().Add(dnsChainStick)
			c.mu.Unlock()
			return answer
		}
		if ctx.Err() != nil {
			return nil
		}
	}
	return nil
}

func (c *dnsChain) close() {
	for _, step := range c.steps {
		if d, ok := step.(dohStep); ok {
			d.close()
		}
	}
}

type dohStep struct{ *dohResolver }

// ask skips a resolver that is resting, and a failure rests it: a dead one would cost every question its wait.
func (d dohStep) ask(ctx context.Context, query []byte) []byte {
	if !d.ready() {
		return nil
	}
	answer := d.dohResolver.ask(ctx, query)
	if answer == nil {
		d.rest()
	}
	return answer
}

// udpStep sends the question to every server at once and takes the first real answer.
type udpStep struct{ servers func() []netip.Addr }

func (s udpStep) ask(ctx context.Context, query []byte) []byte {
	servers := s.servers()
	if len(servers) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, dnsDirectWait)
	defer cancel()
	answers := make(chan []byte, len(servers))
	for _, server := range servers {
		go func() {
			answers <- askUDP(ctx, netip.AddrPortFrom(server, 53), query)
		}()
	}
	for range servers {
		if answer := <-answers; answer != nil && !stubAnswer(answer) {
			return answer
		}
	}
	return nil
}

// askUDP asks one resolver over the physical interface; an answer counts only with the question's id and question.
func askUDP(ctx context.Context, server netip.AddrPort, query []byte) []byte {
	conn, err := directPacketConn(ctx, server)
	if err != nil {
		return nil
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	if _, err := conn.WriteTo(query, net.UDPAddrFromAddrPort(server)); err != nil {
		return nil
	}
	_, end, questionOK := dnsQuestion(query)
	buf := make([]byte, 65535)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return nil
		}
		answer := buf[:n]
		source, ok := from.(*net.UDPAddr)
		if !ok || source.AddrPort().Addr().Unmap() != server.Addr() || n < 12 || answer[0] != query[0] || answer[1] != query[1] || answer[2]&0x80 == 0 {
			continue
		}
		if questionOK && (n < end || !bytes.Equal(answer[12:end], query[12:end])) {
			continue
		}
		return append([]byte(nil), answer...)
	}
}

// noTunnelOutbound stands for the VPN in a run with no server: DNS (UDP and TCP port 53) is answered by the chain,
// anything else has nowhere to go.
type noTunnelOutbound struct{ chain *dnsChain }

func (o noTunnelOutbound) DialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	if target.Port() != 53 {
		return nil, ErrNoTunnel
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	app, ours := net.Pipe()
	go o.serveTCP(ours)
	return app, nil
}

// serveTCP answers length-prefixed questions (RFC 1035 4.2.2) one by one until the other side closes; a question the
// chain cannot answer closes the connection.
func (o noTunnelOutbound) serveTCP(conn net.Conn) {
	defer conn.Close()
	defer func() {
		if r := recover(); r != nil {
			safe.Report("dns over tcp", r)
		}
	}()
	for {
		var size [2]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			return
		}
		query := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(conn, query); err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*dnsDirectWait+2*dohWait)
		answer := o.chain.exchange(ctx, query)
		cancel()
		if answer == nil || len(answer) > 65535 {
			return
		}
		copy(answer[:2], query[:2])
		if _, err := conn.Write(binary.BigEndian.AppendUint16(nil, uint16(len(answer)))); err != nil {
			return
		}
		if _, err := conn.Write(answer); err != nil {
			return
		}
	}
}

func (o noTunnelOutbound) ListenUDP(ctx context.Context) (packetFlow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	return &chainFlow{chain: o.chain, ctx: ctx, cancel: cancel, answers: make(chan chainAnswer, 16)}, nil
}

type chainAnswer struct {
	payload []byte
	from    netip.AddrPort
}

// chainFlow is a UDP flow to a DNS server that the chain answers for: every question is asked on its own goroutine,
// and the answers come back from the address the question was sent to.
type chainFlow struct {
	chain   *dnsChain
	ctx     context.Context
	cancel  context.CancelFunc
	answers chan chainAnswer
}

func (f *chainFlow) WriteTo(payload []byte, to netip.AddrPort) error {
	if to.Port() != 53 {
		return ErrNoTunnel
	}
	if err := f.ctx.Err(); err != nil {
		return net.ErrClosed
	}
	query := append([]byte(nil), payload...)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				safe.Report("dns chain", r)
			}
		}()
		answer := f.chain.exchange(f.ctx, query)
		if answer == nil {
			return // no answer: the program asks again or gives up, as with a lost packet
		}
		copy(answer[:2], query[:2])
		select {
		case f.answers <- chainAnswer{answer, to}:
		case <-f.ctx.Done():
		}
	}()
	return nil
}

func (f *chainFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	select {
	case a := <-f.answers:
		return a.payload, a.from, nil
	case <-f.ctx.Done():
		return nil, netip.AddrPort{}, net.ErrClosed
	}
}

func (f *chainFlow) Close() error {
	f.cancel()
	return nil
}

// bypassDNS is what DNS flows do differently in a run with no server: a stub answer of a direct resolver goes to the
// chain, and a name always says whether the bypass works on it (such a name gets no HTTPS record).
type bypassDNS struct {
	always func(name string) bool
}
