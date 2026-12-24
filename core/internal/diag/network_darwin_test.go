//go:build darwin

package diag

import (
	"context"
	"testing"
)

func TestListenPacketBoundRequiresExplicitFamily(t *testing.T) {
	if _, err := listenPacketBound(context.Background(), interfaceInfo{}, "udp"); err == nil {
		t.Fatal("listenPacketBound(udp) succeeded; want explicit udp4/udp6 requirement")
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