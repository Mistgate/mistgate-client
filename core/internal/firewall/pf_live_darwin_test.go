package firewall

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The real packet filter of the Mac. These close its network for seconds, so they run only from .github/macos-pf.sh, which
// first sets a timer that opens it again whatever becomes of the test.
func livePF(t *testing.T, mode string) uint32 {
	if os.Getenv("MISTGATE_PF_LIVE") != mode {
		t.Skip("closes the network of this machine")
	}
	gid, err := strconv.ParseUint(os.Getenv("MISTGATE_PF_GID"), 10, 32)
	if err != nil || gid == 0 || os.Geteuid() != 0 {
		t.Fatal("needs root and the group of the service")
	}
	return uint32(gid)
}

func pfctlOut(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	out, stderr, err := execPFRunner{}.Run(stdin, args...)
	if err != nil {
		t.Fatalf("pfctl %v: %v: %s", args, err, stderr)
	}
	return out
}

// reaches: a program of this group gets a connection. A refusal is told from a slow network by a second try.
func reaches(gid uint32, port string) bool {
	for range 2 {
		cmd := exec.Command("/usr/bin/nc", "-z", "-G", "3", "1.1.1.1", port)
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 0, Gid: gid}}
		if cmd.Run() == nil {
			return true
		}
	}
	return false
}

func wantReach(t *testing.T, when string, gid uint32, others, dns bool) {
	t.Helper()
	if !reaches(gid, "443") || !reaches(gid, "53") {
		t.Errorf("%s: the service itself is closed out", when)
	}
	if got := reaches(0, "443"); got != others {
		t.Errorf("%s: other programs reach the network: %v, want %v", when, got, others)
	}
	if got := reaches(0, "53"); got != dns {
		t.Errorf("%s: other programs reach a foreign DNS server: %v, want %v", when, got, dns)
	}
}

// refusing breaks the rules after the dry run, so that PF itself refuses them.
type refusing struct{ PFRunner }

func (r refusing) Run(stdin string, args ...string) (string, string, error) {
	if args[0] == "-a" && stdin != "" {
		stdin = "pass quick all\nnonsense here\n"
	}
	return r.PFRunner.Run(stdin, args...)
}

func TestPFLiveSyntax(t *testing.T) {
	gid := livePF(t, "run")
	for _, tunnel := range []string{"", "utun77"} {
		for _, only := range []bool{false, true} {
			for _, lan := range []bool{false, true} {
				for _, ports := range [][]int{nil, {1080}, {1080, 8118}} {
					rules, err := PFRules(PFConfig{Tunnel: tunnel, GID: gid, DoNotRestrict: only, AllowLAN: lan, ProxyPorts: ports, DNS: addrs("10.0.0.1", "fd00::1")})
					if err != nil {
						t.Fatal(err)
					}
					printed := pfctlOut(t, rules, "-n", "-v", "-a", PFAnchor, "-f", "-")
					// the rules of a run that crashed are loaded again as pfctl prints them
					if again := pfctlOut(t, printed, "-n", "-v", "-a", PFAnchor, "-f", "-"); again != printed || !strings.Contains(printed, "pass") {
						t.Errorf("read back otherwise:\n%s\nwere:\n%s", again, printed)
					}
				}
			}
		}
	}
}

// Has to be the first that gives PF a rule since the Mac was started: the system does not go back to its way at once.
func TestPFAheadLive(t *testing.T) {
	gid := livePF(t, "run")
	if begins, open := past(context.Background()); begins != "true" || open == "unknown" {
		t.Fatalf("before: macOS begins connections past PF: %s, open: %s", begins, open)
	}
	g := newPFGuard(execPFRunner{}, pfTokenFileStore{path: filepath.Join(t.TempDir(), "pf.json"), boot: "this"})
	defer func() { _ = g.Remove() }()
	wantCloses(t, g, false, true)
	if err := g.Remove(); err != nil { // the kill switch has never been on
		t.Fatal(err)
	}
	if begins, _ := past(context.Background()); begins != "true" {
		t.Fatalf("a removal with nothing to remove: macOS begins connections past PF: %s", begins)
	}
	if err := g.Ahead(); err != nil {
		t.Fatal(err)
	}
	wantReach(t, "the rule ahead", gid, true, true)
	wantCloses(t, g, false, true)
	if err := g.Check(); err != nil {
		t.Error(err)
	}
	begins, open := past(context.Background())
	if begins != "false" || open == "unknown" {
		t.Errorf("after: macOS begins connections past PF: %s, open: %s", begins, open)
	}
	if err := g.Remove(); err != nil {
		t.Error(err)
	}
	if left := pfctlOut(t, "", "-a", PFAnchor, "-s", "rules"); strings.TrimSpace(left) != "" {
		t.Errorf("left: %s", left)
	}
}

