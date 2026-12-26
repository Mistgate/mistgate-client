package engine

import (
	"testing"

	"github.com/apernet/hysteria/extras/v2/transport/udphop"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// What profile.PortList gives is what the hopping socket takes, with every port in it.
func TestThePortListIsTheEngines(t *testing.T) {
	ports, _, err := profile.PortList("443, 8443/20000-20002")
	if err != nil {
		t.Fatal(err)
	}
	addr, err := udphop.ResolveUDPHopAddr("127.0.0.1:" + ports)
	if err != nil || len(addr.Ports) != 5 {
		t.Fatalf("%q: %v, %v", ports, addr, err)
	}
}
