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

// dnsChainStick is how long the DoH step that gave the last real answer is asked first.
var dnsChainStick = 10 * time.Minute

// dnsChainSlots bounds the questions the chain works on at once; one past it gets SERVFAIL at once.
const dnsChainSlots = 64

// dnsStep is one way of asking: it returns the answer, or nil after its own wait.
type dnsStep interface {
	ask(ctx context.Context, query []byte) []byte
}

// The grades of an answer, worst first. The chain goes on past anything below dnsGood and gives the best it saw.
const (
	dnsNone   = iota // none, truncated, or the resolver's own failure (SERVFAIL, REFUSED…)
	dnsNoName        // NXDOMAIN: public resolvers do not know the local and company names the physical one knows
	dnsStub          // stubAnswer: a resolver that blocks, or a name that really points at a private address
	dnsGood
)

func gradeAnswer(answer []byte) int {
	if len(answer) < 12 || answer[2]&0x02 != 0 { // TC
		return dnsNone
	}
	switch answer[3] & 0x0f {
	case 0:
		if stubAnswer(answer) {
			return dnsStub
		}
		return dnsGood
	case 3:
		return dnsNoName
	}
	return dnsNone
}

// dnsChain is where the questions of a run with no tunnel go: the steps in order until a good answer (gradeAnswer).
// The first sticky steps (DoH: a path cannot forge them) are asked first for dnsChainStick once one answered.
type dnsChain struct {
	steps  []dnsStep
	sticky int
	slots  chan struct{} // nil: no bound
	mu     sync.Mutex
	first  int
	until  time.Time
	calls  map[string]*dnsCall // the questions in flight, by dnsCallKey
}

// dnsCall is a question in flight: the same question asked again meanwhile (Windows repeats one after a second, and
// asks its second server too) waits for its answer instead of running the chain again.
type dnsCall struct {
	done   chan struct{}
	answer []byte
}

// dnsCallKey is what makes two questions the same: the flags RD and CD, and the question in lower case. "" when the
// question cannot be read.
func dnsCallKey(query []byte) string {
	_, end, ok := dnsQuestion(query)
	if !ok {
		return ""
	}
	key := make([]byte, 0, 2+end-12)
	key = append(key, query[2]&0x01, query[3]&0x10)
	for _, b := range query[12:end] {
		if 'A' <= b && b <= 'Z' {
			b += 'a' - 'A'
		}
		key = append(key, b)
	}
	return string(key)
}

// newDNSChain is the built-in order: DoH by address (no name to cut by), plain UDP to public resolvers (a path may
// forge it), the physical interface's own resolvers.
// ponytail: no DoH by name through a bypass strategy yet, and the order is not the set's; both come with the set (step 9).
func newDNSChain(ctx context.Context) *dnsChain {
	var steps []dnsStep
	for _, raw := range []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"} {
		if d := newDoH(ctx, raw, nil, directOutbound{}, netip.Addr{}); d != nil {
			steps = append(steps, dohStep{d})
		}
	}
	sticky := len(steps)
	public := []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9")}
	steps = append(steps,
		udpStep{servers: func() []netip.Addr { return public }},
		udpStep{servers: netcfg.PhysicalDNS4},
	)
	return &dnsChain{steps: steps, sticky: sticky, slots: make(chan struct{}, dnsChainSlots)}
}

// exchange is the chain's answer to a question, shared with the same question asked while it runs. The answer is the
// caller's own copy.
func (c *dnsChain) exchange(ctx context.Context, query []byte) []byte {
	if len(query) < 12 {
		return nil
	}
	key := dnsCallKey(query)
	if key == "" {
		return c.lookup(ctx, query)
	}
	c.mu.Lock()
	if call, ok := c.calls[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return bytes.Clone(call.answer)
		case <-ctx.Done():
			return nil
		}
	}
	call := &dnsCall{done: make(chan struct{})}
	if c.calls == nil {
		c.calls = make(map[string]*dnsCall)
	}
	c.calls[key] = call
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.calls, key)
		c.mu.Unlock()
		close(call.done)
	}()
	call.answer = c.lookup(ctx, query)
	return bytes.Clone(call.answer)
}

