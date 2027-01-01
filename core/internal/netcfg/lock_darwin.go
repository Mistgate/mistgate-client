package netcfg

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

// RouteLock holds both halves of each address family on a utun of its own, where nobody listens. macOS keeps some connections
// of the system past the kernel's own stack, where PF does not see them; once PF has rules of ours these halves cut them.
//
// ORDER: first a rule of ours in PF, then CloseRoutes. The halves alone cut nothing: as long as PF is empty macOS leaves such
// connections as they are, whatever the routes say. Opening goes the other way round: Close, then the rules. And it takes
// both halves: with 0.0.0.0/1 alone the connections to addresses from 128 on live through it (measured on macOS 15).
//
// The service's own sockets are bound to the physical interface. Without a route of that interface (-ifscope) beside the
// halves they find no way out, so each family gets a default one. It must not be halves as well: a scoped 128.0.0.0/1 wins
// over the interface's own network, and a neighbour such as a printer at 192.168.1.5 is then asked of the router (measured
// on macOS 15 and 26; a scoped default does not). The tunnel's routes are all more specific than the
// halves, so that the lock and the tunnel may come and go in any order.
//
// If the service dies, its utun goes, and the halves with it. The routes of the interface stay; they carry RTF_PROTO2, and the
// next CloseRoutes or SweepRoutes takes away those that are ours by that mark, by prefix and by kind. Routes
// without the mark are left alone. The kernel keeps no owner of a route, so the mark is all there is; a list of ours on disk
// would name the same prefix and interface, and would still name them when the route there is another program's by now.
//
// IPv6 goes by the same code and has not been tried on a Mac with an IPv6 uplink.
type RouteLock struct {
	sys routeSystem

	mu      sync.Mutex
	name    string
	index   int
	held    bool         // lockIndex is this lock's, until Close has done all of it
	closeFD func() error // nil: the halves are gone
	uplink  Uplink
	lan     bool
}

// What a lock needs of the system: the tests have one of their own.
type routeSystem struct {
	run    func(context.Context, string, ...string) error
	table  func(family int) ([]route.Message, error)
	nameOf func(index int) string
	device func() (name string, index int, closeFD func() error, err error)
}

var darwinRoutes = routeSystem{runDarwinCommand, routeTable, interfaceName, openLockDevice}

func interfaceName(index int) string {
	if iface, err := net.InterfaceByIndex(index); err == nil {
		return iface.Name
	}
	return ""
}

// The lock of this process, for ConfigureTunnel to tell its halves from those of another VPN. 0: there is none, -1: it is
// being set or has not been taken away whole.
var lockIndex atomic.Int64

var lockHalves = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/1"), netip.MustParsePrefix("128.0.0.0/1"),
	netip.MustParsePrefix("::/1"), netip.MustParsePrefix("8000::/1"),
}

// The way out of the sockets bound to an interface.
var lockWays = [...]netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}

// The private ranges that may lie behind the router. What is on the link itself has more specific routes already.
var lockLAN = [...]netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("fc00::/7"),
}

// ErrRouteTaken: another program, most likely another VPN, holds a route the lock needs. The network is then NOT closed by it.
var ErrRouteTaken = errors.New("another program holds the route")

var errOpen = errors.New("the routes are open")

// lockRoute is a route beside the halves: the default of the interface itself, or a private range by way of the router.
type lockRoute struct {
	prefix netip.Prefix
	scoped bool
	index  int // of a scoped one; an unscoped prefix is there once
}

type lockVia struct {
	index         int
	name, gateway string
	ours          bool
	dead          bool // it is in the table and carries nothing
}

// CloseRoutes sets the lock. On failure it takes back what it has set, and what it could not take the next one does. An
// uplink without a family gets no way out in it. With lan, private networks behind the router stay reachable: see SetLAN. Not at the same time as ConfigureTunnel, which
// would take halves that are only being set for those of another VPN.
func CloseRoutes(ctx context.Context, uplink Uplink, lan bool) (*RouteLock, error) {
	return closeRoutes(ctx, uplink, lan, darwinRoutes)
}

