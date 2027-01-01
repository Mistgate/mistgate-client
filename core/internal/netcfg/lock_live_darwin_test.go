package netcfg

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// The real routes of the Mac. These close its network for seconds, so they run only from .github/macos-routes.sh, on CI. The
// halves go with the process, whatever becomes of it: no timer is needed to open the network again.
func liveRoutes(t *testing.T, mode string) Uplink {
	if os.Getenv("MISTGATE_ROUTES_LIVE") != mode {
		t.Skip("closes the network of this machine")
	}
	if os.Geteuid() != 0 {
		t.Fatal("needs root")
	}
	u, err := PhysicalUplink(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Both sides of 128, for each half is a route of its own.
var liveServers = []string{"1.1.1.1:53", "208.67.222.222:53"}

var liveQuery = []byte("\x12\x34\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x07example\x03com\x00\x00\x01\x00\x01")

// asks: a new connection gets an answer; with an uplink the socket is bound to it, as the service's are.
func asks(network, server string, u *Uplink) bool {
	d := net.Dialer{Timeout: 1500 * time.Millisecond}
	if u != nil {
		d.Control = u.Control
	}
	for range 2 {
		c, err := d.Dial(network, server)
		if err != nil {
			continue
		}
		_ = c.SetDeadline(time.Now().Add(1500 * time.Millisecond))
		query := liveQuery
		if network == "tcp4" {
			query = append([]byte{0, byte(len(liveQuery))}, liveQuery...)
		}
		_, err = c.Write(query)
		if err == nil {
			_, err = c.Read(make([]byte, 600))
		}
		_ = c.Close()
		if err == nil {
			return true
		}
	}
	return false
}

func wantRoutes(t *testing.T, when string, u Uplink, others bool) {
	t.Helper()
	var wg sync.WaitGroup
	for _, server := range liveServers {
		for _, network := range []string{"tcp4", "udp4"} {
			wg.Go(func() {
				if !asks(network, server, &u) {
					t.Errorf("%s: the service does not reach %s by %s", when, server, network)
				}
			})
			wg.Go(func() {
				if got := asks(network, server, nil); got != others {
					t.Errorf("%s: another program reaches %s by %s: %v, want %v", when, server, network, got, others)
				}
			})
		}
	}
	wg.Wait()
}

func command(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v: %s", args, err, out)
	}
	return string(out)
}

// wayTo names the interface that a program's packet to addr leaves by.
func wayTo(t *testing.T, addr string) string {
	t.Helper()
	for line := range strings.Lines(command(t, "/sbin/route", "-n", "get", addr)) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "interface: "); ok {
			return name
		}
	}
	return ""
}

func beside(t *testing.T) map[lockRoute]lockVia {
	t.Helper()
	have, err := darwinRoutes.besideHalves()
	if err != nil {
		t.Fatal(err)
	}
	return have
}

func wantNothingOfOurs(t *testing.T, when string) {
	t.Helper()
	for r, v := range beside(t) {
		if v.ours {
			t.Errorf("%s: %v is still there by %v", when, r, v)
		}
	}
}

func mustClose(t *testing.T, u Uplink, lan bool) *RouteLock {
	t.Helper()
	l, err := CloseRoutes(context.Background(), u, lan)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	if err := l.Check(); err != nil {
		t.Error(err)
	}
	return l
}

