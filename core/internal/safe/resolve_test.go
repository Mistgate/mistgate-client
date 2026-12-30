package safe

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

type askFunc = func(context.Context, netip.Addr, string) ([]netip.Addr, error)

// fallbacks swaps DoH and TCP/53 for the test and gives the cache a file of its own in a new folder.
func fallbacks(t *testing.T, doh, tcp askFunc) {
	t.Helper()
	previousDoH, previousTCP, previousPath := dohLookup, tcpLookup, CachePath
	t.Cleanup(func() { dohLookup, tcpLookup, CachePath = previousDoH, previousTCP, previousPath })
	dohLookup, tcpLookup = doh, tcp
	CachePath = filepath.Join(t.TempDir(), "resolved-hosts.json")
}

func failing(context.Context, netip.Addr, string) ([]netip.Addr, error) {
	return nil, errors.New("no answer")
}

func answering(addresses ...string) askFunc {
	return func(context.Context, netip.Addr, string) ([]netip.Addr, error) {
		var found []netip.Addr
		for _, text := range addresses {
			found = append(found, netip.MustParseAddr(text))
		}
		return found, nil
	}
}

func okServer(t *testing.T) (url string) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	t.Cleanup(server.Close)
	return "http://fetch.invalid:" + server.URL[len("http://127.0.0.1:"):]
}

func get(t *testing.T, url string) error {
	response, err := FetchClient(3 * time.Second).Get(url)
	if err == nil {
		_ = response.Body.Close()
	}
	return err
}

func TestFetchTakesTheDoHAddressWhenTheSystemAnswersNXDOMAIN(t *testing.T) {
	nxdomain := func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	lookups(t, nxdomain, func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{netip.IPv4Unspecified()}, nil })
	fallbacks(t, answering("127.0.0.1"), failing)
	url := okServer(t)
	if err := get(t, url); err != nil {
		t.Fatalf("system NXDOMAIN, own 0.0.0.0, DoH 127.0.0.1: %v", err)
	}
	if ip, ok := remembered("fetch.invalid"); !ok || ip != netip.MustParseAddr("127.0.0.1") {
		t.Fatalf("the address that connected was not written down: %v %v", ip, ok)
	}
}

func TestFetchTakesTheAddressFromTheDiskWhenEverythingFails(t *testing.T) {
	nxdomain := func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	lookups(t, nxdomain, nxdomain)
	fallbacks(t, failing, failing)
	url := okServer(t)
	if err := get(t, url); err == nil {
		t.Fatal("nothing resolves and nothing is on the disk: want an error")
	}
	Remember("Fetch.Invalid.", netip.MustParseAddr("127.0.0.1"))
	if err := get(t, url); err != nil {
		t.Fatalf("everything fails, the disk has an address: %v", err)
	}
}

func TestFallbackSkipsWhatUsableRefuses(t *testing.T) {
	notStub := func(a netip.Addr) bool { return !a.IsLoopback() && !a.IsUnspecified() }
	fallbacks(t, answering("127.0.0.1", "0.0.0.0"), answering("203.0.113.9"))
	got, err := Fallback(context.Background(), "node.invalid", notStub)
	if err != nil || len(got) != 1 || got[0] != netip.MustParseAddr("203.0.113.9") {
		t.Fatalf("stub from DoH, address over TCP: %v, %v", got, err)
	}
	fallbacks(t, answering("127.0.0.1"), answering("0.0.0.0"))
	if got, err := Fallback(context.Background(), "node.invalid", notStub); err == nil {
		t.Fatalf("only stubs and nothing on the disk: %v, want an error", got)
	}
	Remember("node.invalid", netip.MustParseAddr("127.0.0.1")) // a remembered stub is no better
	if got, err := Fallback(context.Background(), "node.invalid", notStub); err == nil {
		t.Fatalf("a stub on the disk: %v, want an error", got)
	}
	Remember("node.invalid", netip.MustParseAddr("203.0.113.10"))
	if got, err := Fallback(context.Background(), "node.invalid", notStub); err != nil || got[0] != netip.MustParseAddr("203.0.113.10") {
		t.Fatalf("the disk: %v, %v", got, err)
	}
}

// A network that cuts DoH by address (seen live: port 443 of the public resolvers times out) must not hold up TCP/53.
func TestFallbackTCPAnswersWhileDoHHangs(t *testing.T) {
	hang := func(ctx context.Context, _ netip.Addr, _ string) ([]netip.Addr, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	tcp := func(_ context.Context, server netip.Addr, _ string) ([]netip.Addr, error) {
		if server.String() == "1.1.1.1" {
			return []netip.Addr{netip.MustParseAddr("203.0.113.9")}, nil
		}
		return nil, errors.New("no answer")
	}
	fallbacks(t, hang, tcp)
	start := time.Now()
	got, err := Fallback(context.Background(), "node.invalid", func(netip.Addr) bool { return true })
	if err != nil || len(got) != 1 || got[0] != netip.MustParseAddr("203.0.113.9") || time.Since(start) > time.Second {
		t.Fatalf("%v %v after %s", got, err, time.Since(start))
	}
}

func TestCacheSurvivesRewritesAndIsBounded(t *testing.T) {
	fallbacks(t, failing, failing)
	for i := 0; i < cacheMax+10; i++ {
		Remember("host"+strconv.Itoa(i)+".invalid", netip.MustParseAddr("203.0.113.1"))
	}
	Remember("host70.invalid", netip.MustParseAddr("203.0.113.2")) // another address replaces the old one
	if got := len(readCache()); got != cacheMax {
		t.Fatalf("%d entries, want %d", got, cacheMax)
	}
	if _, ok := remembered("host0.invalid"); ok {
		t.Error("the oldest name is still there")
	}
	if ip, ok := remembered("HOST70.invalid."); !ok || ip != netip.MustParseAddr("203.0.113.2") {
		t.Errorf("host70: %v %v", ip, ok)
	}
	if ip, ok := remembered("host40.invalid"); !ok || ip != netip.MustParseAddr("203.0.113.1") {
		t.Errorf("host40: %v %v", ip, ok)
	}
	data, _ := os.ReadFile(CachePath)
	if len(data) > 16<<10 {
		t.Errorf("the file is %d bytes", len(data))
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(CachePath), ".resolved-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
	// a damaged file is started again, not an error
	_ = os.WriteFile(CachePath, []byte("{not json"), 0o600)
	Remember("again.invalid", netip.MustParseAddr("203.0.113.3"))
	if got := len(readCache()); got != 1 {
		t.Fatalf("after a damaged file: %d entries, want 1", got)
	}
}
