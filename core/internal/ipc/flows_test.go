package ipc

import (
	"encoding/json"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/engine"
)

func TestFlowsNow(t *testing.T) {
	server := appsServer(t, nil)
	asked := ""
	server.Flows = func(state string) engine.LiveResult {
		asked = state
		return engine.LiveResult{Source: "system", Apps: []engine.LiveApp{{Path: `c:\a.exe`, Name: "A", Direct: 2}}}
	}
	if result, rpcErr := call(t, server, false, "flows.now", ""); result != nil || rpcErr == nil || rpcErr.Code != "not_trusted" || asked != "" {
		t.Fatalf("untrusted caller got %#v, %#v; want not_trusted", result, rpcErr)
	}
	result, rpcErr := call(t, server, true, "flows.now", "")
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	encoded, _ := json.Marshal(result)
	if want := `{"source":"system","apps":[{"path":"c:\\a.exe","name":"A","vpn":0,"direct":2,"bypass":0}]}`; string(encoded) != want || asked != "off" {
		t.Fatalf("flows.now = %s for %q\nwant        %s", encoded, asked, want)
	}
	if _, rpcErr := call(t, server, true, "flows.now", `{"x":1}`); rpcErr == nil || rpcErr.Code != "bad_params" {
		t.Fatalf("params given: %#v; want bad_params", rpcErr)
	}
	server.Flows = nil
	if _, rpcErr := call(t, server, true, "flows.now", ""); rpcErr == nil || rpcErr.Code != "service_error" {
		t.Fatalf("flows.now without a source: %#v", rpcErr)
	}
}
