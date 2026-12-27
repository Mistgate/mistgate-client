package session

import "testing"

func TestInternetClosed(t *testing.T) {
	cases := []struct {
		state, killSwitch string
		perhaps, want     bool
	}{
		{"off", "off", false, false},
		{"off", "while", false, false},
		{"off", "always", false, true},
		{"connected", "while", false, false},
		{"connected", "always", false, true},
		{"error", "while", false, false},
		{"error", "while", true, true},
		{"paused", "while", false, false},
		{"blocked", "off", false, true},
		{"blocked", "while", false, true},
		{"reconnecting", "off", false, false},
		{"reconnecting", "while", false, true},
		{"connecting", "while", false, true},
	}
	for _, c := range cases {
		if got := (Status{State: c.state, PerhapsClosed: c.perhaps}).InternetClosed(c.killSwitch); got != c.want {
			t.Errorf("%s with %q (perhaps %t): %t, want %t", c.state, c.killSwitch, c.perhaps, got, c.want)
		}
	}
}
