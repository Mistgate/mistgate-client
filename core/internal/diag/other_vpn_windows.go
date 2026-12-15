//go:build windows

package diag

import (
	"context"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

func DetectOtherVPN(ctx context.Context) (OtherVPN, error) {
	type outcome struct {
		value OtherVPN
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		list, err := winipcfg.GetAdaptersAddresses(windows.AF_UNSPEC, winipcfg.GAAFlagDefault)
		if err != nil {
			done <- outcome{err: err}
			return
		}
		var adapters []vpnAdapter
		for _, a := range list {
			adapters = append(adapters, vpnAdapter{id: uint64(a.LUID), name: a.FriendlyName(), description: a.Description(), ifType: uint32(a.IfType), up: a.OperStatus == winipcfg.IfOperStatusUp})
		}
		var routes []vpnRoute
		for _, family := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
			rows, err := winipcfg.GetIPForwardTable2(family)
			if err != nil {
				done <- outcome{err: err}
				return
			}
			for _, row := range rows {
				iface, err := row.InterfaceLUID.IPInterface(family)
				if err != nil {
					continue
				}
				routes = append(routes, vpnRoute{id: uint64(row.InterfaceLUID), prefix: row.DestinationPrefix.Prefix(), metric: uint64(row.Metric) + uint64(iface.Metric)})
			}
		}
		done <- outcome{value: classifyOtherVPN(adapters, routes)}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		return OtherVPN{}, ctx.Err()
	}
}
