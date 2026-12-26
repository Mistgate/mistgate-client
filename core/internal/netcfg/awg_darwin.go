//go:build darwin

package netcfg

import (
	"errors"
	"fmt"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"golang.org/x/sys/unix"
)

// scopedAWGBind wraps conn.Bind so every Open binds only the UDP socket
// families that have a physical uplink (via PeekLookAtSocketFd and
// IP_BOUND_IF/IPV6_BOUND_IF), filters out unbound ReceiveFuncs, and fails
// closed on unrecognized ReceiveFuncs, zero bound sockets, or invalid/unscoped
// Send targets.
type scopedAWGBind struct {
	conn.Bind
	idx4 int
	idx6 int
}

// NewScopedAWGBind returns a conn.Bind scoped to idx4 (IPv4) and idx6 (IPv6).
// Either index may be 0 on single-stack networks; Open fails if neither is > 0.
func NewScopedAWGBind(idx4, idx6 int) conn.Bind {
	return &scopedAWGBind{Bind: conn.NewDefaultBind(), idx4: idx4, idx6: idx6}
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
	if len(fns) == 0 {
		_ = b.Bind.Close()
		return nil, 0, errors.New("AmneziaWG bind returned no receive functions")
	}
	boundFns := make([]conn.ReceiveFunc, 0, len(fns))
	var bound4, bound6 bool
	for _, fn := range fns {
		switch fn.PrettyName() {
		case "v4":
			if b.idx4 <= 0 {
				continue
			}
			if !bound4 {
				fd, err := peek.PeekLookAtSocketFd4()
				if err != nil {
					_ = b.Bind.Close()
					return nil, 0, fmt.Errorf("peek AmneziaWG IPv4 fd: %w", err)
				}
				if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_BOUND_IF, b.idx4); err != nil {
					_ = b.Bind.Close()
					return nil, 0, fmt.Errorf("bind AmneziaWG IPv4 socket to ifindex %d: %w", b.idx4, err)
				}
				bound4 = true
			}
			boundFns = append(boundFns, fn)
		case "v6":
			if b.idx6 <= 0 {
				continue
			}
			if !bound6 {
				fd, err := peek.PeekLookAtSocketFd6()
				if err != nil {
					_ = b.Bind.Close()
					return nil, 0, fmt.Errorf("peek AmneziaWG IPv6 fd: %w", err)
				}
				if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF, b.idx6); err != nil {
					_ = b.Bind.Close()
					return nil, 0, fmt.Errorf("bind AmneziaWG IPv6 socket to ifindex %d: %w", b.idx6, err)
				}
				bound6 = true
			}
			boundFns = append(boundFns, fn)
		default:
			_ = b.Bind.Close()
			return nil, 0, errors.New("AmneziaWG bind returned unrecognized receive function")
		}
	}
	if len(boundFns) == 0 {
		_ = b.Bind.Close()
		return nil, 0, errors.New("no physical uplink socket bound for AmneziaWG")
	}
	return boundFns, actualPort, nil
}

func (b *scopedAWGBind) Send(bufs [][]byte, ep conn.Endpoint) error {
	// Match StdNetBind.Send, which routes by DstIP().Is6() without Unmap().
	raw := ep.DstIP()
	if !raw.IsValid() || raw.Is4In6() {
		return errors.New("AmneziaWG send target address is invalid or IPv4-mapped")
	}
	switch {
	case raw.Is4() && b.idx4 <= 0:
		return errors.New("no physical IPv4 uplink for AmneziaWG send")
	case raw.Is6() && b.idx6 <= 0:
		return errors.New("no physical IPv6 uplink for AmneziaWG send")
	}
	return b.Bind.Send(bufs, ep)
}
