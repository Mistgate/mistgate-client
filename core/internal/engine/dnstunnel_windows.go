//go:build windows

package engine

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	mgdns "masterdnsvpn-go"

	"github.com/mistgate/mistgate-client/core/internal/netcfg"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// The DNS tunnel is the last-resort path of a network that passes only an allowlist of sites: TCP streams and DNS
// questions carried in DNS queries to the resolvers the network still answers (the fork's contract is its MISTGATE.md).
// It has no server address of its own, carries no UDP, and its server never says no: a wrong key, a wrong zone and a
// network that drops the queries all look the same, silence.

const (
	// dnstSessionWait is how long a session may take to come up: INIT, then the MTU probes of every resolver.
	dnstSessionWait = 90 * time.Second
	// dnstVerifyWait and dnstProbeWait are the tunnel check's time at the connect and while connected: a connect
	// through the tunnel is several DNS round trips.
	dnstVerifyWait = 20 * time.Second
	dnstProbeWait  = 10 * time.Second
	// dnstAskWait is how long a program's DNS question may take through the tunnel; the program asks again by itself.
	dnstAskWait = 8 * time.Second
)

// The words of these errors are the whole of what a failure says: nothing of the library's own errors, the key, the
// zone or a resolver's address is passed on.
var (
	errDNSTNoUDP     = errors.New("the DNS tunnel carries no UDP")
	errDNSTConfig    = errors.New("DNS tunnel configuration")
	errDNSTResolvers = errors.New("no resolver for the DNS tunnel")
	errDNSTSilent    = errors.New("no DNS tunnel session")
	errDNSTClosed    = errors.New("the DNS tunnel is closed")
)

// dnstNetwork reads what a session depends on: the DNS servers of the physical interface (the panel's "system") and a
// key that differs on another network (the interface and this machine's address on it).
type dnstNetwork func() (system []netip.Addr, key string)

func physicalDNSTNetwork() ([]netip.Addr, string) {
	index, _ := netcfg.PhysicalInterfaceIndex4()
	address, _ := netcfg.PhysicalAddr4()
	return netcfg.PhysicalDNS4(), strconv.FormatUint(uint64(index), 10) + "|" + address.String()
}

// dnstControl binds a socket of the tunnel to the physical interface, so that its queries leave beside the adapter
// whatever the routes say. A connected socket goes to the interface that reaches its resolver. An unconnected one has
// no destination yet and gets the interface the internet is reached through; Go opens such a socket ("udp" on a
// wildcard address) as an IPv6 one that carries IPv4 too, so it is bound for both families: the IPv6 option alone
// would leave its IPv4 queries to the routes, which lead into the adapter. No interface for IPv4: no socket.
// ponytail: a resolver reachable only through a second physical interface is not reached by the unconnected sockets.
func dnstControl(network, address string, raw syscall.RawConn) error {
	if target, err := netip.ParseAddrPort(address); err == nil && !target.Addr().IsUnspecified() {
		index, err := netcfg.CachedPhysicalInterfaceIndexFor(target.Addr().Unmap())
		if err != nil {
			return err
		}
		return netcfg.SocketControl(index)(network, address, raw)
	}
	if strings.HasSuffix(network, "6") {
		// IPv6 on the physical interface is not a given; without it the socket carries IPv4 only.
		if index, err := netcfg.CachedPhysicalInterfaceIndexFor(netip.MustParseAddr("2000::")); err == nil {
			if err := netcfg.SocketControl(index)("udp6", address, raw); err != nil {
				return err
			}
		}
	}
	index, err := netcfg.CachedPhysicalInterfaceIndexFor(netip.MustParseAddr("1.1.1.1"))
	if err != nil {
		return err
	}
	return netcfg.SocketControl(index)("udp4", address, raw)
}

// dnstRanking keeps, for each zone, the resolvers that carried the tunnel best: the next session tries them first.
// ponytail: in memory only, so the first session after the service starts probes in the panel's order; a file in the
// data directory if that start proves slow.
var dnstRanking struct {
	sync.Mutex
	byZone map[string][]netip.AddrPort
}

// dnstConfig is the library's configuration for a path on the network whose DNS servers are system.
func dnstConfig(p profile.Profile, system []netip.Addr, control func(string, string, syscall.RawConn) error) (mgdns.ClientConfig, error) {
	if p.DNST == nil {
		return mgdns.ClientConfig{}, errDNSTConfig
	}
	resolvers := p.PanelDNST.Endpoints(system)
	if len(resolvers) == 0 {
		return mgdns.ClientConfig{}, errDNSTResolvers
	}
	zone := p.DNST.Domain
	return mgdns.ClientConfig{
		Domains:         []string{zone},
		Credential:      p.DNST.Key,
		ServerPublicKey: p.DNST.ServerKey,
		Resolvers:       resolvers,
		Control:         control,
		LoadRanking: func() []netip.AddrPort {
			dnstRanking.Lock()
			defer dnstRanking.Unlock()
			return slices.Clone(dnstRanking.byZone[zone])
		},
		SaveRanking: func(ranked []netip.AddrPort) {
			dnstRanking.Lock()
			defer dnstRanking.Unlock()
			if dnstRanking.byZone == nil {
				dnstRanking.byZone = make(map[string][]netip.AddrPort)
			}
			dnstRanking.byZone[zone] = slices.Clone(ranked)
		},
		IdleTimeout:    -1, // the session stays while the VPN is on: a new one costs the probes again
		SessionTimeout: dnstSessionWait,
		// LogWriter stays nil: the library's lines are discarded.
	}, nil
}

