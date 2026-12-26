package subs

import (
	"reflect"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

func TestHysteriaWithPortsAlone(t *testing.T) {
	for name, c := range map[string]struct {
		proxy map[string]any
		port  uint16
		ports string
	}{
		"ports alone":     {map[string]any{"ports": "20000-30000"}, 20000, "20000-30000"},
		"port 0":          {map[string]any{"port": 0, "ports": "20000-30000"}, 20000, "20000-30000"},
		"a list":          {map[string]any{"ports": "443, 8443,9000-9100"}, 443, "443,8443,9000-9100"},
		"with slashes":    {map[string]any{"ports": "114-514/810-1919,65530"}, 114, "114-514,810-1919,65530"},
		"one as a number": {map[string]any{"ports": 8443}, 8443, "8443"},
		"both, as it was": {map[string]any{"port": 443, "ports": "20000-20100"}, 443, "20000-20100"},
		"port alone":      {map[string]any{"port": 443}, 443, ""},
	} {
		c.proxy["server"], c.proxy["password"] = "h.test", "p"
		if got, err := parseHy2Proxy(c.proxy); err != nil || got.Port != c.port || got.Ports != c.ports {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for _, ports := range []any{"0-10", "9-1", "x", nil} {
		if _, err := parseHy2Proxy(map[string]any{"server": "h.test", "password": "p", "ports": ports}); err == nil {
			t.Errorf("ports %v alone are taken", ports)
		}
	}
	for value, want := range map[any]time.Duration{"15-30": 15 * time.Second, "30 - 15": 15 * time.Second, "3-10": 5 * time.Second, 2: 5 * time.Second, 20: 20 * time.Second} {
		got, err := parseHy2Proxy(map[string]any{"server": "h.test", "password": "p", "ports": "1-9", "hop-interval": value})
		if err != nil || got.HopInterval != want {
			t.Errorf("the interval %v: %+v, %v", value, got, err)
		}
	}
	for _, value := range []string{"15-", "15-x", "-5", "x"} {
		if _, err := parseHy2Proxy(map[string]any{"server": "h.test", "password": "p", "hop-interval": value}); err == nil {
			t.Errorf("the interval %q is taken", value)
		}
	}
	// port 0 is how a provider says no, but not beside the ports
	refusal := map[string]any{"name": "Blocked", "server": "h.test", "port": 0}
	if _, refused := refusedProfile([]any{refusal}); !refused {
		t.Error("a refusal is not seen")
	}
	refusal["type"], refusal["ports"] = "vless", "20000-30000"
	if _, refused := refusedProfile([]any{refusal}); !refused {
		t.Error("ports mean nothing to another protocol")
	}
	refusal["type"] = "hysteria2"
	if _, refused := refusedProfile([]any{refusal}); refused {
		t.Error("a server with ports is a refusal")
	}
}

func TestMihomoNamesOfXHTTPSettings(t *testing.T) {
	proxy := func(opts map[string]any) map[string]any {
		opts["path"], opts["mode"] = "/up", "packet-up"
		return map[string]any{"server": "h.test", "port": 443, "uuid": "8f3c1e2a-6b7d-4c9e-a1b2-3c4d5e6f7a8b", "tls": true, "network": "xhttp", "xhttp-opts": opts}
	}
	got, err := parseVLESSProxy(proxy(map[string]any{
		"headers": map[string]any{"X-A": "b"}, "no-grpc-header": true, "x-padding-bytes": "200 - 300", "x-padding-obfs-mode": true, "x-padding-key": "pk",
		"x-padding-header": "PH", "x-padding-placement": "header", "x-padding-method": "tokenish", "uplink-http-method": "PUT",
		"session-placement": "header", "session-key": "SK", "seq-placement": "cookie", "seq-key": "qk", "uplink-data-placement": "header",
		"uplink-data-key": "DK", "uplink-chunk-size": "3000", "sc-max-each-post-bytes": 5000, "sc-min-posts-interval-ms": "30",
	}))
	if err != nil {
		t.Fatal(err)
	}
	e := got.XHTTP
	if e == nil || e.Headers["X-A"] != "b" || got.XPadding != [2]int32{200, 300} {
		t.Fatalf("%+v, %+v", got, e)
	}
	e.Headers = nil
	want := profile.XHTTPExtra{NoGRPCHeader: true, PaddingObfs: true, PaddingKey: "pk", PaddingHeader: "PH", PaddingPlacement: "header", PaddingMethod: "tokenish",
		UplinkMethod: "PUT", SessionPlacement: "header", SessionKey: "SK", SeqPlacement: "cookie", SeqKey: "qk", DataPlacement: "header", DataKey: "DK",
		ChunkSize: [2]int32{3000, 3000}, MaxEachPostBytes: [2]int32{5000, 5000}}
	if !reflect.DeepEqual(*e, want) {
		t.Errorf("%+v, want %+v", *e, want)
	}
	for value, want := range map[any][2]int32{0: {}, "0-0": {}, "1000-100": {100, 1000}, 50: {50, 50}, 100000000: {}, "x": {}} {
		if got, err := parseVLESSProxy(proxy(map[string]any{"x-padding-bytes": value})); err != nil || got.XPadding != want {
			t.Errorf("the padding %v: %+v, %v", value, got, err)
		}
	}
	if got, err := parseVLESSProxy(proxy(map[string]any{"session-placement": "new"})); got != nil || profile.VLESSReason(err) != profile.ReasonTransport {
		t.Errorf("a place that is not known: %v, %v", got, err)
	}
}
