package netcfg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

// fakeKernel keeps routes as macOS does: a scoped one beside an unscoped one of the same prefix, and a device's with the device.
type fakeKernel struct {
	deadBy int // the flag that is turned over in a dead route; 0: RTF_REJECT
	t      *testing.T
	routes map[lockRoute]lockVia
	log    []string
	failAt int // the command of this number fails; 0: none
	after  func()
}

var fakeNames = map[int]string{7: "en0", 8: "en1", 41: "utun41", 99: "utun99"}

func (k *fakeKernel) system() routeSystem {
	return routeSystem{k.run, k.table, func(i int) string { return fakeNames[i] }, func() (string, int, func() error, error) {
		return "utun41", 41, func() error { k.drop(41); return nil }, nil
	}}
}

func (k *fakeKernel) drop(index int) {
	maps.DeleteFunc(k.routes, func(_ lockRoute, v lockVia) bool { return v.index == index })
}

func (k *fakeKernel) run(_ context.Context, path string, args ...string) error {
	k.log = append(k.log, strings.Join(args, " "))
	if len(k.log) == k.failAt {
		return errors.New("injected")
	}
	if path == "/sbin/ifconfig" {
		return nil
	}
	var r lockRoute
	var via lockVia
	dev := ""
	for i := 3; i < len(args); i++ {
		switch args[i] {
		case "-proto2":
			via.ours = true
		case "-ifscope":
			i++
			r.scoped, dev = true, args[i]
		case "-interface":
			i++
			dev = args[i]
		case "-net":
		default:
			if p, err := netip.ParsePrefix(args[i]); err == nil {
				r.prefix = p
			} else {
				via.gateway, _, _ = strings.Cut(args[i], "%")
			}
		}
	}
	for index, name := range fakeNames {
		if name == dev || dev == "" && name == "en"+map[bool]string{true: "1", false: "0"}[strings.HasPrefix(via.gateway, "10.8.")] {
			via.index = index
		}
	}
	if r.scoped {
		r.index = via.index
	}
	_, there := k.routes[r]
	if there == (args[1] == "add") || !r.prefix.IsValid() || via.index == 0 {
		k.t.Errorf("%v: there already: %v", args, there)
		return errors.New("refused")
	}
	if args[1] == "add" {
		k.routes[r] = via
	} else {
		delete(k.routes, r)
	}
	if k.after != nil {
		k.after()
	}
	return nil
}

func (k *fakeKernel) table(family int) ([]route.Message, error) {
	addr := func(a netip.Addr) route.Addr {
		if a.Is4() {
			return &route.Inet4Addr{IP: a.As4()}
		}
		return &route.Inet6Addr{IP: a.As16()}
	}
	var out []route.Message
	for r, v := range k.routes {
		if r.prefix.Addr().Is4() != (family == unix.AF_INET) {
			continue
		}
		mask, _ := netip.AddrFromSlice(net.CIDRMask(r.prefix.Bits(), r.prefix.Addr().BitLen()))
		m := &route.RouteMessage{Index: v.index, Flags: unix.RTF_UP, Addrs: []route.Addr{addr(r.prefix.Addr()), &route.LinkAddr{Index: v.index}, addr(mask)}}
		if gw, err := netip.ParseAddr(v.gateway); err == nil {
			m.Addrs[1] = addr(gw)
			m.Flags |= unix.RTF_GATEWAY
		}
		if r.scoped {
			m.Flags |= unix.RTF_IFSCOPE
		}
		if v.ours {
			m.Flags |= unix.RTF_PROTO2
		}
		if v.dead {
			m.Flags ^= cmp.Or(k.deadBy, unix.RTF_REJECT)
		}
		out = append(out, m)
	}
	return out, nil
}

var (
	home   = Uplink{uplinkFamily{index: 7, interfaceName: "en0", gateway: "192.168.1.1"}, uplinkFamily{index: 7, interfaceName: "en0", gateway: "fe80::1"}}
	office = Uplink{v4: uplinkFamily{index: 8, interfaceName: "en1", gateway: "10.8.0.1"}}
	low    = netip.MustParsePrefix("0.0.0.0/1")
	high   = netip.MustParsePrefix("128.0.0.0/1")
	all4   = netip.MustParsePrefix("0.0.0.0/0")
	ten    = netip.MustParsePrefix("10.0.0.0/8")
)