func closeRoutes(ctx context.Context, uplink Uplink, lan bool, sys routeSystem) (_ *RouteLock, err error) {
	if !lockIndex.CompareAndSwap(0, -1) {
		return nil, errors.New("the routes are already closed")
	}
	l := &RouteLock{sys: sys, uplink: uplink, lan: lan, held: true}
	defer func() {
		if err != nil {
			err = errors.Join(err, l.Close())
			if l.held { // nobody has this lock to close it again; what is left the next one takes away
				lockIndex.Store(0)
			}
		}
	}()
	owner := cachedRouteOwner(sys.table)
	for _, half := range lockHalves {
		index, err := owner(half)
		if err != nil {
			return nil, err
		}
		if index != 0 {
			return nil, fmt.Errorf("%w: %s on %s", ErrRouteTaken, half, conflictTarget(index))
		}
	}
	if l.name, l.index, l.closeFD, err = sys.device(); err != nil {
		return nil, err
	}
	for _, args := range [][]string{
		{l.name, "inet", "198.18.0.9", "198.18.0.9", "netmask", "255.255.255.255", "alias"},
		{l.name, "inet6", "fd3d:6d69:7374::9", "prefixlen", "128", "alias"},
		{l.name, "up"},
	} {
		if err := runDarwinStep(ctx, sys.run, "/sbin/ifconfig", args...); err != nil {
			return nil, err
		}
	}
	// The ways out come first: a bound socket must not meet the halves without them.
	if err := l.reconcile(ctx); err != nil {
		return nil, err
	}
	for _, half := range lockHalves {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := runDarwinStep(ctx, sys.run, "/sbin/route", "-n", "add", routeFamily(half), half.String(), "-interface", l.name); err != nil {
			return nil, err
		}
	}
	lockIndex.Store(int64(l.index))
	if err := l.check(); err != nil {
		return nil, err
	}
	return l, nil
}

// Update follows a change of the physical network. The halves stay where they are, so that there is no moment at which the
// network is open; only the ways out of the service's own sockets change. After an error call it again.
func (l *RouteLock) Update(ctx context.Context, uplink Uplink) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closeFD == nil {
		return errOpen
	}
	l.uplink = uplink
	return l.reconcile(ctx)
}

// SetLAN lets every program reach the private networks behind the router, or not. While a tunnel is up it is to be off:
// these routes are more specific than the tunnel's, and what belongs in the tunnel would go past it.
func (l *RouteLock) SetLAN(ctx context.Context, on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closeFD == nil {
		return errOpen
	}
	l.lan = on
	return l.reconcile(ctx)
}

// Check tells whether everything of the lock is still in its place. Update puts back what is missing beside the halves, not a
// half: if Check still complains after an Update, it takes Close and a new CloseRoutes. To be asked from time to time, not
// only when the network changes: macOS has scoped defaults of its own for the networks that are not the first one, under the
// same key, and may take ours for one of them.
func (l *RouteLock) Check() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.check()
}

func (l *RouteLock) check() error {
	if l.closeFD == nil {
		return errOpen
	}
	owner := cachedRouteOwner(l.sys.table)
	for _, half := range lockHalves {
		index, err := owner(half)
		if err != nil {
			return err
		}
		if index != l.index {
			return fmt.Errorf("route %s does not belong to %s", half, l.name)
		}
	}
	have, err := l.sys.besideHalves()
	if err != nil {
		return err
	}
	wanted := l.wanted()
	for r, want := range wanted {
		got, ok := have[r]
		if !ok || (r.scoped || got.ours) && !got.leads(want) {
			return fmt.Errorf("route %s of %s is not in its place", r.prefix, want.name)
		}
	}
	for r, got := range have {
		if _, ok := wanted[r]; !ok && got.ours {
			return fmt.Errorf("route %s of %s should be gone", r.prefix, got.name)
		}
	}
	return nil
}

