package netcfg

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

const darwinCommandTimeout = 10 * time.Second

// ConfigureTunnel takes ownership of an exclusive utun. On setup failure it
// closes the device before returning. On success call cleanup to clear DNS
// before closing the device; do not close the device independently.
//
// Supplemental DNS with match domain "" does not cover callers that read
// /etc/resolv.conf directly or interface-scoped queries, and physical DNS
// servers on-link have routes more specific than the /1 capture prefixes;
// the PF firewall layer is expected to block port 53 outside utun.
func ConfigureTunnel(ctx context.Context, name string, dns []netip.Addr, closeDevice func() error) (func() error, error) {
	if !dnsSupported {
		return nil, errors.Join(errors.New("darwin supplemental DNS requires cgo"), closeDevice())
	}
	return configureTunnel(ctx, name, dns, closeDevice, runDarwinCommand, func() func(netip.Prefix) (int, error) { return cachedRouteOwner(routeTable) }, net.InterfaceByName, setTunnelDNS)
}

func configureTunnel(ctx context.Context, name string, dns []netip.Addr, closeDevice func() error, run func(context.Context, string, ...string) error, newRouteOwner func() func(netip.Prefix) (int, error), getInterface func(string) (*net.Interface, error), setDNS func(context.Context, string, []netip.Addr) (func() error, error)) (_ func() error, err error) {
	var clearDNS func() error
	cleanup := sync.OnceValue(func() error {
		var err error
		if clearDNS != nil {
			err = clearDNS()
		}
		return errors.Join(err, closeDevice())
	})
	defer func() {
		if err != nil {
			err = errors.Join(err, cleanup())
		}
	}()
	unit, err := strconv.ParseUint(strings.TrimPrefix(name, "utun"), 10, 32)
	if err != nil || name != fmt.Sprintf("utun%d", unit) {
		return nil, errors.New("invalid utun name")
	}
	if len(dns) == 0 {
		return nil, errors.New("tunnel requires a DNS resolver")
	}
	for _, addr := range dns {
		if !addr.IsGlobalUnicast() || addr.Is4In6() || addr.Zone() != "" {
			return nil, fmt.Errorf("invalid tunnel DNS address: %s", addr)
		}
	}
	// Give Darwin a source address in each family; gVisor impersonates remote
	// addresses and does not need to own these addresses in its own stack.
	for _, args := range [][]string{
		{name, "inet", "198.18.0.1", "198.18.0.1", "netmask", "255.255.255.255"},
		{name, "inet6", "fd3d:6d69:7374::1", "prefixlen", "128"},
	} {
		// Once dispatched, let each mutation report its outcome even if setup is
		// canceled, so cancellation can't lose ownership of a partially added route.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := runDarwinStep(ctx, run, "/sbin/ifconfig", append(slices.Clone(args), "alias")...); err != nil {
			return nil, err
		}
	}
	// Capture routes preserve physical defaults. XNU utun disconnect detaches
	// the interface; protocol detach purges routes by rt_ifp under the route
	// lock (if_rtproto_del/if_rtdel). Never delete by prefix.
	// https://github.com/apple-oss-distributions/xnu/blob/main/bsd/net/if_utun.c
	// https://github.com/apple-oss-distributions/xnu/blob/main/bsd/net/dlil_subr.c
	// https://github.com/apple-oss-distributions/xnu/blob/main/bsd/net/if.c
	iface, err := getInterface(name)
	if err != nil {
		return nil, err
	}
	// A lingering 0.0.0.0/1 or ::/1 route would intercept XNU's IP_BOUND_IF/IPV6_BOUND_IF
	// all-zero fallback lookup and break physical-uplink egress with ENETUNREACH. Our own
	// RouteLock has the halves too, with routes of the interface beside them that prevent it.
	preCheck := newRouteOwner()
	lock := int(lockIndex.Load())
	for _, half := range lockHalves {
		index, err := preCheck(half)
		if err != nil {
			return nil, err
		}
		if index != 0 && (lock <= 0 || index != lock) {
			return nil, fmt.Errorf("route %s already exists on %s", half, conflictTarget(index))
		}
	}
	for _, dst := range captureRoutes {
		prefix := netip.MustParsePrefix(dst)
		index, err := preCheck(prefix)
		if err != nil {
			return nil, err
		}
		if index != 0 {
			return nil, fmt.Errorf("route %s already exists on %s", prefix, conflictTarget(index))
		}
	}
	for _, dst := range captureRoutes {
		prefix := netip.MustParsePrefix(dst)
		family := "-inet"
		if prefix.Addr().Is6() {
			family = "-inet6"
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := runDarwinStep(ctx, run, "/sbin/route", "-n", "add", family, dst, "-interface", name); err != nil {
			return nil, err
		}
	}
	verifyOwner := newRouteOwner()
	for _, dst := range captureRoutes {
		prefix := netip.MustParsePrefix(dst)
		index, err := verifyOwner(prefix)
		if err != nil {
			return nil, err
		}
		if index != iface.Index {
			return nil, fmt.Errorf("route %s not installed on %s", prefix, name)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clearDNS, err = setDNS(ctx, name, dns)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return cleanup, nil
}

func conflictTarget(index int) string {
	if index < 0 {
		return "non-direct or ambiguous route"
	}
	if index > 0 {
		if iface, err := net.InterfaceByIndex(index); err == nil {
			return fmt.Sprintf("%s (interface %d)", iface.Name, index)
		}
		return fmt.Sprintf("interface %d", index)
	}
	return "unknown interface"
}

func runDarwinStep(ctx context.Context, run func(context.Context, string, ...string) error, path string, args ...string) error {
	cmdCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), darwinCommandTimeout)
	defer cancel()
	return run(cmdCtx, path, args...)
}

