package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/session"
)

// The history is for the window alone: a debug bundle has none of it until the owner's preview shows it, nor has the log.
func TestHistoryIsForTheWindowOnly(t *testing.T) {
	server, _, sub, _, call := debugServer(t)
	fake := engine.NewFake(engine.FakeConfig{})
	fake.SetProfiles(profile.Profile{ID: "p1", Name: "name-mark-1", Sub: "s", Protocol: "vless"}, profile.Profile{ID: "p2", Name: "name-mark-2", Sub: "s", Protocol: "vless"})
	manager := session.NewManager(fake, server.Settings.Get)
	t.Cleanup(manager.Close)
	server.Manager = manager
	for _, id := range []string{"p1", "p2"} {
		if _, err := manager.Connect(context.Background(), engine.Target{Server: id, Protocol: "auto", Sub: "s"}); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			if status, err := manager.Status(context.Background()); err == nil && status.State == "connected" && status.ServerID == id {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("%+v, %v", status, err)
			}
		}
	}
	get := func(params string, trusted bool) (any, *RPCError) {
		result, _, rpcErr := server.dispatch(context.Background(), Request{ID: json.RawMessage("1"), Method: "history.get", Params: json.RawMessage(params)}, trusted)
		return result, rpcErr
	}
	result, rpcErr := get(`{}`, true)
	if data, _ := json.Marshal(result); rpcErr != nil || !strings.Contains(string(data), `"name":"name-mark-1"`) || !strings.Contains(string(data), `"by":"person"`) {
		t.Fatalf("history.get = %s, %v", data, rpcErr)
	}
	if result, rpcErr := get(`{}`, false); rpcErr == nil || rpcErr.Code != "not_trusted" || result != nil {
		t.Fatalf("an untrusted caller got %v, %v", result, rpcErr)
	}
	if _, rpcErr := get(`{"days":1}`, true); rpcErr == nil || rpcErr.Code != "bad_params" {
		t.Fatalf("unknown params: %v", rpcErr)
	}
	bundle, rpcErr := call("debug.preview", fmt.Sprintf(`{"sub":%q,"parts":["system","checks","log"]}`, sub))
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if all := fmt.Sprintf("%+v %+v", bundle, server.Logs.Entries()); strings.Contains(all, "name-mark") {
		t.Errorf("the history in the debug bundle or the log: %s", all)
	}
}