func newKernel(t *testing.T) *fakeKernel {
	t.Cleanup(func() {
		if lockIndex.Load() != 0 {
			t.Errorf("the lock is still counted as there")
			lockIndex.Store(0)
		}
	})
	return &fakeKernel{t: t, routes: map[lockRoute]lockVia{}}
}

func TestRouteLockClosesAndOpens(t *testing.T) {
	k := newKernel(t)
	stranger := lockVia{index: 8, gateway: "10.8.0.9"}
	k.routes[lockRoute{all4, true, 8}] = stranger // of another interface, in nobody's way
	before := maps.Clone(k.routes)
	l, err := closeRoutes(context.Background(), home, true, k.system())
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Check(); err != nil {
		t.Error(err)
	}
	for _, half := range lockHalves {
		if k.routes[lockRoute{prefix: half}].index != 41 {
			t.Errorf("%s: %v", half, k.routes)
		}
	}
	for _, p := range lockWays {
		if k.routes[lockRoute{p, true, 7}].index != 7 {
			t.Errorf("%s: %v", p, k.routes)
		}
	}
	// a socket of the service must never meet the halves without a way out beside them
	scoped := slices.IndexFunc(k.log, func(s string) bool { return strings.Contains(s, "-ifscope en0 -net ::/0 fe80::1%en0") })
	half := slices.IndexFunc(k.log, func(s string) bool { return strings.Contains(s, "0.0.0.0/1 -interface utun41") })
	if scoped < 0 || half < scoped {
		t.Errorf("the order: %q", k.log)
	}
	if _, err := closeRoutes(context.Background(), home, true, k.system()); err == nil {
		t.Error("a second lock beside the first")
	}
	if err := l.Close(); err != nil || !maps.Equal(k.routes, before) {
		t.Errorf("%v, left: %v", err, k.routes)
	}
	if l.Check() == nil {
		t.Error("an open lock says that it is in its place")
	}
}

// Whatever step fails, the network is left as it was.
func TestRouteLockFailureLeavesNothing(t *testing.T) {
	steps := newKernel(t)
	l, err := closeRoutes(context.Background(), home, true, steps.system())
	if err != nil {
		t.Fatal(err)
	}
	total := len(steps.log)
	_ = l.Close()
	for n := 1; n <= total; n++ {
		k := newKernel(t)
		k.failAt = n
		if l, err := closeRoutes(context.Background(), home, true, k.system()); err == nil || l != nil || len(k.routes) != 0 {
			t.Errorf("%q failed: %v, left: %v", steps.log[n-1], err, k.routes)
		}
	}
}

func TestRouteLockAndOthersRoutes(t *testing.T) {
	for name, a := range map[string]struct {
		route  lockRoute
		via    lockVia
		closes bool
	}{
		"another VPN's lower half":      {lockRoute{prefix: low}, lockVia{index: 99}, false},
		"another VPN's upper half":      {lockRoute{prefix: high}, lockVia{index: 99}, false},
		"another way of the interface":  {lockRoute{all4, true, 7}, lockVia{index: 7, gateway: "192.168.1.9"}, false},
		"the same way of the interface": {lockRoute{all4, true, 7}, lockVia{index: 7, gateway: "192.168.1.1"}, true},
		"a private range":               {lockRoute{prefix: ten}, lockVia{index: 99}, true},
	} {
		t.Run(name, func(t *testing.T) {
			k := newKernel(t)
			k.routes[a.route] = a.via
			before := maps.Clone(k.routes)
			l, err := closeRoutes(context.Background(), home, true, k.system())
			if (err == nil) != a.closes || err != nil && !errors.Is(err, ErrRouteTaken) {
				t.Fatal(err)
			}
			if k.routes[a.route] != a.via {
				t.Errorf("touched: %v", k.routes[a.route])
			}
			if l != nil {
				if err := errors.Join(l.Check(), l.Update(context.Background(), home), l.Close()); err != nil {
					t.Error(err)
				}
			}
			if !maps.Equal(k.routes, before) {
				t.Errorf("left: %v", k.routes)
			}
		})
	}
}