func TestRoutesLiveCloseAndOpen(t *testing.T) {
	u := liveRoutes(t, "run")
	wantRoutes(t, "before", u, true)
	// the tunnel's own connection is open when the network closes, and has to live on
	d := net.Dialer{Timeout: 3 * time.Second, Control: u.Control}
	var open []net.Conn
	for _, server := range liveServers {
		c, err := d.Dial("tcp4", server)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		open = append(open, c)
	}
	goOn := func(when string) {
		t.Helper()
		for i, c := range open {
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			_, err := c.Write(append([]byte{0, byte(len(liveQuery))}, liveQuery...))
			size := make([]byte, 2)
			if err == nil {
				_, err = io.ReadFull(c, size)
			}
			if err == nil { // whole, or the rest of it would pass for the next answer
				_, err = io.ReadFull(c, make([]byte, int(size[0])<<8|int(size[1])))
			}
			if err != nil {
				t.Errorf("%s: the open connection to %s: %v", when, liveServers[i], err)
			}
		}
	}
	// one after another: a server closes a connection that is idle for long
	goOn("before")
	l := mustClose(t, u, false)
	goOn("closed")
	// the network goes and comes back, and the way out with it
	if err := errors.Join(l.Update(context.Background(), Uplink{}), l.Update(context.Background(), u)); err != nil {
		t.Error(err)
	}
	goOn("the network came back")
	if err := l.Close(); err != nil {
		t.Error(err)
	}
	goOn("opened")

	l = mustClose(t, u, false)
	wantRoutes(t, "closed", u, false)
	if err := l.Close(); err != nil {
		t.Error(err)
	}
	wantRoutes(t, "opened", u, true)
	wantNothingOfOurs(t, "opened")
}

// A private network behind the router: reachable with "allow the local network", as with no lock at all, and not without.
func TestRoutesLiveLAN(t *testing.T) {
	u := liveRoutes(t, "run")
	behind := []string{"10.20.1.1", "172.20.1.1", "192.168.222.1"}
	var open []string
	for _, a := range behind {
		open = append(open, wayTo(t, a))
	}
	l := mustClose(t, u, true)
	for _, on := range []bool{true, false, true} {
		if err := errors.Join(l.SetLAN(context.Background(), on), l.Check()); err != nil {
			t.Error(err)
		}
		for i, a := range behind {
			want := l.name
			if on {
				want = open[i]
			}
			if got := wayTo(t, a); got != want {
				t.Errorf("allowed: %v, %s goes by %q, want %q", on, a, got, want)
			}
		}
		if got := wayTo(t, "1.1.1.1"); got != l.name {
			t.Errorf("allowed: %v, the internet goes by %q", on, got)
		}
	}
	// what is on the link itself is as it was
	if _, gateway, ok := u.Primary4(); !ok || wayTo(t, gateway) != u.v4.interfaceName {
		t.Errorf("the router is not on its own link any more")
	}
}

// A neighbour on the link is asked for directly, not by way of the router, and so is the router itself.
func TestRoutesLiveNeighbours(t *testing.T) {
	u := liveRoutes(t, "run")
	dev, gateway, _ := u.Primary4()
	iface, err := net.InterfaceByName(dev)
	if err != nil {
		t.Fatal(err)
	}
	addrs, err := iface.Addrs()
	if err != nil {
		t.Fatal(err)
	}
	var link netip.Prefix
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Contains(netip.MustParseAddr(gateway)) {
			link = p
		}
	}
	if !link.IsValid() || link.Bits() > 24 || link.Addr().As4()[0] < 128 {
		t.Fatalf("the network %s is not one that shows the fault", link)
	}
	next := byte(200)
	direct := func(when string) {
		t.Helper()
		for _, control := range []func(string, string, syscall.RawConn) error{nil, u.Control} {
			next++
			a := link.Addr().As4()
			a[3] = next
			to := netip.AddrFrom4(a).String()
			_ = exec.Command("/usr/sbin/arp", "-d", to).Run()
			c, err := (&net.Dialer{Control: control}).Dial("udp4", to+":9")
			if err != nil {
				t.Errorf("%s: %v", when, err)
				continue
			}
			_, _ = c.Write([]byte("x"))
			_ = c.Close()
			time.Sleep(300 * time.Millisecond)
			if out, _ := exec.Command("/usr/sbin/arp", "-n", to).CombinedOutput(); !strings.Contains(string(out), "incomplete") {
				t.Errorf("%s, bound %v: nobody asked the link for %s: %s", when, control != nil, to, out)
			}
		}
	}
	direct("before")
	_ = mustClose(t, u, false)
	direct("closed")
	command(t, "/usr/sbin/arp", "-d", gateway)
	wantRoutes(t, "the router had to be found again", u, false)
}

