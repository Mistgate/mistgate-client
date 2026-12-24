//go:build windows

package engine

import (
	"context"
	"net"
	"net/netip"
	"strconv"

	"github.com/mistgate/mistgate-client/core/internal/profile"
	ttclient "github.com/mistgate/mistgate-client/core/internal/trusttunnel"
)

func resolveTTAddresses(ctx context.Context, r *Real, run *realRun, p *profile.TrustTunnel, hold bool) ([]netip.AddrPort, error) {
	if p == nil || len(p.Addresses) == 0 {
		return nil, ttclient.ErrConfig
	}
	endpoints := make([]netip.AddrPort, 0, len(p.Addresses))
	for _, address := range p.Addresses {
		host, portText, err := net.SplitHostPort(address)
		if err != nil {
			continue
		}
		port, err := strconv.ParseUint(portText, 10, 16)
		if err != nil || port == 0 {
			continue
		}
		ip, err := r.resolveServer(ctx, run, host, hold)
		if err == nil {
			endpoints = append(endpoints, netip.AddrPortFrom(ip, uint16(port)))
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if len(endpoints) == 0 {
		return nil, ttclient.ErrEndpoint
	}
	return endpoints, nil
}
