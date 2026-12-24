//go:build windows || darwin

package engine

import (
	"context"
	"errors"
	"net/netip"
)

var errDNSTNoUDP = errors.New("the DNS tunnel carries no UDP")

// noUDPFlow stands where a VPN flow would be on a path that carries no UDP: what is written to it is dropped, and
// nothing comes back. Only a DNS flow gets one, so that its questions still reach the bridge's resolver.
type noUDPFlow struct{ ctx context.Context }

func (noUDPFlow) WriteTo([]byte, netip.AddrPort) error { return nil }
func (noUDPFlow) Close() error                         { return nil }
func (f noUDPFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	<-f.ctx.Done()
	return nil, netip.AddrPort{}, f.ctx.Err()
}
