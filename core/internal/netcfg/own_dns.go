//go:build windows || darwin

package netcfg

import (
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const ownDNSFor = 2 * time.Second

// ownDNS holds what OwnDNS last found. The lock is held while the system is asked: an answer read before a change of the
// network cannot be stored after it.
var ownDNS struct {
	sync.Mutex
	at      time.Time
	address netip.Addr
}

// readOwnDNS and localAddrs are variables for the tests.
var (
	readOwnDNS = PhysicalDNS4
	localAddrs = net.InterfaceAddrs
)

// OwnDNS is the DNS resolver of the network the machine is in: the first of PhysicalDNS4 that is not on this PC. One
// that is (AdGuard Home, dnscrypt-proxy), at 127.0.0.1 or at an address of an adapter, may ask its own questions
// through the tunnel, and they would come back to it. The zero value says there is none. Every direct DNS question
// asks; the system is asked at most once in 2 s, and after a change of the network (InvalidateRoutes) at once.
func OwnDNS() netip.Addr {
	ownDNS.Lock()
	defer ownDNS.Unlock()
	if ownDNS.at.IsZero() || time.Since(ownDNS.at) >= ownDNSFor {
		ownDNS.address = netip.Addr{}
		local, err := localAddrs()
		// when the system does not say which addresses are the PC's, any may be
		here := func(address netip.Addr) bool {
			return err != nil || slices.ContainsFunc(local, func(a net.Addr) bool {
				prefix, err := netip.ParsePrefix(a.String())
				return err == nil && prefix.Addr().Unmap() == address
			})
		}
		for _, address := range readOwnDNS() {
			if !address.IsLoopback() && !address.IsUnspecified() && !here(address) {
				ownDNS.address = address
				break
			}
		}
		ownDNS.at = time.Now()
	}
	return ownDNS.address
}

func forgetOwnDNS() {
	ownDNS.Lock()
	ownDNS.at = time.Time{}
	ownDNS.Unlock()
}
