//go:build windows || darwin

package netcfg

import (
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
	defer func(read func() []netip.Addr) { readOwnDNS = read; forgetOwnDNS() }(readOwnDNS)
	for _, test := range []struct {
		servers []netip.Addr
		want    netip.Addr
	}{
		{list("192.168.1.1", "8.8.8.8"), netip.MustParseAddr("192.168.1.1")},
		{list("127.0.0.1", "192.168.1.1"), netip.MustParseAddr("192.168.1.1")}, // a resolver on this PC is passed over
		{list("127.0.0.53", "0.0.0.0"), netip.Addr{}},
		{nil, netip.Addr{}},
	} {
		readOwnDNS = func() []netip.Addr { return test.servers }
		forgetOwnDNS()
		if got := OwnDNS(); got != test.want {
			t.Errorf("OwnDNS of %v = %v, want %v", test.servers, got, test.want)
		}
	}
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
}