// Close opens the routes. After an error it is to be called again: until all of this lock is gone there can be no other one,
// for their routes of the interface cannot be told apart.
func (l *RouteLock) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.held {
		return nil
	}
	lockIndex.Store(-1)
	var err error
	if l.closeFD != nil { // the halves go with the device, never by prefix
		err = l.closeFD()
		l.closeFD = nil
	}
	if left := sweepRoutes(context.Background(), l.sys); left != nil {
		return errors.Join(err, left)
	}
	l.held = false
	lockIndex.Store(0)
	return err
}

// SweepRoutes takes away what a service that died has left. Only for a start without a lock: CloseRoutes does it by itself.
func SweepRoutes(ctx context.Context) error {
	return sweepAlone(ctx, darwinRoutes)
}

func sweepAlone(ctx context.Context, sys routeSystem) error {
	if !lockIndex.CompareAndSwap(0, -1) { // and no lock can begin while this goes on
		return errors.New("a lock is there, or has not been taken away whole")
	}
	defer lockIndex.Store(0)
	return sweepRoutes(ctx, sys)
}

func sweepRoutes(ctx context.Context, sys routeSystem) error {
	return (&RouteLock{sys: sys}).reconcile(ctx)
}

func (l *RouteLock) wanted() map[lockRoute]lockVia {
	want := map[lockRoute]lockVia{}
	for _, p := range lockWays {
		if u := l.uplink.family(p.Addr()); u.index != 0 {
			want[lockRoute{p, true, u.index}] = lockVia{index: u.index, name: u.interfaceName, gateway: u.gateway}
		}
	}
	for _, p := range lockLAN {
		if u := l.uplink.family(p.Addr()); l.lan && u.index != 0 {
			want[lockRoute{prefix: p}] = lockVia{index: u.index, name: u.interfaceName, gateway: u.gateway}
		}
	}
	return want
}

