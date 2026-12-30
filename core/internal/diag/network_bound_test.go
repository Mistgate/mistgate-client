//go:build windows || darwin

package diag

import (
	"context"
	"errors"
	"net"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// The run may end while the socket of a probe is being made: the function that closes it must not read what New is still
// writing. Only the race detector sees it.
func TestHy2FactoryEndsWhileItBegins(t *testing.T) {
	physical, err := physicalNetwork()
	if runtime.GOOS == "darwin" && (err != nil || physical.Index == 0) { // no IPv4 there; Windows binds without one too
		t.Skip("no network to bind to")
	}
	for _, kind := range []string{"none", "salamander", "gecko"} {
		ctx, cancel := context.WithCancel(context.Background())
		f := &hy2BoundFactory{ctx: ctx, physical: physical, network: "udp4", kind: kind, password: []byte("password")}
		ended := make(chan struct{})
		go func() {
			time.Sleep(100 * time.Millisecond) // no other tie to New: the detector is to see that there is none
			cancel()
			close(ended)
		}()
		conn, err := f.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		<-ended
		for deadline := time.Now().Add(5 * time.Second); ; {
			_ = conn.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
			if _, _, err = conn.ReadFrom(make([]byte, 16)); errors.Is(err, net.ErrClosed) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the socket is open after the end: %v", kind, err)
			}
		}
		_ = conn.Close()
	}
}

// quic-go gives up a connection whose SyscallConn fails, and the obfuscations offer one whatever they wrap. What the
// probe hands over has to lead to its own socket, the one that listenPacketBound bound, or not to offer it.
func TestHy2FactoryGivesItsSocket(t *testing.T) {
	physical, err := physicalNetwork()
	if runtime.GOOS == "darwin" && (err != nil || physical.Index == 0) {
		t.Skip("no network to bind to")
	}
	for _, kind := range []string{"none", "salamander", "gecko"} {
		f := &hy2BoundFactory{ctx: context.Background(), physical: physical, network: "udp4", kind: kind, password: []byte("password")}
		conn, err := f.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		if socket, ok := conn.(syscall.Conn); ok {
			var got, own uintptr
			raw, err := socket.SyscallConn()
			if err != nil {
				t.Errorf("%s: %v", kind, err)
			} else if err := raw.Control(func(fd uintptr) { got = fd }); err != nil {
				t.Errorf("%s: %v", kind, err)
			}
			if raw, err := f.conn.(syscall.Conn).SyscallConn(); err != nil || raw.Control(func(fd uintptr) { own = fd }) != nil || got != own {
				t.Errorf("%s: socket %d, its own is %d (%v)", kind, got, own, err)
			}
		}
		_, _ = conn.WriteTo([]byte("x"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9})
		if f.sent.IsZero() {
			t.Errorf("%s: a packet went past the measure of the round trip", kind)
		}
		_ = conn.Close()
		f.close()
	}
}
