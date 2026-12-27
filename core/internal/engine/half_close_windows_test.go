package engine

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/geo"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// halfOutbound dials its server whatever the target. whole: its connections cannot be closed one way, like those of
// Hysteria2 and VLESS.
type halfOutbound struct {
	failingOutbound
	addr  string
	whole bool
}

func (o halfOutbound) DialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	if !target.Addr().Is4() { // the bridge's own question whether the VPN has IPv6
		return nil, ErrNoTunnel
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", o.addr)
	if err != nil || !o.whole {
		return conn, err
	}
	return struct{ net.Conn }{conn}, nil
}

// halfRig is an app's connection through the bridge to a server, which serve plays.
func halfRig(t *testing.T, whole bool, serve func(*net.TCPConn)) (*gvisorBridge, *gonet.TCPConn) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		if conn, err := ln.Accept(); err == nil {
			defer conn.Close()
			serve(conn.(*net.TCPConn))
		}
	}()
	device := newAppTun(t)
	// counted, as the VPN's outbound is in a run
	vpn := countedOutbound{halfOutbound{addr: ln.Addr().String(), whole: whole}, new(atomic.Uint64), nil}
	bridge, err := newGvisorBridge(context.Background(), device, 1500, vpn, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bridge.Close)
	app, err := gonet.DialTCP(device.stack, tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte{192, 0, 2, 9}), Port: 4443}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	_ = app.SetDeadline(time.Now().Add(10 * time.Second))
	return bridge, app
}

// An app that has sent all it has to say and closed its side still gets the whole answer.
func TestAnAnswerComesAfterTheAppHasClosedItsSide(t *testing.T) {
	question, answer := lossStream(1, 100<<10), lossStream(2, 1<<20)
	for name, whole := range map[string]bool{"one way": false, "the outbound closes only both ways": true} {
		t.Run(name, func(t *testing.T) {
			heard := make(chan bool, 1)
			_, app := halfRig(t, whole, func(conn *net.TCPConn) {
				got := make([]byte, len(question))
				_, err := io.ReadFull(conn, got)
				if err == nil && !whole { // it answers once the question has ended, as a server of a pipe does
					_, err = conn.Read(make([]byte, 1))
				}
				heard <- bytes.Equal(got, question) && (whole || err == io.EOF)
				for part := range bytesIn(answer, 4) {
					time.Sleep(100 * time.Millisecond)
					_, _ = conn.Write(part)
				}
			})
			if _, err := app.Write(question); err != nil {
				t.Fatal(err)
			}
			if err := app.CloseWrite(); err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(app)
			if err != nil || !bytes.Equal(got, answer) {
				t.Errorf("%d of %d bytes of the answer, %v", len(got), len(answer), err)
			}
			if !<-heard {
				t.Error("the server did not get the question and its end")
			}
		})
	}
}

// bytesIn gives all in n parts.
func bytesIn(all []byte, n int) func(func([]byte) bool) {
	return func(yield func([]byte) bool) {
		for i := range n {
			if !yield(all[len(all)*i/n : len(all)*(i+1)/n]) {
				return
			}
		}
	}
}

// A server that has closed its side still gets what the app sends.
func TestAServerThatHasClosedItsSideStillReads(t *testing.T) {
	upload := lossStream(3, 1<<20)
	got := make(chan []byte, 1)
	_, app := halfRig(t, false, func(conn *net.TCPConn) {
		_, _ = conn.Write([]byte("go on"))
		_ = conn.CloseWrite()
		all, _ := io.ReadAll(conn)
		got <- all
	})
	if said, err := io.ReadAll(app); err != nil || string(said) != "go on" {
		t.Fatalf("%q, %v", said, err)
	}
	for part := range bytesIn(upload, 4) {
		time.Sleep(50 * time.Millisecond)
		if _, err := app.Write(part); err != nil {
			t.Fatalf("the server reads no more: %v", err)
		}
	}
	_ = app.Close()
	if all := <-got; !bytes.Equal(all, upload) {
		t.Fatalf("%d of %d bytes sent after the server had closed its side", len(all), len(upload))
	}
}