func TestRoutesLiveOthersRoutes(t *testing.T) {
	u := liveRoutes(t, "run")
	name, _, closeFD, err := openLockDevice()
	if err != nil {
		t.Fatal(err)
	}
	defer closeFD()
	command(t, "/sbin/ifconfig", name, "inet", "198.18.0.20", "198.18.0.20", "netmask", "255.255.255.255", "up")
	for _, half := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		command(t, "/sbin/route", "-n", "add", "-inet", half, "-interface", name)
		if l, err := CloseRoutes(context.Background(), u, true); !errors.Is(err, ErrRouteTaken) || l != nil {
			t.Errorf("%s is of another VPN: %v", half, err)
		}
		far := netip.MustParsePrefix(half).Addr().Next().String()
		if half == "128.0.0.0/1" {
			far = "208.67.222.222"
		}
		if got := wayTo(t, far); got != name {
			t.Errorf("the other VPN's %s goes by %q now", half, got)
		}
		wantNothingOfOurs(t, "refused")
		command(t, "/sbin/route", "-n", "delete", "-inet", half, "-interface", name)
	}

	// a route of the interface that looks as ours do
	dev, gateway, _ := u.Primary4()
	command(t, "/sbin/route", "-n", "add", "-inet", "-ifscope", dev, "-net", "0.0.0.0/0", gateway)
	defer exec.Command("/sbin/route", "-n", "delete", "-inet", "-ifscope", dev, "-net", "0.0.0.0/0", gateway).Run()
	theirs := lockRoute{lockWays[0], true, u.v4.index}
	l := mustClose(t, u, false)
	wantRoutes(t, "beside a route of another program", u, false)
	if err := l.Close(); err != nil {
		t.Error(err)
	}
	if v, there := beside(t)[theirs]; !there || v.ours {
		t.Errorf("another program's route of the interface: there %v, %v", there, v)
	}
	wantNothingOfOurs(t, "closed beside a route of another program")
}

// Not a test by itself: the service that TestRoutesLiveKilled kills.
func TestRoutesLiveVictim(t *testing.T) {
	u := liveRoutes(t, "victim")
	if _, err := CloseRoutes(context.Background(), u, true); err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("holding\n")
	time.Sleep(30 * time.Second)
}

func TestRoutesLiveKilled(t *testing.T) {
	u := liveRoutes(t, "run")
	for _, next := range []string{"sweep", "lock"} {
		victim := exec.Command(os.Args[0], "-test.run", "^TestRoutesLiveVictim$")
		victim.Env = append(os.Environ(), "MISTGATE_ROUTES_LIVE=victim")
		out, err := victim.StdoutPipe()
		if err == nil {
			err = victim.Start()
		}
		if err != nil {
			t.Fatal(err)
		}
		line, _ := bufio.NewReader(out).ReadString('\n')
		held := wayTo(t, "1.1.1.1")
		_ = victim.Process.Kill()
		_ = victim.Wait()
		if line != "holding\n" || !strings.HasPrefix(held, "utun") {
			t.Fatalf("the service did not hold: %q, the way is %q", line, held)
		}
		// the halves went with it; its routes of the interface did not, and do no harm on the same network
		wantRoutes(t, "killed", u, true)
		left := 0
		for _, v := range beside(t) {
			if v.ours {
				left++
			}
		}
		if left < 4 {
			t.Errorf("%d routes are left: this test proves nothing", left)
		}
		other := []string{"-inet", "-ifscope", "lo0", "-net", "0.0.0.0/0", "127.0.0.1"}
		command(t, append([]string{"/sbin/route", "-n", "add"}, other...)...)
		t.Cleanup(func() { _ = exec.Command("/sbin/route", append([]string{"-n", "delete"}, other...)...).Run() })
		if next == "sweep" {
			if err := SweepRoutes(context.Background()); err != nil {
				t.Error(err)
			}
		} else {
			l := mustClose(t, u, false)
			if got := wayTo(t, "10.20.1.1"); got != l.name {
				t.Errorf("a private range that the dead one opened goes by %q", got)
			}
			wantRoutes(t, "closed after a dead one", u, false)
			if err := l.Close(); err != nil {
				t.Error(err)
			}
		}
		wantNothingOfOurs(t, next)
		lo, err := net.InterfaceByName("lo0")
		if err != nil {
			t.Fatal(err)
		}
		if _, there := beside(t)[lockRoute{lockWays[0], true, lo.Index}]; !there {
			t.Errorf("%s: another program's route of the same look is gone", next)
		}
		command(t, append([]string{"/sbin/route", "-n", "delete"}, other...)...)
	}
}