// A service that was killed leaves the routes of the interface. The next one replaces them, with or without a lock.
func TestRouteLockAfterADeadOne(t *testing.T) {
	for _, closes := range []bool{true, false} {
		k := newKernel(t)
		if _, err := closeRoutes(context.Background(), home, true, k.system()); err != nil {
			t.Fatal(err)
		}
		k.drop(41)
		lockIndex.Store(0)
		stranger := lockRoute{all4, true, 8}
		k.routes[stranger] = lockVia{index: 8, gateway: "10.8.0.1"}
		if len(k.routes) != 7 {
			t.Fatalf("left by the dead one: %v", k.routes)
		}
		if closes {
			moved := home
			moved.v4.gateway = "192.168.7.1"
			l, err := closeRoutes(context.Background(), moved, false, k.system())
			if err != nil {
				t.Fatal(err)
			}
			if got := k.routes[lockRoute{all4, true, 7}].gateway; got != "192.168.7.1" {
				t.Errorf("the way out is through %s", got)
			}
			if _, there := k.routes[lockRoute{prefix: ten}]; there {
				t.Error("the private ranges of the dead one are still open")
			}
			if err := l.Close(); err != nil {
				t.Error(err)
			}
		} else if err := sweepRoutes(context.Background(), k.system()); err != nil {
			t.Error(err)
		}
		if len(k.routes) != 1 || k.routes[stranger].index != 8 {
			t.Errorf("left: %v", k.routes)
		}
	}
}

// The network changes, goes and comes back: the halves are there after every single command.
func TestRouteLockUpdateStaysClosed(t *testing.T) {
	k := newKernel(t)
	l, err := closeRoutes(context.Background(), home, true, k.system())
	if err != nil {
		t.Fatal(err)
	}
	k.after = func() {
		for _, half := range lockHalves {
			if k.routes[lockRoute{prefix: half}].index != 41 {
				t.Errorf("open at %s after %q", half, k.log[len(k.log)-1])
			}
		}
	}
	moved := home
	moved.v4.gateway = "192.168.7.1"
	for i, u := range []Uplink{moved, office, {}, office, home} {
		if err := errors.Join(l.Update(context.Background(), u), l.Check()); err != nil {
			t.Errorf("%d: %v", i, err)
		}
		want := 4
		for _, f := range []uplinkFamily{u.v4, u.v4, u.v4, u.v4, u.v6, u.v6} { // a default and the private ranges
			if f.index != 0 {
				want++
			}
		}
		if len(k.routes) != want {
			t.Errorf("%d: %d routes, want %d: %v", i, len(k.routes), want, k.routes)
		}
	}
	k.failAt = len(k.log) + 1
	if l.Update(context.Background(), office) == nil {
		t.Error("a failure was not told")
	}
	if err := errors.Join(l.Update(context.Background(), office), l.Check()); err != nil {
		t.Errorf("once more after a failure: %v", err)
	}
	for _, on := range []bool{false, true, false} {
		if err := l.SetLAN(context.Background(), on); err != nil {
			t.Error(err)
		}
		if _, there := k.routes[lockRoute{prefix: ten}]; there != on {
			t.Errorf("private ranges: %v, want %v", there, on)
		}
	}
	k.after = nil
	if err := l.Close(); err != nil || len(k.routes) != 0 {
		t.Errorf("%v, left: %v", err, k.routes)
	}
}

