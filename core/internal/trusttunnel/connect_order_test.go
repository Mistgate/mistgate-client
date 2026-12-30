package trusttunnel

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Whether TCP fails before the QUIC handshake or after it changes nothing: HTTP/3 has the last word where TCP does not
// reach the server.
func TestConnectWithoutTCPDoesNotDependOnTheOrder(t *testing.T) {
	setVar(t, &h3CheckTimeout, 50*time.Millisecond)
	slow := func(w http.ResponseWriter, r *http.Request) { // slower than h3CheckTimeout, but it answers
		select {
		case <-time.After(400 * time.Millisecond):
			statusHandler(200)(w, r)
		case <-r.Context().Done():
		}
	}
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		right  func(*Client, error) bool
	}{
		"accepted":      {statusHandler(200), func(client *Client, err error) bool { return err == nil && client.Protocol() == "h3" }},
		"accepted late": {slow, func(client *Client, err error) bool { return err == nil && client.Protocol() == "h3" }},
		"refused":       {statusHandler(404), func(_ *Client, err error) bool { return IsRefusal(err) }},
		"broken":        {statusHandler(502), func(_ *Client, err error) bool { return errors.Is(err, ErrEndpoint) }},
	} {
		for _, order := range []string{"TCP first", "QUIC first"} {
			t.Run(name+", "+order, func(t *testing.T) {
				var once sync.Once
				next := make(chan struct{}) // closed when the first of the two has had its result
				stub := newPairStub(t, nil, func(w http.ResponseWriter, r *http.Request) {
					if order == "QUIC first" {
						once.Do(func() { close(next) }) // the _check is asked: the handshake is over and HTTP/3 leads
					}
					c.answer(w, r)
				})
				config := stub.config()
				config.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
					if order == "TCP first" {
						defer close(next)
					} else {
						select {
						case <-next:
						case <-ctx.Done():
						}
					}
					return nil, errors.New("refused")
				}
				config.ListenPacket = func(ctx context.Context, target netip.AddrPort) (net.PacketConn, error) {
					if order == "TCP first" {
						<-next
					}
					return listenUDP(ctx, target)
				}
				client, err, _ := connectWithin(t, config)
				if !c.right(client, err) || h3Recent(config.Host) != (client != nil) {
					t.Fatalf("got %v, %v; HTTP/3 remembered: %v", client, err, h3Recent(config.Host))
				}
				if client != nil {
					if err := client.Check(context.Background()); err != nil {
						t.Fatalf("the session is of no use: %v", err)
					}
					_ = client.Close()
				}
				stub.h3.ended(t)
			})
		}
	}
}

// A TCP dial that hangs is not waited for once the late _check of HTTP/3 has passed.
func TestConnectLateCheckDoesNotWaitForAHungTCP(t *testing.T) {
	setVar(t, &h3CheckTimeout, 50*time.Millisecond)
	stub := newPairStub(t, nil, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(400 * time.Millisecond):
			statusHandler(200)(w, r)
		case <-r.Context().Done():
		}
	})
	config := stub.config()
	config.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	client, err, took := connectWithin(t, config) // which gives it 20 s and closes the client
	if err != nil || client.Protocol() != "h3" || took > 10*time.Second {
		t.Fatalf("%v, %v after %v; want h3 without waiting for TCP", client, err, took)
	}
}

// The TCP port closes after HTTP/3 was taken: the next connection is HTTP/3 again, in the same attempt, and not an error
// for h3Retry.
func TestConnectAgainWithoutTCP(t *testing.T) {
	for name, c := range map[string]struct {
		limit time.Duration // h3CheckTimeout
		dial  func(context.Context, string, string) (net.Conn, error)
	}{
		"closed": {10 * time.Second, func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("refused") }},
		"hangs": {300 * time.Millisecond, func(ctx context.Context, _, _ string) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}},
	} {
		t.Run(name, func(t *testing.T) {
			setVar(t, &h3CheckTimeout, c.limit)
			stub := newPairStub(t, statusHandler(200), statusHandler(200))
			config := stub.config()
			slowTCP(&config, 400*time.Millisecond)
			if c.limit < time.Second { // what the first turn is about has a test of its own
				rememberH3(config.Host)
			} else if client, err, _ := connectWithin(t, config); err != nil || client.Protocol() != "h3" {
				t.Fatalf("the first connection: %v, %v; want h3", client, err)
			}
			config.DialContext = c.dial
			for range 2 {
				client, err, took := connectWithin(t, config)
				if err != nil || client.Protocol() != "h3" || took > 5*time.Second {
					t.Fatalf("%v, %v after %v; want h3", client, err, took)
				}
				if err := client.Check(context.Background()); err != nil {
					t.Fatalf("the session is of no use: %v", err)
				}
				_ = client.Close()
			}
			// TCP is back, and HTTP/3 leaves the host to it
			config = stub.config()
			var asked atomic.Bool
			config.ListenPacket = func(ctx context.Context, target netip.AddrPort) (net.PacketConn, error) {
				asked.Store(true)
				return listenUDP(ctx, target)
			}
			setVar(t, &h3CheckTimeout, 10*time.Second)
			if client, err, _ := connectWithin(t, config); err != nil || client.Protocol() != "h2" || asked.Load() {
				t.Fatalf("%v, %v, HTTP/3 dialled: %v; want h2 alone", client, err, asked.Load())
			}
		})
	}
}

