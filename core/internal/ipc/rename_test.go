package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"github.com/mistgate/mistgate-client/core/internal/subs"
)

// Every answer that carries the subscription has the person's own name for it, and never two names.
func TestRenameCalls(t *testing.T) {
	store, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const link = "hy2://auth@node.example:443#Node"
	sub, err := store.Add(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{}), func() settings.Settings { return settings.Settings{} })
	t.Cleanup(manager.Close)
	server := &Server{Manager: manager, Subs: store}
	call := func(method, params string, trusted bool) (string, string) {
		t.Helper()
		request, bad := ParseRequest([]byte(fmt.Sprintf(`{"id":1,"method":%q,"params":%s}`, method, params)))
		if bad != nil {
			t.Fatal(bad)
		}
		result, _, rpcErr := server.dispatch(context.Background(), request, trusted)
		if rpcErr != nil {
			return "", rpcErr.Code
		}
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return string(data), ""
	}
	rename := fmt.Sprintf(`{"id":%q,"name":"Mine"}`, sub.ID)
	for _, c := range [][2]string{{"subs.rename", rename}, {"subs.list", `{}`}, {"subs.refresh", fmt.Sprintf(`{"id":%q}`, sub.ID)}} {
		if got, code := call(c[0], c[1], true); code != "" || !strings.Contains(got, `"name":"Mine"`) || strings.Contains(got, "own_name") {
			t.Fatalf("%s: %s %s", c[0], got, code)
		}
	}
	for params, want := range map[string]string{
		`{"id":"nobody","name":"x"}`:              "unknown_subscription",
		`{"name":"x"}`:                            "bad_params",
		fmt.Sprintf(`{"id":%q}`, sub.ID):          "bad_params",
		fmt.Sprintf(`{"id":%q,"name":1}`, sub.ID): "bad_params",
	} {
		if _, code := call("subs.rename", params, true); code != want {
			t.Errorf("%s: %q, want %q", params, code, want)
		}
	}
	if _, code := call("subs.rename", rename, false); code != "not_trusted" {
		t.Errorf("an untrusted caller: %q", code)
	}
}
