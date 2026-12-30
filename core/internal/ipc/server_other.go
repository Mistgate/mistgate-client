//go:build !windows && !darwin

package ipc

import (
	"context"
	"errors"
)

// runPipeServer exists so the package builds and its tests run elsewhere; there is no transport there.
func runPipeServer(context.Context, *Server) error {
	return errors.New("ipc: no transport on this platform")
}