// A lock that is closed is out of the game: it neither sets routes again nor touches those of the next one.
func TestRouteLockClosedStaysClosed(t *testing.T) {
	k := newKernel(t)
	old, err := closeRoutes(context.Background(), home, true, k.system())
	if err != nil {
		t.Fatal(err)
	}
	k.failAt = len(k.log) + 1 // the first route that Close takes away
	if old.Close() == nil {
		t.Error("a route is left, and nobody was told")
	}
	if l, err := closeRoutes(context.Background(), home, true, k.system()); err == nil {
		t.Errorf("a new lock among the remains of the old one: %v", l)
	}
	if err := old.Close(); err != nil || len(k.routes) != 0 {
		t.Errorf("once more: %v, left: %v", err, k.routes)
	}
	if old.Update(context.Background(), office) == nil || old.SetLAN(context.Background(), true) == nil || len(k.routes) != 0 {
		t.Errorf("a closed lock sets routes: %v", k.routes)
	}
	l, err := closeRoutes(context.Background(), home, true, k.system())
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(old.Close(), l.Check()); err != nil {
		t.Errorf("the old lock closed beside the new one: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Error(err)
	}
}

// What is open though it should not be is as bad as what is gone.
func TestRouteLockCheckSeesAnOpenRange(t *testing.T) {
	k := newKernel(t)
	l, err := closeRoutes(context.Background(), home, true, k.system())
	if err != nil {
		t.Fatal(err)
	}
	old := k.routes[lockRoute{prefix: ten}]
	old.gateway = "192.168.7.1"
	k.routes[lockRoute{prefix: ten}] = old
	if l.Check() == nil {
		t.Error("a private range goes by a router that is gone")
	}
	k.failAt = len(k.log) + 1
	if l.SetLAN(context.Background(), false) == nil || l.Check() == nil {
		t.Error("a private range is still open, and the lock is whole")
	}
	if err := errors.Join(l.SetLAN(context.Background(), false), l.Check(), l.Close()); err != nil {
		t.Error(err)
	}
}

// A way out that carries nothing is no way out.
func TestRouteLockCheckSeesADeadRoute(t *testing.T) {
	k := newKernel(t)
	l, err := closeRoutes(context.Background(), home, true, k.system())
	if err != nil {
		t.Fatal(err)
	}
	for _, k.deadBy = range []int{unix.RTF_UP, unix.RTF_REJECT, unix.RTF_BLACKHOLE} {
		out := lockRoute{all4, true, 7}
		v := k.routes[out]
		v.dead = true
		k.routes[out] = v
		if l.Check() == nil {
			t.Errorf("the service's way out carries nothing (flag %#x), and the lock is whole", k.deadBy)
		}
		if err := errors.Join(l.Update(context.Background(), home), l.Check()); err != nil {
			t.Error(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Error(err)
	}
}

// A private range that another program has shut stays shut, and is no reason to leave the network open.
func TestRouteLockLeavesAShutRange(t *testing.T) {
	k := newKernel(t)
	shut := lockRoute{prefix: netip.MustParsePrefix("10.0.0.0/8")}
	k.routes[shut] = lockVia{index: 1, name: "lo0", gateway: "127.0.0.1", dead: true}
	l, err := closeRoutes(context.Background(), home, true, k.system())
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(l.Check(), l.Update(context.Background(), home), l.Close()); err != nil {
		t.Error(err)
	}
	if v := k.routes[shut]; !v.dead || v.ours || len(k.routes) != 1 {
		t.Errorf("left: %v", k.routes)
	}
}

// The cleaning at the start and a lock do not meet: it would take the new lock's ways out for those of a dead one.
func TestSweepAndLockDoNotMeet(t *testing.T) {
	k := newKernel(t)
	k.routes[lockRoute{all4, true, 7}] = lockVia{index: 7, gateway: "192.168.1.1", ours: true}
	met := false
	k.after = func() {
		k.after = nil
		l, err := closeRoutes(context.Background(), home, true, k.system())
		if met = err == nil; met {
			_ = l.Close()
		}
	}
	if err := sweepAlone(context.Background(), k.system()); err != nil || met || len(k.routes) != 0 {
		t.Errorf("%v, a lock in the middle: %v, left: %v", err, met, k.routes)
	}
	l, err := closeRoutes(context.Background(), home, true, k.system())
	if err != nil {
		t.Fatal(err)
	}
	if sweepAlone(context.Background(), k.system()) == nil || l.Check() != nil {
		t.Error("the cleaning went on under a lock")
	}
	_ = l.Close()
}

func TestRouteLockCheckSeesALoss(t *testing.T) {
	for _, lost := range []lockRoute{{prefix: low}, {prefix: high}, {all4, true, 7}, {prefix: ten}} {
		k := newKernel(t)
		l, err := closeRoutes(context.Background(), home, true, k.system())
		if err != nil {
			t.Fatal(err)
		}
		delete(k.routes, lost)
		if l.Check() == nil {
			t.Errorf("%s is gone, and the lock is whole", fmt.Sprint(lost))
		}
		_ = l.Close()
	}
}
