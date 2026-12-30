package ipc

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
)

const callerSocket = "MISTGATE_TEST_SOCKET"

// shortDir: the path of a socket has room for 104 bytes, and t.TempDir's is longer.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func startSocket(t *testing.T, path string, access *CallerAccess) (stop func()) {
	t.Helper()
	manager := session.NewManager(engine.NewFake(engine.FakeConfig{}), settings.Defaults)
	listener, lock, err := listenSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveSocket(ctx, &Server{Manager: manager, callerAccess: access}, listener) }()
	stop = func() {
		if cancel == nil {
			return
		}
		cancel()
		cancel = nil
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("the server ended with %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("the server did not stop")
		}
		_ = lock.Close()
		manager.Close()
	}
	t.Cleanup(stop)
	return stop
}

// askSocket is the answer to one method; "closed" when the service hung up instead.
func askSocket(path, method string) string {
	conn, err := net.DialTimeout("unix", path, 5*time.Second)
	if err != nil {
		return "no connection: " + err.Error()
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	params := "{}"
	if method == "hello" {
		params = `{"client":"0.0.1"}`
	}
	_, _ = fmt.Fprintf(conn, `{"id":1,"method":%q,"params":%s}`+"\n", method, params)
	line, err := bufio.NewReader(conn).ReadString('\n')
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "closed"
	case err != nil:
		return err.Error()
	case strings.Contains(line, "not_trusted"):
		return "not_trusted"
	case strings.Contains(line, `"trusted":true`):
		return "trusted"
	case strings.Contains(line, `"state":"off"`):
		return "status"
	}
	return line
}

func TestTheSocketTellsTheWindowFromAnotherProgram(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root's service is TestRootsServiceKnowsTheAccounts")
	}
	path := filepath.Join(shortDir(t), "s")
	startSocket(t, path, nil)
	if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("a developer's socket is %v, %v, want 0600", info.Mode(), err)
	}
	if hello, status := askSocket(path, "hello"), askSocket(path, "status"); hello != "not_trusted" || status != "status" {
		t.Fatalf("another program got %q and %q", hello, status)
	}
	self, err := programPath(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MISTGATE_DEV_CLIENT", self)
	if hello := askSocket(path, "hello"); hello != "trusted" {
		t.Fatalf("the named program got %q", hello)
	}
}

func TestTheSocketTakesOnlyTheNameThatIsFree(t *testing.T) {
	path := filepath.Join(shortDir(t), "s")
	if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := listenSocket(path); err == nil {
		t.Fatal("a file was taken for a socket")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "x" {
		t.Fatalf("the file is gone: %q, %v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	left, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	left.SetUnlinkOnClose(false)
	_ = left.Close() // as a killed service leaves it
	stop := startSocket(t, path, nil)
	if _, _, err := listenSocket(path); err == nil {
		t.Fatal("a second service took the socket of one that runs")
	}
	if got := askSocket(path, "status"); got != "status" {
		t.Fatalf("the first service answers %q after that", got)
	}
	stop()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a stopped service left its socket: %v", err)
	}
}

// Go cannot take a connection from a socket whose own name is longer than its address structure, which the kernel allows.
// Any account can send one, and the service must not end by it.
func TestTheSocketOutlivesACallerWithALongName(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root's service is TestRootsServiceKnowsTheAccounts")
	}
	dir := shortDir(t)
	path := filepath.Join(dir, "s")
	startSocket(t, path, nil)
	address := func(name string) (*[256]byte, uintptr) {
		var raw [256]byte
		size := 2 + len(name) + 1
		raw[0], raw[1] = byte(size), syscall.AF_UNIX
		copy(raw[2:], name)
		return &raw, uintptr(size)
	}
	for range 3 {
		fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer syscall.Close(fd)
		long := filepath.Join(dir, strings.Repeat("x", 150))
		_ = os.Remove(long)
		raw, size := address(long)
		if _, _, errno := syscall.Syscall(syscall.SYS_BIND, uintptr(fd), uintptr(unsafe.Pointer(raw)), size); errno != 0 {
			t.Fatalf("bind to a long name: %v", errno)
		}
		raw, size = address(path)
		if _, _, errno := syscall.Syscall(syscall.SYS_CONNECT, uintptr(fd), uintptr(unsafe.Pointer(raw)), size); errno != 0 {
			t.Fatalf("connect: %v", errno)
		}
	}
	if got := askSocket(path, "status"); got != "status" {
		t.Fatalf("after such callers the service answers %q", got)
	}
}

// TestSocketCaller is not a test: TestRootsServiceKnowsTheAccounts runs it as the program that calls.
func TestSocketCaller(t *testing.T) {
	path := os.Getenv(callerSocket)
	if path == "" {
		t.Skip("run by another test")
	}
	fmt.Printf("answers=%s,%s\n", askSocket(path, "hello"), askSocket(path, "status"))
}

// The account comes from the kernel, so the callers are real processes of other accounts, and only root can start them.
// CI runs it with sudo.
func TestRootsServiceKnowsTheAccounts(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	self, err := programPath(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	window := filepath.Join(filepath.Dir(self), macAppProgram) // beside the service, which is this test
	if _, err := os.Lstat(window); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s is in the way: %v", window, err)
	}
	if err := os.WriteFile(window, program, 0755); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(window)
	path := filepath.Join(shortDir(t), "s")
	call := func(program string, uid uint32) string {
		t.Helper()
		cmd := exec.Command(program, "-test.run=^TestSocketCaller$", "-test.v")
		cmd.Dir = "/"
		cmd.Env = []string{callerSocket + "=" + path}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: 20}}
		out, err := cmd.CombinedOutput()
		_, answers, found := strings.Cut(string(out), "answers=")
		if err != nil || !found {
			t.Fatalf("the caller of account %d: %v\n%s", uid, err, out)
		}
		answers, _, _ = strings.Cut(answers, "\n")
		return answers
	}

	var saved []uint32
	stop := startSocket(t, path, NewUserAccess(nil, func(uid uint32) ([]uint32, error) { saved = append(saved, uid); return saved, nil }))
	if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0666 {
		t.Fatalf("root's socket is %v, %v, want 0666", info.Mode(), err)
	}
	t.Setenv("MISTGATE_DEV_CLIENT", self) // must mean nothing to root's service
	for _, c := range []struct {
		name, program string
		uid           uint32
		want          string
	}{
		{"another program, while nobody is recorded", self, 502, "not_trusted,status"},
		{"a system account", window, 65, "closed,closed"},
		{"root", window, 0, "not_trusted,status"},
		{"the first account with the window", window, 501, "trusted,status"},
		{"the second account with the window", window, 502, "closed,closed"},
		{"another program of the first account", self, 501, "not_trusted,status"},
	} {
		if got := call(c.program, c.uid); got != c.want {
			t.Errorf("%s got %q, want %q", c.name, got, c.want)
		}
	}
	if !slices.Equal(saved, []uint32{501}) {
		t.Errorf("recorded %v, want 501", saved)
	}
	stop()
	// 501 was allowed after the start: 502 still gets in, and is closed when the list is read
	stop = startSocket(t, path, NewUserAccess(nil, func(uint32) ([]uint32, error) { return []uint32{501}, nil }))
	if got := call(window, 502); got != "closed,closed" {
		t.Errorf("an account that another one came before got %q", got)
	}
	stop()
	startSocket(t, path, NewUserAccess([]uint32{502}, nil))
	if first, second := call(window, 501), call(window, 502); first != "closed,closed" || second != "trusted,status" {
		t.Errorf("with 502 on the list 501 got %q and 502 %q", first, second)
	}
}
