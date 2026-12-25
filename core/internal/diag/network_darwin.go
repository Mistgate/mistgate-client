//go:build darwin

package diag

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"github.com/amnezia-vpn/amneziawg-go/v3/device"
	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
	"github.com/amnezia-vpn/amneziawg-go/v3/tun/netstack"
	"github.com/apernet/hysteria/core/v2/client"
	coreerrs "github.com/apernet/hysteria/core/v2/errors"
	"github.com/apernet/hysteria/extras/v2/obfs"
	"github.com/mistgate/mist/pipe"
	"github.com/mistgate/mistgate-client/core/internal/netcfg"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	ttclient "github.com/mistgate/mistgate-client/core/internal/trusttunnel"
	"github.com/mistgate/mistgate-client/core/internal/xray"
	"golang.org/x/sys/unix"
)

type interfaceInfo struct {
	Uplink netcfg.Uplink
	Index  uint32
	Kind   string
	DNS    []netip.Addr
}

func physicalNetwork() (interfaceInfo, error) {
	uplink, err := netcfg.PhysicalUplink(context.Background())
	if err != nil {
		return interfaceInfo{}, errors.New("offline")
	}
	var index uint32
	kind := "other"
	if name, _, ok := uplink.Primary4(); ok {
		kind = interfaceKind(name)
		if iface, err := net.InterfaceByName(name); err == nil {
			index = uint32(iface.Index)
		}
	}
	return interfaceInfo{
		Uplink: uplink,
		Index:  index,
		Kind:   kind,
		DNS:    netcfg.PhysicalDNS4(),
	}, nil
}

func interfaceKind(name string) string {
	switch {
	case strings.HasPrefix(name, "pdp_ip"), strings.HasPrefix(name, "iphone"):
		return "mobile"
	case strings.HasPrefix(name, "en"):
		return "wifi"
	default:
		return "other"
	}
}

// NetworkKey names the network the machine is on without saying which: the hash
// of the salt, the kind of the physical interface with the default IPv4 route,
// and its IPv4 gateway.
func NetworkKey(salt []byte) (key, kind string) {
	uplink, err := netcfg.PhysicalUplink(context.Background())
	if err != nil {
		return "", ""
	}
	name, gateway, ok := uplink.Primary4()
	if !ok {
		return "", ""
	}
	kind = interfaceKind(name)
	addr, err := netip.ParseAddr(gateway)
	if err != nil || !addr.Is4() {
		return "", kind
	}
	return networkKey(salt, kind, addr), kind
}

func interfaceFor(_ netip.Addr, fallback interfaceInfo) interfaceInfo { return fallback }

// listenPacketBound requires an explicit family-specific network ("udp4" or
// "udp6"); Darwin's Uplink.Control rejects unscoped "udp" sockets.
func listenPacketBound(ctx context.Context, physical interfaceInfo, network string) (net.PacketConn, error) {
	if network != "udp4" && network != "udp6" {
		return nil, errors.New("bound packet socket requires udp4 or udp6")
	}
	var config net.ListenConfig
	config.Control = physical.Uplink.Control
	return config.ListenPacket(ctx, network, ":0")
}

func boundDialer(physical interfaceInfo) *net.Dialer {
	return &net.Dialer{Control: physical.Uplink.Control}
}

func dialBound(ctx context.Context, network, address string, physical interfaceInfo) (net.Conn, error) {
	return boundDialer(physical).DialContext(ctx, network, address)
}

func resolveHost(ctx context.Context, host string, physical interfaceInfo, _ Config) (netip.Addr, error) {
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return ip.Unmap(), nil
	}
	if len(physical.DNS) == 0 {
		return netip.Addr{}, errors.New("no physical DNS resolver")
	}
	query, id, err := makeDNSQuery(host)
	if err != nil {
		return netip.Addr{}, err
	}
	for _, server := range physical.DNS {
		response, err := dnsExchange(ctx, server, query, physical)
		if err != nil {
			continue
		}
		answer, err := parseDNSAnswer(response, id)
		if err == nil && answer.Answered && len(answer.Addresses) > 0 {
			return answer.Addresses[0], nil
		}
	}
	return netip.Addr{}, errors.New("host lookup failed")
}