// dnstOutbound is the VPN side of the forwarder over one DNS tunnel path. The library's client belongs to one network
// (its resolvers and the interface its sockets are bound to), so a change of network replaces it (renew).
type dnstOutbound struct {
	ctx     context.Context
	profile profile.Profile
	network dnstNetwork
	control func(string, string, syscall.RawConn) error

	renewing sync.Mutex // one renew at a time

	mu        sync.Mutex
	client    *mgdns.Client
	key       string
	resolvers []netip.AddrPort
	closed    bool
}

// startDNST makes the outbound for the network as it is now. No query is sent before up.
func startDNST(ctx context.Context, p profile.Profile, network dnstNetwork, control func(string, string, syscall.RawConn) error) (*dnstOutbound, error) {
	o := &dnstOutbound{ctx: ctx, profile: p, network: network, control: control}
	if _, err := o.renew(); err != nil {
		return nil, err
	}
	return o, nil
}

// renew puts a client for the network as it is now in place of the one before, whose streams end; nothing happens
// when the network is the one the client was made for. Without a resolver on the new network the old client stays
// (it will not answer, and the session's own check ends the run).
func (o *dnstOutbound) renew() (changed bool, err error) {
	o.renewing.Lock()
	defer o.renewing.Unlock()
	system, key := o.network()
	config, err := dnstConfig(o.profile, system, o.control)
	if err != nil {
		return false, err
	}
	o.mu.Lock()
	same := o.client != nil && key == o.key && slices.Equal(config.Resolvers, o.resolvers)
	closed := o.closed
	o.mu.Unlock()
	if closed {
		return false, errDNSTClosed
	}
	if same {
		return false, nil
	}
	client, err := mgdns.NewClient(config)
	if err != nil {
		return false, errDNSTConfig
	}
	if err := client.Start(o.ctx); err != nil {
		return false, errDNSTConfig
	}
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		go func() { _ = client.Close() }()
		return false, errDNSTClosed
	}
	old := o.client
	o.client, o.key, o.resolvers = client, key, config.Resolvers
	o.mu.Unlock()
	if old != nil {
		go func() { _ = old.Close() }() // beside: Close waits for the session's goroutines
	}
	return true, nil
}

// networkChanged is called when Windows says the routes or interfaces changed.
func (o *dnstOutbound) networkChanged() {
	if changed, _ := o.renew(); changed {
		slog.Info("DNS tunnel: another network, the session starts again")
	}
}

func (o *dnstOutbound) current() *mgdns.Client {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.client
}

// up brings the session up and waits for it, at most wait. The library starts a session with the first thing asked of
// it, so a small question (the root's name servers) is asked; its answer is not waited for. A client that renew puts
// in place meanwhile (another network) is waited for in the old one's stead, in the same time.
func (o *dnstOutbound) up(ctx context.Context, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		client := o.current()
		if client == nil {
			return errDNSTClosed
		}
		asked := make(chan struct{})
		go func() {
			defer close(asked)
			_, _ = client.ResolveDNS(ctx, []byte{0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 2, 0, 1})
		}()
		for replaced := false; !replaced; {
			if client.Ready() {
				return nil
			}
			select {
			case <-asked:
				if client.Ready() {
					return nil
				}
				if err := ctx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
					return err
				}
				if ctx.Err() != nil || o.current() == client {
					return errDNSTSilent
				}
				replaced = true
			case <-tick.C:
				replaced = o.current() != client // its question ends with it
			}
		}
	}
}

func (o *dnstOutbound) DialTCP(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	return o.dial(ctx, target.String())
}

// dial takes a host:port; the server resolves a name.
func (o *dnstOutbound) dial(ctx context.Context, address string) (net.Conn, error) {
	client := o.current()
	if client == nil {
		return nil, errDNSTClosed
	}
	return client.DialContext(ctx, "tcp", address)
}

// ListenUDP refuses: the tunnel carries TCP streams and DNS questions, nothing else. A program whose UDP flow is
// refused (QUIC) goes on over TCP.
func (o *dnstOutbound) ListenUDP(context.Context) (packetFlow, error) { return nil, errDNSTNoUDP }

func (o *dnstOutbound) Close() error {
	o.mu.Lock()
	o.closed = true
	client := o.client
	o.client = nil
	o.mu.Unlock()
	if client != nil {
		go func() { _ = client.Close() }() // beside: a disconnect must not wait for the session's goroutines
	}
	return nil
}

func dnstDialer(o *dnstOutbound) vpnDialer {
	return func(ctx context.Context, host string, port uint16) (net.Conn, error) {
		return o.dial(ctx, net.JoinHostPort(host, strconv.Itoa(int(port))))
	}
}

// dnstAsker answers the programs' DNS questions through the tunnel: the server resolves them. It is the bridge's
// resolver for every question that would go through the VPN, since no UDP flow can carry one there.
type dnstAsker struct{ o *dnstOutbound }

func (dnstAsker) ready() bool { return true }
func (dnstAsker) rest()       {}
func (dnstAsker) close()      {}

func (a dnstAsker) ask(ctx context.Context, query []byte) []byte {
	client := a.o.current()
	if client == nil || len(query) < 12 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, dnstAskWait)
	defer cancel()
	answer, err := client.ResolveDNS(ctx, query)
	if err != nil || len(answer) < 12 || answer[2]&0x80 == 0 {
		return nil
	}
	copy(answer[:2], query[:2])
	return answer
}

// noUDPFlow stands where a VPN flow would be on a path that carries no UDP: what is written to it is dropped, and
// nothing comes back. Only a DNS flow gets one, so that its questions still reach the bridge's resolver.
type noUDPFlow struct{ ctx context.Context }

func (noUDPFlow) WriteTo([]byte, netip.AddrPort) error { return nil }
func (noUDPFlow) Close() error                         { return nil }
func (f noUDPFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	<-f.ctx.Done()
	return nil, netip.AddrPort{}, f.ctx.Err()
}
