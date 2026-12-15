package probereport

import (
	"encoding/json"
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"strings"
	"testing"
)

func TestEngineErrorExcludedFromReport(t *testing.T) {
	r := &diag.Result{Servers: []diag.Server{{ID: "path", Verdict: "app", Reason: "engine_error", Err: "secret_error_marker"}}}
	raw, err := json.Marshal(Build(r, nil, 0))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret_error_marker") {
		t.Fatalf("error leaked: %s", raw)
	}
}
