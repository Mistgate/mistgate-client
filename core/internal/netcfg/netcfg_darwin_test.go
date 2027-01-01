package netcfg

import (
	"context"
	"errors"
	"maps"
	"math/big"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"strings"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

func fakeUtun(name string) (*net.Interface, error) { return &net.Interface{Index: 42, Name: name}, nil }

func TestDarwinCaptureRoutesCoverage(t *testing.T) {
	if len(captureRoutes) != 19 {
		t.Fatalf("captureRoutes len = %d, want 19", len(captureRoutes))
	}

	var v4, v6 []netip.Prefix
	for _, raw := range captureRoutes {
		p, err := netip.ParsePrefix(raw)
		if err != nil || p != p.Masked() || p.String() != raw {
			t.Fatalf("non-canonical capture route %q (%v)", raw, err)
		}
		if p.Addr().Is4() {
			v4 = append(v4, p)
		} else {
			v6 = append(v6, p)
		}
	}
	if len(v4) != 9 || len(v6) != 10 {
		t.Fatalf("family counts = (%d, %d), want (9, 10)", len(v4), len(v6))
	}

	checkFamily := func(name string, prefixes []netip.Prefix, width, excludedBits uint, extraBits ...uint) {
		t.Helper()
		covered := new(big.Int)
		for i, p := range prefixes {
			for _, q := range prefixes[:i] {
				if p.Overlaps(q) {
					t.Fatalf("%s overlapping capture prefixes %v and %v", name, p, q)
				}
			}
			covered.Add(covered, new(big.Int).Lsh(big.NewInt(1), width-uint(p.Bits())))
		}
		want := new(big.Int).Lsh(big.NewInt(1), width)
		want.Sub(want, new(big.Int).Lsh(big.NewInt(1), excludedBits))
		for _, bits := range extraBits {
			want.Add(want, new(big.Int).Lsh(big.NewInt(1), bits))
		}
		if covered.Cmp(want) != 0 {
			t.Fatalf("%s cover size = %s, want %s", name, covered, want)
		}
	}
	checkFamily("ipv4", v4, 32, 24)
	checkFamily("ipv6", v6, 128, 120, 96)

	matchesCapture := func(s string) bool {
		addr := netip.MustParseAddr(s)
		for _, raw := range captureRoutes {
			if netip.MustParsePrefix(raw).Contains(addr) {
				return true
			}
		}
		return false
	}
	for _, excluded := range []string{"0.0.0.0", "::", "::1"} {
		if matchesCapture(excluded) {
			t.Errorf("excluded address %s matched captureRoutes", excluded)
		}
	}
	for _, captured := range []string{
		"1.1.1.1", "8.8.8.8", "10.0.0.1", "192.168.1.1", "255.255.255.254",
		"64:ff9b::101:101", "64:ff9b:1::101:101", "2001:4860:4860::8888", "2606:4700:4700::1111", "fd3d:6d69:7374::1",
	} {
		if !matchesCapture(captured) {
			t.Errorf("target address %s did not match captureRoutes", captured)
		}
	}
}

func TestCheckTunnelRoutes(t *testing.T) {
	bad := netip.MustParsePrefix("c000::/2")
	for _, got := range []int{42, 0, 7, -1} {
		err := checkTunnelRoutes(42, func(p netip.Prefix) (int, error) {
			if p == bad {
				return got, nil
			}
			return 42, nil
		})
		if (err == nil) != (got == 42) {
			t.Errorf("owner %d: %v", got, err)
		}
	}
}

func TestCachedRouteOwner(t *testing.T) {
	calls := map[int]int{}
	owner := cachedRouteOwner(func(family int) ([]route.Message, error) {
		calls[family]++
		return nil, nil
	})
	for _, raw := range captureRoutes {
		if _, err := owner(netip.MustParsePrefix(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if calls[unix.AF_INET] != 1 || calls[unix.AF_INET6] != 1 {
		t.Fatalf("fetch counts = %v, want 1 per family", calls)
	}
}

func TestRouteAcknowledgement(t *testing.T) {
	for _, a := range []struct {
		output string
		want   bool
	}{
		{"add net 1.0.0.0: gateway utun42\n", true},
		{"route: writing to routing socket: File exists\nadd net 1.0.0.0: gateway utun42: File exists\n", false},
		{"", false},
	} {
		if routeAcknowledged(a.output, "add", "utun42") != a.want {
			t.Errorf("unexpected acknowledgement: %q", a.output)
		}
	}
}

func TestExactRouteOwner(t *testing.T) {
	p := netip.MustParsePrefix("1.0.0.0/8")
	m := &route.RouteMessage{
		Index: 42,
		Flags: unix.RTF_UP,
		Addrs: []route.Addr{
			unix.RTAX_DST:     &route.Inet4Addr{IP: p.Addr().As4()},
			unix.RTAX_NETMASK: &route.Inet4Addr{IP: [4]byte{255, 0, 0, 0}},
		},
	}
	for _, tc := range []struct {
		flags int
		want  int
	}{
		{unix.RTF_UP, 42},
		{unix.RTF_UP | unix.RTF_GATEWAY, -1},
		{unix.RTF_UP | unix.RTF_IFSCOPE, 0},
	} {
		m.Flags = tc.flags
		if got := exactRouteOwner(p, []route.Message{m}); got != tc.want {
			t.Errorf("flags %x: got %d, want %d", tc.flags, got, tc.want)
		}
	}
	m.Flags = unix.RTF_UP
	dup := &route.RouteMessage{
		Index: 43,
		Flags: unix.RTF_UP,
		Addrs: []route.Addr{
			unix.RTAX_DST:     &route.Inet4Addr{IP: p.Addr().As4()},
			unix.RTAX_NETMASK: &route.Inet4Addr{IP: [4]byte{255, 0, 0, 0}},
		},
	}
	if got := exactRouteOwner(p, []route.Message{m, dup}); got != -1 {
		t.Errorf("duplicate exact prefix: got %d, want -1", got)
	}
	m.Addrs[unix.RTAX_NETMASK] = &route.Inet4Addr{IP: [4]byte{254, 0, 0, 0}}
	if got := exactRouteOwner(p, []route.Message{m}); got != 0 {
		t.Errorf("different mask: got %d, want absent", got)
	}
	v6p := netip.MustParsePrefix("64:ff9b::/32")
	v6m := &route.RouteMessage{
		Index: 42,
		Flags: unix.RTF_UP,
		Addrs: []route.Addr{
			unix.RTAX_DST:     &route.Inet6Addr{IP: v6p.Addr().As16()},
			unix.RTAX_NETMASK: &route.Inet6Addr{IP: [16]byte{0xff, 0xff, 0xff, 0xff}},
		},
	}
	if got := exactRouteOwner(v6p, []route.Message{v6m}); got != 42 {
		t.Errorf("v6 exact match: got %d, want 42", got)
	}
	for _, badFlags := range []int{unix.RTF_UP | unix.RTF_BLACKHOLE, unix.RTF_UP | unix.RTF_REJECT, 0} {
		v6m.Flags = badFlags
		if got := exactRouteOwner(v6p, []route.Message{v6m}); got != -1 {
			t.Errorf("v6 flags %x: got %d, want -1", badFlags, got)
		}
	}
	v6m.Flags = unix.RTF_UP
	v6m.Index = 0
	if got := exactRouteOwner(v6p, []route.Message{v6m}); got != -1 {
		t.Errorf("v6 zero index: got %d, want -1", got)
	}
	for _, tc := range []struct {
		name   string
		prefix netip.Prefix
		addrs  []route.Addr
	}{
		{
			name:   "link dst for v4 zero half",
			prefix: netip.MustParsePrefix("0.0.0.0/1"),
			addrs:  []route.Addr{unix.RTAX_DST: &route.LinkAddr{Index: 42}, unix.RTAX_NETMASK: &route.Inet4Addr{IP: [4]byte{128, 0, 0, 0}}},
		},
		{
			name:   "nil dst for v6 zero half",
			prefix: netip.MustParsePrefix("::/1"),
			addrs:  []route.Addr{unix.RTAX_DST: nil, unix.RTAX_NETMASK: &route.Inet6Addr{IP: [16]byte{128}}},
		},
		{
			name:   "link netmask",
			prefix: p,
			addrs:  []route.Addr{unix.RTAX_DST: &route.Inet4Addr{IP: p.Addr().As4()}, unix.RTAX_NETMASK: &route.LinkAddr{Index: 42}},
		},
	} {
		nonIP := &route.RouteMessage{Index: 42, Flags: unix.RTF_UP, Addrs: tc.addrs}
		if got := exactRouteOwner(tc.prefix, []route.Message{nonIP}); got != 0 {
			t.Errorf("%s: got %d, want 0", tc.name, got)
		}
	}
}

func TestRunDarwinStepTimeoutAndWithoutCancel(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	var gotErr error
	var hasDeadline bool
	var remaining time.Duration
	err := runDarwinStep(parent, func(ctx context.Context, _ string, _ ...string) error {
		gotErr = ctx.Err()
		var deadline time.Time
		deadline, hasDeadline = ctx.Deadline()
		remaining = time.Until(deadline)
		return nil
	}, "/sbin/route", "-n")
	if err != nil {
		t.Fatalf("runDarwinStep error = %v", err)
	}
	if gotErr != nil {
		t.Fatalf("command context canceled: %v", gotErr)
	}
	if !hasDeadline || remaining <= 0 || remaining > darwinCommandTimeout {
		t.Fatalf("unexpected command deadline: has=%v remaining=%v", hasDeadline, remaining)
	}
}

func TestUplinkAddresses(t *testing.T) {
	v4a := &net.IPNet{IP: net.ParseIP("192.168.1.10").To4(), Mask: net.CIDRMask(24, 32)}
	v4b := &net.IPNet{IP: net.ParseIP("10.0.0.5").To4(), Mask: net.CIDRMask(8, 32)}
	v6Stable := &net.IPNet{IP: net.ParseIP("2001:db8:1:2::10"), Mask: net.CIDRMask(64, 128)}
	v6Temp1 := &net.IPNet{IP: net.ParseIP("2001:db8:1:2::aaaa"), Mask: net.CIDRMask(64, 128)}
	v6Temp2 := &net.IPNet{IP: net.ParseIP("2001:db8:1:2::bbbb"), Mask: net.CIDRMask(64, 128)}
	v6OtherNet := &net.IPNet{IP: net.ParseIP("2001:db8:9:9::1"), Mask: net.CIDRMask(64, 128)}
	v6ULA := &net.IPNet{IP: net.ParseIP("fd12:3456:789a::1"), Mask: net.CIDRMask(64, 128)}
	v4Mapped := &net.IPNet{IP: net.ParseIP("::ffff:192.0.2.1"), Mask: net.CIDRMask(128, 128)}
	v6LL := &net.IPNet{IP: net.ParseIP("fe80::1"), Mask: net.CIDRMask(64, 128)}
	if got := uplinkAddresses(unix.AF_INET, []net.Addr{v4a, v6Stable, v4b}); got != "10.0.0.5/8,192.168.1.10/24" {
		t.Fatalf("AF_INET uplinkAddresses = %q", got)
	}
	if got := uplinkAddresses(unix.AF_INET6, []net.Addr{v4a, v6Stable, v6Temp1, v6LL}); got != "2001:db8:1:2::/64" {
		t.Fatalf("AF_INET6 uplinkAddresses = %q, want 2001:db8:1:2::/64", got)
	}
	if got := uplinkAddresses(unix.AF_INET6, []net.Addr{v6OtherNet, v6ULA, v6Stable, v4Mapped, v6LL}); got != "2001:db8:1:2::/64,2001:db8:9:9::/64,fd12:3456:789a::/64" {
		t.Fatalf("AF_INET6 sorted prefixes = %q", got)
	}
	if got := uplinkAddresses(unix.AF_INET6, []net.Addr{v6LL, v4Mapped}); got != "" {
		t.Fatalf("AF_INET6 link-local/mapped only = %q, want empty", got)
	}
	if got1, got2 := uplinkAddresses(unix.AF_INET6, []net.Addr{v6Stable, v6Temp1, v6LL}), uplinkAddresses(unix.AF_INET6, []net.Addr{v6Stable, v6Temp2, v6LL}); got1 != got2 {
		t.Fatalf("temporary IPv6 rotation changed uplink: %q vs %q", got1, got2)
	}
	if got1, got2 := uplinkAddresses(unix.AF_INET6, []net.Addr{v6Stable, v6LL}), uplinkAddresses(unix.AF_INET6, []net.Addr{v6OtherNet, v6LL}); got1 == got2 {
		t.Fatalf("different IPv6 /64 networks matched: %q", got1)
	}
}

func TestUplinkFailsClosedOnMissingFamily(t *testing.T) {
	u := Uplink{v4: uplinkFamily{index: 1, interfaceName: "en0"}}
	for _, network := range []string{"tcp6", "udp6", "udp"} {
		if err := u.Control(network, "", nil); err == nil {
			t.Fatalf("unscoped %s socket", network)
		}
	}
	if got, err := u.Interface(netip.MustParseAddr("1.1.1.1")); err != nil || got != "en0" {
		t.Fatalf("Interface(v4) = (%q, %v), want (en0, nil)", got, err)
	}
	if got, err := u.Interface(netip.MustParseAddr("::ffff:1.1.1.1")); err != nil || got != "en0" {
		t.Fatalf("Interface(v4-in-v6) = (%q, %v), want (en0, nil)", got, err)
	}
	for _, bad := range []netip.Addr{{}, netip.MustParseAddr("2001:db8::1")} {
		if _, err := u.Interface(bad); err == nil {
			t.Fatalf("Interface(%v) succeeded without uplink", bad)
		}
	}
	u6 := Uplink{v6: uplinkFamily{index: 2, interfaceName: "en1"}}
	if got, err := u6.Interface(netip.MustParseAddr("2001:db8::1")); err != nil || got != "en1" {
		t.Fatalf("Interface(v6) = (%q, %v), want (en1, nil)", got, err)
	}
}

func TestIsPhysicalInterfaceAndConflictTarget(t *testing.T) {
	if !isPhysicalInterface(&net.Interface{Name: "en0", Flags: net.FlagUp}) {
		t.Fatal("en0 should be physical")
	}
	if !isPhysicalInterface(&net.Interface{Name: "ppp0", Flags: net.FlagUp | net.FlagPointToPoint}) {
		t.Fatal("ppp0 should be physical")
	}
	for _, bad := range []*net.Interface{
		nil,
		{Name: "en0", Flags: 0},
		{Name: "lo0", Flags: net.FlagUp | net.FlagLoopback},
		{Name: "ipsec0", Flags: net.FlagUp | net.FlagPointToPoint},
		{Name: "utun4", Flags: net.FlagUp},
	} {
		if isPhysicalInterface(bad) {
			t.Fatalf("unexpected physical interface: %+v", bad)
		}
	}
	if got := conflictTarget(-1); got != "non-direct or ambiguous route" {
		t.Fatalf("conflictTarget(-1) = %q", got)
	}
	if got := conflictTarget(0); got != "unknown interface" {
		t.Fatalf("conflictTarget(0) = %q", got)
	}
}

func TestTunnelTransaction(t *testing.T) {
	dns := []netip.Addr{netip.MustParseAddr("1.1.1.1")}
	for _, scenario := range []string{"success", "invalid", "mapped-dns", "alias", "legacy-conflict", "conflict", "partial-add", "verify-missing", "verify-stolen", "DNS", "cancel", "own-lock", "stale-lock"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			foreign := netip.MustParsePrefix("128.0.0.0/1")
			legacy := netip.MustParsePrefix("0.0.0.0/1")
			owners := map[netip.Prefix]int{netip.MustParsePrefix("0.0.0.0/0"): 7, netip.MustParsePrefix("::/0"): 8, netip.MustParsePrefix("::1/128"): 9}
			if scenario == "conflict" {
				owners[netip.MustParsePrefix("192.0.0.0/2")] = 7
			}
			if scenario == "legacy-conflict" {
				owners[legacy] = 7
			}
			if scenario == "own-lock" || scenario == "stale-lock" {
				for _, half := range lockHalves {
					owners[half] = 41
				}
				lockIndex.Store(41)
				defer lockIndex.Store(0)
			}
			if scenario == "stale-lock" { // one half is of another program
				owners[foreign] = 7
			}
			wantOwners := maps.Clone(owners)
			adds := 0
			fail := errors.New("injected setup failure")
			closeErr := errors.New("injected close error")
			var cleanupOrder []string
			run := func(_ context.Context, path string, args ...string) error {
				if path == "/sbin/ifconfig" && args[len(args)-1] == "alias" {
					if scenario == "alias" {
						return fail
					}
					return nil
				}
				if path != "/sbin/route" || args[1] != "add" {
					t.Fatalf("unexpected command %s %v", path, args)
				}
				dst := args[3]
				prefix := netip.MustParsePrefix(dst)
				if dst != captureRoutes[adds] {
					t.Fatalf("wrong route add: %v", args)
				}
				wantFamily := "-inet"
				if prefix.Addr().Is6() {
					wantFamily = "-inet6"
				}
				if !slices.Equal(args, []string{"-n", "add", wantFamily, dst, "-interface", "utun42"}) {
					t.Fatalf("wrong route add: %v", args)
				}
				if owners[prefix] != 0 {
					t.Fatalf("touched existing route %s", prefix)
				}
				owners[prefix] = 42
				adds++
				if scenario == "verify-missing" && adds == len(captureRoutes) {
					delete(owners, prefix)
				}
				if scenario == "verify-stolen" && adds == len(captureRoutes) {
					owners[prefix] = 99
					wantOwners[prefix] = 99
				}
				if scenario == "partial-add" && adds == 2 {
					return fail
				}
				return nil
			}
			closeDevice := func() error {
				cleanupOrder = append(cleanupOrder, "close")
				for prefix, owner := range owners {
					if owner == 42 {
						delete(owners, prefix)
					}
				}
				return closeErr
			}
			setDNS := func(_ context.Context, name string, got []netip.Addr) (func() error, error) {
				wantAdds := len(captureRoutes)
				if !slices.Equal(got, dns) || name != "utun42" || adds != wantAdds || len(owners) != wantAdds+len(wantOwners) {
					t.Fatal(name, got, owners)
				}
				if scenario == "DNS" {
					return nil, fail
				}
				if scenario == "cancel" {
					cancel()
				}
				return func() error { cleanupOrder = append(cleanupOrder, "DNS"); return nil }, nil
			}
			name := "utun42"
			if scenario == "invalid" {
				name = "en0"
			}
			scenarioDNS := dns
			if scenario == "mapped-dns" {
				scenarioDNS = []netip.Addr{netip.MustParseAddr("::ffff:1.1.1.1")}
			}
			cleanup, err := configureTunnel(ctx, name, scenarioDNS, closeDevice, run, func() func(netip.Prefix) (int, error) {
				return func(p netip.Prefix) (int, error) { return owners[p], nil }
			}, fakeUtun, setDNS)
			if scenario == "success" || scenario == "own-lock" {
				if err != nil || cleanup == nil || len(cleanupOrder) != 0 {
					t.Fatal(err, cleanupOrder)
				}
				if !errors.Is(cleanup(), closeErr) || !errors.Is(cleanup(), closeErr) {
					t.Fatal("missing close error")
				}
			} else {
				if cleanup != nil || !errors.Is(err, closeErr) {
					t.Fatal(err)
				}
				if (scenario == "alias" || scenario == "DNS" || scenario == "partial-add") && !errors.Is(err, fail) {
					t.Fatal(err)
				}
				if (scenario == "verify-missing" || scenario == "verify-stolen") && !strings.Contains(err.Error(), "not installed on utun42") {
					t.Fatalf("unexpected verifyOwner error: %v", err)
				}
				if scenario == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if (scenario == "conflict" || scenario == "stale-lock") && adds != 0 {
					t.Fatalf("conflict added %d routes before failing", adds)
				}
			}
			want := []string{"close"}
			if scenario == "success" || scenario == "own-lock" || scenario == "cancel" {
				want = []string{"DNS", "close"}
			}
			if !slices.Equal(cleanupOrder, want) {
				t.Fatal(cleanupOrder)
			}
			if !maps.Equal(owners, wantOwners) {
				t.Fatalf("remaining routes = %v, want %v", owners, wantOwners)
			}
		})
	}
}

func TestFilterIPv4DNS(t *testing.T) {
	got := filterIPv4DNS([]string{"", "not-an-ip", "2001:4860:4860::8888", "::ffff:192.0.2.1", " 198.51.100.2 "})
	want := []netip.Addr{
		netip.MustParseAddr("192.0.2.1"),
		netip.MustParseAddr("198.51.100.2"),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("filterIPv4DNS = %v, want %v", got, want)
	}
}

func TestSelectPhysicalDNS4(t *testing.T) {
	if got := selectPhysicalDNS4([]string{"1.1.1.1"}, []string{"8.8.8.8"}); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("1.1.1.1")}) {
		t.Fatalf("manual v4 setup = %v, want [1.1.1.1]", got)
	}
	if got := selectPhysicalDNS4([]string{"2606:4700:4700::1111"}, []string{"8.8.8.8"}); len(got) != 0 {
		t.Fatalf("manual v6-only setup fell back to DHCP: %v", got)
	}
	if got := selectPhysicalDNS4([]string{"2606:4700:4700::1111", "1.1.1.1"}, []string{"8.8.8.8"}); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("1.1.1.1")}) {
		t.Fatalf("dual-stack setup = %v, want [1.1.1.1]", got)
	}
	if got := selectPhysicalDNS4([]string{}, []string{"8.8.8.8"}); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("8.8.8.8")}) {
		t.Fatalf("empty setup slice = %v, want [8.8.8.8]", got)
	}
	if got := selectPhysicalDNS4([]string{"", "  "}, []string{"8.8.8.8"}); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("8.8.8.8")}) {
		t.Fatalf("whitespace setup = %v, want [8.8.8.8]", got)
	}
	if got := selectPhysicalDNS4(nil, []string{"8.8.8.8", "2001:4860:4860::8888"}); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("8.8.8.8")}) {
		t.Fatalf("DHCP fallback = %v, want [8.8.8.8]", got)
	}
}