// lookup runs the chain for one question.
func (c *dnsChain) lookup(ctx context.Context, query []byte) []byte {
	if c.slots != nil {
		select {
		case c.slots <- struct{}{}:
			defer func() { <-c.slots }()
		default:
			return nil
		}
	}
	c.mu.Lock()
	start := 0
	if time.Now().Before(c.until) {
		start = c.first
	}
	c.mu.Unlock()
	var best []byte
	grade := dnsNone
	for i := range c.steps {
		step := (start + i) % len(c.steps)
		answer := c.steps[step].ask(ctx, query)
		if g := gradeAnswer(answer); g == dnsGood {
			if step < c.sticky {
				c.mu.Lock()
				c.first, c.until = step, time.Now().Add(dnsChainStick)
				c.mu.Unlock()
			}
			return answer
		} else if g > grade {
			best, grade = answer, g
		}
		if ctx.Err() != nil {
			break
		}
	}
	return best
}

func (c *dnsChain) close() {
	for _, step := range c.steps {
		if d, ok := step.(dohStep); ok {
			d.close()
		}
	}
}

type dohStep struct{ *dohResolver }

// ask skips a resolver that is resting, and a failure of its own rests it, longer each time in a row: a dead one would
// cost every question its wait.
func (d dohStep) ask(ctx context.Context, query []byte) []byte {
	if !d.ready() {
		return nil
	}
	answer := d.dohResolver.ask(ctx, query)
	switch {
	case answer != nil:
		d.answered()
	case ctx.Err() == nil:
		d.restLonger()
	}
	return answer
}

// udpStep sends the question to every server at once. A good answer or NXDOMAIN is taken at once (one dead server must
// not cost every name its wait); else the best one after all have answered or the wait is over.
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
	var best []byte
	grade := dnsNone
	for range servers {
		answer := <-answers
		switch g := gradeAnswer(answer); {
		case g == dnsGood || g == dnsNoName:
			return answer
		case g > grade:
			best, grade = answer, g
		}
	}
	return best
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

// noTunnelOutbound stands for the VPN in a run with no server: DNS (UDP and TCP port 53) is answered by the chain.
// Other TCP the bridge would send to a VPN (private addresses beyond the gateway, IPv6: its probe finds out whether
// the machine has IPv6) goes direct when direct is set, else nowhere.
// ponytail: UDP to such addresses has nowhere to go; a flow that also writes direct would carry it.
type noTunnelOutbound struct {
	chain  *dnsChain
	direct outbound
}

func (o noTunnelOutbound) DialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	if target.Port() != 53 {
		if o.direct == nil {
			return nil, ErrNoTunnel
		}
		return o.direct.DialTCP(ctx, target)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	app, ours := net.Pipe()
	go o.serveTCP(ctx, ours)
	return app, nil
}

// serveTCP answers length-prefixed questions (RFC 1035 4.2.2) one by one until the other side closes. ctx is the run's:
// a question in flight when the program goes away still runs to its wait, which the chain's slots bound.
func (o noTunnelOutbound) serveTCP(ctx context.Context, conn net.Conn) {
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
		askCtx, cancel := context.WithTimeout(ctx, 4*dnsDirectWait+2*dohWait)
		answer := o.chain.answer(askCtx, query)
		cancel()
		if answer == nil || len(answer) > 65535 {
			return
		}
		reply := binary.BigEndian.AppendUint16(make([]byte, 0, 2+len(answer)), uint16(len(answer)))
		if _, err := conn.Write(append(reply, answer...)); err != nil {
			return
		}
	}
}

// answer is exchange with the question's id, and SERVFAIL when the chain has nothing: the program stops waiting at
// once. nil only for a query too short to answer.
func (c *dnsChain) answer(ctx context.Context, query []byte) []byte {
	answer := c.exchange(ctx, query)
	if answer == nil {
		return serverFailure(query)
	}
	copy(answer[:2], query[:2])
	return answer
}

// serverFailure turns a query into SERVFAIL, in place; a question it cannot read is left out.
func serverFailure(query []byte) []byte {
	if len(query) < 12 {
		return nil
	}
	_, end, ok := dnsQuestion(query)
	if !ok {
		end = 12
		clear(query[4:6])
	}
	answer := noData(query, end)
	answer[3] = 0x82
	return answer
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
		answer := f.chain.answer(f.ctx, query)
		if answer == nil || f.ctx.Err() != nil {
			return
		}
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
