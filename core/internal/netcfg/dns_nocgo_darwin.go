//go:build !cgo

package netcfg

import (
	"context"
	"errors"
	"net/netip"
)

const dnsSupported = false

func setTunnelDNS(context.Context, string, []netip.Addr) (func() error, error) {
	return nil, errors.New("darwin supplemental DNS requires cgo")
}

// PhysicalDNS4 returns nil when cgo is disabled.
func PhysicalDNS4() []netip.Addr {
	return nil
}
