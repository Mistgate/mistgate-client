package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/settings"
)

// An attempt that was called off before it began leaves the network as it is: whoever called it off has opened or closed it
// by then, and an attempt that holds would close it with nobody left to open it.
func TestAnAttemptCalledOffBeforeItBeganChangesNothing(t *testing.T) {
	r := NewReal(nil, settings.Defaults, nil)
	held := &realRun{cancel: func() { t.Error("the run that holds the network was ended") }, tunnel: &realTunnel{}, hold: true}
	r.current = held
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Start(ctx, Target{Server: "a", Hold: true}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("Start() = %v", err)
	}
	if r.current != held {
		t.Fatal("the attempt took the place of the run that holds the network")
	}
}
