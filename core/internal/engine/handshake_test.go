//go:build windows || darwin

package engine

import (
	"syscall"
	"testing"
)

func TestHy2ObfsFactoryUsesExplicitUDPFamily(t *testing.T) {
	for _, tc := range []struct {
		ipv6 bool
		want string
	}{
		{ipv6: false, want: "udp4"},
		{ipv6: true, want: "udp6"},
	} {
		var gotNetwork string
		factory := hy2ObfsFactory{
			kind: "none",
			ipv6: tc.ipv6,
			control: func(network, _ string, _ syscall.RawConn) error {
				gotNetwork = network
				return nil
			},
		}
		pc, err := factory.New(nil)
		if err != nil {
			t.Fatalf("ipv6=%v: New() error = %v", tc.ipv6, err)
		}
		_ = pc.Close()
		if gotNetwork != tc.want {
			t.Fatalf("ipv6=%v: socket network = %q, want %q", tc.ipv6, gotNetwork, tc.want)
		}
	}
}
