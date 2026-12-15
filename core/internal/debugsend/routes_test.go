package debugsend

import (
	"encoding/json"
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"strings"
	"testing"
)

func TestRoutesAndEngineErrorsAreScrubbed(t *testing.T) {
	result := &diag.Result{Servers: []diag.Server{{ID: "path", Verdict: "app", Reason: "engine_error", Err: "connect secret.example 192.0.2.4"}}}
	bundle, err := Build(Input{Parts: []string{"checks"}, Mode: "smart", Checks: result, Routes: []RouteLine{{Label: "discord_gateway", Route: "vpn", Why: "rules", DNS: "tunnel"}, {Label: "secret.example", Route: "secret.example", Why: "secret.example", DNS: "secret.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(bundle.Lines)
	text := string(data)
	if !strings.Contains(text, "discord_gateway") || !strings.Contains(text, "connect") {
		t.Fatalf("missing data: %s", text)
	}
	if strings.Contains(text, "secret.example") || strings.Contains(text, "192.0.2.4") {
		t.Fatalf("private value leaked: %s", text)
	}
}
