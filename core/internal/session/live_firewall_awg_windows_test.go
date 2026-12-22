//go:build windows && livefw

package session

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"github.com/amnezia-vpn/amneziawg-go/v3/device"
	"github.com/amnezia-vpn/amneziawg-go/v3/tun/netstack"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// liveAWG is an AmneziaWG server in this process. Its tunnel ends in a stack that has the addresses the client checks a
// tunnel by, and sends nothing on.
type liveAWG struct {
	t       *testing.T
	device  *device.Device
	person  string // the client's public key, hex
	profile *profile.AWG
}

func newLiveAWG(t *testing.T) *liveAWG {
	t.Helper()
	const at = "127.0.0.2:24444"
	key := func() *ecdh.PrivateKey {
		key, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	own, person := key(), key()
	checked := []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}
	tunnel, stack, err := netstack.CreateNetTUN(checked, nil, 1280)
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range checked {
		listener, err := stack.ListenTCPAddrPort(netip.AddrPortFrom(address, 443))
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				flow, err := listener.Accept()
				if err != nil {
					return
				}
				go func() { _, _ = io.Copy(io.Discard, flow); _ = flow.Close() }()
			}
		}()
	}
	s := &liveAWG{t: t, person: fmt.Sprintf("%x", person.PublicKey().Bytes()),
		device: device.NewDevice(tunnel, conn.NewStdNetBind(), device.NewLogger(device.LogLevelSilent, ""))}
	t.Cleanup(s.device.Close)
	if err := s.device.IpcSet(fmt.Sprintf("private_key=%x\nlisten_port=%d\n", own.Bytes(), netip.MustParseAddrPort(at).Port())); err != nil {
		t.Fatal(err)
	}
	if err := s.device.Up(); err != nil {
		t.Fatal(err)
	}
	text := base64.StdEncoding.EncodeToString
	s.profile, err = profile.ParseAWG("[Interface]\nPrivateKey = " + text(person.Bytes()) + "\nAddress = 10.66.0.2/32\n" +
		"[Peer]\nPublicKey = " + text(own.PublicKey().Bytes()) + "\nAllowedIPs = 0.0.0.0/0, ::/0\nEndpoint = " + at + "\n")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// take puts the person's key on the server or takes it off. Without it the server is silent: AmneziaWG has no refusal.
func (s *liveAWG) take(key bool) {
	s.t.Helper()
	change := "remove=true\n"
	if key {
		change = "replace_allowed_ips=true\nallowed_ip=10.66.0.2/32\n"
	}
	if err := s.device.IpcSet("public_key=" + s.person + "\n" + change); err != nil {
		s.t.Fatal(err)
	}
}

// awg is the same check for AmneziaWG: on the plain adapter, or behind the forwarder with a stack of its own.
func (l *liveRun) awg(srv *liveAWG, profiles *atomic.Pointer[[]profile.Profile], mode string) {
	l.t.Helper()
	here := []profile.Profile{{ID: "p1", Name: "stand", Sub: "sub", Protocol: "awg", AWG: srv.profile, NoIPv6: mode == "stack"}}
	held := func(s Status) bool { return s.State == "blocked" && s.Error == "kill_switch" }
	off := func(s Status) bool { return s.State == "off" }
	profiles.Store(&here)
	srv.take(true)
	leftOn(l.t, l.store, true)
	turnKillSwitch(l.t, l.manager, l.store, "while")

	l.connect()
	l.awgMode(mode)
	l.begin("awg "+mode+", while: up, no answer, 3 attempts, up", "none")
	time.Sleep(2 * time.Second)
	srv.take(false)
	l.wait("lost", time.Minute, func(s Status) bool { return s.State != "connected" })
	l.attempts(4, 2*time.Minute) // when it begins, three at least have had no answer
	srv.take(true)
	l.wait("came back", time.Minute, connected)
	time.Sleep(2 * time.Second)
	l.end()
	l.disconnect()
	l.wait("off", 10*time.Second, off)
	l.phase("awg "+mode+", while: off", "some", 5*time.Second)

	turnKillSwitch(l.t, l.manager, l.store, "always")
	l.wait("held", 10*time.Second, held)
	time.Sleep(300 * time.Millisecond)
	l.begin("awg "+mode+", always: held, up, off, up, subscription gone, renewed, up", "none")
	time.Sleep(2 * time.Second)
	l.connect()
	time.Sleep(2 * time.Second)
	l.disconnect()
	l.wait("held", 10*time.Second, held)
	time.Sleep(2 * time.Second)
	l.connect()
	time.Sleep(2 * time.Second)
	srv.take(false)
	profiles.Store(&[]profile.Profile{})
	l.manager.SubscriptionsChanged()
	l.wait("no subscription", time.Minute, func(s Status) bool { return s.State == "blocked" && s.Error == "no_subscription" })
	time.Sleep(3 * time.Second)
	srv.take(true)
	profiles.Store(&here)
	l.renew()
	l.wait("came back", time.Minute, func(s Status) bool { return s.State == "connected" && s.RenewedUnix != 0 })
	time.Sleep(2 * time.Second)
	l.end()
	turnKillSwitch(l.t, l.manager, l.store, "while")
	time.Sleep(time.Second)
	l.disconnect()
	l.wait("off", 10*time.Second, off)
	l.phase("awg "+mode+", always turned down", "some", 5*time.Second)
}

// awgMode holds what the engine wrote of its last tunnel against the mode that is meant: the engine picks it by itself.
func (l *liveRun) awgMode(want string) {
	l.t.Helper()
	data, err := os.ReadFile(filepath.Join(*liveDir, "service.log"))
	if err != nil {
		l.t.Fatal(err)
	}
	log := string(data)
	if at := strings.LastIndex(log, "awg: tunnel adapter="); at < 0 || !strings.HasPrefix(log[at:], "awg: tunnel adapter="+want+" ") {
		l.t.Fatalf("the tunnel is not in the mode %q", want)
	}
}
