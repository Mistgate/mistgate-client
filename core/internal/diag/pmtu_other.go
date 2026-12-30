//go:build !windows

package diag

import (
	"errors"
	"net/netip"
)

func newPMTUProbe(netip.Addr, uint32) (func(int) (bool, bool, error), func(), error) {
	return nil, nil, errors.New("unsupported")
}
