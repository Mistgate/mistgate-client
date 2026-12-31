package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/proxy"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// freePort is a port nobody has. Not one from the system (":0"): those come one after another, and a test in another
// process would get this one next, or have the one above it. And from below them: Windows' own services listen on every
// address there, which does not stop a listener on the loopback, and the proxy says that the port is taken.
func freePort(t *testing.T) int {
	t.Helper()
	for range 100 {
		port, free := 10000+rand.IntN(22000), true
		for _, host := range []string{"0.0.0.0", "127.0.0.1"} { // on Windows either can be had when the other is taken
			ln, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
			if err != nil {
				free = false
				break
			}
			_ = ln.Close()
		}
		if free {
			return port
		}
	}
	t.Fatal("no free port")
	return 0
}

func proxyServer(t *testing.T, logs *bytes.Buffer) (*Server, func(method, params string, trusted bool) (any, *RPCError)) {
	t.Helper()
	dataDir := t.TempDir()
	settingsStore, err := settings.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	socks, web := freePort(t), freePort(t)
	for web == socks {
		web = freePort(t)
	}
	if _, err := settingsStore.Set(map[string]json.RawMessage{
		"proxy_socks_port": json.RawMessage(strconv.Itoa(socks)), "proxy_http_port": json.RawMessage(strconv.Itoa(web)),
	}); err != nil {
		t.Fatal(err)
	}
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{}), settingsStore.Get)
	t.Cleanup(manager.Close)
	local := proxy.New(proxy.Config{
		Dir: dataDir, Settings: settingsStore.Get,
		Host: func() string { return "192.168.1.5" },
		Dial: func(context.Context, string, uint16) (net.Conn, error) { return nil, engine.ErrNoTunnel },
	})
	t.Cleanup(local.Close)
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	server := &Server{Manager: manager, Settings: settingsStore, Proxy: local, Logger: logger}
	return server, func(method, params string, trusted bool) (any, *RPCError) {
		t.Helper()
		request, err := ParseRequest([]byte(fmt.Sprintf(`{"id":1,"method":%q,"params":%s}`, method, params)))
		if err != nil {
			t.Fatal(err)
		}
		result, _, rpcErr := server.dispatch(context.Background(), request, trusted)
		return result, rpcErr
	}
}

func asObject(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatal(err)
	}
	return object
}

func TestProxyRPCShapeAndTrust(t *testing.T) {
	var logs bytes.Buffer
	server, call := proxyServer(t, &logs)
	object := asObject(t, mustCall(t, call, "proxy.get"))
	for key, want := range map[string]any{"on": false, "lan": false, "local_login": false, "host": "192.168.1.5", "user": "mistgate", "password": "",
		"socks_error": "", "http_error": "", "clients": 0.0} {
		if got, ok := object[key]; !ok || got != want {
			t.Errorf("proxy.get[%q] = %v, want %v", key, got, want)
		}
	}
	if object["socks_port"] == nil || object["http_port"] == nil || len(object) != 11 {
		t.Errorf("proxy.get = %v", object)
	}
	for _, method := range []string{"proxy.get", "proxy.password"} {
		if _, rpcErr := call(method, `{}`, false); rpcErr == nil || rpcErr.Code != "not_trusted" {
			t.Errorf("%s from an untrusted caller: %v", method, rpcErr)
		}
		if _, rpcErr := call(method, `{"x":1}`, true); rpcErr == nil || rpcErr.Code != "bad_params" {
			t.Errorf("%s with params: %v", method, rpcErr)
		}
	}
	// a service built without the proxy says so
	server.Proxy = nil
	if _, rpcErr := call("proxy.get", `{}`, true); rpcErr == nil || rpcErr.Code != "service_error" {
		t.Errorf("no proxy: %v", rpcErr)
	}
}

