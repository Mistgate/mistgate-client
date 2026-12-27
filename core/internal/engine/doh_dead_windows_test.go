//go:build windows

package engine

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// fadingRelay stands between the resolver and its server. fade: the connections open now carry nothing more and are not
// closed, as after a change of network or a restart of the exit; new ones work.
type fadingRelay struct {
	listener net.Listener
	server   string
	epoch    atomic.Int32
}

func newFadingRelay(t *testing.T, server string) *fadingRelay {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &fadingRelay{listener: listener, server: server}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			remote, err := net.Dial("tcp", server)
			if err != nil {
				_ = client.Close()
				continue
			}
			epoch := r.epoch.Load()
			carry := func(to, from net.Conn) {
				buf := make([]byte, 16<<10)
				for {
					n, err := from.Read(buf)
					if err != nil {
						_ = client.Close()
						_ = remote.Close()
						return
					}
					if r.epoch.Load() == epoch {
						_, _ = to.Write(buf[:n])
					}
				}
			}
			go carry(remote, client)
			go carry(client, remote)
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	return r
}

func (r *fadingRelay) fade() { r.epoch.Add(1) }

func TestDoHLeavesADeadConnection(t *testing.T) {
	wait := dohWait
	dohWait = time.Second
	defer func() { dohWait = wait }()
	for _, h2 := range []bool{true, false} {
		name := map[bool]string{true: "HTTP/2", false: "HTTP/1.1"}[h2]
		t.Run(name, func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if (r.ProtoMajor == 2) != h2 {
					t.Errorf("asked over %s", r.Proto)
				}
				query, _ := io.ReadAll(r.Body)
				answerWith(t)(w, query)
			}))
			server.EnableHTTP2 = h2
			server.StartTLS()
			t.Cleanup(server.Close)
			parsed, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			relay := newFadingRelay(t, parsed.Host)
			out := &serverOutbound{addr: relay.listener.Addr().String(), dialed: make(chan netip.AddrPort, 8)}
			doh := newDoH(context.Background(), "https://example.com/dns-query", []netip.Addr{netip.MustParseAddr("198.51.100.9")}, out, netip.Addr{})
			pool := x509.NewCertPool()
			pool.AddCert(server.Certificate())
			doh.client.Load().Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool}
			t.Cleanup(doh.close)
			ask := func() bool {
				return doh.ask(context.Background(), dnsQuery(t, 1, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)) != nil
			}
			if !ask() {
				t.Fatal("no answer over a live connection")
			}
			relay.fade()
			if ask() {
				t.Fatal("an answer over a dead connection")
			}
			failed := 1
			for failed < 20 && !ask() {
				failed++
			}
			if failed != 1 {
				t.Fatalf("%d questions in a row were sent into the dead connection", failed)
			}
		})
	}
}

// slowOutbound opens a connection after delay.
type slowOutbound struct {
	*serverOutbound
	delay time.Duration // not dohWait itself: an opening may outlive the test, which puts that back
}

