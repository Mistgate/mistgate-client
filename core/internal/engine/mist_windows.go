package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mistgate/mist"
	"github.com/mistgate/mist/frame"
	"github.com/mistgate/mist/pipe"
	"github.com/mistgate/mist/session"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// Resolve the entry addresses while the physical resolver is available. The
// HTTP client only dials these addresses, including on subsequent path changes.
// The original names stay in the URLs for certificate verification.
type mistPaths struct {
	all         []string // of the profile, also those whose address was not found
	urls        []string
	byAuthority map[string]netip.AddrPort
	first       netip.AddrPort
}

func resolveMist(ctx context.Context, p *profile.Mist, resolve func(string) (netip.Addr, error)) (mistPaths, error) {
	routes := mistPaths{byAuthority: make(map[string]netip.AddrPort)}
	if p != nil {
		for _, entry := range p.Paths {
			if ctx.Err() != nil {
				return mistPaths{}, ctx.Err()
			}
			routes.all = append(routes.all, entry.URL)
			ip, err := resolve(entry.Host)
			if err != nil || !ip.IsValid() {
				continue
			}
			addr := netip.AddrPortFrom(ip, entry.Port)
			authority := net.JoinHostPort(strings.ToLower(entry.Host), strconv.Itoa(int(entry.Port)))
			routes.byAuthority[authority] = addr
			routes.urls = append(routes.urls, entry.URL)
			if !routes.first.IsValid() {
				routes.first = addr
			}
		}
	}
	if !routes.first.IsValid() {
		return mistPaths{}, errors.New("no Mist endpoints")
	}
	return routes, nil
}

// mistStartWait bounds the first connection. Mist itself keeps retrying for its
// whole recovery budget (12 s), which suits a lost path of a live session, but
// here a dead server must give way to the next one. A variable for the test.
var mistStartWait = 6 * time.Second

type mistOutbound struct {
	client    *session.Client
	cancel    context.CancelFunc
	transport *http.Transport
	log       *mistLog
}

func (routes mistPaths) transport(serverName string, dial func(context.Context, netip.AddrPort) (net.Conn, error)) *http.Transport {
	return &http.Transport{
		ForceAttemptHTTP2:   true,
		TLSClientConfig:     &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS13},
		TLSHandshakeTimeout: 5 * time.Second,
		IdleConnTimeout:     time.Minute,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			dest, ok := routes.byAuthority[strings.ToLower(addr)]
			if !ok {
				return nil, errors.New("unexpected Mist endpoint")
			}
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return dial(ctx, dest)
		},
	}
}

func startMist(ctx context.Context, paths mistPaths, key string, tr *http.Transport) (*mistOutbound, error) {
	// The context lives as long as the session, so a timer ends only the start.
	runCtx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(mistStartWait, cancel)
	// Every connection and UDP flow of the computer is a stream, and a browser alone fills the default of 64. The
	// server's own limit applies as well: one that allows fewer gives fewer.
	log := newMistLog(paths.all)
	client, err := mist.NewClientWithOptions(runCtx, paths.urls, key, &http.Client{Transport: tr}, session.Options{MaxStreams: session.MaxStreamLimit, OnEvent: log.switched})
	if !timer.Stop() && err == nil {
		client.Close()
		err = context.DeadlineExceeded
	}
	if err != nil {
		cancel()
		tr.CloseIdleConnections()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var cert *tls.CertificateVerificationError
		switch {
		case errors.Is(err, pipe.ErrUnauthorized):
			return nil, failure("auth_rejected", "Mist credential rejected")
		case errors.As(err, &cert):
			return nil, failure("cert_rejected", "Mist certificate verification")
		default:
			return nil, failure("no_server_answers", "Mist handshake")
		}
	}
	o := &mistOutbound{client: client, cancel: cancel, transport: tr, log: log}
	go o.logPeaks()
	return o, nil
}

func (o *mistOutbound) path() string          { return o.client.Stats().Path }
func (o *mistOutbound) done() <-chan struct{} { return o.client.Done() }

func (o *mistOutbound) Close() error {
	err := o.client.Close()
	o.cancel()
	o.transport.CloseIdleConnections()
	return err
}

func (o *mistOutbound) DialTCP(ctx context.Context, dest netip.AddrPort) (net.Conn, error) {
	return o.dial(ctx, "tcp", dest.String())
}

func (o *mistOutbound) dialProxy(ctx context.Context, host string, port uint16) (net.Conn, error) {
	return o.dial(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
}

func (o *mistOutbound) ListenUDP(ctx context.Context) (packetFlow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	return &mistFlow{ctx: ctx, cancel: cancel, ready: make(chan struct{}), dial: o.dial}, nil
}

// The bridge creates one flow per destination. Open its connected datagram
// stream lazily when the first packet supplies that address.
type mistFlow struct {
	ctx    context.Context
	cancel context.CancelFunc
	dial   func(ctx context.Context, network, addr string) (net.Conn, error)
	first  sync.Once
	ready  chan struct{}
	conn   net.Conn
	target netip.AddrPort
	err    error
}

func (f *mistFlow) WriteTo(p []byte, target netip.AddrPort) error {
	if err := f.ctx.Err(); err != nil {
		return err
	}
	if len(p) > frame.MaxPacket {
		return session.ErrPacket
	}
	f.first.Do(func() {
		defer close(f.ready)
		f.target = target
		f.conn, f.err = f.dial(f.ctx, "udp", target.String())
		if f.err == nil {
			context.AfterFunc(f.ctx, func() { f.conn.Close() })
		}
	})
	if err := f.ctx.Err(); err != nil {
		return err
	}
	if f.err != nil {
		return f.err
	}
	if target != f.target {
		return errors.New("UDP flow target changed")
	}
	_, err := f.conn.Write(p)
	return err
}

func (f *mistFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	select {
	case <-f.ctx.Done():
		return nil, netip.AddrPort{}, f.ctx.Err()
	case <-f.ready:
	}
	if f.err != nil {
		return nil, netip.AddrPort{}, f.err
	}
	buf := make([]byte, frame.MaxPacket)
	n, err := f.conn.Read(buf)
	return buf[:n], f.target, err
}

func (f *mistFlow) Close() error { f.cancel(); return nil }

func (t *realTunnel) setMist(out *mistOutbound) bool {
	t.mu.Lock()
	if !t.closed {
		t.mist = out
		t.mu.Unlock()
		return true
	}
	t.mu.Unlock()
	out.Close()
	return false
}
