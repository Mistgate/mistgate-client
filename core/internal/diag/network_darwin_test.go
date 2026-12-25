//go:build darwin

package diag

import (
	"context"
	"net"
	"testing"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"golang.org/x/sys/unix"
)

func TestListenPacketBoundRequiresExplicitFamily(t *testing.T) {
	if _, err := listenPacketBound(context.Background(), interfaceInfo{}, "udp"); err == nil {
		t.Fatal("listenPacketBound(udp) succeeded; want explicit udp4/udp6 requirement")
	}
	if _, err := listenPacketBound(context.Background(), interfaceInfo{}, "udp4"); err == nil {
		t.Fatal("listenPacketBound(udp4) succeeded with empty Uplink")
	}
	if _, err := listenPacketBound(context.Background(), interfaceInfo{}, "udp6"); err == nil {
		t.Fatal("listenPacketBound(udp6) succeeded with empty Uplink")
	}
}

func TestInterfaceKindDarwin(t *testing.T) {
	if got := interfaceKind("en0"); got != "wifi" {
		t.Fatalf("interfaceKind(en0) = %q, want wifi", got)
	}
	if got := interfaceKind("pdp_ip0"); got != "mobile" {
		t.Fatalf("interfaceKind(pdp_ip0) = %q, want mobile", got)
	}
	if got := interfaceKind("ppp0"); got != "other" {
		t.Fatalf("interfaceKind(ppp0) = %q, want other", got)
	}
}

func TestDiagAWGBindSetsBoundIf(t *testing.T) {
	lo, err := net.InterfaceByName("lo0")
	if err != nil {
		t.Fatalf("InterfaceByName(lo0): %v", err)
	}
	b := &diagAWGBind{Bind: conn.NewDefaultBind(), idx4: lo.Index, idx6: lo.Index}
	_, _, err = b.Open(0)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer b.Close()
	peek := b.Bind.(conn.PeekLookAtSocketFd)
	if fd, err := peek.PeekLookAtSocketFd4(); err == nil {
		got, err := unix.GetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_BOUND_IF)
		if err != nil || got != lo.Index {
			t.Fatalf("IP_BOUND_IF = (%d, %v), want (%d, nil)", got, err, lo.Index)
		}
	}
}

type unknownDiagRecvBind struct {
	conn.Bind
	closed bool
}

func (u *unknownDiagRecvBind) Open(uint16) ([]conn.ReceiveFunc, uint16, error) {
	return []conn.ReceiveFunc{func([][]byte, []int, []conn.Endpoint) (int, error) { return 0, nil }}, 51820, nil
}

func (u *unknownDiagRecvBind) Close() error {
	u.closed = true
	return nil
}

func (u *unknownDiagRecvBind) PeekLookAtSocketFd4() (int, error) { return -1, nil }
func (u *unknownDiagRecvBind) PeekLookAtSocketFd6() (int, error) { return -1, nil }

func TestDiagAWGBindRejectsUnknownReceiveFunc(t *testing.T) {
	inner := &unknownDiagRecvBind{Bind: conn.NewDefaultBind()}
	b := &diagAWGBind{Bind: inner, idx4: 1, idx6: 1}
	if _, _, err := b.Open(0); err == nil || !inner.closed {
		t.Fatalf("Open with unknown ReceiveFunc = (%v, closed=%v), want error and closed=true", err, inner.closed)
	}
}

func TestNetworkKeyDarwin(t *testing.T) {
	key1, kind := NetworkKey([]byte("salt-a"))
	if kind != "" && key1 == "" {
		// On an online machine with an IPv4 gateway, key1 must be non-empty.
		if _, err := physicalNetwork(); err == nil {
			t.Fatalf("NetworkKey returned empty key for online kind=%q", kind)
		}
	}
	key2, _ := NetworkKey([]byte("salt-b"))
	if key1 != "" && key1 == key2 {
		t.Fatalf("NetworkKey did not vary with salt: %q", key1)
	}
}
