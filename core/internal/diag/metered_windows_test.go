//go:build windows

package diag

import (
	"testing"
	"unsafe"

	"github.com/mistgate/mistgate-client/core/internal/netcfg"
)

func TestMeteredHint(t *testing.T) {
	for _, c := range []struct {
		hint connectivityHint
		kind string
		want bool
	}{
		{connectivityHint{cost: 1}, "wifi", false},
		{connectivityHint{cost: 2}, "wifi", true},
		{connectivityHint{cost: 3}, "ethernet", true},
		{connectivityHint{cost: 1}, "mobile", false}, // the person has said that it is not
		{connectivityHint{}, "mobile", true},
		{connectivityHint{}, "wifi", false},
		{connectivityHint{cost: 1, roaming: 1}, "mobile", true},
		{connectivityHint{cost: 1, overLimit: 1}, "wifi", true},
		{connectivityHint{cost: 1, nearDataLimit: 1}, "wifi", true},
	} {
		if got := c.hint.metered(c.kind); got != c.want {
			t.Errorf("%+v on %s: metered = %v", c.hint, c.kind, got)
		}
	}
}

// The call of Windows: it takes the structure as it is laid out here, and knows the cost of this machine's network.
func TestMeteredOfThisMachine(t *testing.T) {
	var hint connectivityHint
	at := [...]uintptr{unsafe.Offsetof(hint.level), unsafe.Offsetof(hint.cost), unsafe.Offsetof(hint.nearDataLimit), unsafe.Offsetof(hint.overLimit), unsafe.Offsetof(hint.roaming), unsafe.Sizeof(hint)}
	if at != [...]uintptr{0, 4, 8, 9, 10, 12} { // nldef.h
		t.Fatalf("the structure is laid out as %v", at)
	}
	index, err := netcfg.PhysicalInterfaceIndex4()
	if err != nil || index == 0 || getConnectivityHintForInterface.Find() != nil {
		t.Skip("no network, or a Windows without the call")
	}
	if status, _, _ := getConnectivityHintForInterface.Call(uintptr(index), uintptr(unsafe.Pointer(&hint))); status != 0 {
		t.Fatalf("status %d", status)
	}
	if hint.level > 5 || hint.cost > 3 || hint.nearDataLimit > 1 || hint.overLimit > 1 || hint.roaming > 1 {
		t.Fatalf("hint = %+v", hint)
	}
	t.Logf("hint = %+v, metered = %v", hint, Metered())
}
