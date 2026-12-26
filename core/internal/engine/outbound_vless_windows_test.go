//go:build windows

package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/xray"
	"github.com/mistgate/mistgate-client/core/internal/xray/xraytest"
)

// The path under test is a real one: REALITY to an Xray server of the same library on loopback.
func vlessPaths(t *testing.T) map[string]*profile.VLESS {
	return map[string]*profile.VLESS{
		"reality+raw+vision": func() *profile.VLESS {
			p := xraytest.RealityProfile("raw", profile.VLESSFlowVision, "")
			return xraytest.Server(t, p, "")
		}(),
		"reality+xhttp": func() *profile.VLESS {
			p := xraytest.RealityProfile("xhttp", "", "auto")
			return xraytest.Server(t, p, "")
		}(),
	}
}

func TestVLESSOutboundTCPAndUDP(t *testing.T) {
	for name, p := range vlessPaths(t) {
		t.Run(name, func(t *testing.T) {
			x, err := xray.Start(p, netip.MustParseAddr(p.Host), "")
			if err != nil {
				t.Fatal(err)
			}
			defer x.Close()
			var out outbound = vlessOutbound{x: x}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			echo := netip.MustParseAddrPort(xraytest.TCPEcho(t))
			udpA, okA := xraytest.UDPEcho(t, "127.0.0.1:0")
			udpB, okB := xraytest.UDPEcho(t, "127.0.0.1:0")
			if !okA || !okB {
				t.Skip("no UDP socket")
			}
			// Every connection here is new, and so is REALITY's own to the site it imitates. When Windows has no port to
			// give to one of them (other tests take and leave many), all that is seen here is a closed pipe.
			flow, err := vlessEchoes(ctx, out, echo, udpA, udpB)
			for try := 1; errors.Is(err, io.ErrClosedPipe) && try < 3; try++ {
				t.Logf("try %d: %v", try, err)
				time.Sleep(200 * time.Millisecond)
				flow, err = vlessEchoes(ctx, out, echo, udpA, udpB)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := flow.Close(); err != nil {
				t.Fatal(err)
			}
			if err := flow.WriteTo([]byte("late"), netip.MustParseAddrPort(udpA)); !errors.Is(err, net.ErrClosed) {
				t.Fatalf("write after Close = %v", err)
			}
			if _, _, err := flow.ReadFrom(); err == nil {
				t.Fatal("read after Close succeeded")
			}
		})
	}
}

// vlessEchoes sends a stream and three datagrams there and back; the UDP flow is still open when it returns no error.
func vlessEchoes(ctx context.Context, out outbound, echo netip.AddrPort, udpA, udpB string) (packetFlow, error) {
	conn, err := out.DialTCP(ctx, echo)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	payload := bytes.Repeat([]byte("mistgate"), 8192)
	go conn.Write(payload)
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		return nil, fmt.Errorf("TCP echo: %w", err)
	}
	if !bytes.Equal(got, payload) {
		return nil, errors.New("TCP echo: other bytes came back")
	}
	// one flow, two destinations: the engine's flows have one, but the interface allows more
	flow, err := out.ListenUDP(ctx)
	if err != nil {
		return nil, err
	}
	for i, target := range []string{udpA, udpB, udpA} {
		addr := netip.MustParseAddrPort(target)
		err := flow.WriteTo([]byte("hello "+target), addr)
		var reply []byte
		var from netip.AddrPort
		if err == nil {
			reply, from, err = flow.ReadFrom()
		}
		if err == nil && (from != addr || string(reply) != "echo:hello "+target) {
			err = fmt.Errorf("reply from %v: %q", from, reply)
		}
		if err != nil {
			_ = flow.Close()
			return nil, fmt.Errorf("UDP %d: %w", i, err)
		}
	}
	return flow, nil
}

func TestVLESSFlowEndsWithItsContext(t *testing.T) {
	p := vlessPaths(t)["reality+raw+vision"]
	x, err := xray.Start(p, netip.MustParseAddr(p.Host), "")
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	ctx, cancel := context.WithCancel(context.Background())
	flow, err := vlessOutbound{x: x}.ListenUDP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := flow.ReadFrom(); done <- err }()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ReadFrom returned no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadFrom did not end with the context")
	}
	_ = flow.Close()
}

func TestStartVLESSMapsFailures(t *testing.T) {
	p := vlessPaths(t)["reality+raw+vision"]
	server := netip.MustParseAddr(p.Host)
	// the real targets are public addresses; the test's server reaches loopback only
	old := xray.CheckTargets
	xray.CheckTargets = []string{xraytest.MaskSite(t)}
	defer func() { xray.CheckTargets = old }()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	x, err := startVLESS(ctx, p, server)
	if err != nil {
		t.Fatalf("good path: %v", err)
	}
	_ = x.Close()
	wrong := *p
	wrong.UUID = "00000000-0000-4000-8000-000000000001"
	if _, err := startVLESS(ctx, &wrong, server); !errors.Is(err, xray.ErrRejected) {
		t.Fatalf("unknown user = %v", err)
	}
	dead := *p
	dead.Port = xraytest.Port(t)
	if _, err := startVLESS(ctx, &dead, server); !errors.Is(err, errVLESSPort) {
		t.Fatalf("closed port = %v", err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := startVLESS(cancelled, p, server); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled start = %v", err)
	}
}
