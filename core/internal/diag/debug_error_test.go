package diag

import (
	"context"
	"encoding/json"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"strings"
	"testing"
)

func TestEngineErrorNotSerialized(t *testing.T) {
	server, _ := checkProfile(context.Background(), profile.Profile{}, interfaceInfo{}, Config{})
	if server.Reason != "engine_error" || server.Err == "" {
		t.Fatalf("missing engine error: %+v", server)
	}
	server.Err = "secret_error_marker"
	raw, err := json.Marshal(Result{Servers: []Server{server}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), server.Err) {
		t.Fatalf("error serialized: %s", raw)
	}
}
