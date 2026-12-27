package diag

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Login is what the network answered when it was asked for a small file that every Windows asks for.
type Login int

const (
	LoginUnknown Login = iota // no answer, or one that says nothing: no claim is made
	LoginDone                 // the file came as it is: the internet is there
	LoginAsked                // something else came in its place: the network wants the person to sign in on its page
)

const (
	loginURL   = "http://www.msftconnecttest.com/connecttest.txt" // plain HTTP on purpose: a login page can only answer that
	loginText  = "Microsoft Connect Test"
	loginLimit = 5 * time.Second
)

// AskLogin asks beside the VPN, through the physical network and its own resolver. IPv4 only. off: how far this machine's
// clock is ahead of the time in the answer (behind: negative), 0 under an hour or when it was not told. The time counts only
// with the file itself; the answer is not encrypted, so it is a hint and nothing more.
func AskLogin(ctx context.Context) (login Login, off time.Duration) {
	physical, err := physicalNetwork()
	if err != nil {
		return LoginUnknown, 0
	}
	return askLogin(ctx, loginURL, func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ip, err := resolveHost(ctx, host, physical, Config{})
		if err != nil {
			return nil, err
		}
		if !ip.Is4() {
			return nil, errors.New("not an IPv4 address")
		}
		return dialBound(ctx, network, net.JoinHostPort(ip.String(), port), interfaceFor(ip, physical))
	})
}

// askLogin sends nothing that tells the client from any other program, and follows no redirect: where the network leads
// is for the person's browser.
func askLogin(ctx context.Context, url string, dial func(ctx context.Context, network, address string) (net.Conn, error)) (Login, time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, loginLimit)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return LoginUnknown, 0
	}
	request.Header.Set("User-Agent", "") // none at all, not Go's own
	client := &http.Client{
		Transport:     &http.Transport{Proxy: nil, DialContext: dial, DisableKeepAlives: true, DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return LoginUnknown, 0
	}
	defer response.Body.Close()
	switch code := response.StatusCode; {
	case code == http.StatusNetworkAuthenticationRequired,
		code == http.StatusMovedPermanently, code == http.StatusFound, code == http.StatusSeeOther,
		code == http.StatusTemporaryRedirect, code == http.StatusPermanentRedirect:
		return LoginAsked, 0
	case code != http.StatusOK:
		return LoginUnknown, 0 // a refusal or a server in trouble is no login page
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1024))
	text := strings.TrimSpace(string(body))
	switch {
	case text == loginText:
		if off, ok := clockAgainst(response.Header, time.Now()); ok && off.Abs() >= clockEnough {
			return LoginDone, off
		}
		return LoginDone, 0
	case err != nil || text == "": // cut short: it may have been the file
		return LoginUnknown, 0
	}
	return LoginAsked, 0
}