func dnsExchange(ctx context.Context, server netip.Addr, query []byte, physical interfaceInfo) ([]byte, error) {
	if !server.Is4() {
		return nil, errors.New("physical resolver is not IPv4")
	}
	conn, err := listenPacketBound(ctx, physical, "udp4")
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Now()) })
	defer stop()
	if _, err := conn.WriteTo(query, &net.UDPAddr{IP: net.IP(server.AsSlice()), Port: 53}); err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetReadDeadline(deadline)
	}
	response := make([]byte, 4096)
	count, _, err := conn.ReadFrom(response)
	if err != nil {
		return nil, err
	}
	return response[:count], nil
}

func dohRequest(ctx context.Context, endpoint string, physical interfaceInfo) ([]byte, error) {
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ip, err := resolveHost(ctx, host, physical, Config{})
		if err != nil {
			return nil, err
		}
		return dialBound(ctx, network, net.JoinHostPort(ip.String(), port), physical)
	}}
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("accept", "application/dns-message")
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/dns-message" {
		return nil, errors.New("DoH request failed")
	}
	message, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err != nil || len(message) == 0 || len(message) >= 4096 {
		return nil, errors.New("invalid DoH response")
	}
	return message, nil
}

func attemptProfile(ctx context.Context, p profile.Profile, endpoint netip.AddrPort, physical interfaceInfo, config Config) (time.Duration, error) {
	switch p.Protocol {
	case "hysteria2":
		return attemptHy2(ctx, p.Hy2, endpoint, physical)
	case "vless":
		return attemptVLESS(ctx, p.VLESS, endpoint, physical)
	case "trusttunnel":
		return attemptTT(ctx, p.TT, endpoint, physical)
	case "mist":
		return attemptMist(ctx, p.Mist, endpoint, physical)
	case "awg":
		if rtt, live := LiveGuard(p); live {
			return rtt, nil
		}
		return attemptAWG(ctx, p.AWG, endpoint, physical, config.AWGTimeout)
	default:
		return 0, errors.New("unsupported protocol")
	}
}

type hy2BoundFactory struct {
	ctx      context.Context
	physical interfaceInfo
	network  string
	kind     string
	password []byte
	mu       sync.Mutex
	conn     net.PacketConn
	stop     func() bool
	err      error
	sent     time.Time
	answered time.Time
}

func (f *hy2BoundFactory) New(net.Addr) (net.PacketConn, error) {
	conn, err := listenPacketBound(f.ctx, f.physical, f.network)
	if err != nil {
		f.mu.Lock()
		f.err = err
		f.mu.Unlock()
		return nil, err
	}
	f.mu.Lock()
	f.conn = conn
	f.stop = context.AfterFunc(f.ctx, func() { _ = conn.Close() })
	f.mu.Unlock()
	conn = &timedConn{PacketConn: conn, factory: f}
	if f.kind == "none" {
		return conn, nil
	}
	var wrapped net.PacketConn
	if f.kind == "gecko" {
		wrapped, err = obfs.WrapPacketConnGecko(conn, obfs.GeckoOptions{Password: f.password})
	} else {
		wrapped, err = obfs.WrapPacketConnSalamander(conn, f.password)
	}
	if err != nil {
		f.mu.Lock()
		f.err = err
		f.mu.Unlock()
		f.close()
		return nil, err
	}
	return wrapped, nil
}

type timedConn struct {
	net.PacketConn
	factory *hy2BoundFactory
}

func (c *timedConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	c.factory.mu.Lock()
	if c.factory.sent.IsZero() {
		c.factory.sent = time.Now()
	}
	c.factory.mu.Unlock()
	return c.PacketConn.WriteTo(b, addr)
}

func (c *timedConn) ReadFrom(b []byte) (int, net.Addr, error) {
	n, addr, err := c.PacketConn.ReadFrom(b)
	if err == nil {
		c.factory.mu.Lock()
		if c.factory.answered.IsZero() {
			c.factory.answered = time.Now()
		}
		c.factory.mu.Unlock()
	}
	return n, addr, err
}

func (f *hy2BoundFactory) roundTrip() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sent.IsZero() || f.answered.IsZero() || f.answered.Before(f.sent) {
		return 0
	}
	return f.answered.Sub(f.sent)
}

func (f *hy2BoundFactory) failure() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *hy2BoundFactory) close() {
	f.mu.Lock()
	conn, stop := f.conn, f.stop
	f.conn, f.stop = nil, nil
	f.mu.Unlock()
	if stop != nil {
		stop()
	}
	if conn != nil {
		_ = conn.Close()
	}
}

