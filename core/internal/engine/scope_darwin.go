//go:build darwin

package engine

import (
	"context"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"github.com/mistgate/mistgate-client/core/internal/netcfg"
)

// directSocketControl binds direct sockets to the cached physical uplink by
// socket family (tcp4/udp4/tcp6/udp6). Destination addr is unused on Darwin
// because Uplink.Control routes via IP_BOUND_IF/IPV6_BOUND_IF.
func directSocketControl(ctx context.Context, _ netip.Addr) (func(string, string, syscall.RawConn) error, error) {
	uplink, err := netcfg.CachedPhysicalUplink(ctx)
	if err != nil {
		return nil, err
	}
	return uplink.Control, nil
}

var direct6 struct{ at, ok atomic.Int64 }

// directIPv6 reports whether the physical IPv6 uplink has a globally routable
// IPv6 address (excluding ULA, Teredo, and 6to4). Checked at most once every 30 s.
var directIPv6 = func() bool {
	now := time.Now().Unix()
	if now-direct6.at.Load() < 30 {
		return direct6.ok.Load() == 1
	}
	var ok int64
	if uplink, err := netcfg.PhysicalUplink(context.Background()); err == nil {
		if idx := uplink.Index6(); idx > 0 && hasGlobalIPv6(uint32(idx)) {
			ok = 1
		}
	}
	direct6.ok.Store(ok)
	direct6.at.Store(now)
	return ok == 1
}

func newScopedAWGBind(uplink netcfg.Uplink) conn.Bind {
	return netcfg.NewScopedAWGBind(uplink.Index4(), uplink.Index6())
}
