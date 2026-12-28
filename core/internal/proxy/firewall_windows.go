//go:build windows

package proxy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// RuleName is the Windows Firewall rule that lets the home network reach the proxy ports.
const RuleName = "MistgateLocalProxy"

// FirewallRule makes the inbound rule let in these ports and no others; with none it takes the rule away. This program
// only, TCP, the private and domain profiles (never public), and only the machines of the local subnet. Windows Firewall
// blocks inbound connections by default, and our own kill-switch filters (WFP, another sub-layer) cannot lift that block.
// netsh is the plain way to do it, and the service runs as LocalSystem. Removing a rule that is not there is not an error.
func FirewallRule(ctx context.Context, ports []int) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// for all of it: the window waits 10 s for its answer, and a stuck firewall service must not hold the service's start
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return setRule(ctx, runNetsh, ruleKept, longPath(exe), ports)
}

func setRule(ctx context.Context, netsh func(context.Context, string) error, kept func() bool, exe string, ports []int) error {
	// The add would stand beside an earlier rule of this name, so that one goes first, and the port it let in with it.
	// The delete fails when there is no such rule, and netsh does not say that it was this. One that was cut short may have
	// left anything.
	if err := netsh(ctx, `advfirewall firewall delete rule name=`+RuleName); err != nil && (ctx.Err() != nil || kept()) {
		return err
	}
	if len(ports) == 0 {
		return nil
	}
	return netsh(ctx, addRule(exe, ports))
}

// ruleKept looks for the rule where Windows keeps them, which can be read with the firewall's service stuck or stopped too.
// When it cannot be read the rule counts as there.
func ruleKept() bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer key.Close()
	names, err := key.ReadValueNames(-1)
	if err != nil {
		return true
	}
	for _, name := range names {
		text, _, err := key.GetStringValue(name)
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, registry.ErrUnexpectedType) { // gone meanwhile, or no rule
			continue
		}
		if err != nil || strings.Contains(text, "|Name="+RuleName+"|") {
			return true
		}
	}
	return false
}

// longPath: netsh does not take a path with a short name in it (RUNNER~1).
func longPath(path string) string {
	from, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	long := make([]uint16, windows.MAX_LONG_PATH)
	if n, err := windows.GetLongPathName(from, &long[0], uint32(len(long))); err != nil || n == 0 || int(n) > len(long) {
		return path
	}
	return windows.UTF16ToString(long)
}

func addRule(exe string, ports []int) string {
	list := make([]string, len(ports))
	for i, port := range ports {
		list[i] = strconv.Itoa(port)
	}
	return `advfirewall firewall add rule name=` + RuleName + ` dir=in action=allow protocol=TCP localport=` + strings.Join(list, ",") +
		` program="` + exe + `" profile=private,domain remoteip=localsubnet enable=yes`
}

func runNetsh(ctx context.Context, arguments string) error {
	netsh := filepath.Join(os.Getenv("SystemRoot"), "System32", "netsh.exe")
	cmd := exec.CommandContext(ctx, netsh)
	// the whole line is given, so the quoting of the program path is exactly netsh's own syntax
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + netsh + `" ` + arguments, HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil { // killed by us, which Run calls "exit status 1"
			err = ctx.Err()
		}
		return fmt.Errorf("netsh: %w", err)
	}
	return nil
}
