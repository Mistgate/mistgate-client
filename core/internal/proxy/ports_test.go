package proxy

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// freePorts are ports nobody has.
func freePorts(t *testing.T, n int) []int {
	t.Helper()
	ports := make([]int, n)
	for i := range ports {
		ln, port := hold(t, "127.0.0.1")
		defer ln.Close()
		ports[i] = port
	}
	return ports
}

var nextPort atomic.Int32

func init() { nextPort.Store(rand.Int32N(22000)) }

// somePort is a port for a test to try. Not one from the system (":0"): it gives them out one after another, so that the one
// above, where FreePort looks next, goes to whoever asks at that moment, in any other process. These are below what the
// system gives out unless it is set otherwise, and at least ten apart: what FreePort finds above one of them is no other one here. One after
// another they go over the whole range, since Windows may keep a thousand in a row.
func somePort() int { return 10000 + int(nextPort.Add(7010)%22000) }

// hold is another program's listener.
func hold(t *testing.T, host string) (net.Listener, int) {
	t.Helper()
	for range 100 {
		port := somePort()
		// Windows gives the loopback's port though another program has it on every address, where the proxy then finds it taken
		all, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
		if err != nil {
			continue
		}
		_ = all.Close()
		if ln, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port))); err == nil {
			t.Cleanup(func() { _ = ln.Close() })
			return ln, port
		}
	}
	t.Fatal("no free port")
	return nil, 0
}

func (h *harness) at(socksPort, httpPort int, lan bool) State {
	h.t.Helper()
	h.setSettings(settings.Settings{Proxy: true, ProxyLAN: lan, ProxySocksPort: socksPort, ProxyHTTPPort: httpPort})
	h.p.Reload()
	return h.p.State()
}

func answers(port int) bool {
	c, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err == nil {
		_ = c.Close()
	}
	return err == nil
}

func (h *harness) works(t *testing.T, socksPort int) net.Conn {
	t.Helper()
	c, _, _ := socksOpen(t, net.JoinHostPort("127.0.0.1", strconv.Itoa(socksPort)), []byte{0}, "", "")
	if socksRequest(t, c, 1, "example.com", 443) != 0 {
		t.Fatal("no tunnel")
	}
	return c
}

func TestABusyPortStopsOnlyItsOwnProxy(t *testing.T) {
	blocker, busy := hold(t, "127.0.0.1")
	free := freePorts(t, 1)[0]
	h := newHarness(t)
	if state := h.at(free, busy, false); state.SocksError != "" || state.HTTPError != portBusy || state.HTTPPort != busy {
		t.Fatalf("HTTP busy: %+v", state)
	}
	c := h.works(t, free)
	h.p.Reload() // still busy: tried again, and the other one's connections stay
	if state := h.p.State(); state.HTTPError != portBusy {
		t.Fatalf("still busy: %+v", state)
	}
	echoes(t, c, "alive")
	_ = blocker.Close()
	h.p.Reload()
	if state := h.p.State(); state.HTTPError != "" || !answers(busy) {
		t.Fatalf("after the port was freed: %+v", state)
	}
	echoes(t, c, "alive")

	_, busy = hold(t, "127.0.0.1")
	h, free = newHarness(t), freePorts(t, 1)[0]
	if state := h.at(busy, free, false); state.SocksError != portBusy || state.HTTPError != "" || !answers(free) {
		t.Fatalf("SOCKS busy: %+v", state)
	}
}

func TestAPortIsChangedAlone(t *testing.T) {
	ports := freePorts(t, 3)
	h := newHarness(t)
	h.at(ports[0], ports[1], false)
	c := h.works(t, ports[0])
	if state := h.at(ports[0], ports[2], false); state.HTTPError != "" || state.HTTPPort != ports[2] {
		t.Fatalf("state = %+v", state)
	}
	if answers(ports[1]) || !answers(ports[2]) {
		t.Fatal("the HTTP proxy did not move")
	}
	echoes(t, c, "the SOCKS5 connection stays")
	// the two change places
	if state := h.at(ports[2], ports[0], false); state.SocksError+state.HTTPError != "" {
		t.Fatalf("swapped: %+v", state)
	}
	h.works(t, ports[2])
	closedSoon(t, c)
}

func TestFreePortIsForTheOneThatFailed(t *testing.T) {
	_, busy := hold(t, "127.0.0.1")
	free := freePorts(t, 1)[0]
	h := newHarness(t)
	h.at(free, busy, false)
	setting, port, ok := h.p.FreePort("http")
	if !ok || setting != "proxy_http_port" || port < 1024 || port > 65535 || port == busy || port == free {
		t.Fatalf("FreePort(http) = %q, %d, %v", setting, port, ok)
	}
	if state := h.at(free, port, false); state.HTTPError != "" {
		t.Fatalf("the port it found is no good: %+v", state)
	}
	if setting, port, ok := h.p.FreePort("socks"); !ok || setting != "proxy_socks_port" || port != 0 {
		t.Fatalf("a proxy that works was given %q, %d, %v", setting, port, ok)
	}
	if _, _, ok := h.p.FreePort("ftp"); ok {
		t.Fatal("ftp")
	}
}

