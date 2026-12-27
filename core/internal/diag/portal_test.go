package diag

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAskLogin(t *testing.T) {
	var followed atomic.Int32
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		followed.Add(1)
		_, _ = io.WriteString(w, loginText)
	}))
	defer page.Close()
	answer := func(code int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if code >= 300 && code < 400 {
				w.Header().Set("Location", page.URL)
			}
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		}
	}
	for name, test := range map[string]struct {
		answer http.HandlerFunc
		want   Login
	}{
		"the file":                   {answer(200, "Microsoft Connect Test"), LoginDone},
		"the file and a line end":    {answer(200, "Microsoft Connect Test\r\n"), LoginDone},
		"moved for good":             {answer(301, ""), LoginAsked},
		"found elsewhere":            {answer(302, ""), LoginAsked},
		"see other":                  {answer(303, ""), LoginAsked},
		"moved for now":              {answer(307, ""), LoginAsked},
		"moved for good, new":        {answer(308, ""), LoginAsked},
		"not modified":               {answer(304, ""), LoginUnknown},
		"a page in its place":        {answer(200, "<html>Welcome, Microsoft Connect Test</html>"), LoginAsked},
		"a page of many megabytes":   {answer(200, strings.Repeat("welcome ", 1<<20)), LoginAsked},
		"the file and a long tail":   {answer(200, loginText+strings.Repeat(" .", 1<<20)), LoginAsked},
		"sign in to the network":     {answer(511, "sign in"), LoginAsked},
		"nothing in it":              {answer(200, ""), LoginUnknown},
		"refused":                    {answer(403, "<html>no</html>"), LoginUnknown},
		"a server in trouble":        {answer(503, "<html>later</html>"), LoginUnknown},
		"no answer, the line breaks": {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, LoginUnknown},
		"cut in the middle": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "22")
			_, _ = io.WriteString(w, "Microsoft")
		}, LoginUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(test.answer)
			defer server.Close()
			if got, _, _ := askLogin(context.Background(), server.URL, (&net.Dialer{}).DialContext); got != test.want {
				t.Errorf("%d, want %d", got, test.want)
			}
		})
	}
	if n := followed.Load(); n != 0 {
		t.Errorf("a redirect was followed %d times", n)
	}
}

// What is sent does not tell the client from any other program.
func TestAskLoginSaysNothingOfItself(t *testing.T) {
	sent := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sent <- r.Header.Clone() }))
	defer server.Close()
	askLogin(context.Background(), server.URL, (&net.Dialer{}).DialContext)
	select {
	case header := <-sent:
		header.Del("Connection")
		if len(header) != 0 {
			t.Errorf("sent along: %v", header)
		}
	default:
		t.Fatal("the server was not asked")
	}
}

func TestAskLoginDoesNotWait(t *testing.T) {
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer server.Close()
	defer close(stop)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	began := time.Now()
	if got, _, _ := askLogin(ctx, server.URL, (&net.Dialer{}).DialContext); got != LoginUnknown || time.Since(began) > 3*time.Second {
		t.Errorf("silence: %d after %v", got, time.Since(began))
	}
}