func TestPhysicalDNS4(t *testing.T) {
	for _, addr := range PhysicalDNS4() {
		if !addr.Is4() {
			t.Fatalf("non-IPv4 address returned by PhysicalDNS4: %v", addr)
		}
	}
}

func TestFormatRouteAddrAndPrimary4(t *testing.T) {
	if got := formatRouteAddr(nil); got != "" {
		t.Fatalf("formatRouteAddr(nil) = %q, want empty", got)
	}
	if got := formatRouteAddr(&route.Inet4Addr{IP: [4]byte{192, 168, 68, 1}}); got != "192.168.68.1" {
		t.Fatalf("formatRouteAddr(v4) = %q, want 192.168.68.1", got)
	}
	if got := formatRouteAddr(&route.Inet6Addr{IP: [16]byte{0xfe, 0x80, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}}); got != "fe80::1" {
		t.Fatalf("formatRouteAddr(v6) = %q, want fe80::1", got)
	}
	if got := formatRouteAddr(&route.LinkAddr{Index: 5, Name: "ppp0", Addr: []byte{0x01, 0x02}}); got != "link#5:ppp0:0102" {
		t.Fatalf("formatRouteAddr(link) = %q, want link#5:ppp0:0102", got)
	}
	u := Uplink{
		v4: uplinkFamily{index: 12, interfaceName: "en0", gateway: "192.168.68.1"},
		v6: uplinkFamily{index: 14, interfaceName: "en1", addresses: "2001:db8::/64"},
	}
	if name, gw, ok := u.Primary4(); !ok || name != "en0" || gw != "192.168.68.1" {
		t.Fatalf("Primary4 = (%q, %q, %v)", name, gw, ok)
	}
	if u.Index4() != 12 || u.Index6() != 14 {
		t.Fatalf("Index4/Index6 = (%d, %d), want (12, 14)", u.Index4(), u.Index6())
	}
}