// A flow whose one side has ended lives while bytes still go through and ends once it is quiet: soon when the outbound
// closes only both ways, after a longer while otherwise.
func TestAHalfClosedFlowEndsWhenItIsQuiet(t *testing.T) {
	half, both := quietAfterApp, quietAfterEnd
	t.Cleanup(func() { quietAfterApp, quietAfterEnd = half, both })
	for name, whole := range map[string]bool{"one way": false, "the outbound closes only both ways": true} {
		t.Run(name, func(t *testing.T) {
			const quiet = 600 * time.Millisecond
			quietAfterApp, quietAfterEnd = quiet, time.Hour
			if whole {
				quietAfterApp, quietAfterEnd = time.Hour, quiet
			}
			start, over := time.Now(), make(chan struct{})
			defer close(over)
			_, app := halfRig(t, whole, func(conn *net.TCPConn) {
				for range 10 {
					_, _ = conn.Write([]byte("."))
					time.Sleep(100 * time.Millisecond)
				}
				<-over // silent, and it does not close
			})
			_ = app.CloseWrite()
			got, err := io.ReadAll(app)
			if err != nil || len(got) != 10 {
				t.Fatalf("%d of 10 bytes, %v", len(got), err)
			}
			if took := time.Since(start); took < 900*time.Millisecond+quiet || took > 5*time.Second {
				t.Fatalf("it ended after %s", took)
			}
		})
	}
}

// The end of a run does not wait for a flow whose app has closed its side.
func TestABridgeClosesWithAHalfClosedFlow(t *testing.T) {
	asked, over := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(over) })
	bridge, app := halfRig(t, false, func(conn *net.TCPConn) {
		_, _ = io.ReadAll(conn)
		close(asked)
		<-over
	})
	_ = app.CloseWrite()
	<-asked
	closed := make(chan struct{})
	go func() { bridge.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the bridge waits for the flow")
	}
}

// Silence, or a close, after the app has ended its side is not the site's failure.
func TestASiteIsNotBlamedAfterTheAppHasLeft(t *testing.T) {
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := noAnswerAfter
	noAnswerAfter = 50 * time.Millisecond
	t.Cleanup(func() { noAnswerAfter = old })
	tr := store.Failures()
	tr.OK(geo.ViaVPN, "other.org", time.Now())
	for i, silence := range []time.Duration{0, 0, 0, 200 * time.Millisecond, 200 * time.Millisecond, 200 * time.Millisecond} {
		remote, site := tcpPair(t)
		local, app := tcpPair(t)
		done := make(chan struct{})
		watch := &flowWatch{track: tr, route: geo.ViaVPN, name: "www.example.com"}
		go func() { proxyTCP(context.Background(), local, remote, watch); close(done) }()
		_ = app.CloseWrite()
		if _, err := io.ReadAll(site); err != nil { // the end was passed on
			t.Fatal(err)
		}
		time.Sleep(silence)
		_ = site.Close()
		<-done
		if got := failedOnVPN(store); got != 0 {
			t.Fatalf("flow %d: %d failures", i, got)
		}
	}
}

func tcpPair(t *testing.T) (*net.TCPConn, *net.TCPConn) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a, err := net.Dial("tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	return a.(*net.TCPConn), b.(*net.TCPConn)
}

// An app that keeps its connection after the server has closed does not hold a stream of the tunnel, which has few.
func TestAnAppThatDoesNotCloseHoldsNoStream(t *testing.T) {
	old := quietAfterEnd
	quietAfterEnd = 300 * time.Millisecond
	t.Cleanup(func() { quietAfterEnd = old })
	for name, whole := range map[string]bool{"one way": false, "the outbound closes only both ways": true} {
		t.Run(name, func(t *testing.T) {
			gone := make(chan error, 1)
			_, app := halfRig(t, whole, func(conn *net.TCPConn) {
				_ = conn.CloseWrite()
				_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				_, err := conn.Read(make([]byte, 1))
				gone <- err
			})
			if _, err := io.ReadAll(app); err != nil {
				t.Fatal(err)
			}
			if err := <-gone; err != io.EOF {
				t.Fatalf("the connection to the server stays: %v", err)
			}
		})
	}
}

// refusingConn is a connection whose half-close fails, with the answer already there.
type refusingConn struct{ net.Conn }

func (refusingConn) CloseWrite() error { return net.ErrClosed }