func attemptHy2(ctx context.Context, p *profile.Hy2, endpoint netip.AddrPort, physical interfaceInfo) (time.Duration, error) {
	if p == nil || ctx.Err() != nil {
		return 0, errNoAnswer
	}
	started := time.Now()
	factory := &hy2BoundFactory{ctx: ctx, physical: physical, network: networkFor(endpoint.Addr(), "udp"), kind: p.Obfs, password: []byte(p.ObfsPassword)}
	tlsConfig := client.TLSConfig{ServerName: p.ServerName, InsecureSkipVerify: p.Insecure}
	if p.HasPin {
		pin := p.PinSHA256
		tlsConfig.InsecureSkipVerify = true
		tlsConfig.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("server certificate missing")
			}
			sum := sha256.Sum256(rawCerts[0])
			if subtle.ConstantTimeCompare(sum[:], pin[:]) != 1 {
				return errors.New("server certificate pin mismatch")
			}
			return nil
		}
	}
	config := &client.Config{
		ConnFactory: factory,
		ServerAddr:  &net.UDPAddr{IP: net.IP(endpoint.Addr().AsSlice()), Port: int(endpoint.Port()), Zone: endpoint.Addr().Zone()},
		Auth:        p.Auth, TLSConfig: tlsConfig,
	}
	done := make(chan struct{ err error }, 1)
	go func() {
		hclient, _, err := client.NewClient(config)
		if hclient != nil {
			_ = hclient.Close()
		}
		factory.close()
		done <- struct{ err error }{err}
	}()
	select {
	case outcome := <-done:
		if outcome.err == nil {
			if rtt := factory.roundTrip(); rtt > 0 {
				return rtt, nil
			}
			return time.Since(started), nil
		}
		if err := factory.failure(); err != nil {
			return 0, err
		}
		var authErr coreerrs.AuthError
		if errors.As(outcome.err, &authErr) {
			return 0, errAuthRejected
		}
		var configErr coreerrs.ConfigError
		if errors.As(outcome.err, &configErr) {
			return 0, outcome.err
		}
		return 0, errNoAnswer
	case <-ctx.Done():
		factory.close()
		return 0, errNoAnswer
	}
}

func attemptVLESS(ctx context.Context, p *profile.VLESS, endpoint netip.AddrPort, physical interfaceInfo) (time.Duration, error) {
	if p == nil || ctx.Err() != nil {
		return 0, errNoAnswer
	}
	started := time.Now()
	conn, err := dialBound(ctx, networkFor(endpoint.Addr(), "tcp"), endpoint.String(), physical)
	if err != nil {
		return 0, errNoAnswer
	}
	rtt := time.Since(started)
	_ = conn.Close()
	ifaceName, err := physical.Uplink.Interface(endpoint.Addr())
	if err != nil {
		return 0, errNoAnswer
	}
	x, err := xray.Start(p, endpoint.Addr(), ifaceName)
	if err != nil {
		return 0, errBadConfig
	}
	defer x.Close()
	switch err := x.CheckAny(ctx); {
	case err == nil:
		return max(rtt, time.Microsecond), nil
	case errors.Is(err, xray.ErrRejected):
		return 0, errAuthRejected
	}
	return 0, errNoAnswer
}

func attemptTT(ctx context.Context, p *profile.TrustTunnel, endpoint netip.AddrPort, physical interfaceInfo) (time.Duration, error) {
	if p == nil || !endpoint.IsValid() || ctx.Err() != nil {
		return 0, errNoAnswer
	}
	started := time.Now()
	client, err := ttclient.Dial(ctx, ttclient.Config{
		Host: p.Host, Addresses: []string{endpoint.String()}, SNI: p.SNI, Username: p.Username, Password: p.Password,
		HasIPv6: p.HasIPv6, Insecure: p.Insecure, PinSHA256: p.PinSHA256, HasPin: p.HasPin, Certs: p.Certs, Name: p.Name,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialBound(ctx, network, address, physical)
		},
	})
	if err != nil {
		switch {
		case errors.Is(err, ttclient.ErrAuth):
			return 0, errAuthRejected
		case errors.Is(err, ttclient.ErrCertificate), errors.Is(err, ttclient.ErrConfig):
			return 0, errBadConfig
		default:
			return 0, errNoAnswer
		}
	}
	defer client.Close()
	if err := client.Check(ctx); err != nil {
		switch {
		case ttclient.IsRefusal(err):
			return 0, errAuthRejected
		case errors.Is(err, ttclient.ErrCertificate), errors.Is(err, ttclient.ErrConfig):
			return 0, errBadConfig
		default:
			return 0, errNoAnswer
		}
	}
	return max(time.Since(started), time.Microsecond), nil
}

