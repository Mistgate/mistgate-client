package engine

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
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
// closes only both ways, after minutes otherwise.
func TestAHalfClosedFlowEndsWhenItIsQuiet(t *testing.T) {
	half, both := halfClosedQuiet, wholeCloseQuiet
	t.Cleanup(func() { halfClosedQuiet, wholeCloseQuiet = half, both })
	for name, whole := range map[string]bool{"one way": false, "the outbound closes only both ways": true} {
		t.Run(name, func(t *testing.T) {
			const quiet = 600 * time.Millisecond
			halfClosedQuiet, wholeCloseQuiet = quiet, time.Hour
			if whole {
				halfClosedQuiet, wholeCloseQuiet = time.Hour, quiet
			}
			gone := make(chan error, 1)
			_, app := halfRig(t, whole, func(conn *net.TCPConn) {
				for range 10 {
					_, _ = conn.Write([]byte("."))
					time.Sleep(100 * time.Millisecond)
				}
				// silent from here on, and it does not close
				for {
					_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
					if _, err := conn.Write(nil); err != nil {
						gone <- err
						return
					}
					if _, err := conn.Read(make([]byte, 1)); err != nil && (whole || err != io.EOF) {
						gone <- err
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
			})
			_ = app.CloseWrite()
			start := time.Now()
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

// An app that keeps its connection after the server has closed does not hold a stream of an outbound that closes only
// both ways: the server counts those.
func TestAnAppThatDoesNotCloseHoldsNoStream(t *testing.T) {
	old := wholeCloseQuiet
	wholeCloseQuiet = 300 * time.Millisecond
	t.Cleanup(func() { wholeCloseQuiet = old })
	gone := make(chan error, 1)
	_, app := halfRig(t, true, func(conn *net.TCPConn) {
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
}
