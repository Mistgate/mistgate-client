//go:build darwin

package engine

import (
	"net"
	"testing"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"golang.org/x/sys/unix"
)

type unknownRecvBind struct {
	conn.Bind
	closed bool
}

func (u *unknownRecvBind) Open(uint16) ([]conn.ReceiveFunc, uint16, error) {
	return []conn.ReceiveFunc{func([][]byte, []int, []conn.Endpoint) (int, error) { return 0, nil }}, 51820, nil
}

func (u *unknownRecvBind) Close() error {
	u.closed = true
	return nil
}

func (u *unknownRecvBind) PeekLookAtSocketFd4() (int, error) { return -1, nil }
func (u *unknownRecvBind) PeekLookAtSocketFd6() (int, error) { return -1, nil }

func TestScopedAWGBindSetsBoundIfAndFailsClosed(t *testing.T) {
	lo, err := net.InterfaceByName("lo0")
	if err != nil {
		t.Fatalf("InterfaceByName(lo0): %v", err)
	}
	b := &scopedAWGBind{Bind: conn.NewDefaultBind(), idx4: lo.Index, idx6: lo.Index}
	fns, _, err := b.Open(0)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer b.Close()
	has4, has6, known := openedFamilies(fns)
	if !known || (!has4 && !has6) {
		t.Fatalf("openedFamilies = (has4=%v, has6=%v, known=%v)", has4, has6, known)
	}
	peek := b.Bind.(conn.PeekLookAtSocketFd)
	if has4 {
		fd, err := peek.PeekLookAtSocketFd4()
		if err != nil {
			t.Fatalf("PeekLookAtSocketFd4: %v", err)
		}
		got, err := unix.GetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_BOUND_IF)
		if err != nil || got != lo.Index {
			t.Fatalf("IP_BOUND_IF = (%d, %v), want (%d, nil)", got, err, lo.Index)
		}
	}
	if has6 {
		fd, err := peek.PeekLookAtSocketFd6()
		if err != nil {
			t.Fatalf("PeekLookAtSocketFd6: %v", err)
		}
		got, err := unix.GetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF)
		if err != nil || got != lo.Index {
			t.Fatalf("IPV6_BOUND_IF = (%d, %v), want (%d, nil)", got, err, lo.Index)
		}
	}

	// IPv6-only uplink: idx4 == 0, idx6 > 0 must succeed when IPv6 is open, and Send refuses IPv4.
	if has6 {
		v6Only := &scopedAWGBind{Bind: conn.NewDefaultBind(), idx6: lo.Index}
		if _, _, err := v6Only.Open(0); err != nil {
			t.Fatalf("IPv6-only Open(idx4=0, idx6=%d): %v", lo.Index, err)
		}
		v6Peek := v6Only.Bind.(conn.PeekLookAtSocketFd)
		fd6, err := v6Peek.PeekLookAtSocketFd6()
		if err != nil {
			_ = v6Only.Close()
			t.Fatalf("IPv6-only PeekLookAtSocketFd6: %v", err)
		}
		got6, err := unix.GetsockoptInt(fd6, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF)
		if err != nil || got6 != lo.Index {
			_ = v6Only.Close()
			t.Fatalf("IPv6-only IPV6_BOUND_IF = (%d, %v), want (%d, nil)", got6, err, lo.Index)
		}
		ep4, err := v6Only.ParseEndpoint("127.0.0.1:51820")
		if err != nil {
			_ = v6Only.Close()
			t.Fatalf("ParseEndpoint(v4): %v", err)
		}
		if err := v6Only.Send([][]byte{{1}}, ep4); err == nil {
			_ = v6Only.Close()
			t.Fatal("Send(v4) succeeded on IPv6-only uplink")
		}
		_ = v6Only.Close()
	}

	// Fail closed when no uplink is available.
	bad := &scopedAWGBind{Bind: conn.NewDefaultBind()}
	if _, _, err := bad.Open(0); err == nil {
		t.Fatal("Open succeeded with zero uplink indices")
	}

	// Fail closed when a receive function is unrecognized.
	inner := &unknownRecvBind{Bind: conn.NewDefaultBind()}
	unknown := &scopedAWGBind{Bind: inner, idx4: lo.Index, idx6: lo.Index}
	if _, _, err := unknown.Open(0); err == nil || !inner.closed {
		t.Fatalf("Open with unknown ReceiveFunc = (%v, closed=%v), want error and closed=true", err, inner.closed)
	}

	// Fail closed on Send for a family without an uplink.
	v4Only := &scopedAWGBind{Bind: conn.NewDefaultBind(), idx4: lo.Index}
	ep6, err := v4Only.ParseEndpoint("[::1]:51820")
	if err != nil {
		t.Fatalf("ParseEndpoint: %v", err)
	}
	if err := v4Only.Send([][]byte{{1}}, ep6); err == nil {
		t.Fatal("Send(v6) succeeded without IPv6 uplink")
	}
}