func attemptMist(ctx context.Context, p *profile.Mist, endpoint netip.AddrPort, physical interfaceInfo) (time.Duration, error) {
	if p == nil || len(p.Paths) == 0 || !endpoint.IsValid() {
		return 0, errBadConfig
	}
	tr := &http.Transport{
		ForceAttemptHTTP2:   true,
		TLSClientConfig:     &tls.Config{ServerName: p.ServerName, MinVersion: tls.VersionTLS13},
		TLSHandshakeTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialBound(ctx, network, endpoint.String(), physical)
		},
	}
	defer tr.CloseIdleConnections()
	started := time.Now()
	stream, err := pipe.Dial(ctx, &http.Client{Transport: tr}, p.Paths[0].URL, p.Credential)
	if err != nil {
		var cert *tls.CertificateVerificationError
		switch {
		case errors.Is(err, pipe.ErrUnauthorized):
			return 0, errAuthRejected
		case errors.As(err, &cert), errors.Is(err, pipe.ErrProtocol):
			return 0, errBadConfig
		default:
			return 0, errNoAnswer
		}
	}
	defer stream.Close()
	return max(time.Since(started), time.Microsecond), nil
}

func attemptAWG(ctx context.Context, p *profile.AWG, endpoint netip.AddrPort, physical interfaceInfo, timeout time.Duration) (time.Duration, error) {
	if p == nil || ctx.Err() != nil {
		return 0, errNoAnswer
	}
	addresses := make([]netip.Addr, 0, len(p.Addresses))
	for _, address := range p.Addresses {
		if address.IsValid() {
			addresses = append(addresses, address.Addr())
		}
	}
	if len(addresses) == 0 {
		return 0, errors.New("AmneziaWG profile has no tunnel address")
	}
	tunDevice, _, err := netstack.CreateNetTUN(addresses, nil, p.MTU)
	if err != nil {
		return 0, err
	}
	gated := newGatedTun(tunDevice)
	bind, err := newDiagAWGBind(physical.Uplink, endpoint.Addr())
	if err != nil {
		_ = gated.Close()
		return 0, err
	}
	awgDevice := device.NewDevice(gated, bind, device.NewLogger(device.LogLevelSilent, ""))
	if err := awgDevice.IpcSet(p.UAPI(endpoint)); err != nil {
		gated.release()
		awgDevice.Close()
		return 0, errBadConfig
	}
	gated.release()
	if err := awgDevice.Up(); err != nil {
		awgDevice.Close()
		return 0, err
	}
	defer awgDevice.Close()
	keyBytes, err := hex.DecodeString(p.ServerKey)
	if err != nil || len(keyBytes) != 32 {
		return 0, errors.New("AmneziaWG peer key is invalid")
	}
	var serverKey [32]byte
	copy(serverKey[:], keyBytes)
	started := time.Now()
	if peer := awgDevice.LookupPeer(device.NoisePublicKey(serverKey)); peer != nil {
		_ = peer.SendHandshakeInitiation(false)
	}
	if err := waitHandshake(ctx, awgDevice, p.ServerKey, timeout); err != nil {
		return 0, errNoAnswer
	}
	return time.Since(started), nil
}

func waitHandshake(ctx context.Context, awgDevice *device.Device, serverKey string, timeout time.Duration) error {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		text, err := awgDevice.IpcGet()
		if err == nil && handshakeSeen(text, serverKey) {
			return nil
		}
		select {
		case <-ticker.C:
		case <-timer.C:
			return context.DeadlineExceeded
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func handshakeSeen(text, serverKey string) bool {
	scanner := bufio.NewScanner(strings.NewReader(text))
	var active bool
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), "=")
		if !ok {
			continue
		}
		if key == "public_key" {
			active = strings.EqualFold(value, serverKey)
		} else if active && key == "last_handshake_time_sec" {
			seconds, err := strconv.ParseInt(value, 10, 64)
			return err == nil && seconds > 0
		}
	}
	return false
}

