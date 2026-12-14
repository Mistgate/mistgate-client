//go:build !mistv1

package engine

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// Managed subscriptions skip Mist in this build. Reject a stale selection
// before resolving an endpoint or changing the machine's network settings.
var errMistDisabled = errors.New("Mist is unavailable in this build")

type mistPaths struct {
	first       netip.AddrPort
	byAuthority map[string]netip.AddrPort
}
type mistOutbound struct{}

func resolveMist(context.Context, *profile.Mist, func(string) (netip.Addr, error)) (mistPaths, error) {
	return mistPaths{}, errMistDisabled
}
func (mistPaths) transport(string, func(context.Context, netip.AddrPort) (net.Conn, error)) *http.Transport {
	return nil
}
func startMist(context.Context, mistPaths, string, *http.Transport) (*mistOutbound, error) {
	return nil, errMistDisabled
}
func (*realTunnel) setMist(*mistOutbound) bool { return false }
func (*mistOutbound) Close() error             { return nil }
func (*mistOutbound) path() string             { return "" }
func (*mistOutbound) done() <-chan struct{}    { return nil }
func (*mistOutbound) DialTCP(context.Context, netip.AddrPort) (net.Conn, error) {
	return nil, errMistDisabled
}
func (*mistOutbound) ListenUDP(context.Context) (packetFlow, error) { return nil, errMistDisabled }
func (*mistOutbound) dialProxy(context.Context, string, uint16) (net.Conn, error) {
	return nil, errMistDisabled
}
