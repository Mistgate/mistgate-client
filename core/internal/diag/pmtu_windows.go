//go:build windows

package diag

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

var procIcmpSendEcho2Ex = iphlpapi.NewProc("IcmpSendEcho2Ex")

const (
	ipFlagDF       = 0x2   // IP_FLAG_DF
	ipPacketTooBig = 11009 // IP_PACKET_TOO_BIG
)

// sourceAddr is the interface's first IPv4 address (the echo must leave from it, so it leaves by that interface).
func sourceAddr(index uint32) netip.Addr {
	addresses, err := winipcfg.GetAdaptersAddresses(windows.AF_INET, winipcfg.GAAFlagDefault)
	if err != nil {
		return netip.Addr{}
	}
	for _, adapter := range addresses {
		if adapter.IfIndex != index {
			continue
		}
		for unicast := adapter.FirstUnicastAddress; unicast != nil; unicast = unicast.Next {
			if address, ok := netip.AddrFromSlice(unicast.Address.IP().To4()); ok && !address.IsLinkLocalUnicast() {
				return address
			}
		}
	}
	return netip.Addr{}
}

// newPMTUProbe makes the probe of searchPayload: one echo of the given payload size with DF set, sent through the
// system's ICMP interface (no raw socket, no privilege) from the address of the physical interface. closeProbe frees
// the handle.
func newPMTUProbe(target netip.Addr, iface uint32) (probe func(int) (bool, bool, error), closeProbe func(), err error) {
	source := sourceAddr(iface)
	if !source.IsValid() {
		return nil, nil, errors.New("no source address")
	}
	handle, _, _ := procIcmpCreateFile.Call()
	if handle == 0 || handle == ^uintptr(0) {
		return nil, nil, errors.New("IcmpCreateFile failed")
	}
	src, dst := source.As4(), target.As4()
	options := ipOptionInformation{TTL: 128, Flags: ipFlagDF}
	var wait echoWait
	probe = func(size int) (bool, bool, error) {
		payload := make([]byte, size)
		reply := make([]byte, unsafe.Sizeof(icmpEchoReply{})+uintptr(size)+128)
		count, _, errno := procIcmpSendEcho2Ex.Call(
			handle, 0, 0, 0,
			uintptr(binary.LittleEndian.Uint32(src[:])), uintptr(binary.LittleEndian.Uint32(dst[:])), // as they lie in memory
			uintptr(unsafe.Pointer(&payload[0])), uintptr(size),
			uintptr(unsafe.Pointer(&options)),
			uintptr(unsafe.Pointer(&reply[0])), uintptr(len(reply)),
			uintptr(wait.now().Milliseconds()),
		)
		if count == 0 { // the local interface's own limit is reported this way, a silent path as a time-out
			tooBig := errno == windows.Errno(ipPacketTooBig)
			if !tooBig {
				wait.silent++
			}
			return false, tooBig, nil
		}
		answer := (*icmpEchoReply)(unsafe.Pointer(&reply[0]))
		switch answer.Status {
		case ipSuccess:
			wait.answered(time.Duration(answer.RoundTripTime) * time.Millisecond)
			return true, false, nil
		case ipPacketTooBig: // a router on the way: fragmentation needed
			return false, true, nil
		}
		wait.silent++
		return false, false, nil
	}
	return probe, func() { procIcmpCloseHandle.Call(handle) }, nil
}