// A TCP that is only slow takes the host back from HTTP/3, whose _check is under way by then and would pass.
func TestConnectAgainWithASlowTCP(t *testing.T) {
	setVar(t, &h3CheckTimeout, 2500*time.Millisecond)
	asked := make(chan struct{})
	var once sync.Once
	stub := newPairStub(t, statusHandler(200), func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(asked) })
		select {
		case <-time.After(1500 * time.Millisecond):
			statusHandler(200)(w, r)
		case <-r.Context().Done():
		}
	})
	config := stub.config()
	rememberH3(config.Host)
	config.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		select {
		case <-asked:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	client, err, _ := connectWithin(t, config)
	if err != nil || client.Protocol() != "h2" {
		t.Fatalf("%v, %v; want h2", client, err)
	}
	stub.h3.ended(t)
}

type closeNoted struct {
	net.Conn
	once   sync.Once
	closed chan struct{}
}

func (c *closeNoted) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// HTTP/2 that comes up during the _check of HTTP/3 waits for it within h3CheckTimeout, and is closed when it passes.
func TestConnectHTTP2WaitsForTheCheckAndIsClosed(t *testing.T) {
	setVar(t, &h3CheckTimeout, 10*time.Second)
	asked, dialed := make(chan struct{}), make(chan *closeNoted, 1)
	stub := newPairStub(t, statusHandler(200), func(w http.ResponseWriter, r *http.Request) {
		close(asked)
		select {
		case conn := <-dialed:
			dialed <- conn
			time.Sleep(300 * time.Millisecond) // time for its TLS handshake; cut short, it must be closed all the same
		case <-r.Context().Done():
			return
		}
		statusHandler(200)(w, r)
	})
	config := stub.config()
	config.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		<-asked
		conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		noted := &closeNoted{Conn: conn, closed: make(chan struct{})}
		dialed <- noted
		return noted, nil
	}
	client, err, _ := connectWithin(t, config)
	if err != nil || client.Protocol() != "h3" || stub.requests.Load() != 0 {
		t.Fatalf("%v, %v, HTTP/2 asked %d times; want h3 and none", client, err, stub.requests.Load())
	}
	select {
	case <-(<-dialed).closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the HTTP/2 connection was left open")
	}
}

// The caller's end is told as such in both orders, and leaves nothing open.
func TestConnectEndsWithItsCaller(t *testing.T) {
	setVar(t, &h3CheckTimeout, 50*time.Millisecond)
	for _, order := range []string{"TCP first", "QUIC first", "TCP hangs"} {
		t.Run(order, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			failed := make(chan struct{})
			stub := newPairStub(t, nil, func(w http.ResponseWriter, r *http.Request) { // answers nothing
				if order == "QUIC first" {
					close(failed)
				}
				time.AfterFunc(200*time.Millisecond, cancel) // past h3CheckTimeout
				<-r.Context().Done()
			})
			config := stub.config()
			config.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
				switch order {
				case "TCP first":
					close(failed)
				case "QUIC first":
					<-failed
				default:
					<-ctx.Done()
				}
				return nil, errors.New("refused")
			}
			config.ListenPacket = func(ctx context.Context, target netip.AddrPort) (net.PacketConn, error) {
				if order == "TCP first" {
					<-failed
				}
				return listenUDP(ctx, target)
			}
			start := time.Now()
			client, err := Connect(ctx, config)
			if client != nil || !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
				t.Fatalf("%v, %v after %v; want the caller's end", client, err, time.Since(start))
			}
			stub.h3.ended(t)
		})
	}
}
