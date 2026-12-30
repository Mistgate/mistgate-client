package engine

import "testing"

// A subscription without DoH, and every AmneziaWG path, leaves the bridge with no DoH asker at all.
func TestDebugRoutesWithoutDoH(t *testing.T) {
	r := &Real{}
	r.current = &realRun{tunnel: &realTunnel{bridge: &gvisorBridge{names: r.nameRoute}}}
	routes := r.DebugRoutes()
	if len(routes) != len(debugSites) {
		t.Fatalf("%d routes, want %d", len(routes), len(debugSites))
	}
	for _, route := range routes {
		if route.DNS == "doh" {
			t.Errorf("%s: asked over DoH, and there is none", route.Label)
		}
	}
}
