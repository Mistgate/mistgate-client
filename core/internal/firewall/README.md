# firewall

The kill switch's rules. This is `tunnel/firewall` from WireGuard for Windows v1.1.1
(golang.zx2c4.com/wireguard/windows, MIT, see COPYING), copied because its rule helpers are not exported.

Ours: `lan.go` (the local network stays reachable), its optional call in `blocker.go`, replacing an existing dynamic
session only after the new session commits, installing DNS rules independently of full restrictions (and DNS deny
filters when the allowed server list is empty), and the "Mistgate" display names. `EnableFirewall` takes `allowLAN`;
when `doNotRestrict` is true it installs only DNS rules, if resolvers were supplied.
Everything else is upstream, unchanged: take fixes from there.

macOS: `pf_rules.go`, `pf_guard.go` and `pf_darwin.go` (with their tests) are ours, not WireGuard's: the kill switch's PF
anchor `com.apple/100.mistgate` (rule text, load/check/remove, the guard that re-enables PF after an outside `pfctl -d`)
and the `pfctl` runner. Only `pf_darwin.go` and the tests of the real PF are for darwin alone, the rest is tested on any host. The engine does not call
them yet; `mistgate-clientd uninstall` calls `Remove`. `Apply`, `Remove` and `Closes` stand for `EnableFirewall`,
`DisableFirewall` and `Closes` of Windows. What differs from Windows:

- The rules outlive the process: after a crash the network stays as it was held until the next start of the service sets its
  own over them, `uninstall` takes them away, or the Mac is restarted (PF forgets everything then). The token of our PF
  reference is in `/Library/Mistgate/pf.json` (root only), so that it is given back and does not pile up.
- PF is shared. We touch our anchor and our reference, never the main rules, others' anchors or states. A connection others'
  rules made a state for before ours were set goes on past them; the stock rules of macOS make none.
- The local proxy that a person opened is let in from the home network by its ports and the service's group (`ProxyPorts`),
  with the rest of the local network closed.

`.github/macos-pf.sh` tries the rules in the real PF, on CI only: it closes the machine's network, and a launchd job of its
own opens it again should the script die.