// The physical network changes: no connection of another program comes through at any moment, and the service follows.
func TestRoutesLiveNetworkChange(t *testing.T) {
	u := liveRoutes(t, "run")
	command(t, "/sbin/ifconfig", "feth77", "create")
	defer exec.Command("/sbin/ifconfig", "feth77", "destroy").Run()
	command(t, "/sbin/ifconfig", "feth78", "create")
	defer exec.Command("/sbin/ifconfig", "feth78", "destroy").Run()
	command(t, "/sbin/ifconfig", "feth77", "peer", "feth78")
	command(t, "/sbin/ifconfig", "feth78", "up")
	command(t, "/sbin/ifconfig", "feth77", "inet", "10.77.0.1", "netmask", "255.255.255.0", "up")
	command(t, "/sbin/ifconfig", "feth77", "inet6", "fe80::77", "prefixlen", "64")
	iface, err := net.InterfaceByName("feth77")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := Uplink{v4: uplinkFamily{index: iface.Index, interfaceName: "feth77", gateway: "10.77.0.2"}, v6: uplinkFamily{index: iface.Index, interfaceName: "feth77", gateway: "fe80::2"}}

	l := mustClose(t, u, false)
	stop := make(chan struct{})
	var through, tries atomic.Int64
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, server := range liveServers {
					// what counts is the address the system gives the socket: it is that of the way out
					c, err := net.Dial("udp4", server)
					if err != nil {
						continue
					}
					tries.Add(1)
					if a := c.LocalAddr().(*net.UDPAddr).IP.String(); a != "198.18.0.9" {
						through.Add(1)
						t.Errorf("open: a socket to %s goes out from %s", server, a)
					}
					_ = c.Close()
				}
			}
		})
	}
	for range 5 {
		for _, to := range []Uplink{elsewhere, {}, u} {
			if err := errors.Join(l.Update(context.Background(), to), l.Check()); err != nil {
				t.Error(err)
			}
		}
	}
	close(stop)
	wg.Wait()
	if through.Load() != 0 || tries.Load() < 100 {
		t.Errorf("%d of %d tries found the network open", through.Load(), tries.Load())
	}
	wantRoutes(t, "back on the first network", u, false)
}

