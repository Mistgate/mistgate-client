//go:build darwin

package engine

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"github.com/mistgate/mistgate-client/core/internal/netcfg"
	"golang.org/x/sys/unix"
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

// scopedAWGBind wraps conn.Bind so every Open binds the underlying UDP
// sockets via PeekLookAtSocketFd and IP_BOUND_IF / IPV6_BOUND_IF, failing
// closed if binding fails, a receive function is unrecognized, or Send
// targets a family without an uplink.
type scopedAWGBind struct {
	conn.Bind
	idx4 int
	idx6 int
}

func newScopedAWGBind(uplink netcfg.Uplink) conn.Bind {
	return &scopedAWGBind{Bind: conn.NewDefaultBind(), idx4: uplink.Index4(), idx6: uplink.Index6()}
}

func (b *scopedAWGBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	if b.idx4 <= 0 && b.idx6 <= 0 {
		return nil, 0, errors.New("no physical uplink for AmneziaWG")
	}
	peek, ok := b.Bind.(conn.PeekLookAtSocketFd)
	if !ok {
		return nil, 0, errors.New("AmneziaWG bind does not support PeekLookAtSocketFd")
	}
	fns, actualPort, err := b.Bind.Open(port)
	if err != nil {
		return nil, 0, err
	}
	has4, has6, known := openedFamilies(fns)
	if !known {
		_ = b.Bind.Close()
		return nil, 0, errors.New("AmneziaWG bind returned unrecognized receive function")
	}
	bound := 0
	if has4 && b.idx4 > 0 {
		fd, err := peek.PeekLookAtSocketFd4()
		if err != nil {
			_ = b.Bind.Close()
			return nil, 0, fmt.Errorf("peek AmneziaWG IPv4 fd: %w", err)
		}
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_BOUND_IF, b.idx4); err != nil {
			_ = b.Bind.Close()
			return nil, 0, fmt.Errorf("bind AmneziaWG IPv4 socket to ifindex %d: %w", b.idx4, err)
		}
		bound++
	}
	if has6 && b.idx6 > 0 {
		fd, err := peek.PeekLookAtSocketFd6()
		if err != nil {
			_ = b.Bind.Close()
			return nil, 0, fmt.Errorf("peek AmneziaWG IPv6 fd: %w", err)
		}
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF, b.idx6); err != nil {
			_ = b.Bind.Close()
			return nil, 0, fmt.Errorf("bind AmneziaWG IPv6 socket to ifindex %d: %w", b.idx6, err)
		}
		bound++
	}
	if bound == 0 {
		_ = b.Bind.Close()
		return nil, 0, errors.New("no physical uplink socket bound for AmneziaWG")
	}
	return fns, actualPort, nil
}

func (b *scopedAWGBind) Send(bufs [][]byte, ep conn.Endpoint) error {
	ip := ep.DstIP().Unmap()
	switch {
	case ip.Is4() && b.idx4 <= 0:
		return errors.New("no physical IPv4 uplink for AmneziaWG send")
	case ip.Is6() && b.idx6 <= 0:
		return errors.New("no physical IPv6 uplink for AmneziaWG send")
	}
	return b.Bind.Send(bufs, ep)
}

func openedFamilies(fns []conn.ReceiveFunc) (has4, has6, known bool) {
	if len(fns) == 0 {
		return false, false, false
	}
	for _, fn := range fns {
		name := runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name()
		switch {
		case strings.Contains(name, "IPv4"):
			has4 = true
		case strings.Contains(name, "IPv6"):
			has6 = true
		default:
			return false, false, false
		}
	}
	return has4, has6, true
}