func TestPFLive(t *testing.T) {
	gid := livePF(t, "run")
	disk := pfTokenFileStore{path: filepath.Join(t.TempDir(), "pf.json"), boot: "this"}
	const other = "com.apple/200.mgother"
	foreign := func() string {
		return pfctlOut(t, "", "-s", "rules") + pfctlOut(t, "", "-s", "nat") + pfctlOut(t, "", "-a", other, "-s", "rules")
	}
	on := func() bool { return !pfDisabled.MatchString(pfctlOut(t, "", "-s", "info")) }
	references := func() int { return strings.Count(pfctlOut(t, "", "-s", "References"), "pfctl") }

	pfctlOut(t, "block drop out quick inet proto tcp from any to 192.0.2.77\n", "-a", other, "-f", "-")
	defer pfctlOut(t, "", "-a", other, "-F", "all")
	before, wasOn, had := foreign(), on(), references()
	wantReach(t, "before", gid, true, true)

	hold := PFConfig{GID: gid, DNS: addrs("10.0.0.1"), ProxyPorts: []int{1080, 8118}}
	only := PFConfig{Tunnel: "utun77", GID: gid, DoNotRestrict: true, DNS: addrs("10.0.0.1")}
	g := newPFGuard(execPFRunner{}, disk)
	defer func() { _ = g.Remove() }()
	wantCloses(t, g, false, true)
	if err := g.Apply(hold); err != nil {
		t.Fatal(err)
	}
	wantReach(t, "held", gid, false, false)
	wantCloses(t, g, true, true)

	g.run = refusing{execPFRunner{}}
	if err := g.Apply(only); err == nil {
		t.Fatal("PF took nonsense")
	}
	g.run = execPFRunner{}
	wantReach(t, "after a refusal", gid, false, false)
	wantCloses(t, g, true, true)

	g = newPFGuard(execPFRunner{}, disk) // the service crashed
	wantCloses(t, g, true, true)
	if err := g.Ahead(); err != nil {
		t.Fatal(err)
	}
	wantReach(t, "the rule ahead after a crash", gid, false, false)
	pfctlOut(t, "", "-a", PFAnchor, "-F", "rules")
	if err := g.Check(); err != nil {
		t.Error(err)
	}
	wantReach(t, "somebody took away the rules of the crashed run", gid, false, false)
	wantCloses(t, g, true, true)
	if err := g.Apply(only); err != nil {
		t.Fatal(err)
	}
	wantReach(t, "DNS only", gid, true, false)
	wantCloses(t, g, false, true)
	if n := references(); n != had+1 {
		t.Errorf("%d references of ours", n-had)
	}
	if now := foreign(); now != before {
		t.Errorf("the rules of others changed:\n%s\nwere:\n%s", now, before)
	}

	g = newPFGuard(execPFRunner{}, disk) // and again, with nothing to hold
	if err := g.Remove(); err != nil {
		t.Fatal(err)
	}
	wantReach(t, "removed", gid, true, true)
	if foreign() != before || on() != wasOn || references() != had || strings.TrimSpace(pfctlOut(t, "", "-a", PFAnchor, "-s", "rules")) != "" {
		t.Errorf("PF is not as it was: on %v (was %v), references %d (were %d)", on(), wasOn, references(), had)
	}

	// somebody switches PF off, which kills every token
	if err := g.Apply(hold); err != nil {
		t.Fatal(err)
	}
	pfctlOut(t, "", "-d")
	if err := g.Check(); err != nil {
		t.Fatal(err)
	}
	wantReach(t, "after pfctl -d", gid, false, false)
	if err := g.Remove(); err != nil {
		t.Fatal(err)
	}
	wantReach(t, "at the end", gid, true, true)
}

