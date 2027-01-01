/* SPDX-License-Identifier: MIT */

package firewall

import "testing"

func TestCountPast(t *testing.T) {
	const head = "Proto Local Address        Remote Address    InBytes  Local State  Remote State  Process\n"
	const list = head +
		" tcp4 192.0.2.12.49197     203.0.113.1.80    8690     ESTABLISHED  ESTABLISHED   kernel_tas.0\n" +
		" tcp4 192.0.2.12.49357     203.0.113.2.443   5840                                softwareupdated.267\n" +
		" quic4 192.0.2.12.49358    203.0.113.3.443   5840                                cloudd.362\n" +
		" udp6 2001:db8::1.5353     2001:db8::2.5353  12                                  mDNSResponder.180\n"
	for _, c := range []struct {
		name, out string
		n         int
		ok        bool
	}{
		{"three past the kernel, one in it", list, 3, true},
		{"none", head, 0, true},
		{"nothing printed", "", 0, false},
		{"another list", "Proto State Process\n", 0, false},
		{"another answer", "skywalkctl: Operation not permitted\n", 0, false},
	} {
		if n, ok := countPast(c.out); n != c.n || ok != c.ok {
			t.Errorf("%s: %d %v, want %d %v", c.name, n, ok, c.n, c.ok)
		}
	}
}