// A half-close that fails does not cost the app the answer.
func TestAFailedHalfCloseKeepsTheAnswer(t *testing.T) {
	remote, site := tcpPair(t)
	local, app := tcpPair(t)
	done := make(chan struct{})
	go func() { proxyTCP(context.Background(), local, refusingConn{remote}, nil); close(done) }()
	_ = app.CloseWrite()
	time.Sleep(50 * time.Millisecond)
	_, _ = site.Write([]byte("answer"))
	_ = site.Close()
	if got, err := io.ReadAll(app); err != nil || string(got) != "answer" {
		t.Errorf("%q, %v", got, err)
	}
	<-done
}

// stuckConn is an outbound's connection whose server is gone: a read and a write wait until it is closed.
type stuckConn struct {
	net.Conn
	writing, closed chan struct{}
	once            sync.Once
}

func (c *stuckConn) wait() (int, error)        { <-c.closed; return 0, net.ErrClosed }
func (c *stuckConn) Read([]byte) (int, error)  { return c.wait() }
func (c *stuckConn) Write([]byte) (int, error) { close(c.writing); return c.wait() }
func (c *stuckConn) Close() error              { c.once.Do(func() { close(c.closed) }); return nil }

// The end of a run frees a flow with both directions stuck in the outbound: the app's side cannot tell it of the end.
func TestTheEndOfARunFreesAStuckFlow(t *testing.T) {
	local, app := tcpPair(t)
	remote := &stuckConn{writing: make(chan struct{}), closed: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		proxyTCP(ctx, local, remote, nil)
		close(done)
	}()
	_, _ = app.Write([]byte("x"))
	<-remote.writing
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the flow stays")
	}
}

// slowConn takes a second for each write.
type slowConn struct {
	*net.TCPConn
	writing chan struct{} // room for one
}

func (c slowConn) Write(p []byte) (int, error) {
	select {
	case c.writing <- struct{}{}:
	default:
	}
	time.Sleep(time.Second)
	return c.TCPConn.Write(p)
}

// An app that reads slowly gets the whole answer, though one write to it takes longer than the quiet time.
func TestASlowReaderGetsTheWholeAnswer(t *testing.T) {
	old := quietAfterApp
	quietAfterApp = 300 * time.Millisecond
	t.Cleanup(func() { quietAfterApp = old })
	remote, site := tcpPair(t)
	local, app := tcpPair(t)
	answer := lossStream(4, 48<<10)
	if _, err := site.Write(answer); err != nil {
		t.Fatal(err)
	}
	_ = site.Close()
	done, writing := make(chan struct{}), make(chan struct{}, 1)
	go func() { proxyTCP(context.Background(), slowConn{local, writing}, remote, nil); close(done) }()
	<-writing
	_ = app.CloseWrite()
	if got, err := io.ReadAll(app); err != nil || !bytes.Equal(got, answer) {
		t.Errorf("%d of %d bytes, %v", len(got), len(answer), err)
	}
	<-done
}

// An app that has closed its side and reads nothing does not hold the flow for ever. That the flow was idle before does
// not shorten its time.
func TestAnAppThatReadsNothingLosesTheFlow(t *testing.T) {
	oldQuiet, oldSlow := quietAfterApp, slowWrite
	quietAfterApp, slowWrite = 200*time.Millisecond, time.Second
	t.Cleanup(func() { quietAfterApp, slowWrite = oldQuiet, oldSlow })
	remote, site := tcpPair(t)
	local, app := tcpPair(t)
	stuck := &halfStuckConn{TCPConn: local, writing: make(chan struct{}), closed: make(chan struct{})}
	done := make(chan struct{})
	go func() { proxyTCP(context.Background(), stuck, remote, nil); close(done) }()
	time.Sleep(1500 * time.Millisecond) // idle for longer than slowWrite
	start := time.Now()
	if _, err := site.Write([]byte("answer")); err != nil {
		t.Fatal(err)
	}
	<-stuck.writing
	_ = app.CloseWrite()
	select {
	case <-done:
		if took := time.Since(start); took < time.Second {
			t.Errorf("over after %v", took)
		}
	case <-time.After(5 * time.Second):
		t.Error("the flow is still there")
		_ = stuck.Close()
		<-done
	}
}

// halfStuckConn is read as usual, but a write waits until the close.
type halfStuckConn struct {
	*net.TCPConn
	writing, closed chan struct{}
	once            sync.Once
}

func (c *halfStuckConn) Write([]byte) (int, error) {
	close(c.writing)
	<-c.closed
	return 0, net.ErrClosed
}

func (c *halfStuckConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.TCPConn.Close()
}
