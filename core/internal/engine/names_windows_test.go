package engine

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/apernet/hysteria/core/v2/client"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/safe"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

var (
	firstHome  = netip.MustParseAddr("93.184.216.77")
	secondHome = netip.MustParseAddr("93.184.216.99")
)

type noClient struct{ client.Client }

func (noClient) Close() error { return nil }

// movingServer is an engine whose servers a.invalid and b.invalid answer at the addresses in alive, and a network whose
// resolver gives the address in dns. Nothing here leaves the test: the firewall, the resolver and the handshake are its own.
type movingServer struct {
	*Real
	rules *fakeRules

	mu    sync.Mutex
	dns   netip.Addr // invalid: no answer
	alive []netip.Addr
	tried []string // the addresses, as the attempts went to them
	asked int
	in    func() // called within the handshake
}

func newMovingServer(t *testing.T, killSwitch string) *movingServer {
	m := &movingServer{dns: firstHome, alive: []netip.Addr{firstHome}, rules: newFakeRules(t)}
	resolver, system, public, hysteria, path := ownResolver, askWindows, askPublic, startHysteria, safe.CachePath
	t.Cleanup(func() {
		ownResolver, askWindows, askPublic, startHysteria, safe.CachePath = resolver, system, public, hysteria, path
	})
	safe.CachePath = filepath.Join(t.TempDir(), "resolved-hosts.json")
	ownResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no resolver") // the answers come from askPublic, which is asked next
	}}
	askWindows = ownResolver
	askPublic = func(context.Context, string, func(netip.Addr) bool) ([]netip.Addr, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.asked++
		if !m.dns.IsValid() {
			return nil, errors.New("no address")
		}
		return []netip.Addr{m.dns}, nil
	}
	startHysteria = func(ctx context.Context, _ *profile.Hy2, endpoint netip.AddrPort) (client.Client, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.tried = append(m.tried, endpoint.Addr().String())
		if m.in != nil {
			m.in()
		}
		if slices.Contains(m.alive, endpoint.Addr()) {
			return noClient{}, nil
		}
		return nil, errors.New("silence")
	}
	configured := settings.Defaults()
	configured.KillSwitch, configured.RouteMode = killSwitch, "all"
	store, err := geo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var profiles []profile.Profile
	for _, id := range []string{"a", "b"} {
		profiles = append(profiles, profile.Profile{ID: id, Protocol: "hysteria2", Hy2: &profile.Hy2{Host: strings.ToUpper(id) + ".invalid", Port: 443}})
	}
	m.Real = NewReal(func() ([]profile.Profile, error) { return profiles, nil }, func() settings.Settings { return configured }, store)
	t.Cleanup(m.Stop)
	return m
}

// attempt is one held attempt; it says whether the server answered. It is called off right after the handshake, before
// there would be an adapter.
func (m *movingServer) attempt(t *testing.T, server string) bool {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answered := false
	_, err := m.Start(ctx, Target{Server: server, Hold: true}, func(step Step) {
		if step == StepTunnel {
			answered = true
			cancel()
		}
	})
	var failed *Failure
	if !answered && (!errors.As(err, &failed) || failed.Code != "no_server_answers") {
		t.Fatalf("the attempt ended with %v", err)
	}
	return answered
}

func (m *movingServer) went(t *testing.T, want ...netip.Addr) {
	t.Helper()
	var text []string
	for _, address := range want {
		text = append(text, address.String())
	}
	if !slices.Equal(m.tried, text) {
		t.Errorf("the attempts went to %v, want %v", m.tried, text)
	}
	m.tried = nil
}

func (m *movingServer) lives(dns netip.Addr, alive ...netip.Addr) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dns, m.alive, m.asked = dns, alive, 0
}

func TestAHeldNetworkFollowsAServerThatMoved(t *testing.T) {
	for _, killSwitch := range []string{"while", "always"} {
		t.Run(killSwitch, func(t *testing.T) {
			m := newMovingServer(t, killSwitch)
			if !m.attempt(t, "a") {
				t.Fatal("no first connection")
			}
			m.went(t, firstHome)
			m.lives(secondHome, secondHome)
			if m.attempt(t, "a") || m.asked != 0 {
				t.Errorf("the first attempt after the loss: the name was asked for %d times", m.asked)
			}
			if !m.attempt(t, "a") {
				t.Error("the second attempt did not find the server at its new address")
			}
			m.went(t, firstHome, secondHome)
			m.asked = 0
			if !m.attempt(t, "a") || m.asked != 0 {
				t.Errorf("the new address is not kept: asked %d times", m.asked)
			}
			if got, err := safeRemembered("a.invalid"); err != nil || got != secondHome {
				t.Errorf("written down for the next start: %v, %v", got, err)
			}
			if !slices.Equal(m.rules.history, []string{"closed"}) {
				t.Errorf("the network was not closed all along: %q", m.rules.history)
			}
		})
	}
}

