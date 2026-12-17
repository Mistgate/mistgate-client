package session

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/engine"
)

type terminalFake struct {
	*engine.Fake
	mu       sync.Mutex
	current  chan struct{}
	observed chan struct{}
}

func (f *terminalFake) Start(ctx context.Context, target engine.Target, report func(engine.Step)) (engine.Info, error) {
	info, err := f.Fake.Start(ctx, target, report)
	f.mu.Lock()
	f.current = make(chan struct{})
	f.mu.Unlock()
	return info, err
}

func (f *terminalFake) SessionDone() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.observed != nil {
		close(f.observed)
		f.observed = nil
	}
	return f.current
}

func (f *terminalFake) detach() {
	f.mu.Lock()
	if f.current != nil {
		select {
		case <-f.current:
		default:
			close(f.current)
		}
		f.current = nil
	}
	f.mu.Unlock()
}

func (f *terminalFake) Stop() {
	f.detach()
	f.Fake.Stop()
}

func (f *terminalFake) Hold() bool {
	f.detach()
	return f.Fake.Hold()
}

func TestTerminalSessionReconnectAndManualStop(t *testing.T) {
	for _, mode := range []string{"while", "off", "always"} {
		t.Run(mode, func(t *testing.T) {
			store := testSettings(t, mode)
			f := &terminalFake{Fake: engine.NewFake(engine.FakeConfig{})}
			m := NewManager(f, store.Get)
			defer m.Close()
			if _, err := m.Connect(t.Context(), engine.Target{Server: "one", Protocol: "mist"}); err != nil {
				t.Fatal(err)
			}
			up := func(s Status) bool { return s.State == "connected" }
			waitForManagerStatus(t, m, up)
			f.mu.Lock()
			close(f.current)
			f.mu.Unlock()
			waitForStarts(t, f.Fake, 2)
			waitForManagerStatus(t, m, up)
			targets := f.Targets()
			if len(targets) != 2 || targets[1].Server != "one" || targets[1].Hold != (mode != "off") || f.ProbeCount() != 0 {
				t.Fatal("terminal loss should reconnect once, honoring the existing hold policy without waiting for probes")
			}
			wantState := "off"
			if mode == "always" {
				wantState = "blocked"
			}
			if s, err := m.Disconnect(t.Context()); err != nil || s.State != wantState {
				t.Fatal("disconnect did not stop the engine")
			}
			if s, err := m.Status(t.Context()); err != nil || s.State != wantState || f.StartCount() != 2 || f.SessionDone() != nil {
				t.Fatal("manual stop triggered a reconnect")
			}
		})
	}
}

func TestTerminalSessionIgnoresReplacedRun(t *testing.T) {
	store := testSettings(t, "off")
	f := &terminalFake{Fake: engine.NewFake(engine.FakeConfig{})}
	m := NewManager(f, store.Get)
	defer m.Close()
	if _, err := m.Connect(t.Context(), engine.Target{Server: "one", Protocol: "mist"}); err != nil {
		t.Fatal(err)
	}
	waitForManagerStatus(t, m, func(s Status) bool { return s.State == "connected" })
	// Simulate the old run closing after replacement but before its pending
	// notification reaches the actor. Only the replacement can cause a retry.
	f.mu.Lock()
	old := f.current
	f.current = make(chan struct{})
	observed := make(chan struct{})
	f.observed = observed
	close(old)
	f.mu.Unlock()
	select {
	case <-observed:
	case <-time.After(time.Second):
		t.Fatal("manager did not recheck the run")
	}
	if s, err := m.Status(t.Context()); err != nil || s.State != "connected" || f.StartCount() != 1 {
		t.Fatal("stale signal restarted the new session")
	}
	f.mu.Lock()
	close(f.current)
	f.mu.Unlock()
	waitForStarts(t, f.Fake, 2)
}
