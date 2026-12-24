//go:build darwin

package engine

import (
	"net"
	"testing"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"golang.org/x/sys/unix"
)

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
	has4, has6 := openedFamilies(fns)
	if !has4 && !has6 {
		t.Fatal("openedFamilies returned neither v4 nor v6")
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

	// Fail closed when no uplink is available.
	bad := &scopedAWGBind{Bind: conn.NewDefaultBind()}
	if _, _, err := bad.Open(0); err == nil {
		t.Fatal("Open succeeded with zero uplink indices")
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