func (o slowOutbound) DialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	select {
	case <-time.After(o.delay):
		return o.serverOutbound.DialTCP(ctx, target)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// On a slow path the first question gives up before the connection is open. The connection opens all the same, and the
// next question has its answer.
func TestDoHWorksOnASlowPath(t *testing.T) {
	wait := dohWait
	dohWait = time.Second
	defer func() { dohWait = wait }()
	rig := newDoHRig(t, answerWith(t))
	rig.doh.client.Load().Transport.(*http.Transport).DialContext = rig.doh.dial(slowOutbound{rig.out, dohWait * 5 / 4})
	query := dnsQuery(t, 1, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	if rig.doh.ask(context.Background(), query) != nil {
		t.Fatal("an answer before the connection could open")
	}
	if rig.doh.ask(context.Background(), query) == nil {
		t.Fatal("the opening of the connection was given up with the question")
	}
}

// The answer of a question that was in flight on the old connection still comes, and an asker that went away says nothing
// about the connection.
func TestDoHKeepsAConnectionThatWorks(t *testing.T) {
	hold := make(chan struct{})
	started := make(chan struct{}, 1)
	rig := newDoHRig(t, func(w http.ResponseWriter, query []byte) {
		if query[1] == 9 {
			started <- struct{}{}
			<-hold
		}
		answerWith(t)(w, query)
	})
	release := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(release) // before the server closes, which waits for its handlers
	question := func(id uint16) []byte { return dnsQuery(t, id, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET) }
	if rig.doh.ask(context.Background(), question(1)) == nil { // from here on the connection is a used one
		t.Fatal("no answer")
	}
	client := rig.doh.client.Load()
	ctx, cancel := context.WithCancel(context.Background())
	gone := make(chan []byte, 1)
	go func() { gone <- rig.doh.ask(ctx, question(9)) }()
	<-started
	cancel()
	if <-gone != nil || rig.doh.client.Load() != client {
		t.Fatal("the resolver left its connection because the asker went away")
	}
	answer := make(chan []byte, 1)
	go func() { answer <- rig.doh.ask(context.Background(), question(9)) }()
	<-started
	rig.doh.leave(client)
	release()
	if <-answer == nil {
		t.Fatal("the question in flight lost its answer")
	}
}

func TestANewNetworkStartsTheChainAnew(t *testing.T) {
	d := &dohResolver{}
	d.client.Store(&http.Client{Transport: &http.Transport{}})
	addrs := []netip.Addr{netip.MustParseAddr("198.51.100.9")}
	d.addrs.Store(&addrs)
	d.restLonger()
	d.down.Store(time.Now().Add(-time.Second).UnixNano())
	d.restLonger()
	old := d.client.Load()
	chain := &dnsChain{steps: []dnsStep{dohStep{d}}, sticky: 1}
	chain.stick(0, 0)
	chain.newNetwork()
	if !d.ready() || d.misses.Load() != 0 || d.client.Load() == old || time.Now().Before(chain.until) {
		t.Fatal("the last network's failures or connections go on")
	}
	// a question asked on the last network fails after the change
	d.client.Load().Transport.(*http.Transport).DialContext = func(context.Context, string, string) (net.Conn, error) {
		chain.newNetwork()
		return nil, net.ErrClosed
	}
	d.url = "https://198.51.100.9/"
	if (dohStep{d}).ask(context.Background(), dnsQuery(t, 1, "a.example", dnsmessage.TypeA, dnsmessage.ClassINET)) != nil || !d.ready() {
		t.Fatal("a failure of the last network rests the resolver on this one")
	}
}

// funcStep is a step of the chain that is a function.
type funcStep func([]byte) []byte

func (f funcStep) ask(_ context.Context, query []byte) []byte { return f(query) }

// An answer that was on its way when the network changed does not choose the resolver for this one.
func TestAnAnswerOfTheLastNetworkDoesNotStick(t *testing.T) {
	var chain *dnsChain
	change := true
	chain = &dnsChain{sticky: 1, steps: []dnsStep{funcStep(func(query []byte) []byte {
		if change {
			chain.newNetwork()
		}
		return replyFor(t, query, 1, [4]byte{93, 184, 215, 14})
	})}}
	for _, change = range []bool{true, false} {
		if chain.exchange(context.Background(), dnsQuery(t, 1, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)) == nil {
			t.Fatal("no answer")
		}
		if sticks := time.Now().Before(chain.until); sticks == change {
			t.Fatalf("the network changed: %t, the resolver sticks: %t", change, sticks)
		}
	}
}

// A question asked again after the network changed is sent on this one, and does not wait for the one from before.
func TestTheSameQuestionOnANewNetworkIsSentAgain(t *testing.T) {
	var asked atomic.Int32
	started, hold := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(hold) })
	defer release()
	chain := &dnsChain{sticky: 1, slots: make(chan struct{}, 1), steps: []dnsStep{funcStep(func(query []byte) []byte {
		if asked.Add(1) == 1 {
			close(started)
			<-hold
			return nil
		}
		return replyFor(t, query, 1, [4]byte{93, 184, 215, 14})
	})}}
	query := dnsQuery(t, 1, "site.example", dnsmessage.TypeA, dnsmessage.ClassINET)
	first := make(chan []byte, 1)
	go func() { first <- chain.exchange(context.Background(), query) }()
	<-started
	chain.newNetwork()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if chain.exchange(ctx, query) == nil {
		t.Fatal("the question waited for the last network")
	}
	// the end of the old call leaves the new network's calls alone
	key := dnsCallKey(query)
	call := &dnsCall{done: make(chan struct{})}
	chain.mu.Lock()
	chain.calls = map[string]*dnsCall{key: call}
	chain.mu.Unlock()
	release()
	<-first
	chain.mu.Lock()
	defer chain.mu.Unlock()
	if chain.calls[key] != call {
		t.Fatal("the old call took away the new one")
	}
}
