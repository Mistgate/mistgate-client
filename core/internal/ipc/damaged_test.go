package ipc

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"github.com/mistgate/mistgate-client/core/internal/subs"
)

func TestDamagedFilesAreToldToTheWindow(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"settings.json": "", "routes.json": `{"vpn":{"sites":["a.example","b d"]}}`, "subscriptions.bin": "zeros"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	settingsStore, err := settings.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	geoStore, err := geo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	subsStore, err := subs.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{}), settings.Defaults)
	defer manager.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := &Server{Manager: manager, Logger: logger, Settings: settingsStore, Geo: geoStore, Subs: subsStore}
	// call gives the answer as the window gets it, or the error's code. It goes past dispatch, which would turn a panic
	// into an error.
	call := func(server *Server, method, params string, trusted bool) string {
		t.Helper()
		result, _, rpcError := server.handle(context.Background(), Request{Method: method, Params: json.RawMessage(params)}, trusted)
		if rpcError != nil {
			return rpcError.Code
		}
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	expect := func(server *Server, method, params, want string) {
		t.Helper()
		if got := call(server, method, params, true); got != want {
			t.Errorf("%s %s: %s, want %s", method, params, got, want)
		}
	}
	const all = `{"settings":true,"routes":"part","subs":true}`
	expect(server, "damaged.get", "", all)
	for _, method := range []string{"damaged.get", "damaged.seen"} {
		if got := call(server, method, `{"file":"settings"}`, false); got != "not_trusted" {
			t.Errorf("untrusted %s: %s", method, got)
		}
	}
	expect(server, "damaged.get", `{"file":"subs"}`, "bad_params")
	for _, params := range []string{``, `{}`, `{"file":"users"}`, `{"file":7}`, `{"file":"subs","all":true}`, `["subs"]`} {
		expect(server, "damaged.seen", params, "bad_params")
	}
	expect(server, "damaged.get", "", all)

	expect(server, "damaged.seen", `{"file":"settings"}`, `{"settings":false,"routes":"part","subs":true}`)
	expect(server, "damaged.seen", `{"file":"routes"}`, `{"settings":false,"routes":"","subs":true}`)
	expect(server, "damaged.seen", `{"file":"subs"}`, `{"settings":false,"routes":"","subs":false}`)
	expect(server, "damaged.seen", `{"file":"subs"}`, `{"settings":false,"routes":"","subs":false}`)

	bare := &Server{Manager: manager, Logger: logger}
	expect(bare, "damaged.get", "", `{"settings":false,"routes":"","subs":false}`)
	for _, file := range []string{"settings", "routes", "subs"} {
		expect(bare, "damaged.seen", `{"file":"`+file+`"}`, "service_error")
	}

	// a mark that cannot be written: the person is told again, and the window learns that
	stuck := t.TempDir()
	if err := os.WriteFile(filepath.Join(stuck, "settings.json"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(stuck, "settings.lost"), 0700); err != nil {
		t.Fatal(err)
	}
	if server.Settings, err = settings.Open(stuck); err != nil {
		t.Fatal(err)
	}
	expect(server, "damaged.seen", `{"file":"settings"}`, "service_error")
	expect(server, "damaged.get", "", `{"settings":true,"routes":"","subs":false}`)
}
