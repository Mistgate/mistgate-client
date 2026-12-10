package ipc

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

func bypassServer(t *testing.T, funcs engine.BypassState, check func() (engine.BypassState, error)) (*Server, func(method, params string) (any, *session.Subscription, *RPCError)) {
	t.Helper()
	store, err := settings.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{}), store.Get)
	t.Cleanup(manager.Close)
	server := &Server{Manager: manager, Settings: store}
	if check != nil {
		server.Bypass = BypassFuncs{Get: func() engine.BypassState { return funcs }, Check: check}
	}
	call := func(method, params string) (any, *session.Subscription, *RPCError) {
		t.Helper()
		request, parseErr := ParseRequest([]byte(fmt.Sprintf(`{"id":1,"method":%q,"params":%s}`, method, params)))
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		return server.dispatch(context.Background(), request, true)
	}
	return server, call
}

func TestBypassMethods(t *testing.T) {
	state := engine.BypassState{Active: true, Check: engine.BypassCheck{Running: true, Total: 2}}
	var checkErr error
	_, call := bypassServer(t, state, func() (engine.BypassState, error) { return state, checkErr })
	for _, method := range []string{"bypass.get", "bypass.check"} {
		for _, params := range []string{`{"services":["a"]}`, `[]`, `1`} {
			if _, _, rpcErr := call(method, params); rpcErr == nil || rpcErr.Code != "bad_params" {
				t.Fatalf("%s %s = %+v, want bad_params", method, params, rpcErr)
			}
		}
		for _, params := range []string{`{}`, `null`} {
			if _, _, rpcErr := call(method, params); rpcErr != nil {
				t.Fatalf("%s %s = %+v", method, params, rpcErr)
			}
		}
	}
	result, _, _ := call("bypass.get", `{}`)
	if got, ok := result.(engine.BypassState); !ok || !got.Active || got.Check.Total != 2 {
		t.Fatalf("bypass.get = %#v", result)
	}
	result, _, _ = call("bypass.check", `{}`)
	if got, ok := result.(engine.BypassState); !ok || !got.Check.Running {
		t.Fatalf("bypass.check = %#v", result)
	}
	for err, code := range map[error]string{
		engine.ErrBypassOff:     "bypass_off",
		engine.ErrBypassOffline: "offline",
		errors.New("x"):         "service_error",
	} {
		checkErr = err
		if _, _, rpcErr := call("bypass.check", `{}`); rpcErr == nil || rpcErr.Code != code {
			t.Fatalf("bypass.check with %v = %+v, want %s", err, rpcErr, code)
		}
	}
}

func TestBypassWithoutFunctions(t *testing.T) {
	_, call := bypassServer(t, engine.BypassState{}, nil)
	for _, method := range []string{"bypass.get", "bypass.check"} {
		if _, _, rpcErr := call(method, `{}`); rpcErr == nil || rpcErr.Code != "service_error" {
			t.Fatalf("%s = %+v, want service_error", method, rpcErr)
		}
	}
}

func TestSubscribeBypassEvent(t *testing.T) {
	server, call := bypassServer(t, engine.BypassState{}, nil)
	_, subscription, rpcErr := call("subscribe", `{"events":["bypass"]}`)
	if rpcErr != nil || subscription == nil {
		t.Fatalf("subscribe = %+v", rpcErr)
	}
	defer subscription.Close()
	server.Manager.Events().Publish("status", session.Status{}) // not asked for
	server.Manager.Events().Publish("bypass", engine.BypassState{Active: true})
	select {
	case event := <-subscription.C:
		if state, ok := event.Data.(engine.BypassState); event.Name != "bypass" || !ok || !state.Active {
			t.Fatalf("event = %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("the bypass event was not forwarded")
	}
}
