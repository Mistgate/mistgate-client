//go:build darwin

package diag

import (
	"context"
	"net/netip"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/netcfg"
)

func TestListenPacketBoundRequiresExplicitFamily(t *testing.T) {
	if _, err := listenPacketBound(context.Background(), interfaceInfo{}, "udp"); err == nil {
		t.Fatal("listenPacketBound(udp) succeeded; want explicit udp4/udp6 requirement")
	}
	if _, err := listenPacketBound(context.Background(), interfaceInfo{}, "udp4"); err == nil {
		t.Fatal("listenPacketBound(udp4) succeeded with empty Uplink")
	}
	if _, err := listenPacketBound(context.Background(), interfaceInfo{}, "udp6"); err == nil {
		t.Fatal("listenPacketBound(udp6) succeeded with empty Uplink")
	}
}

func TestInterfaceKindDarwin(t *testing.T) {
	if got := interfaceKind("en0"); got != "wifi" {
		t.Fatalf("interfaceKind(en0) = %q, want wifi", got)
	}
	if got := interfaceKind("pdp_ip0"); got != "mobile" {
		t.Fatalf("interfaceKind(pdp_ip0) = %q, want mobile", got)
	}
	if got := interfaceKind("ppp0"); got != "other" {
		t.Fatalf("interfaceKind(ppp0) = %q, want other", got)
	}
}

func TestNewDiagAWGBindRequiresMatchingUplink(t *testing.T) {
	if _, err := newDiagAWGBind(netcfg.Uplink{}, netip.MustParseAddr("1.1.1.1")); err == nil {
		t.Fatal("newDiagAWGBind(v4) succeeded with empty Uplink")
	}
	if _, err := newDiagAWGBind(netcfg.Uplink{}, netip.MustParseAddr("2606:4700:4700::1111")); err == nil {
		t.Fatal("newDiagAWGBind(v6) succeeded with empty Uplink")
	}
}

func TestNetworkKeyDarwin(t *testing.T) {
	key1, kind := NetworkKey([]byte("salt-a"))
	if kind != "" && key1 == "" {
		if _, err := physicalNetwork(); err == nil {
			t.Fatalf("NetworkKey returned empty key for online kind=%q", kind)
		}
	}
	key2, _ := NetworkKey([]byte("salt-b"))
	if key1 != "" && key1 == key2 {
		t.Fatalf("NetworkKey did not vary with salt: %q", key1)
	}
}
