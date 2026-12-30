//go:build windows

package engine

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// limitRig is a bridge whose flows end nowhere, with small limits.
type limitRig struct {
	t      *testing.T
	bridge *gvisorBridge
	device *packetTun
}

// silentOutbound's flows swallow what they are given and never answer.
type silentOutbound struct{ failingOutbound }

type silentFlow struct {
	ctx  context.Context
	done chan struct{}
	once sync.Once
	got  atomic.Bool // a packet came through: the flow has noted its time
}

func (silentOutbound) ListenUDP(ctx context.Context) (packetFlow, error) {
	return &silentFlow{ctx: ctx, done: make(chan struct{})}, nil
}
func (f *silentFlow) WriteTo([]byte, netip.AddrPort) error { f.got.Store(true); return nil }
func (f *silentFlow) ReadFrom() ([]byte, netip.AddrPort, error) {
	<-f.done
	return nil, netip.AddrPort{}, net.ErrClosed
}
func (f *silentFlow) Close() error { f.once.Do(func() { close(f.done) }); return nil }

func newLimitRig(t *testing.T, vpn outbound) *limitRig {
	t.Helper()
	flows, dns := udpFlowLimit, dnsFlowLimit
	udpFlowLimit, dnsFlowLimit = 3, 2
	device := newPacketTun()
	bridge, err := newGvisorBridge(context.Background(), device, 1500, vpn, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bridge.Close(); udpFlowLimit, dnsFlowLimit = flows, dns })
	return &limitRig{t, bridge, device}
}

// open sends a packet from the program's port to a server's port and waits for the flow, or for its refusal.
func (r *limitRig) open(from, to uint16) bool {
	r.t.Helper()
	refused := r.refusals()
	r.device.in <- udpPacket(netip.AddrPortFrom(netip.MustParseAddr("198.18.0.1"), from), netip.AddrPortFrom(netip.MustParseAddr("203.0.113.7"), to), []byte("x"))
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		// its first packet is through: nothing sets the flow's time after the test does
		if flow := r.flow(from); flow != nil && flow.remote.(countedFlow).packetFlow.(*silentFlow).got.Load() {
			return true
		}
		if r.refusals() != refused {
			return false
		}
	}
	r.t.Fatalf("port %d: neither a flow nor a refusal", from)
	return false
}

func (r *limitRig) refusals() uint64 {
	return r.bridge.stack.Stats().ICMP.V4.PacketsSent.DstUnreachable.Value()
}

func (r *limitRig) flow(from uint16) *udpFlow {
	r.bridge.mu.Lock()
	defer r.bridge.mu.Unlock()
	for flow := range r.bridge.flows {
		// nil: closed, and not yet taken off the list
		if addr := flow.local.RemoteAddr(); addr != nil && netip.MustParseAddrPort(addr.String()).Port() == from {
			return flow
		}
	}
	return nil
}

func (r *limitRig) count() int {
	r.bridge.mu.Lock()
	defer r.bridge.mu.Unlock()
	return len(r.bridge.flows)
}

func (r *limitRig) silentFor(from uint16, d time.Duration) *udpFlow {
	r.t.Helper()
	flow := r.flow(from)
	if flow == nil {
		r.t.Fatalf("no flow of port %d", from)
	}
	flow.lastActivity.Store(time.Now().Add(-d).UnixNano())
	return flow
}

func (r *limitRig) fill() {
	r.t.Helper()
	for port := uint16(5001); port <= 5003; port++ {
		if !r.open(port, 4000) {
			r.t.Fatalf("port %d refused under the limit", port)
		}
	}
}

func TestAtTheLimitTheLongestSilentUDPFlowGivesItsPlace(t *testing.T) {
	r := newLimitRig(t, silentOutbound{})
	r.fill()
	r.silentFor(5001, 20*time.Second)
	gone := r.silentFor(5002, 40*time.Second)
	if !r.open(5004, 4000) {
		t.Fatal("refused, though a flow was silent")
	}
	select {
	case <-gone.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the longest silent flow was not closed")
	}
	if r.flow(5001) == nil || r.flow(5003) == nil || r.flow(5002) != nil {
		t.Fatal("another flow lost its place")
	}
}

