//go:build windows || darwin

package netcfg

import (
	"errors"
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"
)

func TestOwnDNS(t *testing.T) {
	list := func(texts ...string) (out []netip.Addr) {
		for _, text := range texts {
			out = append(out, netip.MustParseAddr(text))
		}
		return out
	}
	defer func(read func() []netip.Addr, local func() ([]net.Addr, error)) {
		readOwnDNS, localAddrs = read, local
		forgetOwnDNS()
	}(readOwnDNS, localAddrs)
	localAddrs = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.IPv4(192, 168, 1, 5), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.IPv4(10, 8, 0, 2), Mask: net.CIDRMask(32, 32)},
		}, nil
	}
	for _, test := range []struct {
		servers []netip.Addr
		want    netip.Addr
	}{
		{list("192.168.1.1", "8.8.8.8"), netip.MustParseAddr("192.168.1.1")},
		{list("127.0.0.1", "192.168.1.1"), netip.MustParseAddr("192.168.1.1")},   // a resolver on this PC is passed over
		{list("192.168.1.5", "192.168.1.1"), netip.MustParseAddr("192.168.1.1")}, // and so is one at an address of the PC
		{list("127.0.0.53", "0.0.0.0", "10.8.0.2"), netip.Addr{}},
		{nil, netip.Addr{}},
	} {
		readOwnDNS = func() []netip.Addr { return test.servers }
		forgetOwnDNS()
		if got := OwnDNS(); got != test.want {
			t.Errorf("OwnDNS of %v = %v, want %v", test.servers, got, test.want)
		}
	}
	known := localAddrs
	localAddrs = func() ([]net.Addr, error) { return nil, errors.New("not now") }
	readOwnDNS = func() []netip.Addr { return list("192.168.1.1") }
	forgetOwnDNS()
	if got := OwnDNS(); got.IsValid() {
		t.Errorf("OwnDNS = %v, and nobody knows whether it is this PC", got)
	}
	localAddrs = known
	synctest.Test(t, func(t *testing.T) {
		reads, now := 0, "192.168.1.1"
		readOwnDNS = func() []netip.Addr { reads++; return list(now) }
		forgetOwnDNS()
		OwnDNS()
		now = "10.20.0.1"
		time.Sleep(ownDNSFor - time.Millisecond)
		if got := OwnDNS(); got != netip.MustParseAddr("192.168.1.1") || reads != 1 {
			t.Fatalf("%v after %d reads: the system is asked for every question", got, reads)
		}
		time.Sleep(time.Millisecond) // the network changed, and nobody said so
		if got := OwnDNS(); got != netip.MustParseAddr("10.20.0.1") {
			t.Fatalf("still %v", got)
		}
		now = "10.30.0.1"
		forgetOwnDNS()
		if got := OwnDNS(); got != netip.MustParseAddr("10.30.0.1") {
			t.Fatalf("the network changed, and the resolver is still %v", got)
		}
	})
	// the network changes while the system is asked: what it says then is of the network that was left
	forgotten, now := make(chan struct{}), "192.168.1.1"
	readOwnDNS = func() []netip.Addr {
		was := list(now)
		if now == "192.168.1.1" {
			now = "10.40.0.1"
			go func() { forgetOwnDNS(); close(forgotten) }()
			time.Sleep(50 * time.Millisecond)
		}
		return was
	}
	forgetOwnDNS()
	OwnDNS()
	<-forgotten
	if got := OwnDNS(); got != netip.MustParseAddr("10.40.0.1") {
		t.Fatalf("an answer of the old network was kept: %v", got)
	}
}