// reconcile brings the routes beside the halves to what is wanted: adds what is missing, then takes away ours that are not.
func (l *RouteLock) reconcile(ctx context.Context) error {
	have, err := l.sys.besideHalves()
	if err != nil {
		return err
	}
	want := l.wanted()
	var errs []error
	for _, r := range inOrder(want) {
		via := want[r]
		got, there := have[r]
		if there && got.leads(via) {
			continue
		}
		if there && !got.ours {
			if r.scoped {
				errs = append(errs, fmt.Errorf("%w: %s of %s", ErrRouteTaken, r.prefix, via.name))
			}
			// A private range that somebody routes knows better than we do where it lies, also when they have shut it: it was no
			// more open before the lock, and a refusal to close the network for it would leave the person without the lock.
			continue
		}
		if there {
			if err := l.change(ctx, "delete", r, got); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if err := l.change(ctx, "add", r, via); err != nil {
			errs = append(errs, err)
		}
	}
	for _, r := range inOrder(have) {
		if _, keep := want[r]; !keep && have[r].ours {
			errs = append(errs, l.change(ctx, "delete", r, have[r]))
		}
	}
	return errors.Join(errs...)
}

func (l *RouteLock) change(ctx context.Context, command string, r lockRoute, via lockVia) error {
	args := []string{"-n", command, routeFamily(r.prefix), "-proto2"}
	if r.scoped {
		args = append(args, "-ifscope", via.name)
	}
	args = append(args, "-net", r.prefix.String())
	gateway, err := netip.ParseAddr(via.gateway)
	switch {
	case err != nil: // a link without a router, such as PPPoE
		args = append(args, "-interface", via.name)
	case gateway.IsLinkLocalUnicast() && gateway.Is6():
		args = append(args, gateway.WithZone(via.name).String())
	default:
		args = append(args, via.gateway)
	}
	return runDarwinStep(ctx, l.sys.run, "/sbin/route", args...)
}

func (v lockVia) leads(to lockVia) bool {
	_, link := netip.ParseAddr(to.gateway)
	_, gotLink := netip.ParseAddr(v.gateway)
	return !v.dead && v.index == to.index && (v.gateway == to.gateway || link != nil && gotLink != nil)
}

func (u Uplink) family(addr netip.Addr) uplinkFamily {
	if addr.Is4() {
		return u.v4
	}
	return u.v6
}

func routeFamily(p netip.Prefix) string {
	if p.Addr().Is6() {
		return "-inet6"
	}
	return "-inet"
}

// inOrder gives the keys in the order of the lists above, so that what is run does not hang on the order of a map.
func inOrder(routes map[lockRoute]lockVia) []lockRoute {
	var out []lockRoute
	for _, list := range [][]netip.Prefix{lockWays[:], lockLAN[:]} {
		for _, p := range list {
			for r := range routes {
				if r.prefix == p {
					out = append(out, r)
				}
			}
		}
	}
	return out
}

// besideHalves reads the scoped defaults and the unscoped private ranges there are, whoever set them.
func (sys routeSystem) besideHalves() (map[lockRoute]lockVia, error) {
	have := map[lockRoute]lockVia{}
	for _, family := range []int{unix.AF_INET, unix.AF_INET6} {
		messages, err := sys.table(family)
		if err != nil {
			return nil, err
		}
		for _, message := range messages {
			m, ok := message.(*route.RouteMessage)
			if !ok || m.Flags&unix.RTF_HOST != 0 || len(m.Addrs) <= unix.RTAX_NETMASK {
				continue
			}
			prefix, ok := routePrefix(m)
			r := lockRoute{prefix: prefix, scoped: m.Flags&unix.RTF_IFSCOPE != 0}
			list := lockLAN[:]
			if r.scoped {
				r.index, list = m.Index, lockWays[:]
			}
			if !ok || !contains(list, prefix) {
				continue
			}
			have[r] = lockVia{
				index: m.Index, name: sys.nameOf(m.Index), gateway: formatRouteAddr(m.Addrs[unix.RTAX_GATEWAY]),
				ours: m.Flags&unix.RTF_PROTO2 != 0,
				dead: m.Flags&unix.RTF_UP == 0 || m.Flags&(unix.RTF_REJECT|unix.RTF_BLACKHOLE) != 0,
			}
		}
	}
	return have, nil
}

func contains(list []netip.Prefix, p netip.Prefix) bool {
	for _, q := range list {
		if p == q {
			return true
		}
	}
	return false
}

func routePrefix(m *route.RouteMessage) (netip.Prefix, bool) {
	switch dst := m.Addrs[unix.RTAX_DST].(type) {
	case *route.Inet4Addr:
		if mask, ok := m.Addrs[unix.RTAX_NETMASK].(*route.Inet4Addr); ok {
			ones, bits := net.IPMask(mask.IP[:]).Size()
			return netip.PrefixFrom(netip.AddrFrom4(dst.IP), ones), bits != 0
		}
	case *route.Inet6Addr:
		if mask, ok := m.Addrs[unix.RTAX_NETMASK].(*route.Inet6Addr); ok {
			ones, bits := net.IPMask(mask.IP[:]).Size()
			return netip.PrefixFrom(netip.AddrFrom16(dst.IP), ones), bits != 0
		}
	}
	return netip.Prefix{}, false
}

// openLockDevice makes a utun that nobody reads. The system takes it away when the descriptor closes, however that comes about.
func openLockDevice() (string, int, func() error, error) {
	fd, name, err := openUtun()
	if err != nil {
		return "", 0, nil, fmt.Errorf("utun: %w", err)
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return "", 0, nil, errors.Join(err, unix.Close(fd))
	}
	return name, iface.Index, func() error { return unix.Close(fd) }, nil
}

func openUtun() (fd int, name string, err error) {
	syscall.ForkLock.RLock()
	fd, err = unix.Socket(unix.AF_SYSTEM, unix.SOCK_DGRAM, 2) // SYSPROTO_CONTROL
	if err == nil {
		unix.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return -1, "", err
	}
	info := unix.CtlInfo{}
	copy(info.Name[:], "com.apple.net.utun_control")
	if err = unix.IoctlCtlInfo(fd, &info); err == nil {
		err = unix.Connect(fd, &unix.SockaddrCtl{ID: info.Id})
	}
	if err == nil {
		name, err = unix.GetsockoptString(fd, 2, 2) // UTUN_OPT_IFNAME
	}
	if err != nil {
		return -1, "", errors.Join(err, unix.Close(fd))
	}
	return fd, name, nil
}
