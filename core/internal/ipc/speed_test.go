package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/session"
)

func TestSpeedMethods(t *testing.T) {
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{}), nil)
	t.Cleanup(manager.Close)
	// the dial hangs until the run ends, so no name of a real host is ever asked for
	dialed := make(chan struct{}, 8)
	speed := diag.NewSpeedTest(diag.SpeedTestConfig{
		Connected: func() (string, string) { return "p1", "srv" },
		DialVPN: func(ctx context.Context, _ string, _ uint16) (net.Conn, error) {
			dialed <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}, func(state diag.SpeedTestState) { manager.Events().Publish("speed", state) })
	t.Cleanup(func() { speed.Cancel() })
	server := &Server{Manager: manager, Speed: speed}
	call := func(method, params string) (any, *session.Subscription, *RPCError) {
		t.Helper()
		request, parseErr := ParseRequest([]byte(fmt.Sprintf(`{"id":1,"method":%q,"params":%s}`, method, params)))
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		return server.dispatch(context.Background(), request, true)
	}
	state := func(method, params string) string {
		t.Helper()
		result, _, rpcErr := call(method, params)
		if rpcErr != nil {
			t.Fatalf("%s %s: %+v", method, params, rpcErr)
		}
		out, _ := json.Marshal(result)
		return string(out)
	}
	want := func(state, code, stage string) string {
		return fmt.Sprintf(`{"state":%q,"error":%q,"direct":false,"stage":%q,"now_mbps":0,"via":null,"direct_result":null,"limit_mb":260}`, state, code, stage)
	}
	for method, params := range map[string][]string{
		"speed.run":    {`{"direct":1}`, `{"other":true}`, `[]`},
		"speed.get":    {`{"direct":true}`, `1`},
		"speed.cancel": {`{"direct":true}`, `[]`},
	} {
		for _, p := range params {
			if _, _, rpcErr := call(method, p); rpcErr == nil || rpcErr.Code != "bad_params" {
				t.Errorf("%s %s = %+v, want bad_params", method, p, rpcErr)
			}
		}
	}
	if got := state("speed.get", `{}`); got != want("idle", "", "") {
		t.Fatalf("idle: %s", got)
	}
	if _, _, rpcErr := call("speed.run", `{"direct":true}`); rpcErr == nil || rpcErr.Code != "no_vpn_result" {
		t.Fatalf("direct without a result = %+v", rpcErr)
	}
	_, sub, rpcErr := call("subscribe", `{"events":["speed"]}`)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	defer sub.Close()
	select {
	case <-dialed:
		t.Fatal("a run started by itself")
	default:
	}
	for _, params := range []string{`{}`, `{"direct":false}`} { // the second one finds it running
		if got := state("speed.run", params); got != want("running", "", "down") {
			t.Fatalf("speed.run %s: %s", params, got)
		}
	}
	select {
	case <-dialed:
	case <-time.After(2 * time.Second):
		t.Fatal("the run does not dial")
	}
	if got := state("speed.cancel", `null`); got != want("failed", "cancelled", "") {
		t.Fatalf("speed.cancel: %s", got)
	}
	var last []byte
	for done := false; !done; {
		select {
		case event := <-sub.C:
			if event.Name != "speed" {
				t.Fatalf("event %q", event.Name)
			}
			last, _ = json.Marshal(event.Data)
			done = event.Data.(diag.SpeedTestState).State != "running"
		case <-time.After(2 * time.Second):
			t.Fatal("no final event")
		}
	}
	if string(last) != want("failed", "cancelled", "") {
		t.Errorf("the final event: %s", last)
	}
	server.Speed = nil
	for _, method := range []string{"speed.run", "speed.get", "speed.cancel"} {
		if _, _, rpcErr := call(method, `{}`); rpcErr == nil || rpcErr.Code != "service_error" {
			t.Errorf("%s without a speed test = %+v", method, rpcErr)
		}
	}
}

// The run is cancelled when the connection of the window that asked for it closes, and not when another one does.
func TestSpeedRunEndsWithItsWindow(t *testing.T) {
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{}), nil)
	t.Cleanup(manager.Close)
	speed := diag.NewSpeedTest(diag.SpeedTestConfig{
		Connected: func() (string, string) { return "p1", "srv" },
		DialVPN: func(ctx context.Context, _ string, _ uint16) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}, nil)
	t.Cleanup(func() { speed.Cancel() })
	server := &Server{Manager: manager, Speed: speed}
	window := func() (net.Conn, func(method string)) {
		near, far := net.Pipe()
		go server.ServeConn(context.Background(), far, true)
		answers := bufio.NewReader(near)
		return near, func(method string) {
			t.Helper()
			_ = near.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err := fmt.Fprintf(near, `{"id":1,"method":%q,"params":{}}`+"\n", method); err != nil {
				t.Fatal(err)
			}
			if _, err := answers.ReadBytes('\n'); err != nil {
				t.Fatal(err)
			}
		}
	}
	first, call := window()
	defer first.Close()
	other, callOther := window()
	call("speed.run")
	callOther("speed.run") // it finds the run, and does not own it
	_ = other.Close()
	time.Sleep(20 * time.Millisecond)
	call("speed.get")
	if state := speed.Get(); state.State != "running" {
		t.Fatalf("after another window left: %+v", state)
	}
	_ = first.Close()
	for end := time.Now().Add(2 * time.Second); speed.Get().State == "running"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the run goes on without its window")
		}
	}
	if state := speed.Get(); state.Error != "cancelled" {
		t.Errorf("state %+v", state)
	}
}
