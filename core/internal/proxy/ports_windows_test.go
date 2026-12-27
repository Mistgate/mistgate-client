package proxy

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// reservedPort is a port that Windows keeps. A CI machine is given one when it has none; a person's PC is left as it is.
func reservedPort(t *testing.T) int {
	t.Helper()
	find := func() int {
		out, err := exec.Command("netsh", "interface", "ipv4", "show", "excludedportrange", "protocol=tcp").Output()
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(out)) {
			if fields := strings.Fields(line); len(fields) >= 2 {
				first, err1 := strconv.Atoi(fields[0])
				last, err2 := strconv.Atoi(fields[1])
				for port := max(first, 1024); err1 == nil && err2 == nil && port <= last; port++ {
					if !taken(false, port) {
						return port
					}
				}
			}
		}
		return 0
	}
	port := find()
	if port == 0 && os.Getenv("GITHUB_ACTIONS") == "true" {
		if out, err := exec.Command("netsh", "interface", "ipv4", "add", "excludedportrange", "protocol=tcp", "startport=23999", "numberofports=1", "store=active").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		t.Cleanup(func() {
			_ = exec.Command("netsh", "interface", "ipv4", "delete", "excludedportrange", "protocol=tcp", "startport=23999", "numberofports=1").Run()
		})
		port = find()
	}
	if port == 0 {
		t.Skip("Windows keeps no port here")
	}
	return port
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

// The rule as Windows has it. It changes the firewall, so only a CI machine runs it.
func TestTheOldPortLeavesTheFirewall(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("changes the firewall of the PC")
	}
	rule := func() string {
		out, _ := exec.Command("netsh", "advfirewall", "firewall", "show", "rule", "name="+RuleName).CombinedOutput()
		return string(out)
	}
	t.Cleanup(func() { _ = FirewallRule(nil) })
	for _, ports := range [][]int{{23901, 23902}, {23903, 23902}, {23903}} {
		if err := FirewallRule(ports); err != nil {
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
	if err := FirewallRule(nil); err != nil || ruleKept() || strings.Contains(rule(), "2390") {
		t.Fatalf("%v, left:\n%s", err, rule())
	}
	if err := FirewallRule(nil); err != nil {
		t.Fatalf("no rule to take away: %v", err)
	}
}