func runDarwinCommand(ctx context.Context, path string, args ...string) error {
	output, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if err == nil && path == "/sbin/route" && !routeAcknowledged(string(output), args[1], args[len(args)-1]) {
		err = errors.New("routing socket did not acknowledge change")
	}
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", path, strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}

func routeAcknowledged(output, command, iface string) bool {
	line := strings.TrimSpace(output)
	return !strings.Contains(line, "\n") && strings.HasPrefix(line, command+" net ") && strings.HasSuffix(line, ": gateway "+iface)
}

// Capture all routable IPv4 (outside 0.0.0.0/8) and IPv6 (outside ::/8, plus
// 64:ff9b::/32 for NAT64 well-known 64:ff9b::/96 and local-use 64:ff9b:1::/48)
// without matching 0.0.0.0 or ::, which XNU's IP_BOUND_IF/IPV6_BOUND_IF fallback
// looks up masklessly to find the unscoped physical default route.
// All are more specific than the halves of RouteLock, which may be there at the same time.
var captureRoutes = [...]string{
	"1.0.0.0/8", "2.0.0.0/7", "4.0.0.0/6", "8.0.0.0/5",
	"16.0.0.0/4", "32.0.0.0/3", "64.0.0.0/2", "128.0.0.0/2", "192.0.0.0/2",
	"64:ff9b::/32",
	"100::/8", "200::/7", "400::/6", "800::/5",
	"1000::/4", "2000::/3", "4000::/2", "8000::/2", "c000::/2",
}

// CheckTunnelRoutes checks the owned capture routes, not more-specific routes or DNS policy.
func CheckTunnelRoutes(name string) error {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return err
	}
	return checkTunnelRoutes(iface.Index, cachedRouteOwner(routeTable))
}

func checkTunnelRoutes(index int, owner func(netip.Prefix) (int, error)) error {
	for _, dst := range captureRoutes {
		actual, err := owner(netip.MustParsePrefix(dst))
		if err != nil {
			return err
		}
		if actual != index {
			return fmt.Errorf("route %s no longer belongs to utun index %d", dst, index)
		}
	}
	return nil
}

func routeOwnerFrom(fetch func(int) ([]route.Message, error), prefix netip.Prefix) (int, error) {
	family := unix.AF_INET
	if prefix.Addr().Is6() {
		family = unix.AF_INET6
	}
	messages, err := fetch(family)
	if err != nil {
		return 0, err
	}
	return exactRouteOwner(prefix, messages), nil
}

func cachedRouteOwner(fetch func(int) ([]route.Message, error)) func(netip.Prefix) (int, error) {
	tables := make(map[int][]route.Message, 2)
	return func(prefix netip.Prefix) (int, error) {
		return routeOwnerFrom(func(family int) ([]route.Message, error) {
			if messages, ok := tables[family]; ok {
				return messages, nil
			}
			messages, err := fetch(family)
			if err != nil {
				return nil, err
			}
			tables[family] = messages
			return messages, nil
		}, prefix)
	}
}

