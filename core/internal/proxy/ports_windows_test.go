package proxy

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// reservedPort is a port that Windows keeps from everyone, as it does for Hyper-V and WSL, until the end of the test. One
// reserved with netsh will not do: Windows only leaves it out when it hands ports out, and a program that names it gets it.
func reservedPort(t *testing.T) int {
	t.Helper()
	const acquirePortReservation = windows.IOC_IN | windows.IOC_VENDOR | 100 // SIO_ACQUIRE_PORT_RESERVATION
	s, err := windows.Socket(windows.AF_INET, windows.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.Closesocket(s) }) // the reservation goes with the socket
	var out [16]byte                                 // INET_PORT_RESERVATION_INSTANCE, the port first, in network order
	var n uint32
	for range 100 {
		in := [4]byte{2: 1} // INET_PORT_RANGE: this port, one of them
		binary.BigEndian.PutUint16(in[:], uint16(somePort()))
		if err = windows.WSAIoctl(s, acquirePortReservation, &in[0], uint32(len(in)), &out[0], uint32(len(out)), &n, nil, 0); err == nil {
			return int(binary.BigEndian.Uint16(out[:]))
		}
	}
	t.Fatal(err)
	return 0
}

func TestAPortKeptByWindowsIsNotCalledBusy(t *testing.T) {
	kept, free := reservedPort(t), freePorts(t, 1)[0]
	h := newHarness(t)
	if state := h.at(free, kept, false); state.SocksError != "" || state.HTTPError != portReserved {
		t.Fatalf("port %d: %+v", kept, state)
	}
	h.works(t, free)
	_, port, _ := h.p.FreePort("http")
	if state := h.at(free, port, false); port == 0 || state.HTTPError != "" {
		t.Fatalf("found %d: %+v", port, state)
	}
}

// Windows lets us have 127.0.0.1 at a port where another program listens on every address, or refuses it with the error
// of a reserved port when that program holds it for itself alone. Either way the port is that program's.
func TestAProgramOnEveryAddressHasThePort(t *testing.T) {
	const exclusive = ^4 // SO_EXCLUSIVEADDRUSE
	for name, c := range map[string]struct {
		network, address string
		exclusive        bool
	}{
		"IPv4":           {"tcp4", "0.0.0.0:0", false},
		"IPv4 exclusive": {"tcp4", "0.0.0.0:0", true},
		"both":           {"tcp", "[::]:0", false}, // IPv6 too
		"both exclusive": {"tcp", "[::]:0", true},
	} {
		t.Run(name, func(t *testing.T) {
			config := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
				var err error
				if c.exclusive {
					_ = raw.Control(func(fd uintptr) { err = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, exclusive, 1) })
				}
				return err
			}}
			ln, err := config.Listen(context.Background(), c.network, c.address)
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			busy, free := ln.Addr().(*net.TCPAddr).Port, freePorts(t, 1)[0]
			h := newHarness(t)
			for _, lan := range []bool{false, true} {
				if state := h.at(free, busy, lan); state.SocksError != "" || state.HTTPError != portBusy {
					t.Errorf("home network %v: %+v", lan, state)
				}
			}
		})
	}
}

func TestTheRuleNamesThePortsAndNothingWider(t *testing.T) {
	want := `advfirewall firewall add rule name=MistgateLocalProxy dir=in action=allow protocol=TCP localport=1081,8081` +
		` program="C:\Program Files\Mistgate\x.exe" profile=private,domain remoteip=localsubnet enable=yes`
	if got := addRule(`C:\Program Files\Mistgate\x.exe`, []int{1081, 8081}); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// A rule that may still be there is an error, so that it is tried again: the old port would stay open.
func TestARuleThatDoesNotGoIsAnError(t *testing.T) {
	no := errors.New("no")
	for name, c := range map[string]struct {
		remove      error
		kept        bool
		fails, adds bool
	}{
		"gone":           {nil, false, false, true},
		"there was none": {no, false, false, true},
		"still there":    {no, true, true, false},
	} {
		for _, ports := range [][]int{{1081}, nil} {
			added := false
			err := setRule(context.Background(), func(_ context.Context, line string) error {
				if strings.Contains(line, " delete ") {
					return c.remove
				}
				added = true
				return nil
			}, func() bool { return c.kept }, "x.exe", ports)
			if (err != nil) != c.fails || added != (c.adds && ports != nil) {
				t.Errorf("%s, ports %v: %v, added %v", name, ports, err, added)
			}
		}
	}
}

// A netsh that was killed says that the time was up, and the rule counts as not set, whatever Windows shows now.
func TestANetshThatIsCutShort(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if err := runNetsh(ctx, "advfirewall show allprofiles"); !errors.Is(err, context.DeadlineExceeded) { // it only reads
		t.Errorf("%v", err)
	}
	<-ctx.Done()
	if setRule(ctx, runNetsh, func() bool { return false }, "x.exe", nil) == nil {
		t.Error("the rule counts as gone")
	}
}

// The rule as Windows has it. It changes the firewall, so only a CI machine runs it.
func TestTheOldPortLeavesTheFirewall(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("changes the firewall of the PC")
	}
	rule := func() string {
		out, _ := exec.Command("netsh", "advfirewall", "firewall", "show", "rule", "name="+RuleName).CombinedOutput()
		return string(out)
	}
	// netsh of a CI machine takes longer than the 8 s now and then: the proxy tries again, and so does this
	set := func(ports []int) error {
		err := FirewallRule(context.Background(), ports)
		for try := 0; try < 2 && errors.Is(err, context.DeadlineExceeded); try++ {
			t.Log(err)
			err = FirewallRule(context.Background(), ports)
		}
		return err
	}
	t.Cleanup(func() { _ = set(nil) })
	for _, ports := range [][]int{{23901, 23902}, {23903, 23902}, {23903}} {
		if err := set(ports); err != nil {
			t.Fatal(err)
		}
		if !ruleKept() {
			t.Fatal("the rule is not found where Windows keeps it")
		}
		text := rule()
		for port := 23901; port <= 23903; port++ {
			asked := false
			for _, p := range ports {
				asked = asked || p == port
			}
			if strings.Contains(text, strconv.Itoa(port)) != asked {
				t.Fatalf("asked for %v, the rule is\n%s", ports, text)
			}
		}
	}
	if err := set(nil); err != nil || ruleKept() || strings.Contains(rule(), "2390") {
		t.Fatalf("%v, left:\n%s", err, rule())
	}
	if err := set(nil); err != nil {
		t.Fatalf("no rule to take away: %v", err)
	}
}
