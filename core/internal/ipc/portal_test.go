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
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// The person quits the window during the count: nobody sees the network open any more, so it is closed.
func TestTheNetworkClosesWithTheWindowThatOpenedIt(t *testing.T) {
	store, err := settings.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set(map[string]json.RawMessage{"kill_switch": json.RawMessage(`"always"`)}); err != nil {
		t.Fatal(err)
	}
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{FailStartCode: "no_server_answers"}), store.Get)
	defer manager.Close()
	manager.Portal = &session.Portal{Ask: func(context.Context) (diag.Login, time.Duration, bool) { return diag.LoginAsked, 0, false }, NetworkKey: func() string { return "cafe" }}
	until := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			status, _ := manager.Status(context.Background())
			if status.Portal != nil && status.Portal.State == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("not %s: %+v", want, status)
			}
		}
	}
	server := &Server{Manager: manager, Settings: store}
	window := func() (net.Conn, func(method string) Response) {
		near, far := net.Pipe()
		go server.ServeConn(context.Background(), far, true)
		answers := bufio.NewReader(near)
		return near, func(method string) Response {
			t.Helper()
			_ = near.SetDeadline(time.Now().Add(5 * time.Second))
			if _, err := fmt.Fprintf(near, `{"id":1,"method":%q,"params":{}}`+"\n", method); err != nil {
				t.Fatal(err)
			}
			line, err := answers.ReadBytes('\n')
			var response Response
			if err != nil || json.Unmarshal(line, &response) != nil {
				t.Fatalf("%s: %s, %v", method, line, err)
			}
			return response
		}
	}
	first, call := window()
	defer first.Close()
	if response := call("portal.open"); response.Error == nil || response.Error.Code != "no_portal" {
		t.Fatalf("open with nothing found: %+v", response)
	}
	if _, err := manager.Connect(context.Background(), engine.Target{Server: "p1"}); err != nil {
		t.Fatal(err)
	}
	until("found")
	if response := call("portal.open"); response.Error != nil {
		t.Fatalf("%+v", response.Error)
	}
	until("open")
	other, callOther := window()
	callOther("status")
	_ = other.Close() // one that did not open it
	time.Sleep(20 * time.Millisecond)
	until("open")
	_ = first.Close()
	until("closed")
}
