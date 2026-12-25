//go:build darwin

package engine

import (
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/netcfg"
)

func TestNewScopedAWGBindFailsClosedWithoutUplink(t *testing.T) {
	b := newScopedAWGBind(netcfg.Uplink{})
	if _, _, err := b.Open(0); err == nil {
		t.Fatal("Open succeeded with empty Uplink")
	}
}