// safeRemembered is the address the file has, as a start with every resolver silent would get it.
func safeRemembered(host string) (netip.Addr, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // nobody is asked
	found, err := safe.Fallback(ctx, host, notStub)
	if err != nil {
		return netip.Addr{}, err
	}
	return found[0], nil
}

func TestTheAddressThatWorkedOutlivesABadResolver(t *testing.T) {
	for _, killSwitch := range []string{"while", "always"} {
		for name, dns := range map[string]netip.Addr{"silent": {}, "lies": netip.MustParseAddr("93.184.216.1")} {
			t.Run(killSwitch+", "+name, func(t *testing.T) {
				m := newMovingServer(t, killSwitch)
				m.attempt(t, "a")
				m.went(t, firstHome)
				m.lives(dns) // the server is away, and the resolver is no help
				for range 4 {
					m.attempt(t, "a")
				}
				if m.asked != 2 {
					t.Errorf("the name was asked for %d times in 4 attempts, want every other one", m.asked)
				}
				m.lives(dns, firstHome) // it is back where it was
				if !m.attempt(t, "a") {
					t.Error("the address that worked was lost")
				}
				bad := dns
				if !bad.IsValid() {
					bad = firstHome
				}
				m.went(t, firstHome, bad, firstHome, bad, firstHome)
				if got, err := safeRemembered("a.invalid"); err != nil || got != firstHome {
					t.Errorf("written down for the next start: %v, %v", got, err)
				}
				if !slices.Equal(m.rules.history, []string{"closed"}) {
					t.Errorf("the network was not closed all along: %q", m.rules.history)
				}
			})
		}
	}
}

// A server that has never answered has no address worth going back to.
func TestANameThatNeverWorkedIsAskedForEachTime(t *testing.T) {
	m := newMovingServer(t, "always")
	m.lives(firstHome)
	m.attempt(t, "a")
	m.attempt(t, "a")
	if m.asked != 2 {
		t.Errorf("the name was asked for %d times in two attempts", m.asked)
	}
	m.lives(secondHome, secondHome)
	if !m.attempt(t, "a") {
		t.Error("the server was not found")
	}
	if m.asked != 1 {
		t.Errorf("the name was asked for %d times at the last attempt", m.asked)
	}
	m.went(t, firstHome, firstHome, secondHome)
}

func TestOnlyTheNameThatFailedIsAskedForAgain(t *testing.T) {
	m := newMovingServer(t, "while")
	m.attempt(t, "a")
	m.attempt(t, "b")
	m.lives(secondHome)
	m.attempt(t, "a")
	m.asked, m.tried = 0, nil
	m.attempt(t, "b")
	if m.asked != 0 {
		t.Error("the other server's name was asked for too")
	}
	m.went(t, firstHome)
}

// Called off during the handshake, by the person or by the next attempt: that is no failure of the address.
func TestAnAttemptCalledOffForgetsNothing(t *testing.T) {
	m := newMovingServer(t, "while")
	m.attempt(t, "a")
	m.lives(secondHome)
	ctx, cancel := context.WithCancel(context.Background())
	m.in = cancel
	if _, err := m.Start(ctx, Target{Server: "a", Hold: true}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("Start() = %v", err)
	}
	m.in, m.tried = nil, nil
	m.attempt(t, "a")
	if m.asked != 0 {
		t.Error("the name was asked for after an attempt that was called off")
	}
	m.went(t, firstHome)

	// the server's silence and the calling off at the same moment: the attempt has its failure, and it does not count
	ctx, cancel = context.WithCancel(context.Background())
	run := &realRun{ctx: ctx}
	r := &Real{resolved: map[string]serverName{}, current: run}
	_ = r.useName(run, "a.invalid", firstHome, false)
	cancel()
	r.namesFailed(run, failure("no_server_answers", "test"))
	if r.resolved["a.invalid"].ask {
		t.Error("the failure of an attempt that was called off counts")
	}
}