func exactRouteOwner(prefix netip.Prefix, messages []route.Message) int {
	addr := prefix.Addr()
	mask := net.CIDRMask(prefix.Bits(), addr.BitLen())
	owner := 0
	for _, msg := range messages {
		m, ok := msg.(*route.RouteMessage)
		if !ok || m.Flags&unix.RTF_IFSCOPE != 0 || len(m.Addrs) <= unix.RTAX_DST {
			continue
		}
		var dst, netmask netip.Addr
		switch d := m.Addrs[unix.RTAX_DST].(type) {
		case *route.Inet4Addr:
			dst = netip.AddrFrom4(d.IP)
		case *route.Inet6Addr:
			dst = netip.AddrFrom16(d.IP)
		default:
			continue
		}
		if dst != addr {
			continue
		}
		if m.Flags&unix.RTF_HOST != 0 {
			if prefix.Bits() != addr.BitLen() {
				continue
			}
		} else {
			if len(m.Addrs) <= unix.RTAX_NETMASK {
				continue
			}
			switch rmask := m.Addrs[unix.RTAX_NETMASK].(type) {
			case *route.Inet4Addr:
				netmask = netip.AddrFrom4(rmask.IP)
			case *route.Inet6Addr:
				netmask = netip.AddrFrom16(rmask.IP)
			default:
				continue
			}
			if !slices.Equal(netmask.AsSlice(), []byte(mask)) {
				continue
			}
		}
		if m.Flags&unix.RTF_UP == 0 || m.Flags&(unix.RTF_REJECT|unix.RTF_BLACKHOLE|unix.RTF_GATEWAY) != 0 {
			return -1
		}
		if m.Index == 0 || owner != 0 {
			return -1 // Exact prefix occupied, but no unique direct owner.
		}
		owner = m.Index
	}
	return owner
}

func routeTable(family int) ([]route.Message, error) {
	rib, err := route.FetchRIB(family, route.RIBTypeRoute, 0)
	if err != nil {
		return nil, err
	}
	return route.ParseRIB(route.RIBTypeRoute, rib)
}

type uplinkFamily struct {
	index                             int
	interfaceName, gateway, addresses string
}

// Uplink is comparable so a caller can tear down and reconnect when the
// physical default's interface, gateway, assigned IPv4 addresses or global
// IPv6 /64 prefixes change (avoiding churn from daily temporary IPv6 rotation).
// A family without a usable physical default never uses an unbound socket.
type Uplink struct{ v4, v6 uplinkFamily }

// Interface returns the physical interface name for a numeric destination.
func (u Uplink) Interface(addr netip.Addr) (string, error) {
	addr = addr.Unmap()
	family := u.v6
	if addr.Is4() {
		family = u.v4
	}
	if !addr.IsValid() || family.index == 0 {
		return "", fmt.Errorf("no physical uplink for destination family")
	}
	return family.interfaceName, nil
}

// Primary4 returns the physical IPv4 uplink's interface name and gateway, if any.
func (u Uplink) Primary4() (name, gateway string, ok bool) {
	if u.v4.index == 0 {
		return "", "", false
	}
	return u.v4.interfaceName, u.v4.gateway, true
}

// Index4 returns the physical IPv4 uplink interface index, or 0 if unavailable.
func (u Uplink) Index4() int { return u.v4.index }

// Index6 returns the physical IPv6 uplink interface index, or 0 if unavailable.
func (u Uplink) Index6() int { return u.v6.index }

// HasIPv6 reports whether the physical uplink has a global IPv6 prefix.
func (u Uplink) HasIPv6() bool {
	return u.v6.index != 0 && u.v6.addresses != ""
}

var uplinkCache struct {
	mu     sync.Mutex
	uplink Uplink
	at     time.Time
}

// CachedPhysicalUplink returns PhysicalUplink cached for up to 2 seconds.
func CachedPhysicalUplink(ctx context.Context) (Uplink, error) {
	uplinkCache.mu.Lock()
	u := uplinkCache.uplink
	at := uplinkCache.at
	uplinkCache.mu.Unlock()
	if !at.IsZero() && time.Since(at) < 2*time.Second {
		return u, nil
	}
	u, err := PhysicalUplink(ctx)
	if err != nil {
		return Uplink{}, err
	}
	uplinkCache.mu.Lock()
	uplinkCache.uplink = u
	uplinkCache.at = time.Now()
	uplinkCache.mu.Unlock()
	return u, nil
}

// InvalidateUplinkCache clears the cached physical uplink.
func InvalidateUplinkCache() {
	uplinkCache.mu.Lock()
	uplinkCache.at = time.Time{}
	uplinkCache.mu.Unlock()
}

func PhysicalUplink(ctx context.Context) (Uplink, error) {
	v4, e4 := physicalDefault(unix.AF_INET)
	v6, e6 := physicalDefault(unix.AF_INET6)
	if err := ctx.Err(); err != nil {
		return Uplink{}, err
	}
	if e4 != nil && e6 != nil {
		return Uplink{}, fmt.Errorf("no physical default route: %w", errors.Join(e4, e6))
	}
	return Uplink{v4, v6}, nil
}

