//go:build !windows

package ipc

import (
	"context"
	"errors"
)

// runPipeServer exists so the package builds and its tests run off Windows; there is no transport there yet.
func runPipeServer(context.Context, *Server) error {
	return errors.New("ipc: no transport on this platform")
}
