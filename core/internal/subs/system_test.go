package subs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httputil"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/version"
)

// wire keeps the bytes of the one request it gets, and answers nothing.
type wire struct{ sent string }

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	raw, err := httputil.DumpRequestOut(r, true)
	if err != nil {
		return nil, err
	}
	w.sent = string(raw)
	return nil, errors.New("no network")
}

func lines(l ...string) string { return strings.Join(l, "\r\n") }

// Byte for byte: a panel tells the devices apart by these words, and the ones Windows sends are on the panels already.
func TestWhatThePanelIsToldOfTheSystem(t *testing.T) {
	for goos, said := range map[string]struct{ platform, name string }{
		"windows": {"windows", "Windows"},
		"darwin":  {"macos", "macOS"},
		"linux":   {"windows", "Windows"}, // the router names itself; until it does, it is what it was
	} {
		t.Run(goos, func(t *testing.T) {
			if goos == runtime.GOOS && (platform != said.platform || systemName != said.name || apiUserAgent != userAgentOf(said.name)) {
				t.Errorf("this build says %q, %q, %q", platform, systemName, apiUserAgent)
			}
			was := []string{platform, systemName, apiUserAgent}
			t.Cleanup(func() { platform, systemName, apiUserAgent = was[0], was[1], was[2] })
			platform, systemName = systemOf(goos)
			apiUserAgent = userAgentOf(systemName)

			w := &wire{}
			s := openTestStore(t, t.TempDir(), nil)
			s.client = &http.Client{Transport: w}

			_, _ = s.enrol(context.Background(), "https://panel.example/sub/token", "hwid-1", "key-1", "")
			body := `{"hwid":"hwid-1","platform":"` + said.platform + `","model":"","os_version":"","device_key":"key-1"}`
			if want := lines("POST /sub/token/client/enrol HTTP/1.1", "Host: panel.example",
				"User-Agent: Mistgate/"+version.Service+" ("+said.name+")", "Content-Length: "+strconv.Itoa(len(body)),
				"Content-Type: application/json", "X-Mistgate-Caps: "+capsHeader, "Accept-Encoding: gzip", "", body); w.sent != want {
				t.Errorf("enrol sent\n%s\nwant\n%s", w.sent, want)
			}

			hwid, err := s.enrolHwid("https://panel.example")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = s.Preview(context.Background(), "https://panel.example/sub/token")
			if want := lines("GET /sub/token HTTP/1.1", "Host: panel.example",
				"User-Agent: mihomo/1.19.33 Mistgate/"+version.Service+" ("+said.name+")", "X-Device-Os: "+said.name, "X-Hwid: "+hwid,
				"X-Mistgate-Caps: "+capsHeader, "Accept-Encoding: gzip", "", ""); w.sent != want {
				t.Errorf("the plain fetch sent\n%s\nwant\n%s", w.sent, want)
			}
		})
	}
}
