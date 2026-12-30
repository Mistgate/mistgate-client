//go:build windows

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// executed runs the handler as svc.Run does and returns its exit code; ask is what Windows does meanwhile.
func executed(t *testing.T, run handler, ask func(requests chan<- svc.ChangeRequest)) uint32 {
	t.Helper()
	requests, status := make(chan svc.ChangeRequest), make(chan svc.Status, 9)
	code := make(chan uint32, 1)
	go func() { _, exit := run.Execute(nil, requests, status); code <- exit }()
	if ask != nil {
		go ask(requests)
	}
	select {
	case exit := <-code:
		return exit
	case <-time.After(5 * time.Second): // a request in the pause ends it at once
		t.Fatal("the service did not end")
		return 0
	}
}

func pauseOf(t *testing.T, period, pause time.Duration) {
	wasPeriod, was := startPeriod, startPause
	startPeriod, startPause = period, pause
	t.Cleanup(func() { startPeriod, startPause = wasPeriod, was })
}

func TestAStopThatWasAskedForEndsWithNoError(t *testing.T) {
	for _, period := range []time.Duration{0, time.Minute} { // an error at work, an error at the start
		pauseOf(t, period, time.Minute)
		testStops(t)
	}
}

func testStops(t *testing.T) {
	t.Helper()
	for _, cmd := range []svc.Cmd{svc.Stop, svc.Shutdown} {
		stop := func(requests chan<- svc.ChangeRequest) { requests <- svc.ChangeRequest{Cmd: cmd} }
		for name, run := range map[string]handler{
			"at work":           func(ctx context.Context, _ <-chan time.Duration) error { <-ctx.Done(); return nil },
			"error on end":      func(ctx context.Context, _ <-chan time.Duration) error { <-ctx.Done(); return errors.New("x") },
			"error just before": func(context.Context, <-chan time.Duration) error { return errors.New("x") },
		} {
			asks := stop
			if name == "error just before" {
				asks = func(requests chan<- svc.ChangeRequest) { time.Sleep(30 * time.Millisecond); stop(requests) }
			}
			if exit := executed(t, run, asks); exit != 0 {
				t.Errorf("command %d, %s: code %d, want 0", cmd, name, exit)
			}
		}
		if startPeriod == 0 {
			continue
		}
		// told to stop in the pause after a failed start: it does not sit the pause out
		late := func(requests chan<- svc.ChangeRequest) { time.Sleep(300 * time.Millisecond); stop(requests) }
		failed := func(context.Context, <-chan time.Duration) error { return errors.New("x") }
		if exit := executed(t, failed, late); exit != 0 {
			t.Errorf("command %d, in the pause: code %d, want 0", cmd, exit)
		}
	}
}

func TestAnErrorOfItsOwnEndsWithOneAfterThePause(t *testing.T) {
	pauseOf(t, time.Minute, 500*time.Millisecond)
	began := time.Now()
	if exit := executed(t, func(context.Context, <-chan time.Duration) error { return errors.New("x") }, nil); exit != 1 {
		t.Errorf("code %d, want 1", exit)
	}
	if took := time.Since(began); took < startPause {
		t.Errorf("a service that cannot start ended after %v, want at least %v", took, startPause)
	}
	startPeriod, startPause = 0, time.Minute // after work it does not wait
	if exit := executed(t, func(context.Context, <-chan time.Duration) error { return errors.New("x") }, nil); exit != 1 {
		t.Errorf("after work: code %d, want 1", exit)
	}
}

