//go:build windows

package engine

import (
	"context"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/netcfg"
)

func directSocketControl(_ context.Context, addr netip.Addr) (func(string, string, syscall.RawConn) error, error) {
	index, err := netcfg.CachedPhysicalInterfaceIndexFor(addr)
	return netcfg.SocketControl(index), err
}

var direct6 struct{ at, ok atomic.Int64 }

// directIPv6 says whether this machine reaches IPv6 beside the tunnel: a route outside the tunnel to a global address,
// whose interface has a global address of its own (Teredo and 6to4 add a ::/0 route of their own, and with it a false
// yes). The routing table is asked at most once in 30 s.
var directIPv6 = func() bool { // a variable for the tests
	now := time.Now().Unix()
	if now-direct6.at.Load() < 30 {
		return direct6.ok.Load() == 1
	}
	var ok int64
	if index, err := netcfg.PhysicalInterfaceIndexFor(netip.MustParseAddr("2001:4860:4860::8888")); err == nil && hasGlobalIPv6(index) {
		ok = 1
	}
	direct6.ok.Store(ok)
	direct6.at.Store(now)
	return ok == 1
}
