//go:build windows

package engine

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

func v6Paths() []profile.Profile {
	return []profile.Profile{
		{ID: "v4", Protocol: "hysteria2", Sub: "s", Hy2: &profile.Hy2{Host: "192.0.2.1", Port: 443}},
		{ID: "v6", Protocol: "vless", Sub: "s", VLESS: &profile.VLESS{Host: "2001:db8::1", Port: 443}},
	}
}

func withIPv6(t *testing.T, has bool) {
	t.Helper()
	real := directIPv6
	t.Cleanup(func() { directIPv6 = real })
	directIPv6 = func() bool { return has }
}

// Without IPv6 on the device Auto's choices (Select's order, the background probes) leave IPv6 paths out; the one asked
// for by name stays, and its connect is refused at once with its own code.
func TestIPv6PathsOnADeviceWithoutIPv6(t *testing.T) {
	r := &Real{load: func() ([]profile.Profile, error) { return v6Paths(), nil }}
	withIPv6(t, false)
	if selection, _ := r.Select(Target{Server: "auto"}); !slices.Equal(selection.Order, []string{"v4"}) {
		t.Errorf("Auto's order = %v, want the IPv4 path only", selection.Order)
	}
	if selection, _ := r.Select(Target{Server: "v6"}); !slices.Contains(selection.Order, "v6") {
		t.Errorf("a path asked for by name left the order: %v", selection.Order)
	}
	rtts, skipped := r.Measure(context.Background(), []string{"v6"})
	if len(rtts) != 0 || !slices.Equal(skipped, []string{"v6"}) {
		t.Errorf("Measure of an IPv6 path = %v, skipped %v; want it skipped, not dialed", rtts, skipped)
	}
	err := ipv6Refusal(v6Paths()[1])
	if ErrorCode(err) != "no_ipv6" || ipv6Refusal(v6Paths()[0]) != nil {
		t.Errorf("refusals = %v / %v", err, ipv6Refusal(v6Paths()[0]))
	}
	withIPv6(t, true)
	if selection, _ := r.Select(Target{Server: "auto"}); len(selection.Order) != 2 || ipv6Refusal(v6Paths()[1]) != nil {
		t.Errorf("with IPv6 the order is %v and the path refused", selection.Order)
	}
}

// Teredo, 6to4 and local addresses are no sign of IPv6 on the Internet.
func TestGlobalIPv6(t *testing.T) {
	for address, want := range map[string]bool{
		"2001:db8::1": true, "2a00:1450::1": true, "fe80::1": false, "fd00::1": false, "2001:0:4136:e378::1": false,
		"2002:c000:204::1": false, "::1": false, "192.0.2.1": false, "::ffff:192.0.2.1": false,
	} {
		if got := globalIPv6(netip.MustParseAddr(address)); got != want {
			t.Errorf("globalIPv6(%s) = %v, want %v", address, got, want)
		}
	}
}
