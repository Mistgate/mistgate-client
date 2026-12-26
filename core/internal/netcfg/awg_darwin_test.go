//go:build darwin

package netcfg

import (
	"net"
	"net/netip"
	"testing"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"golang.org/x/sys/unix"
)

type fakeAWGBind struct {
	conn.Bind
	fns    []conn.ReceiveFunc
	opened bool
	closed bool
}

func (f *fakeAWGBind) Open(uint16) ([]conn.ReceiveFunc, uint16, error) {
	f.opened = true
	return f.fns, 51820, nil
}

func (f *fakeAWGBind) Close() error {
	f.closed = true
	return nil
}

func (f *fakeAWGBind) PeekLookAtSocketFd4() (int, error) { return -1, nil }
func (f *fakeAWGBind) PeekLookAtSocketFd6() (int, error) { return -1, nil }

type invalidEndpoint struct{ conn.Endpoint }

func (invalidEndpoint) DstIP() netip.Addr { return netip.Addr{} }

func dummyReceiveIPv4([][]byte, []int, []conn.Endpoint) (int, error)  { return 0, nil }
func dummyReceiveOther([][]byte, []int, []conn.Endpoint) (int, error) { return 0, nil }

func TestScopedAWGBindOpenModesAndFiltering(t *testing.T) {
	lo, err := net.InterfaceByName("lo0")
	if err != nil {
		t.Fatalf("InterfaceByName(lo0): %v", err)
	}

	t.Run("dual-stack", func(t *testing.T) {
		b := NewScopedAWGBind(lo.Index, lo.Index).(*scopedAWGBind)
		fns, _, err := b.Open(0)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer b.Close()
		if len(fns) == 0 {
			t.Fatal("Open returned 0 functions")
		}
		peek := b.Bind.(conn.PeekLookAtSocketFd)
		for _, fn := range fns {
			switch fn.PrettyName() {
			case "v4":
				fd, err := peek.PeekLookAtSocketFd4()
				if err != nil {
					t.Fatalf("PeekLookAtSocketFd4: %v", err)
				}
				got, err := unix.GetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_BOUND_IF)
				if err != nil || got != lo.Index {
					t.Fatalf("IP_BOUND_IF = (%d, %v), want (%d, nil)", got, err, lo.Index)
				}
			case "v6":
				fd, err := peek.PeekLookAtSocketFd6()
				if err != nil {
					t.Fatalf("PeekLookAtSocketFd6: %v", err)
				}
				got, err := unix.GetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF)
				if err != nil || got != lo.Index {
					t.Fatalf("IPV6_BOUND_IF = (%d, %v), want (%d, nil)", got, err, lo.Index)
				}
			default:
				t.Fatalf("unexpected PrettyName %q", fn.PrettyName())
			}
		}
	})

	t.Run("ipv4-only-filters-v6", func(t *testing.T) {
		b := NewScopedAWGBind(lo.Index, 0).(*scopedAWGBind)
		fns, _, err := b.Open(0)
		if err != nil {
			t.Fatalf("Open(v4-only): %v", err)
		}
		defer b.Close()
		if len(fns) != 1 || fns[0].PrettyName() != "v4" {
			t.Fatalf("v4-only Open returned %d fns, want [v4]", len(fns))
		}
		ep6, _ := b.ParseEndpoint("[::1]:51820")
		if err := b.Send([][]byte{{1}}, ep6); err == nil {
			t.Fatal("Send(v6) succeeded on v4-only bind")
		}
		epMapped, _ := b.ParseEndpoint("[::ffff:127.0.0.1]:51820")
		if err := b.Send([][]byte{{1}}, epMapped); err == nil {
			t.Fatal("Send(::ffff:127.0.0.1) succeeded")
		}
		if err := b.Send([][]byte{{1}}, invalidEndpoint{}); err == nil {
			t.Fatal("Send(invalid) succeeded")
		}
	})

	t.Run("ipv6-only-filters-v4", func(t *testing.T) {
		b := NewScopedAWGBind(0, lo.Index).(*scopedAWGBind)
		fns, _, err := b.Open(0)
		if err != nil {
			t.Fatalf("Open(v6-only): %v", err)
		}
		defer b.Close()
		if len(fns) != 1 || fns[0].PrettyName() != "v6" {
			t.Fatalf("v6-only Open returned %d fns, want [v6]", len(fns))
		}
		fd6, err := b.Bind.(conn.PeekLookAtSocketFd).PeekLookAtSocketFd6()
		if err != nil {
			t.Fatalf("PeekLookAtSocketFd6: %v", err)
		}
		got6, err := unix.GetsockoptInt(fd6, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF)
		if err != nil || got6 != lo.Index {
			t.Fatalf("IPV6_BOUND_IF = (%d, %v), want (%d, nil)", got6, err, lo.Index)
		}
		ep4, _ := b.ParseEndpoint("127.0.0.1:51820")
		if err := b.Send([][]byte{{1}}, ep4); err == nil {
			t.Fatal("Send(v4) succeeded on v6-only bind")
		}
	})
}

func TestScopedAWGBindFailClosedBranches(t *testing.T) {
	t.Run("zero-uplinks", func(t *testing.T) {
		inner := &fakeAWGBind{Bind: conn.NewDefaultBind(), fns: []conn.ReceiveFunc{dummyReceiveIPv4}}
		b := &scopedAWGBind{Bind: inner}
		if _, _, err := b.Open(0); err == nil || inner.opened {
			t.Fatalf("Open = (%v, opened=%v), want error and opened=false", err, inner.opened)
		}
	})

	t.Run("empty-fns", func(t *testing.T) {
		inner := &fakeAWGBind{Bind: conn.NewDefaultBind()}
		b := &scopedAWGBind{Bind: inner, idx4: 1}
		if _, _, err := b.Open(0); err == nil || !inner.closed {
			t.Fatalf("Open = (%v, closed=%v), want error and closed=true", err, inner.closed)
		}
	})

	t.Run("unknown-fn", func(t *testing.T) {
		inner := &fakeAWGBind{Bind: conn.NewDefaultBind(), fns: []conn.ReceiveFunc{dummyReceiveOther}}
		b := &scopedAWGBind{Bind: inner, idx4: 1, idx6: 1}
		if _, _, err := b.Open(0); err == nil || !inner.closed {
			t.Fatalf("Open = (%v, closed=%v), want error and closed=true", err, inner.closed)
		}
	})

	t.Run("zero-bound-family-mismatch", func(t *testing.T) {
		inner := &fakeAWGBind{Bind: conn.NewDefaultBind(), fns: []conn.ReceiveFunc{dummyReceiveIPv4}}
		b := &scopedAWGBind{Bind: inner, idx4: 0, idx6: 1}
		if _, _, err := b.Open(0); err == nil || !inner.closed {
			t.Fatalf("Open = (%v, closed=%v), want error and closed=true", err, inner.closed)
		}
	})
}