func TestAUDPFlowInUseIsNotClosedForANewOne(t *testing.T) {
	r := newLimitRig(t, silentOutbound{})
	r.fill()
	if r.open(5004, 4000) {
		t.Fatal("let in over the limit")
	}
	for port := uint16(5001); port <= 5003; port++ {
		if flow := r.flow(port); flow == nil || flow.ctx.Err() != nil {
			t.Fatalf("the flow of port %d was closed", port)
		}
	}
	// a place is free again: the program's next packet gets it
	r.flow(5002).close()
	for deadline := time.Now().Add(5 * time.Second); r.count() == 3; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a closed flow keeps its place")
		}
	}
	if !r.open(5004, 4000) {
		t.Fatal("refused with a free place")
	}
}

func TestDNSHasPlacesOfItsOwn(t *testing.T) {
	r := newLimitRig(t, silentOutbound{})
	r.fill()
	if !r.open(6001, 53) || !r.open(6002, 53) {
		t.Fatal("other flows took the places of DNS")
	}
	if r.open(6003, 53) {
		t.Fatal("DNS has no limit")
	}
	r.silentFor(5001, time.Minute)
	if r.open(6003, 53) || r.flow(5001) == nil {
		t.Fatal("a DNS question closed a flow of another kind")
	}
	r.silentFor(6001, 6*time.Second)
	if !r.open(6003, 53) || r.flow(6001) != nil {
		t.Fatal("the answered question did not give its place")
	}
}

func TestAClockSetBackDoesNotCloseTheDoor(t *testing.T) {
	r := newLimitRig(t, silentOutbound{})
	r.fill()
	r.silentFor(5002, -time.Hour)
	if !r.open(5004, 4000) || r.flow(5002) != nil {
		t.Fatal("refused, though a flow has a time to come")
	}
}

// The packets go on while the flows are looked at: one that came a moment after the look began is not a clock set back.
func TestAPacketDuringTheLookKeepsItsFlow(t *testing.T) {
	r := newLimitRig(t, silentOutbound{})
	r.fill()
	r.silentFor(5002, -time.Second)
	if r.open(5004, 4000) || r.flow(5002) == nil {
		t.Fatal("a flow in use was closed")
	}
}

// A flow has one place, also at the moment it is opened.
func TestAUDPFlowIsCountedOnce(t *testing.T) {
	r := newLimitRig(t, silentOutbound{})
	app, local := net.Pipe()
	defer app.Close()
	r.bridge.openUDP(local, false)
	ctx, cancel := context.WithCancel(r.bridge.ctx)
	r.bridge.serveUDP(local, &silentFlow{ctx: ctx, done: make(chan struct{})}, netip.MustParseAddrPort("203.0.113.7:4000"), ctx, cancel, quicStart{}, liveFlow{})
	r.bridge.mu.Lock()
	defer r.bridge.mu.Unlock()
	if got := len(r.bridge.openingUDP) + len(r.bridge.flows); got != 1 {
		t.Fatalf("one flow has %d places", got)
	}
}

// A flow whose outbound is still being opened has its place already: a dead server must not let them pile up.
func TestUDPFlowsBeingOpenedCount(t *testing.T) {
	vpn := &hangingOutbound{release: make(chan struct{})}
	r := newLimitRig(t, vpn)
	release := sync.OnceFunc(func() { close(vpn.release) })
	t.Cleanup(release) // before the bridge closes, which waits for them
	send := func(port uint16) {
		r.device.in <- udpPacket(netip.AddrPortFrom(netip.MustParseAddr("198.18.0.1"), port), netip.MustParseAddrPort("203.0.113.7:4000"), []byte("x"))
	}
	for port := uint16(5001); port <= 5004; port++ {
		send(port)
	}
	for deadline := time.Now().Add(5 * time.Second); r.refusals() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the fourth flow was not refused")
		}
	}
	release()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) { // they could not be opened: the places are free
		r.bridge.mu.Lock()
		opening := len(r.bridge.openingUDP)
		r.bridge.mu.Unlock()
		if opening == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d places are still taken", opening)
		}
	}
}

func TestUDPIdleTimeKeepsToRFC4787(t *testing.T) {
	if udpIdleTimeout < 2*time.Minute {
		t.Fatalf("a UDP flow ends after %s of silence; REQ-5 of RFC 4787 allows no less than two minutes", udpIdleTimeout)
	}
}
