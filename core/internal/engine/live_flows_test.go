package engine

import (
	"fmt"
	"testing"
)

// The unknown programs are one row, the last one, however many connections it has; the others go by their number of
// connections and then by name.
func TestLiveAppsOrder(t *testing.T) {
	count := liveCount{}
	for range 3 {
		count.add("", liveVPN)
	}
	count.add("c:\\z.exe", liveDirect)
	count.add("c:\\z.exe", liveBypass)
	count.add("c:\\b.exe", liveVPN)
	count.add("c:\\a.exe", liveVPN)
	apps := count.apps(func(path string) string { return path[3:4] })
	got := ""
	for _, a := range apps {
		got += fmt.Sprintf("%s:%d/%d/%d ", a.Name, a.VPN, a.Direct, a.Bypass)
	}
	if want := "z:0/1/1 a:1/0/0 b:1/0/0 :3/0/0 "; got != want || apps[3].Path != "" {
		t.Fatalf("apps = %q, want %q", got, want)
	}
}

// Past the limit the smallest known programs are left out, never the unknown row.
func TestLiveAppsLimit(t *testing.T) {
	count := liveCount{}
	for i := range liveMost + 5 {
		count.add(fmt.Sprintf("%03d", i), liveVPN)
	}
	name := func(path string) string { return path }
	if apps := count.apps(name); len(apps) != liveMost || apps[liveMost-1].Path != "099" {
		t.Fatalf("%d apps, the last %q", len(apps), apps[len(apps)-1].Path)
	}
	count.add("", liveVPN)
	if apps := count.apps(name); len(apps) != liveMost || apps[liveMost-1].Path != "" || apps[liveMost-2].Path != "098" {
		t.Fatalf("%d apps, the last two %q and %q", len(apps), apps[len(apps)-2].Path, apps[len(apps)-1].Path)
	}
}

func TestLiveSource(t *testing.T) {
	for _, c := range []struct {
		state      string
		up, closed bool
		want       string
	}{
		{"connected", true, false, "tunnel"},
		{"connecting", true, false, "tunnel"}, // it is being checked: the traffic is in it already
		{"connecting", true, true, "tunnel"},
		{"reconnecting", true, false, "tunnel"}, // lost and not taken down yet
		{"connected", false, false, "none"},
		{"connecting", false, true, "none"},
		{"reconnecting", false, true, "none"},
		{"connecting", false, false, "system"},
		{"reconnecting", false, false, "system"}, // no kill switch: programs are online all the while
		{"blocked", false, true, "none"},
		{"error", false, true, "none"}, // the rules that close stayed
		{"off", false, false, "system"},
		{"error", false, false, "system"},
		{"paused", false, false, "system"},
		{"sign_in", false, false, "system"},
	} {
		if got := LiveSource(c.state, c.up, c.closed); got != c.want {
			t.Errorf("LiveSource(%q, %t, %t) = %q, want %q", c.state, c.up, c.closed, got, c.want)
		}
	}
}
