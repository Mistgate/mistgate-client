//go:build mistv1

package diag

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"git.mistgate.app/mistgate/mist/pipe"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// Authenticate the first pipe without reserving a full session or dialing
// an origin. Only this endpoint is measured; recovery belongs to the engine.
func attemptMist(ctx context.Context, p *profile.Mist, endpoint netip.AddrPort, physical interfaceInfo) (time.Duration, error) {
	if p == nil || len(p.Paths) == 0 || !endpoint.IsValid() {
		return 0, errBadConfig
	}
	tr := &http.Transport{
		ForceAttemptHTTP2:   true,
		TLSClientConfig:     &tls.Config{ServerName: p.ServerName, MinVersion: tls.VersionTLS13},
		TLSHandshakeTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialBound(ctx, network, endpoint.String(), physical)
		},
	}
	defer tr.CloseIdleConnections()
	started := time.Now()
	stream, err := pipe.Dial(ctx, &http.Client{Transport: tr}, p.Paths[0].URL, p.Credential)
	if err != nil {
		var cert *tls.CertificateVerificationError
		switch {
		case errors.Is(err, pipe.ErrUnauthorized):
			return 0, errAuthRejected
		case errors.As(err, &cert), errors.Is(err, pipe.ErrProtocol):
			return 0, errBadConfig
		default:
			return 0, errNoAnswer
		}
	}
	defer stream.Close()
	return max(time.Since(started), time.Microsecond), nil
}
