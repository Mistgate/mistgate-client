//go:build windows && mistinterop && mistv1

package engine

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// TestMistInteropClient is driven by the panel's TestMistWindowsInterop.
// The parent supplies temporary profiles on stdin. The only possible network
// destinations here are numeric IPv4 loopback addresses on the same machine.
func TestMistInteropClient(t *testing.T) {
	if os.Getenv("MIST_INTEROP_CHILD") != "1" {
		t.Skip("requires the local panel fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 11*time.Second)
	defer cancel()
	var msg struct {
		Root          []byte
		First, Second json.RawMessage
	}
	in := json.NewDecoder(io.LimitReader(os.Stdin, 32<<10))
	if in.Decode(&msg) != nil {
		t.Fatal("missing interop fixture")
	}
	expect := func(stage string) {
		t.Helper()
		var got string
		if in.Decode(&got) != nil || got != stage {
			t.Fatal("bad fixture stage")
		}
	}
	root, err := x509.ParseCertificate(msg.Root)
	if err != nil {
		t.Fatal("invalid fixture certificate")
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	// Run the actual managed subscription parser and store in its package's
	// test binary. It returns only the parsed public route metadata.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal("locate client tests")
	}
	settings, err := json.Marshal([2]json.RawMessage{msg.First, msg.Second})
	if err != nil {
		t.Fatal("bad settings")
	}
	store := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), "subs.test.exe"), "-test.run=^TestMistInteropStore$", "-test.timeout=7s")
	store.Stdin = bytes.NewReader(settings)
	output, err := store.Output()
	var paths [2]*profile.Mist
	if err != nil || json.NewDecoder(bytes.NewReader(output)).Decode(&paths) != nil {
		t.Fatal("managed subscription rejected profile")
	}
	parse := func(raw json.RawMessage, p *profile.Mist, count int) *profile.Mist {
		t.Helper()
		source, err := profile.ParseMistPath(raw)
		if err != nil || p == nil || p.ServerName != "example.com" || len(p.Paths) != count || p.ServerName != source.ServerName || !slices.Equal(p.Paths, source.Paths) {
			t.Fatal("incompatible panel profile")
		}
		p.Credential = source.Credential
		for _, ep := range p.Paths {
			if ep.Host != "127.0.0.1" {
				t.Fatal("non-loopback profile")
			}
		}
		return p
	}
	first, second := parse(msg.First, paths[0], 2), parse(msg.Second, paths[1], 1)
	if first.Credential == second.Credential || first.Paths[1] != second.Paths[0] {
		t.Fatal("bad device isolation or alternate route")
	}
	open := func(p *profile.Mist) (*mistOutbound, error) {
		paths, err := resolveMist(ctx, p, netip.ParseAddr)
		if err != nil {
			return nil, err
		}
		tr := paths.transport(p.ServerName, func(ctx context.Context, dest netip.AddrPort) (net.Conn, error) {
			if !dest.Addr().IsLoopback() {
				return nil, errors.New("only loopback permitted")
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp4", dest.String())
		})
		tr.TLSClientConfig.RootCAs = pool
		return startMist(ctx, paths, p.Credential, tr)
	}
	fmt.Println("parsed")
	attach := func(p *profile.Mist) (*mistOutbound, net.Conn) {
		t.Helper()
		o, err := open(p)
		if err != nil {
			t.Fatal("cannot start Mist")
		}
		tunnel := &realTunnel{}
		if !tunnel.setMist(o) {
			t.Fatal("adapter closed")
		}
		t.Cleanup(tunnel.Close)
		c, err := o.dialProxy(ctx, "echo.example.com", 443)
		if err != nil {
			t.Fatal("cannot open TCP")
		}
		t.Cleanup(func() { c.Close() })
		if o.client.Stats().Epoch != 1 {
			t.Fatal("did not use primary")
		}
		return o, c
	}
	a, tcp := attach(first)
	b, peer := attach(second)
	udp, err := a.ListenUDP(ctx)
	if err != nil {
		t.Fatal("cannot open UDP")
	}
	defer udp.Close()
	dns := netip.MustParseAddrPort("192.0.2.1:53")
	tcpEcho := func(c net.Conn, seq byte) {
		t.Helper()
		want := bytes.Repeat([]byte{seq}, 32<<10)
		got := make([]byte, len(want))
		c.SetDeadline(time.Now().Add(3 * time.Second))
		if n, err := c.Write(want); err != nil || n != len(want) {
			t.Fatal("TCP write")
		}
		if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, want) {
			t.Fatal("TCP echo mismatch")
		}
	}
	udpEcho := func(seq byte) {
		t.Helper()
		want := bytes.Repeat([]byte{seq}, 1472)
		if udp.WriteTo(want, dns) != nil {
			t.Fatal("UDP write")
		}
		got, from, err := udp.ReadFrom()
		if err != nil || from != dns || !bytes.Equal(got, want) {
			t.Fatal("UDP echo mismatch")
		}
	}
	tcpEcho(tcp, 1)
	tcpEcho(peer, 2)
	udpEcho(3)
	fmt.Println("connected")
	expect("cut")
	tcpEcho(tcp, 4)
	udpEcho(5)
	if s := a.client.Stats(); !s.Connected || s.Epoch != 2 || s.Path != net.JoinHostPort(first.Paths[1].Host, fmt.Sprint(first.Paths[1].Port)) {
		t.Fatal("wrong recovery path")
	}
	// No more echo data is pending. Revoke while an application is reading
	// both streams, with no inherited application deadline to mask a failure.
	if tcp.SetDeadline(time.Time{}) != nil {
		t.Fatal("cannot clear TCP deadline")
	}
	readErrors := make(chan error, 2)
	go func() { _, err := tcp.Read(make([]byte, 1)); readErrors <- err }()
	go func() { _, _, err := udp.ReadFrom(); readErrors <- err }()
	fmt.Println("resumed")
	expect("revoked")
	select {
	case <-a.client.Done():
	case <-time.After(4 * time.Second):
		t.Fatal("revocation left the session active")
	}
	for range 2 {
		select {
		case err := <-readErrors:
			if err == nil || errors.Is(err, os.ErrDeadlineExceeded) || ctx.Err() != nil {
				t.Fatal("revoked read returned data or timed out")
			}
		case <-time.After(time.Second):
			t.Fatal("application read blocked after revocation")
		}
	}
	if _, err := tcp.Write([]byte{1}); err == nil {
		t.Fatal("revoked TCP still open")
	}
	if udp.WriteTo([]byte{2}, dns) == nil {
		t.Fatal("revoked UDP still open")
	}
	if stale, err := open(first); stale != nil || err == nil || ErrorCode(err) != "auth_rejected" {
		if stale != nil {
			stale.Close()
		}
		t.Fatal("expected explicit rejection of old key")
	}
	tcpEcho(peer, 6)
	if s := b.client.Stats(); !s.Connected || s.Epoch != 1 {
		t.Fatal("unrelated device reconnected")
	}
	fmt.Println("isolated")
	expect("close")
	b.Close()
	fmt.Println("closed")
}