func TestProxyPasswordRPCAndTheLogs(t *testing.T) {
	var logs bytes.Buffer
	server, call := proxyServer(t, &logs)
	first, rpcErr := call("proxy.password", `{}`, true)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	password := asObject(t, first)["password"].(string)
	if len(password) != 16 {
		t.Fatalf("password = %q", password)
	}
	if got := asObject(t, mustCall(t, call, "proxy.get"))["password"]; got != password {
		t.Fatalf("proxy.get password = %v, want the one just made", got)
	}
	second := asObject(t, mustCall(t, call, "proxy.password"))["password"].(string)
	if second == password {
		t.Fatal("the password did not change")
	}
	// nothing secret goes to the log, to settings.get or to the settings event
	if strings.Contains(logs.String(), password) || strings.Contains(logs.String(), second) {
		t.Fatalf("the log has a password:\n%s", logs.String())
	}
	encoded, _ := json.Marshal(server.Settings.Get())
	if strings.Contains(string(encoded), second) || strings.Contains(string(encoded), "password") {
		t.Fatalf("settings carry the password: %s", encoded)
	}
}

func mustCall(t *testing.T, call func(string, string, bool) (any, *RPCError), method string) any {
	t.Helper()
	result, rpcErr := call(method, `{}`, true)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	return result
}

func TestSettingsSetStartsAndStopsTheProxy(t *testing.T) {
	var logs bytes.Buffer
	server, call := proxyServer(t, &logs)
	set := func(params string) {
		t.Helper()
		if _, rpcErr := call("settings.set", params, true); rpcErr != nil {
			t.Fatal(rpcErr)
		}
	}
	address := func() string {
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(int(asObject(t, mustCall(t, call, "proxy.get"))["socks_port"].(float64))))
	}
	listening := func() bool {
		conn, err := net.DialTimeout("tcp", address(), time.Second)
		if err == nil {
			conn.Close()
		}
		return err == nil
	}
	if listening() {
		t.Fatal("listening before it was switched on")
	}
	set(`{"proxy":true}`)
	// the answer to the next proxy.get already shows the result
	object := asObject(t, mustCall(t, call, "proxy.get"))
	if object["on"] != true || object["socks_error"] != "" || object["http_error"] != "" || object["password"] == "" || !listening() {
		t.Fatalf("after proxy=true: %v", object)
	}
	set(`{"proxy_lan":true}`)
	if object := asObject(t, mustCall(t, call, "proxy.get")); object["lan"] != true || !listening() {
		t.Fatalf("after proxy_lan=true: %v", object)
	}
	if _, rpcErr := call("settings.set", `{"proxy":"yes"}`, true); rpcErr == nil || rpcErr.Code != "bad_params" {
		t.Fatalf("bad value: %v", rpcErr)
	}
	set(`{"proxy":false}`)
	if object := asObject(t, mustCall(t, call, "proxy.get")); object["on"] != false || object["lan"] != false || listening() {
		t.Fatalf("after proxy=false: %v", object)
	}
	if !server.Settings.Get().ProxyLAN {
		t.Fatal("proxy_lan was not kept")
	}
}

func TestTheLoginOfThisMachineIsNeededAtOnce(t *testing.T) {
	var logs bytes.Buffer
	_, call := proxyServer(t, &logs)
	for _, params := range []string{`{"proxy":true}`, `{"proxy_local_login":true}`} {
		if _, rpcErr := call("settings.set", params, true); rpcErr != nil {
			t.Fatal(rpcErr)
		}
	}
	object := asObject(t, mustCall(t, call, "proxy.get"))
	if object["local_login"] != true {
		t.Fatalf("proxy.get = %v", object)
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(object["socks_port"].(float64)))), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	answer := make([]byte, 2)
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, answer); err != nil || answer[1] != 0xFF {
		t.Fatalf("answer %v, %v", answer, err)
	}
}