func physicalDefault(family int) (uplinkFamily, error) {
	messages, err := routeTable(family)
	if err != nil {
		return uplinkFamily{}, err
	}
	for _, message := range messages {
		m, ok := message.(*route.RouteMessage)
		if !ok || m.Flags&unix.RTF_UP == 0 || m.Flags&(unix.RTF_IFSCOPE|unix.RTF_HOST|unix.RTF_REJECT|unix.RTF_BLACKHOLE) != 0 || len(m.Addrs) <= unix.RTAX_NETMASK || !zeroRouteAddr(m.Addrs[unix.RTAX_DST], family) || !zeroRouteAddr(m.Addrs[unix.RTAX_NETMASK], family) {
			continue
		}
		iface, err := net.InterfaceByIndex(m.Index)
		if err != nil {
			return uplinkFamily{}, err
		}
		if !isPhysicalInterface(iface) {
			return uplinkFamily{}, fmt.Errorf("default is not on a physical interface: %s", iface.Name)
		}
		addrs, err := iface.Addrs()
		if err != nil {
			return uplinkFamily{}, err
		}
		return uplinkFamily{iface.Index, iface.Name, formatRouteAddr(m.Addrs[unix.RTAX_GATEWAY]), uplinkAddresses(family, addrs)}, nil
	}
	return uplinkFamily{}, fmt.Errorf("no physical default for address family %d", family)
}

func uplinkAddresses(family int, addrs []net.Addr) string {
	var ips []string
	for _, addr := range addrs {
		p, err := netip.ParsePrefix(addr.String())
		if err != nil {
			continue
		}
		a := p.Addr()
		if family == unix.AF_INET {
			if a.Is4() {
				ips = append(ips, addr.String())
			}
			continue
		}
		if family == unix.AF_INET6 && a.Is6() && !a.Is4In6() && a.IsGlobalUnicast() {
			ips = append(ips, netip.PrefixFrom(a, 64).Masked().String())
		}
	}
	slices.Sort(ips)
	ips = slices.Compact(ips)
	return strings.Join(ips, ",")
}

func formatRouteAddr(addr route.Addr) string {
	switch a := addr.(type) {
	case nil:
		return ""
	case *route.Inet4Addr:
		return netip.AddrFrom4(a.IP).String()
	case *route.Inet6Addr:
		return netip.AddrFrom16(a.IP).String()
	case *route.LinkAddr:
		return fmt.Sprintf("link#%d:%s:%x", a.Index, a.Name, a.Addr)
	default:
		return fmt.Sprint(addr)
	}
}

// isPhysicalInterface allows en* and ppp* (PPPoE; note macOS L2TP/IPsec also
// uses pppN) while rejecting loopback, down interfaces, utun*, and other P2P.
func isPhysicalInterface(iface *net.Interface) bool {
	if iface == nil || iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || strings.HasPrefix(iface.Name, "utun") {
		return false
	}
	if iface.Flags&net.FlagPointToPoint != 0 {
		return strings.HasPrefix(iface.Name, "ppp")
	}
	return true
}

func zeroRouteAddr(addr route.Addr, family int) bool {
	switch a := addr.(type) {
	case *route.Inet4Addr:
		return family == unix.AF_INET && a.IP == [4]byte{}
	case *route.Inet6Addr:
		return family == unix.AF_INET6 && a.IP == [16]byte{}
	}
	return false
}

// Control is suitable for net.Dialer.Control and net.ListenConfig.Control.
// Darwin's IP_BOUND_IF/IPV6_BOUND_IF scope routing to the physical interface.
func (u Uplink) Control(network, _ string, c syscall.RawConn) error {
	var index, level, option int
	switch network {
	case "tcp4", "udp4":
		index, level, option = u.v4.index, unix.IPPROTO_IP, unix.IP_BOUND_IF
	case "tcp6", "udp6":
		index, level, option = u.v6.index, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF
	default:
		return fmt.Errorf("cannot scope unknown socket family %q", network)
	}
	if index == 0 {
		return fmt.Errorf("no physical uplink for %s", network)
	}
	var sockErr error
	if err := c.Control(func(fd uintptr) { sockErr = unix.SetsockoptInt(int(fd), level, option, index) }); err != nil {
		return err
	}
	return sockErr
}

func filterIPv4DNS(raw []string) []netip.Addr {
	var out []netip.Addr
	for _, s := range raw {
		addr, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil {
			continue
		}
		if addr = addr.Unmap(); addr.Is4() {
			out = append(out, addr)
		}
	}
	return out
}

func selectPhysicalDNS4(setup, state []string) []netip.Addr {
	if hasParsedAddr(setup) {
		return filterIPv4DNS(setup)
	}
	return filterIPv4DNS(state)
}

func hasParsedAddr(raw []string) bool {
	for _, s := range raw {
		if _, err := netip.ParseAddr(strings.TrimSpace(s)); err == nil {
			return true
		}
	}
	return false
}