type gatedTun struct {
	tun.Device
	once  sync.Once
	close sync.Once
	ready chan struct{}
	done  chan struct{}
}

func newGatedTun(device tun.Device) *gatedTun {
	return &gatedTun{Device: device, ready: make(chan struct{}), done: make(chan struct{})}
}

func (g *gatedTun) release() { close(g.ready) }

func (g *gatedTun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	first := false
	g.once.Do(func() { first = true })
	if first {
		select {
		case <-g.ready:
			return 0, nil
		case <-g.done:
			return 0, os.ErrClosed
		}
	}
	return g.Device.Read(bufs, sizes, offset)
}

func (g *gatedTun) Close() error {
	g.close.Do(func() { close(g.done) })
	return g.Device.Close()
}

func tlsProbe(ctx context.Context, host string, physical interfaceInfo, config Config) bool {
	name, port, err := parseEndpoint(host, 443)
	if err != nil || name == "" {
		return false
	}
	ip, err := resolveHost(ctx, name, physical, config)
	if err != nil {
		return false
	}
	conn, err := dialBound(ctx, networkFor(ip, "tcp"), net.JoinHostPort(ip.String(), strconv.Itoa(int(port))), physical)
	if err != nil {
		return false
	}
	defer conn.Close()
	tlsConn := tls.Client(conn, &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12})
	return tlsConn.HandshakeContext(ctx) == nil
}

type diagAWGBind struct {
	conn.Bind
	idx4 int
	idx6 int
}

func newDiagAWGBind(uplink netcfg.Uplink, target netip.Addr) (conn.Bind, error) {
	idx4, idx6 := uplink.Index4(), uplink.Index6()
	if target.Unmap().Is6() {
		if idx6 <= 0 {
			return nil, errors.New("no physical IPv6 uplink for AmneziaWG")
		}
		return &diagAWGBind{Bind: conn.NewDefaultBind(), idx6: idx6}, nil
	}
	if idx4 <= 0 {
		return nil, errors.New("no physical IPv4 uplink for AmneziaWG")
	}
	return &diagAWGBind{Bind: conn.NewDefaultBind(), idx4: idx4}, nil
}

func (b *diagAWGBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	peek, ok := b.Bind.(conn.PeekLookAtSocketFd)
	if !ok {
		return nil, 0, errors.New("AmneziaWG bind does not support PeekLookAtSocketFd")
	}
	fns, actualPort, err := b.Bind.Open(port)
	if err != nil {
		return nil, 0, err
	}
	if len(fns) == 0 {
		_ = b.Bind.Close()
		return nil, 0, errors.New("AmneziaWG bind returned no receive functions")
	}
	var has4, has6 bool
	for _, fn := range fns {
		name := runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name()
		switch {
		case strings.Contains(name, "IPv4"):
			has4 = true
		case strings.Contains(name, "IPv6"):
			has6 = true
		default:
			_ = b.Bind.Close()
			return nil, 0, errors.New("AmneziaWG bind returned unrecognized receive function")
		}
	}
	bound := 0
	if has4 && b.idx4 > 0 {
		fd, err := peek.PeekLookAtSocketFd4()
		if err != nil {
			_ = b.Bind.Close()
			return nil, 0, err
		}
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_BOUND_IF, b.idx4); err != nil {
			_ = b.Bind.Close()
			return nil, 0, err
		}
		bound++
	}
	if has6 && b.idx6 > 0 {
		fd, err := peek.PeekLookAtSocketFd6()
		if err != nil {
			_ = b.Bind.Close()
			return nil, 0, err
		}
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF, b.idx6); err != nil {
			_ = b.Bind.Close()
			return nil, 0, err
		}
		bound++
	}
	if bound == 0 {
		_ = b.Bind.Close()
		return nil, 0, errors.New("no physical uplink socket bound for AmneziaWG")
	}
	return fns, actualPort, nil
}

func (b *diagAWGBind) Send(bufs [][]byte, ep conn.Endpoint) error {
	ip := ep.DstIP().Unmap()
	if (ip.Is4() && b.idx4 <= 0) || (ip.Is6() && b.idx6 <= 0) {
		return errors.New("AmneziaWG send target family has no physical uplink")
	}
	return b.Bind.Send(bufs, ep)
}