func TestFreePortChangesOnlyTheProxyThatAsked(t *testing.T) {
	var logs bytes.Buffer
	server, call := proxyServer(t, &logs)
	before := server.Settings.Get()
	blocker, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(before.ProxyHTTPPort)))
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	if _, rpcErr := call("settings.set", `{"proxy":true}`, true); rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if object := asObject(t, mustCall(t, call, "proxy.get")); object["http_error"] != "port_busy" || object["socks_error"] != "" {
		t.Fatalf("busy: %v", object)
	}
	answer, rpcErr := call("proxy.free_port", `{"port":"http"}`, true)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	after := server.Settings.Get()
	if object := asObject(t, answer); object["http_error"] != "" || object["http_port"] != float64(after.ProxyHTTPPort) {
		t.Fatalf("answer: %v", object)
	}
	if after.ProxyHTTPPort == before.ProxyHTTPPort || after.ProxySocksPort != before.ProxySocksPort {
		t.Fatalf("before %+v, after %+v", before, after)
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(after.ProxyHTTPPort)), time.Second)
	if err != nil {
		t.Fatal("the new port does not listen")
	}
	conn.Close()
	// a port that the person chose is in force when the answer comes
	chosen := freePort(t)
	if _, rpcErr := call("settings.set", fmt.Sprintf(`{"proxy_http_port":%d}`, chosen), true); rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if conn, err = net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(chosen)), time.Second); err != nil {
		t.Fatal("the chosen port does not listen")
	}
	conn.Close()
	after = server.Settings.Get()
	// one that works keeps its port
	if _, rpcErr := call("proxy.free_port", `{"port":"socks"}`, true); rpcErr != nil || server.Settings.Get() != after {
		t.Fatalf("%v, %+v", rpcErr, server.Settings.Get())
	}
	for _, params := range []string{`{}`, `{"port":"ftp"}`, `{"port":1080}`} {
		if _, rpcErr := call("proxy.free_port", params, true); rpcErr == nil || rpcErr.Code != "bad_params" {
			t.Errorf("%s: %v", params, rpcErr)
		}
	}
	if _, rpcErr := call("proxy.free_port", `{"port":"http"}`, false); rpcErr == nil || rpcErr.Code != "not_trusted" {
		t.Errorf("an untrusted caller: %v", rpcErr)
	}
}

// Another program may take the port that was found before the proxy listens on it: then the search goes on, but not for ever.
func TestFreePortGoesOnWhenTheFoundOneIsTaken(t *testing.T) {
	for _, c := range []struct {
		name  string
		taken int // so many found ports are taken before the proxy gets there
		err   string
	}{{"once", 1, ""}, {"as often as it is tried", freePortTries, "port_busy"}} {
		t.Run(c.name, func(t *testing.T) {
			var logs bytes.Buffer
			server, call := proxyServer(t, &logs)
			first := server.Settings.Get().ProxyHTTPPort
			seen := []int{first}
			take := func(port int) {
				// Windows gives ports out one after another: a test beside this one may have it for a moment
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
					if ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil {
						t.Cleanup(func() { _ = ln.Close() })
						return
					}
				}
				t.Errorf("port %d stays taken", port)
			}
			take(first)
			// the proxy asks for its settings after the new port is saved and before it listens there
			server.Proxy = proxy.New(proxy.Config{Dir: t.TempDir(), Settings: func() settings.Settings {
				now := server.Settings.Get()
				if port := now.ProxyHTTPPort; port != seen[len(seen)-1] {
					if seen = append(seen, port); len(seen) <= c.taken+1 {
						take(port)
					}
				}
				return now
			}})
			t.Cleanup(server.Proxy.Close)
			if _, rpcErr := call("settings.set", `{"proxy":true}`, true); rpcErr != nil {
				t.Fatal(rpcErr)
			}
			answer, rpcErr := call("proxy.free_port", `{"port":"http"}`, true)
			if rpcErr != nil {
				t.Fatal(rpcErr)
			}
			object := asObject(t, answer)
			if object["http_error"] != c.err || object["http_port"] != float64(server.Settings.Get().ProxyHTTPPort) {
				t.Errorf("after the ports %v: %v, %v", seen, object["http_port"], object["http_error"])
			}
			if len(seen) <= c.taken || len(seen) > freePortTries+1 {
				t.Errorf("ports tried: %v", seen)
			}
		})
	}
}
