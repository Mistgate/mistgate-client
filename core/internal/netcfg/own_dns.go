//go:build windows || darwin

package netcfg

import (
	"net/netip"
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

// readOwnDNS is a variable for the tests.
var readOwnDNS = PhysicalDNS4

// OwnDNS is the DNS resolver of the network the machine is in: the first of PhysicalDNS4 that can be reached from a socket
// bound to the network's adapter, so not one on this PC (127.0.0.1: AdGuard Home, dnscrypt-proxy). The zero value says
// there is none. Every direct DNS question asks; the system is asked at most once in 2 s, and after a change of the
// network (InvalidateRoutes) at once.
func OwnDNS() netip.Addr {
	ownDNS.Lock()
	defer ownDNS.Unlock()
	if ownDNS.at.IsZero() || time.Since(ownDNS.at) >= ownDNSFor {
		ownDNS.address = netip.Addr{}
		for _, address := range readOwnDNS() {
			if !address.IsLoopback() && !address.IsUnspecified() {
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
