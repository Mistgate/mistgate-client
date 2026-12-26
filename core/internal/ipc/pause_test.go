package ipc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

func TestPauseCalls(t *testing.T) {
	store, err := settings.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set(map[string]json.RawMessage{"kill_switch": json.RawMessage(`"always"`)}); err != nil {
		t.Fatal(err)
	}
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{}), store.Get)
	defer manager.Close()
	server := &Server{Manager: manager, Settings: store}
	call := func(method, params string, trusted bool) (session.Status, string) {
		t.Helper()
		result, _, rpcErr := server.dispatch(context.Background(), Request{ID: json.RawMessage("1"), Method: method, Params: json.RawMessage(params)}, trusted)
		if rpcErr != nil {
			return session.Status{}, rpcErr.Code
		}
		return result.(session.Status), ""
	}
	refused := func(want, method, params string, trusted bool) {
		t.Helper()
		if _, code := call(method, params, trusted); code != want {
			t.Errorf("%s %s: %q, want %q", method, params, code, want)
		}
	}
	refused("not_on", "pause", `{"for":"1h","confirmed":true}`, true)
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1"}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if status, _ := manager.Status(context.Background()); status.State == "connected" {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("%+v", status)
		}
	}
	refused("needs_confirm", "pause", `{"for":"1h"}`, true)
	refused("bad_params", "pause", `{"for":"2h","confirmed":true}`, true)
	refused("bad_params", "pause", `{}`, true)
	refused("bad_params", "pause", `{"for":"1h","until":5}`, true)
	refused("bad_params", "pause.end", `{"for":"1h"}`, true)
	refused("not_trusted", "pause", `{"for":"1h","confirmed":true}`, false)
	refused("not_trusted", "pause.end", `{}`, false)
	status, code := call("pause", `{"for":"1h","confirmed":true}`, true)
	if code != "" || status.State != "paused" || status.Pause == nil {
		t.Fatalf("%+v, %q", status, code)
	}
	if text, _ := json.Marshal(status.Pause); string(text) != `{"state":"on","until_unix":`+jsonOf(t, status.Pause.UntilUnix)+`,"open":true}` {
		t.Fatalf("%s", text)
	}
	if status, code := call("pause.end", `{}`, true); code != "" || status.State != "connecting" || status.Pause != nil {
		t.Fatalf("%+v, %q", status, code)
	}
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	text, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