// An error of its own is no stop: the start after it finds the mark of a crash, brings back what was up and counts the ends.
func TestAnErrorOfItsOwnIsACrashForTheNextStart(t *testing.T) {
	pauseOf(t, 0, 0)
	var mu sync.Mutex
	var mark runMark
	save := func(m runMark) { mu.Lock(); defer mu.Unlock(); mark = m }
	now := func() runMark { mu.Lock(); defer mu.Unlock(); return mark }
	service := func(own bool) handler { // as run in main.go
		return func(ctx context.Context, _ <-chan time.Duration) error {
			run, _ := beginRun(now(), time.Hour, save)
			defer run.stoppedWith(ctx)()
			if !own {
				<-ctx.Done()
			}
			return errors.New("x")
		}
	}
	for range maxReturns + 1 {
		executed(t, service(true), nil)
		time.Sleep(20 * time.Millisecond) // what is called at the end of the context, is called by now
		if !now().Alive {
			t.Fatal("the mark says that the service was told to stop")
		}
	}
	if _, last := beginRun(now(), time.Hour, func(runMark) {}); !last.crashed || !last.often {
		t.Errorf("the next start finds %+v", last)
	}
	stop := func(requests chan<- svc.ChangeRequest) { requests <- svc.ChangeRequest{Cmd: svc.Stop} }
	executed(t, service(false), stop)
	if now().Alive {
		t.Error("a stop that was asked for leaves the mark")
	}
	pauseOf(t, time.Minute, time.Minute)
	executed(t, service(true), func(requests chan<- svc.ChangeRequest) { time.Sleep(100 * time.Millisecond); stop(requests) })
	if now().Alive {
		t.Error("a stop in the pause after a failed start leaves the mark")
	}
	pauseOf(t, 0, 0)
	executed(t, service(true), func(requests chan<- svc.ChangeRequest) { time.Sleep(30 * time.Millisecond); stop(requests) })
	if now().Alive {
		t.Error("a stop at the very end leaves the mark")
	}
}

// Windows takes no request once the service says that it is stopping. One that it took before that is still handed over.
func TestTheServiceSaysThatItIsStoppingBeforeItsLastLook(t *testing.T) {
	pauseOf(t, 0, 0)
	requests, status, code := make(chan svc.ChangeRequest), make(chan svc.Status), make(chan uint32, 1)
	go func() {
		_, exit := handler(func(context.Context, <-chan time.Duration) error { return errors.New("x") }).Execute(nil, requests, status)
		code <- exit
	}()
	for {
		select {
		case s := <-status:
			if s.State != svc.StopPending {
				continue
			}
			requests <- svc.ChangeRequest{Cmd: svc.Stop}
			if exit := <-code; exit != 0 {
				t.Errorf("code %d, want 0", exit)
			}
			return
		case <-code:
			t.Fatal("it ended without a word")
		case <-time.After(5 * time.Second):
			t.Fatal("it did not end")
		}
	}
}

// TestWindowsStartsItAgainOnlyAfterAnError asks Windows itself, with a service of its own. Only on a build machine.
func TestWindowsStartsItAgainOnlyAfterAnError(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("registers a Windows service: only on a build machine")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	starts := filepath.Join(t.TempDir(), "starts")
	manager, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Disconnect()
	name := fmt.Sprintf("MistgateTest%d", os.Getpid())
	service, err := manager.CreateService(name, exe, mgr.Config{StartType: mgr.StartManual}, "-test.run=^TestTheServiceItself$", name, starts)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	defer func() { _, _ = service.Control(svc.Stop); _ = service.Delete() }()
	setRecovery(service)
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	count := func() int { data, _ := os.ReadFile(starts); return bytes.Count(data, []byte("start")) }
	until := func(what string, done func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !done(); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: not in 20 seconds, %d starts", what, count())
			}
		}
	}
	state := func(want svc.State) func() bool {
		return func() bool { now, err := service.Query(); return err == nil && now.State == want }
	}
	until("the start after an error", func() bool { return count() == 2 && state(svc.Running)() })
	if _, err := service.Control(svc.Stop); err != nil {
		t.Fatal(err)
	}
	until("the stop", state(svc.Stopped))
	time.Sleep(4 * time.Second) // the second recovery action would come after 1 second
	if count() != 2 || !state(svc.Stopped)() {
		t.Errorf("a service that was told to stop was started again: %d starts", count())
	}
}

// TestTheServiceItself is the service of the test above: its first start ends with an error, the second works until it is
// told to stop, and says an error then too.
func TestTheServiceItself(t *testing.T) {
	if is, err := svc.IsWindowsService(); err != nil || !is {
		t.Skip("run by Windows, for the test above")
	}
	name, starts := flag.Arg(0), flag.Arg(1)
	pauseOf(t, 0, 0)
	before, _ := os.ReadFile(starts)
	if err := os.WriteFile(starts, append(before, "start\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = svc.Run(name, handler(func(ctx context.Context, _ <-chan time.Duration) error {
		if len(before) > 0 {
			<-ctx.Done()
		}
		return errors.New("x")
	}))
}
