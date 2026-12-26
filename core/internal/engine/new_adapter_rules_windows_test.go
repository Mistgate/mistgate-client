package engine

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/firewall"
)

// The rules name the adapter by its LUID, and an adapter made anew may have another. The rules of the attempt before go
// before the new adapter is there, and nothing sets them again.
func TestRulesFollowANewAdapter(t *testing.T) {
	r, _, _ := refusedReal(t, "while")
	type rule struct {
		luid uint64
		open bool
	}
	var rules []rule
	enableFirewall = func(luid uint64, open, _ bool, _ []netip.Addr) error {
		rules = append(rules, rule{luid, open})
		return nil
	}
	t.Cleanup(func() { enableFirewall = firewall.EnableFirewall })
	const lost, made = 7, 9
	_, before, err := r.startRun(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.closeAround(before, lost, nil); err != nil {
		t.Fatal(err)
	}
	_, after, err := r.startRun(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.closeAround(before, lost, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("the attempt before sets its rules still: %v", err)
	}
	r.Reapply() // a setting is changed before the new adapter is there
	if err := r.closeAround(after, made, nil); err != nil {
		t.Fatal(err)
	}
	r.Reapply() // and after: the run knows its adapter's LUID
	if want := []rule{{0, false}, {lost, false}, {0, false}, {0, false}, {made, false}, {made, false}}; !slices.Equal(rules, want) {
		t.Errorf("the rules were %v, want %v", rules, want)
	}
}
