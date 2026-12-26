package engine

import (
	"context"
	"errors"
	"net/netip"
	"strings"

	"github.com/mistgate/mistgate-client/core/internal/safe"
)

// serverName is what the engine remembers of a server's name.
type serverName struct {
	address netip.Addr
	worked  bool // the server itself answered there, by its handshake
	ask     bool // the last attempt with it failed: the server may have moved
}

// usedName is the address a run went to for a name.
type usedName struct {
	address netip.Addr
	asked   bool // the name was asked for, not only looked up in memory
}

func nameKey(host string) string { return strings.ToLower(strings.TrimSuffix(host, ".")) }

// ForgetNames drops the servers' addresses that a held network is answered from. A network with a sign-in page may have
// given its own address for each of them, and after the sign-in the VPN would go on asking there.
func (r *Real) ForgetNames() {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.resolved)
}

// useName notes that the run goes to this address for the name. An address where the server has answered is kept until the
// server answers at another one: a network's resolver may lie.
func (r *Real) useName(run *realRun, key string, address netip.Addr, asked bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current != run {
		return context.Canceled
	}
	if known := r.resolved[key]; !known.worked {
		r.resolved[key] = serverName{address: address, ask: known.ask}
	}
	if run.names == nil {
		run.names = make(map[string]usedName)
	}
	run.names[key] = usedName{address, asked}
	return nil
}

// namesWorked notes that the server has answered the run at this address.
func (r *Real) namesWorked(run *realRun, server netip.Addr) {
	var reached []string
	r.mu.Lock()
	if r.current == run {
		for key, used := range run.names {
			if used.address == server {
				r.resolved[key] = serverName{address: server, worked: true}
				reached = append(reached, key)
			}
		}
	}
	r.mu.Unlock()
	for _, key := range reached {
		safe.Remember(key, server)
	}
}

// namesFailed notes that the run's attempt has failed. The next one that holds the network asks for the names again; when it
// has asked and failed too, the one after it goes back to the address that worked, and so on in turn.
func (r *Real) namesFailed(run *realRun, err error) {
	var failed *Failure
	if !errors.As(err, &failed) {
		return
	}
	switch failed.Code {
	case "no_server_answers", "auth_rejected", "cert_rejected", "verify_failed":
	default:
		return // not the server's address: no network, no adapter, no rules
	}
	if !hasDefaultRoute() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current != run || run.ctx.Err() != nil { // called off, or another attempt has taken over: it says nothing
		return
	}
	for key, used := range run.names {
		if known, ok := r.resolved[key]; ok {
			known.ask = !used.asked || !known.worked
			r.resolved[key] = known
		}
	}
}
