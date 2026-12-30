package engine

import (
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/firewall"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// "Always" chosen in the moment in which an attempt sets the rules of its tunnel, after it has read "off": the network ends
// closed, with the name servers of the tunnel.
func TestAlwaysWhileTheTunnelSetsItsRules(t *testing.T) {
	type rules struct {
		open bool
		dns  []netip.Addr
	}
	var last rules // under the lock of the engine
	enableFirewall = func(_ uint64, open, _ bool, dns []netip.Addr) error {
		last = rules{open, slices.Clone(dns)}
		return nil
	}
	t.Cleanup(func() { enableFirewall = firewall.EnableFirewall })

	var mu sync.Mutex
	set := settings.Defaults()
	set.KillSwitch = "off"
	get := func() settings.Settings { mu.Lock(); defer mu.Unlock(); return set }
	r := NewReal(nil, get, nil)
	run := &realRun{cancel: func() {}, tunnel: &realTunnel{}, hold: true}
	r.current = run
	reapplied := make(chan struct{})
	r.getSettings = func() settings.Settings {
		read := get()
		if read.KillSwitch == "off" {
			mu.Lock()
			set.KillSwitch = "always"
			mu.Unlock()
			go func() { r.Reapply(); close(reapplied) }()
			select { // before the rules are set, unless the engine makes it wait
			case <-reapplied:
			case <-time.After(200 * time.Millisecond):
			}
		}
		return read
	}
	dns := []netip.Addr{netip.MustParseAddr("192.0.2.53")}
	if err := r.closeAround(run, 7, dns); err != nil {
		t.Fatal(err)
	}
	<-reapplied
	if last.open || !slices.Equal(last.dns, dns) {
		t.Fatalf("the rules at the end: open %v, name servers %v", last.open, last.dns)
	}
}