// An attempt that ends late does not touch what the one after it has found out.
func TestALateFailureDoesNotTouchTheNextAttempt(t *testing.T) {
	r := &Real{resolved: map[string]serverName{}}
	late := &realRun{ctx: context.Background()}
	r.current = late
	if err := r.useName(late, "a.invalid", firstHome, false); err != nil {
		t.Fatal(err)
	}
	next := &realRun{ctx: context.Background()}
	r.current = next
	if err := r.useName(next, "a.invalid", secondHome, true); err != nil {
		t.Fatal(err)
	}
	r.namesWorked(next, secondHome)
	want := serverName{address: secondHome, worked: true}
	r.namesFailed(late, failure("no_server_answers", "late"))
	r.namesWorked(late, firstHome)
	if err := r.useName(late, "a.invalid", firstHome, true); !errors.Is(err, context.Canceled) {
		t.Errorf("a late attempt goes on: %v", err)
	}
	if got := r.resolved["a.invalid"]; got != want {
		t.Errorf("the late attempt left %+v, want %+v", got, want)
	}
}

// A server with several names, as TrustTunnel and Mist have them: all are looked up before the first is tried.
func TestSeveralNamesOfOneServer(t *testing.T) {
	r := &Real{resolved: map[string]serverName{}}
	begin := func() *realRun {
		run := &realRun{ctx: context.Background()}
		r.current = run
		_ = r.useName(run, "a.invalid", firstHome, false)
		_ = r.useName(run, "b.invalid", secondHome, false)
		return run
	}
	asks := func(when string, a, b bool) {
		t.Helper()
		if got := [2]bool{r.resolved["a.invalid"].ask, r.resolved["b.invalid"].ask}; got != [2]bool{a, b} {
			t.Errorf("%s: asked for again: %v, want %v", when, got, [2]bool{a, b})
		}
	}
	r.namesFailed(begin(), failure("no_server_answers", "test"))
	asks("nobody answered", true, true)
	run := begin()
	r.namesWorked(run, firstHome)
	asks("one answered", false, false) // or every loss after this would ask for the other
	if r.resolved["b.invalid"].worked || !r.resolved["a.invalid"].worked {
		t.Error("the name that did not answer counts as one that did")
	}
	r.namesFailed(run, failure("verify_failed", "test"))
	asks("the one that answered carries nothing", true, true) // the other may have moved
}

// One name with two ports is one question, and one address for both, whatever a resolver would say the second time.
func TestAnAttemptHasOneAddressForAName(t *testing.T) {
	m := newMovingServer(t, "while")
	run := &realRun{ctx: context.Background(), cancel: func() {}, tunnel: &realTunnel{}}
	m.current = run
	first, err := m.resolveServer(run.ctx, run, "a.invalid", true)
	if err != nil {
		t.Fatal(err)
	}
	m.lives(secondHome)
	m.resolved["a.invalid"] = serverName{address: firstHome, ask: true}
	if again, err := m.resolveServer(run.ctx, run, "A.invalid.", true); err != nil || again != first || m.asked != 0 {
		t.Errorf("the second port: %v, %v after %v, asked %d times", again, err, first, m.asked)
	}
	m.resolved["a.invalid"] = serverName{address: firstHome, worked: true}
	run.names["a.invalid"] = usedName{address: firstHome}
	m.namesUntried(run) // no adapter for AmneziaWG: nothing was sent
	m.namesFailed(run, failure("no_server_answers", "test"))
	if m.resolved["a.invalid"].ask {
		t.Error("an attempt that sent nothing counts against the address")
	}
}

func TestOnlyAFailureOfTheServerCounts(t *testing.T) {
	for code, want := range map[string]bool{
		"no_server_answers": true, "auth_rejected": true, "cert_rejected": true, "verify_failed": true,
		"offline": false, "tunnel_failed": false, "server_not_found": false,
	} {
		r := &Real{resolved: map[string]serverName{"a.invalid": {address: firstHome, worked: true}}}
		run := &realRun{ctx: context.Background()}
		r.current = run
		_ = r.useName(run, "a.invalid", firstHome, false)
		r.namesFailed(run, failure(code, "test"))
		if got := r.resolved["a.invalid"].ask; got != want {
			t.Errorf("%s: asked for again: %v, want %v", code, got, want)
		}
	}
}
