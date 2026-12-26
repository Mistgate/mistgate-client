package xraytest

import (
	"net"
	"testing"
)

// A port that another program took after it was found free: the server starts on the next one.
func TestServerTakesAnotherPort(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	taken, asked := uint16(l.Addr().(*net.TCPAddr).Port), 0
	t.Cleanup(func() { freePort = Port })
	freePort = func(t testing.TB) uint16 {
		if asked++; asked == 1 {
			return taken
		}
		return Port(t)
	}
	for _, transport := range []string{"raw", "xhttp"} {
		asked = 0
		if p := Server(t, RealityProfile(transport, "", ""), ""); p.Port == taken || asked != 2 {
			t.Errorf("%s: the server is on port %d after %d looks, %d is taken", transport, p.Port, asked, taken)
		}
	}
}
