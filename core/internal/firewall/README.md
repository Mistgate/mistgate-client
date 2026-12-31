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
- The service's TCP has no states in PF. A state made in the middle of a connection lets nothing in until the service sends
  something, and with two packets out before the server's next one PF may take the server's numbers for wrong ones and reset
  the connection. So what comes back is let in by the group of the socket it is for, never a bare SYN, and it is the system
  that checks the numbers. ICMP "too big" is let in for every program: PF cannot tell whose packet it is about, and
  leaves that to the system. While the network is closed, other ICMP errors about the service's TCP stay out, and a server that goes on
  sending to a connection the service has forgotten is not refused, it gives up by itself.
- The service's UDP has states, for a socket hears anybody. A server that speaks first after the rules is heard once the
  service has sent something.
- A datagram that comes to the service in pieces is dropped: PF looks at the pieces before the system puts them together, and
  a piece has no port to find a state by. To be settled before the engine calls these rules.
- Connections that macOS keeps past the kernel's own stack (Network.framework, programs of the system) and that were open
  before PF was first turned on are not stopped at once. The system gives this way up when it sees rules of ours; new
  connections are closed. To be settled before the engine calls these rules.
- The local proxy that a person opened is let in from the home network by its ports and the service's group (`ProxyPorts`),
  with the rest of the local network closed.

`.github/macos-pf.sh` tries the rules in the real PF, on CI only: it closes the machine's network, and a launchd job of its
own opens it again should the script die.