// The next port up may be the other proxy's, though that one does not listen now either.
func TestFreePortLeavesTheOtherProxysPort(t *testing.T) {
	var first net.Listener
	busy := 0
	for busy == 0 { // a port with a free neighbour
		ln, port := hold(t, "127.0.0.1")
		if port < 65000 && !answers(port+1) {
			if next, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port+1))); err == nil {
				first, busy = next, port
				continue
			}
		}
		_ = ln.Close()
	}
	defer first.Close()
	h := newHarness(t)
	if state := h.at(busy+1, busy, false); state.SocksError != portBusy || state.HTTPError != portBusy {
		t.Fatalf("state = %+v", state)
	}
	_ = first.Close() // free by now, and still the SOCKS5 proxy's
	if _, port, _ := h.p.FreePort("http"); port == busy+1 || port == 0 {
		t.Fatalf("FreePort(http) = %d, the other proxy's is %d", port, busy+1)
	}
}

func (h *harness) lastRule() []int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fwCalls[len(h.fwCalls)-1]
}

func TestTheFirewallRuleFollowsThePortsOnTheHomeNetwork(t *testing.T) {
	ports := freePorts(t, 3)
	_, busy := hold(t, "0.0.0.0")
	h := newHarness(t)
	h.at(ports[0], ports[1], true)
	if got := h.lastRule(); !slices.Equal(got, ports[:2]) {
		t.Fatalf("rule = %v, want %v", got, ports[:2])
	}
	h.at(ports[2], ports[1], true)
	if got, want := h.lastRule(), []int{ports[2], ports[1]}; !slices.Equal(got, want) {
		t.Fatalf("after the change: rule = %v, want %v", got, want)
	}
	// the port of a proxy that does not listen is not opened
	h.at(ports[2], busy, true)
	if got := h.lastRule(); !slices.Equal(got, ports[2:]) {
		t.Fatalf("one does not listen: rule = %v", got)
	}
	// a rule that could not be set is set by the next Reload, though the ports are the same
	h.mu.Lock()
	h.fwErr = errors.New("no")
	h.mu.Unlock()
	h.at(ports[2], ports[1], true)
	h.mu.Lock()
	h.fwErr = nil
	n := len(h.fwCalls)
	h.mu.Unlock()
	h.p.Reload()
	if h.p.Reload(); len(h.fwCalls) != n+1 {
		t.Fatalf("%d calls after a failure, want 1", len(h.fwCalls)-n)
	}
	// this PC only: nothing is open
	h.at(ports[2], ports[1], false)
	if got := h.lastRule(); got != nil {
		t.Fatalf("home network off: rule = %v", got)
	}
	h.at(ports[2], ports[1], true)
	h.p.Close()
	if got := h.lastRule(); got != nil {
		t.Fatalf("Close left the rule %v", got)
	}
}

// A rule that could not be set is tried again by itself, later each time, until it is right; not after Close.
func TestTheFirewallRuleIsTriedAgain(t *testing.T) {
	calls := func(h *harness) int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.fwCalls) }
	fails := func(h *harness, err error) { h.mu.Lock(); defer h.mu.Unlock(); h.fwErr = err }
	h := newHarness(t)
	h.p.fwAgain = 20 * time.Millisecond
	fails(h, errors.New("no"))
	begin := time.Now()
	h.p.Reload()
	for deadline := begin.Add(5 * time.Second); calls(h) < 4; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d calls", calls(h))
		}
	}
	if took := time.Since(begin); took < 140*time.Millisecond { // 20, 40 and 80
		t.Errorf("three tries more in %v", took)
	}
	h.mu.Lock()
	h.fwErr = nil
	n := len(h.fwCalls)
	h.mu.Unlock()
	for deadline := time.Now().Add(5 * time.Second); calls(h) == n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not tried after that")
		}
	}
	h.p.ctl.Lock()
	wait := h.p.fwWait
	h.p.ctl.Unlock()
	if time.Sleep(100 * time.Millisecond); calls(h) != n+1 || wait != 0 {
		t.Errorf("%d calls after it was right, the next failure would wait from %v", calls(h)-n-1, wait)
	}

	h = newHarness(t)
	h.p.fwAgain = time.Hour
	fails(h, errors.New("no"))
	h.p.Reload()
	h.p.Reload()
	wait = h.p.fwWait        // the timer is far
	if wait != h.p.fwAgain { // each change of the settings would make the tries rarer
		t.Errorf("%v until the next try after two changes of the settings", wait)
	}
	h.p.fwAgain = 20 * time.Millisecond
	h.p.Reload()
	h.p.Close()
	n = calls(h)
	if time.Sleep(100 * time.Millisecond); calls(h) != n {
		t.Error("tried after Close")
	}
}

