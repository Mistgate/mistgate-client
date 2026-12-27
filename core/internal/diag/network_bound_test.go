//go:build windows || darwin

package diag

import (
	"context"
	"runtime"
	"testing"
	"time"
)

// The run may end while the socket of a probe is being made: the function that closes it must not read what New is still
// writing. Only the race detector sees it.
func TestHy2FactoryEndsWhileItBegins(t *testing.T) {
	physical, err := physicalNetwork()
	if err != nil && runtime.GOOS == "darwin" { // Windows binds without one too
		t.Skip("no network to bind to")
	}
	for _, kind := range []string{"none", "salamander", "gecko"} {
		ctx, cancel := context.WithCancel(context.Background())
		f := &hy2BoundFactory{ctx: ctx, physical: physical, network: "udp4", kind: kind, password: []byte("password")}
		ended := make(chan struct{})
		go func() {
			time.Sleep(20 * time.Millisecond) // no other tie to New: the detector is to see that there is none
			cancel()
			close(ended)
		}()
		conn, err := f.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		<-ended
		time.Sleep(20 * time.Millisecond)
		if _, _, err := conn.ReadFrom(make([]byte, 16)); err == nil {
			t.Errorf("%s: the socket is open after the end", kind)
		}
		_ = conn.Close()
	}
}
