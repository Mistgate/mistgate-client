//go:build darwin

package engine

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"github.com/mistgate/mistgate-client/core/internal/netcfg"
)

func directSocketControl(ctx context.Context, _ netip.Addr) (func(string, string, syscall.RawConn) error, error) {
	uplink, err := netcfg.PhysicalUplink(ctx)
	if err != nil {
		return nil, err
	}
	return uplink.Control, nil
}

var direct6 struct{ at, ok atomic.Int64 }

// directIPv6 reports whether the physical uplink has a global IPv6 prefix.
// Checked at most once every 30 s.
var directIPv6 = func() bool {
	now := time.Now().Unix()
	if now-direct6.at.Load() < 30 {
		return direct6.ok.Load() == 1
	}
	var ok int64
	if uplink, err := netcfg.PhysicalUplink(context.Background()); err == nil && uplink.HasIPv6() {
		ok = 1
	}
	direct6.ok.Store(ok)
	direct6.at.Store(now)
	return ok == 1
}

// scopedAWGBind wraps a conn.Bind so every Open binds the underlying UDP
// sockets to the physical uplink via IP_BOUND_IF / IPV6_BOUND_IF.
type scopedAWGBind struct {
	conn.Bind
	uplink netcfg.Uplink
}

func newScopedAWGBind(uplink netcfg.Uplink) conn.Bind {
	return &scopedAWGBind{Bind: conn.NewDefaultBind(), uplink: uplink}
}

func (b *scopedAWGBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	fns, actualPort, err := b.Bind.Open(port)
	if err != nil {
		return nil, 0, err
	}
	if ib, ok := b.Bind.(conn.BindSocketToInterface); ok {
		if name, _, ok4 := b.uplink.Primary4(); ok4 {
			if iface, err := net.InterfaceByName(name); err == nil {
				_ = ib.BindSocketToInterface4(uint32(iface.Index), false)
			}
		}
		if b.uplink.HasIPv6() {
			if name, err := b.uplink.Interface(netip.MustParseAddr("2001:4860:4860::8888")); err == nil {
				if iface, err := net.InterfaceByName(name); err == nil {
					_ = ib.BindSocketToInterface6(uint32(iface.Index), false)
				}
			}
		}
	}
	return fns, actualPort, nil
}