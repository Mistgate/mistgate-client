package diag

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The time counts only with the file itself: a login page's clock says nothing of ours.
func TestTheLookSaysHowWrongTheClockIs(t *testing.T) {
	const hour = time.Hour
	for name, test := range map[string]struct {
		code   int
		body   string
		header map[string]string
		ahead  time.Duration // of the real time, this PC's clock
		want   time.Duration
		known  bool
	}{
		"right":                {200, loginText, nil, 0, 0, true},
		"under an hour":        {200, loginText, nil, 50 * time.Minute, 0, true},
		"three hours ahead":    {200, loginText, nil, 3 * hour, 3 * hour, true},
		"two days behind":      {200, loginText, nil, -48 * hour, -48 * hour, true},
		"an answer of a cache": {200, loginText, map[string]string{"Age": "10800"}, 3 * hour, 0, false},
		"no time":              {200, loginText, map[string]string{"Date": ""}, 3 * hour, 0, false},
		"a login page":         {200, "<html>Welcome</html>", nil, 3 * hour, 0, false},
		"a redirect":           {302, "", nil, 3 * hour, 0, false},
		"trouble":              {503, loginText, nil, 3 * hour, 0, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Date", time.Now().Add(-test.ahead).UTC().Format(http.TimeFormat))
			for k, v := range test.header {
				w.Header()[k] = []string{v}
			}
			w.WriteHeader(test.code)
			_, _ = io.WriteString(w, test.body)
		}))
		_, off, known := askLogin(context.Background(), server.URL, (&net.Dialer{}).DialContext)
		server.Close()
		if (off-test.want).Abs() > time.Minute || test.want == 0 && off != 0 || known != test.known {
			t.Errorf("%s: %v %v, want %v %v", name, off, known, test.want, test.known)
		}
	}
}
