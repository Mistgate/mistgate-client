/* SPDX-License-Identifier: MIT
 *
 * Mistgate's macOS kill switch: how many connections macOS carries past its own stack (see README.md here). No build tag,
 * so it is tested everywhere.
 */

package firewall

import "strings"

// countPast counts the connections in the output of `skywalkctl flow -n` that PF does not see. ok is false when it is no
// such list. One that has fallen silent is still in it.
func countPast(out string) (n int, ok bool) {
	for l := range strings.Lines(out) {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		switch strings.TrimRight(f[0], "46") {
		case "Proto": // the head of the list
			ok = f[1] == "Local"
		case "tcp", "udp", "quic":
			if !strings.Contains(l, "kernel_ta") { // those of the kernel's own stack
				n++
			}
		}
	}
	return n, ok
}
