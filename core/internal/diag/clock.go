package diag

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"sync"
	"time"
)

// A clock that is hours or years off makes servers refuse a connection (certificates look expired or not yet valid), and
// nothing in the refusal names it. The hosts that the check asks anyway say the time in their answers.

const (
	clockEnough = time.Hour // less than this keeps no certificate from being valid
	clockLimit  = 5 * time.Second
)

// clockAgainst: how far now is ahead of the time in an answer. An answer out of a cache tells an old time.
func clockAgainst(header http.Header, now time.Time) (off time.Duration, ok bool) {
	at, err := http.ParseTime(header.Get("Date"))
	if err != nil || header.Get("Age") != "" {
		return 0, false
	}
	return now.Sub(at), true
}

// clockOff folds the answers into seconds: the smallest difference, so that one host with a wrong clock blames nobody.
func clockOff(answers []transfer) (seconds int64, known bool) {
	var least time.Duration
	for _, t := range answers {
		if t.Dated && (!known || t.Off.Abs() < least.Abs()) {
			least, known = t.Off, true
		}
	}
	if least.Abs() < clockEnough {
		return 0, known
	}
	return int64(least / time.Second), known
}

// checkClock takes the time from the downloads that were made anyway. When none of them told it, the clock itself may be
// why (every certificate looks out of date), so the same hosts are asked once more by a client that does not mind that.
func checkClock(ctx context.Context, answers []transfer, client *http.Client, urls []string) (seconds int64, known bool) {
	if off, known := clockOff(answers); known {
		return off, true
	}
	ctx, cancel := context.WithTimeout(ctx, clockLimit)
	defer cancel()
	again := make([]transfer, len(urls))
	var wait sync.WaitGroup
	for i, url := range urls {
		wait.Add(1)
		go func() {
			defer wait.Done()
			request, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
			if err != nil {
				return
			}
			response, err := client.Do(request)
			if err != nil {
				return
			}
			response.Body.Close()
			again[i].Off, again[i].Dated = clockAgainst(response.Header, time.Now())
		}()
	}
	wait.Wait()
	return clockOff(again)
}

// clockClient is freezeClient, but a certificate's dates are not held against this machine's clock.
func clockClient(physical interfaceInfo) *http.Client {
	client := freezeClient(physical)
	client.Transport.(*http.Transport).TLSClientConfig = clockTLS(nil)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

// clockTLS checks the name and the chain as always, at a moment when the certificate was valid. Only the time is taken
// from such a connection. roots nil: the system's.
func clockTLS(roots *x509.CertPool) *tls.Config {
	return &tls.Config{
		InsecureSkipVerify: true, // VerifyConnection does it
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("no certificate")
			}
			leaf, others := state.PeerCertificates[0], x509.NewCertPool()
			for _, c := range state.PeerCertificates[1:] {
				others.AddCert(c)
			}
			_, err := leaf.Verify(x509.VerifyOptions{
				DNSName: state.ServerName, Roots: roots, Intermediates: others,
				CurrentTime: leaf.NotBefore.Add(leaf.NotAfter.Sub(leaf.NotBefore) / 2),
			})
			return err
		},
	}
}
