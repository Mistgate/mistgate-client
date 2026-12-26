//go:build windows

package diag

import (
	"unsafe"

	"github.com/mistgate/mistgate-client/core/internal/netcfg"
)

var getConnectivityHintForInterface = iphlpapi.NewProc("GetNetworkConnectivityHintForInterface")

// connectivityHint is NL_NETWORK_CONNECTIVITY_HINT of nldef.h.
type connectivityHint struct {
	level, cost                       uint32 // cost: 0 unknown, 1 unrestricted, 2 fixed, 3 variable
	nearDataLimit, overLimit, roaming uint8
	_                                 uint8
}

// Metered says whether Windows counts the network the machine is on as metered. It asks about the physical interface: the
// answer for the whole machine may be about a tunnel. Windows before 10 2004 has no such call: there, and where Windows
// does not know the cost, a mobile network is taken for a metered one. It asks the network for nothing.
func Metered() bool {
	index, err := netcfg.PhysicalInterfaceIndex4()
	if err != nil || index == 0 {
		return false
	}
	var hint connectivityHint
	if getConnectivityHintForInterface.Find() == nil {
		if status, _, _ := getConnectivityHintForInterface.Call(uintptr(index), uintptr(unsafe.Pointer(&hint))); status != 0 {
			hint = connectivityHint{}
		}
	}
	_, kind := NetworkKey(nil)
	return hint.metered(kind)
}

func (h connectivityHint) metered(kind string) bool {
	if h.overLimit != 0 || h.nearDataLimit != 0 || h.roaming != 0 {
		return true
	}
	if h.cost == 0 {
		return kind == "mobile"
	}
	return h.cost > 1
}