// A connection that was open before the rules is cut off too, also when somebody else had PF on already.
func TestPFLiveCutsWhatWasOpen(t *testing.T) {
	gid := livePF(t, "run")
	t.Run("pf off", func(t *testing.T) { cutsWhatWasOpen(t, gid) })
	t.Run("pf on", func(t *testing.T) {
		others := newPFGuard(execPFRunner{}, &memStore{})
		if err := others.enable(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = others.giveBack() }()
		cutsWhatWasOpen(t, gid)
	})
}

func cutsWhatWasOpen(t *testing.T, gid uint32) {
	conn, err := net.DialTimeout("tcp", "1.1.1.1:80", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ask := func() error {
		_, _ = conn.Write([]byte("HEAD / HTTP/1.1\r\nHost: 1.1.1.1\r\n\r\n"))
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, err := conn.Read(make([]byte, 4096)) // the answer is one packet
		return err
	}
	if err := errors.Join(ask(), ask()); err != nil {
		t.Fatalf("the server does not answer twice on a connection: %v", err)
	}
	g := newPFGuard(execPFRunner{}, &memStore{})
	defer func() { _ = g.Remove() }()
	if err := g.Apply(PFConfig{GID: gid}); err != nil {
		t.Fatal(err)
	}
	if ask() == nil {
		t.Error("an answer came through the closed network")
	}
}

// The service's own connection that was open before the rules goes on, though PF has not seen its window scale (macOS knows no
// `sloppy`): the rest of the answer is far more than one window.
func TestPFLiveServiceConnectionGoesOn(t *testing.T) {
	gid := livePF(t, "run")
	if err := syscall.Setegid(int(gid)); err != nil { // PF asks for the group a socket was made with
		t.Fatal(err)
	}
	// closed with the answer, which HTTP/2 does not do: PF lets its late packets in, rightly, and another test would count them
	way := &http.Transport{DisableKeepAlives: true, TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}}
	client := http.Client{Timeout: 40 * time.Second, Transport: way}
	const size = 40 << 20 // of a file that the machine gets Go from anyway
	answer, err := client.Get("https://dl.google.com/go/go1.27.5.darwin-arm64.tar.gz")
	if back := syscall.Setegid(0); back != nil {
		t.Fatal(back)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK || answer.ContentLength < size {
		t.Fatalf("no file to try with: %s, %d bytes", answer.Status, answer.ContentLength)
	}
	if _, err := io.CopyN(io.Discard, answer.Body, 1<<20); err != nil {
		t.Fatal(err)
	}
	g := newPFGuard(execPFRunner{}, &memStore{})
	defer func() { _ = g.Remove() }()
	if err := g.Apply(PFConfig{GID: gid}); err != nil {
		t.Fatal(err)
	}
	if n, err := io.CopyN(io.Discard, answer.Body, size-1<<20); err != nil {
		t.Errorf("%d bytes more, then %v", n, err)
	}
}

// A service that dies with the network closed, for the script to go on from.
func TestPFLiveLeave(t *testing.T) {
	gid := livePF(t, "leave")
	if err := NewPFGuard().Apply(PFConfig{GID: gid, DNS: addrs("10.0.0.1")}); err != nil {
		t.Fatal(err)
	}
	if reaches(0, "443") {
		t.Fatal("the network is not closed")
	}
}

func TestPFTokenFile(t *testing.T) {
	s := pfTokenFileStore{path: filepath.Join(t.TempDir(), "pf.json"), boot: "one"}
	if s.Load() != "" || s.Save("") != nil {
		t.Error("no file yet is not an empty token")
	}
	if err := os.WriteFile(s.path, []byte(`{"boot":"zero","token":"7"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := newPFGuard(newFakePF(), s).Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Errorf("a removal left the token of an earlier start behind: %v", err)
	}
	if err := s.Save("18352411526052671247"); err != nil || s.Load() != "18352411526052671247" {
		t.Fatalf("%v, %q", err, s.Load())
	}
	if info, err := os.Stat(s.path); err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("the mode is %v, %v", info.Mode(), err)
	}
	if later := (pfTokenFileStore{path: s.path, boot: "two"}); later.Load() != "" {
		t.Error("a token of an earlier start of the system was taken")
	}
	if err := os.WriteFile(s.path, []byte(`{"boot":"one","token":"-d"}`), 0600); err != nil || s.Load() != "" {
		t.Errorf("not a token: %v, %q", err, s.Load())
	}
	if err := s.Save(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
}
