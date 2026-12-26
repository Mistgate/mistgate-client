//go:build windows || darwin

package engine

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"

	"github.com/mistgate/mistgate-client/core/internal/profile"
	ttclient "github.com/mistgate/mistgate-client/core/internal/trusttunnel"
)

// verifyReason words why the tunnel check failed, for the log: a class of failure, never an address or a name.
func verifyReason(err error) string {
	var status interface{ StatusCode() int }
	var tt ttclient.StatusError
	switch {
	case errors.As(err, &tt) && tt.Warning != 0:
		return "the server answered " + strconv.Itoa(tt.Code) + ", warning " + strconv.Itoa(tt.Warning)
	case errors.As(err, &status):
		return "the server answered " + strconv.Itoa(status.StatusCode())
	case errors.Is(err, context.DeadlineExceeded):
		return "no answer in time"
	case errors.Is(err, errTTUnavailable):
		return "the session is gone"
	default:
		return "the connection was closed"
	}
}

func step(report func(Step), current Step) {
	if report != nil {
		report(current)
	}
}

func failure(code, message string) error {
	return &Failure{Code: code, Err: errors.New(message)}
}

// awgTunnelLine is the log's line for an AmneziaWG tunnel as it comes up, for support: whether it runs on the plain
// adapter or behind the stack, whose DNS it takes (in tunnelDNS's order), its MTU, whether the path has an IPv6
// address and whether the panel says no IPv6 leaves. Words and numbers only, never an address.
func awgTunnelLine(stack bool, customDNS []netip.Addr, p profile.Profile, mtu int) string {
	adapter, dns := "plain", "default"
	if stack {
		adapter = "stack"
	}
	switch {
	case len(customDNS) != 0:
		dns = "user"
	case p.AWG != nil && len(p.AWG.DNS) != 0:
		dns = "profile"
	case len(p.PanelDNS) != 0:
		dns = "panel"
	}
	ipv6 := p.AWG != nil && slices.ContainsFunc(p.AWG.Addresses, func(a netip.Prefix) bool { return a.Addr().Is6() })
	return "awg: tunnel adapter=" + adapter + " dns=" + dns + " mtu=" + strconv.Itoa(mtu) + " ipv6=" + strconv.FormatBool(ipv6) +
		" no_ipv6=" + strconv.FormatBool(p.NoIPv6)
}