// A try of the timer that hangs gives way to the person and to the stop of the service.
func TestATryOfTheFirewallRuleGivesWay(t *testing.T) {
	for name, do := range map[string]func(*Proxy){
		"Reload": (*Proxy).Reload, "Close": (*Proxy).Close,
		"NewPassword": func(p *Proxy) { _, _ = p.NewPassword() }, "FreePort": func(p *Proxy) { p.FreePort("socks") },
	} {
		h := newHarness(t)
		h.p.fwAgain = time.Millisecond
		h.fwErr = errors.New("no")
		h.p.Reload()
		began, gone := make(chan struct{}), make(chan struct{})
		var once sync.Once
		h.mu.Lock()
		h.fwStuck = func(ctx context.Context) error {
			hangs := false
			once.Do(func() { hangs = true })
			if !hangs {
				return nil
			}
			close(began)
			select {
			case <-ctx.Done():
				close(gone)
			case <-time.After(5 * time.Second):
			}
			return errors.New("no")
		}
		h.mu.Unlock()
		<-began
		do(h.p)
		select {
		case <-gone:
		default:
			t.Errorf("%s waited for the try to end by itself", name)
		}
	}
}

// One that comes for ctl just before the try begins, and gets it later, does not wait either; the next try is no later for it.
func TestATryOfTheFirewallRuleSeesWhoIsWaiting(t *testing.T) {
	h := newHarness(t)
	h.p.fwAgain = 20 * time.Millisecond
	ended := make(chan bool, 9)
	h.fwErr = errors.New("no")
	h.p.Reload()
	h.p.ctl.Lock()
	h.p.mu.Lock()
	h.p.waiting++ // as lock has it between the two mutexes
	h.p.mu.Unlock()
	h.mu.Lock()
	h.fwStuck = func(ctx context.Context) error {
		select {
		case ended <- ctx.Err() != nil:
		default:
		}
		return errors.New("no")
	}
	h.mu.Unlock()
	h.p.ctl.Unlock()
	for range 3 {
		if gaveWay := <-ended; !gaveWay {
			t.Fatal("the try goes on")
		}
	}
	h.p.ctl.Lock()
	defer h.p.ctl.Unlock()
	if h.p.fwWait != h.p.fwAgain {
		t.Errorf("%v until the next try, want %v", h.p.fwWait, h.p.fwAgain)
	}
}

// A try that has begun and waits for its turn while the service stops does not put the rule back.
func TestATryOfTheFirewallRuleAfterCloseDoesNothing(t *testing.T) {
	h := newHarness(t)
	h.p.fwAgain = 20 * time.Millisecond
	h.fwErr = errors.New("no")
	h.p.Reload()
	h.p.ctl.Lock() // as Close has it
	for began := false; !began; time.Sleep(time.Millisecond) {
		h.p.mu.Lock()
		began = h.p.fwStop != nil
		h.p.closed = began
		h.p.mu.Unlock()
	}
	h.mu.Lock()
	n := len(h.fwCalls)
	h.mu.Unlock()
	h.p.ctl.Unlock()
	time.Sleep(50 * time.Millisecond)
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.fwCalls) != n {
		t.Error("the rule was set after the stop")
	}
}

// Everything at once, for the race detector and for a lock that is never given back. Nothing listens in the end.
func TestThePortsChangeFromManySidesAtOnce(t *testing.T) {
	h, ports := newHarness(t), freePorts(t, 3)
	_, busy := hold(t, "127.0.0.1")
	h.at(ports[0], ports[1], false)
	var all sync.WaitGroup
	for i := range 8 {
		all.Go(func() {
			for n := range 10 {
				h.at([]int{ports[0], ports[2], busy}[(i+n)%3], ports[1], false)
				h.p.FreePort("socks")
				_, _ = h.p.NewPassword() // the disk may refuse, with this many at one file: not what this test is about
			}
		})
	}
	done := make(chan struct{})
	all.Go(func() { time.Sleep(50 * time.Millisecond); h.p.Close() }) // in the middle of it
	go func() { all.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("stuck")
	}
	h.at(ports[1], ports[2], false)
	for _, port := range ports {
		if answers(port) {
			t.Errorf("port %d listens after the end", port)
		}
	}
}

// Between the saving of a new port and Reload nothing is known of that port: the old one's reason is not the new one's.
func TestTheOldPortsReasonIsNotGivenForTheNewPort(t *testing.T) {
	h, free := newHarness(t), freePorts(t, 2)
	_, busy := hold(t, "127.0.0.1")
	if state := h.at(free[0], busy, false); state.HTTPError != portBusy {
		t.Fatalf("%+v", state)
	}
	h.setSettings(settings.Settings{Proxy: true, ProxySocksPort: free[0], ProxyHTTPPort: free[1]})
	if state := h.p.State(); state.HTTPPort != free[1] || state.HTTPError != "" {
		t.Fatalf("%+v", state)
	}
}