// liveTunnel is the tunnel as the engine sets it, without its DNS, and with a reader that tells where packets are for.
func liveTunnel(t *testing.T) (sees func(addr string) bool, closeTunnel func() error) {
	t.Helper()
	fd, name, err := openUtun()
	if err != nil {
		t.Fatal(err)
	}
	_ = unix.SetNonblock(fd, true)
	closeTunnel, err = configureTunnel(context.Background(), name, []netip.Addr{netip.MustParseAddr("1.1.1.1")}, func() error { return unix.Close(fd) },
		runDarwinCommand, func() func(netip.Prefix) (int, error) { return cachedRouteOwner(routeTable) }, net.InterfaceByName,
		func(context.Context, string, []netip.Addr) (func() error, error) {
			return func() error { return nil }, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeTunnel() })
	sent := 0
	return func(addr string) bool {
		want := netip.MustParseAddr(addr)
		buf := make([]byte, 2000)
		// Each packet has words of its own: one that an earlier call left in the queue says nothing of the routes now.
		first, next := sent, time.Time{}
		mark := func(n int) []byte { return fmt.Appendf(nil, "mistgate packet %d.", n) }
		var said error    // of the last packet
		read, old := 0, 0 // all packets, and those to this address from before: a long queue is not a wrong route
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			// Far fewer are sent than can be read. The system hands the packets over slowly, and all its programs send into the
			// tunnel: with a packet for each look at the queue it only grew, and the next address was not seen in its time.
			if !time.Now().Before(next) {
				next = time.Now().Add(100 * time.Millisecond)
				c, err := net.Dial("udp", net.JoinHostPort(addr, "9"))
				if err == nil {
					if _, err = c.Write(mark(sent)); err == nil {
						sent++
					}
					_ = c.Close()
				}
				said = err
			}
			n, err := unix.Read(fd, buf)
			if err != nil || n < 24 {
				_, _ = unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 5)
				continue
			}
			read++
			var to netip.Addr
			if packet := buf[4:n]; packet[0]>>4 == 4 {
				to = netip.AddrFrom4([4]byte(packet[16:20]))
			} else if n >= 44 {
				to = netip.AddrFrom16([16]byte(packet[24:40]))
			}
			for k := first; to == want && k < sent; k++ {
				if bytes.HasSuffix(buf[:n], mark(k)) {
					return true
				}
			}
			if to == want {
				old++
			}
		}
		t.Logf("%s was not seen in %s: %d packets sent, the last one: %v; %d read, %d of them to it from before; the tunnel's routes: %v",
			addr, name, sent-first, said, read, old, CheckTunnelRoutes(name))
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		family := "-inet"
		if want.Is6() {
			family = "-inet6"
		}
		for _, args := range [][]string{{"/sbin/route", "-n", "get", family, addr}, {"/usr/sbin/netstat", "-rn", "-f", family[1:]}, {"/sbin/ifconfig", name}} {
			out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
			t.Logf("%v: %v\n%s", args, err, out)
		}
		return false
	}, closeTunnel
}

// The lock and the tunnel come and go in any order. With a tunnel everything of other programs is in it, lock or no lock.
func TestRoutesLiveLockAndTunnel(t *testing.T) {
	u := liveRoutes(t, "run")
	var lock *RouteLock
	var sees func(string) bool
	var closeTunnel func() error
	for i, step := range strings.Fields("+lock +tunnel -tunnel +tunnel -lock +lock -tunnel -lock +tunnel +lock -lock -tunnel") {
		var err error
		switch step {
		case "+lock":
			lock = mustClose(t, u, false)
		case "-lock":
			err, lock = lock.Close(), nil
		case "+tunnel":
			sees, closeTunnel = liveTunnel(t)
		case "-tunnel":
			err, sees = closeTunnel(), nil
		}
		if err != nil {
			t.Errorf("%d %s: %v", i, step, err)
		}
		if lock != nil {
			if err := lock.Check(); err != nil {
				t.Errorf("%d %s: %v", i, step, err)
			}
		}
		if sees == nil {
			wantRoutes(t, step, u, lock == nil)
			continue
		}
		for _, addr := range []string{"8.8.8.8", "10.20.1.1", "128.1.1.1", "172.20.1.1", "208.67.222.222", "2001:4860:4860::8888", "8001::1", "fd00:20::1"} {
			if !sees(addr) {
				t.Errorf("%d %s: a packet to %s is not in the tunnel", i, step, addr)
			}
		}
		for _, server := range liveServers {
			if !asks("tcp4", server, &u) || !asks("udp4", server, &u) {
				t.Errorf("%d %s: the service does not reach %s", i, step, server)
			}
		}
	}
	wantNothingOfOurs(t, "the end")
}
