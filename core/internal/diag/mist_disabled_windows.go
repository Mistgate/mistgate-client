//go:build !mistv1

package diag

import (
	"context"
	"net/netip"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

func attemptMist(context.Context, *profile.Mist, netip.AddrPort, interfaceInfo) (time.Duration, error) {
	return 0, errBadConfig
}
