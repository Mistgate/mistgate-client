//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/ipc"
	"github.com/mistgate/mistgate-client/core/internal/proxy"
	"github.com/mistgate/mistgate-client/core/internal/safe"
	"github.com/mistgate/mistgate-client/core/internal/subs"
	"github.com/mistgate/mistgate-client/core/internal/users"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName = "MistgateClient"
	accountWord = "SID"
)

func defaultDataDir() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "Mistgate")
}

func isLocalSystemProcess() bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && user != nil && user.User.Sid != nil && user.User.Sid.IsWellKnown(windows.WinLocalSystemSid)
}

// openCallerAccess: a console run (development) has no list. failed: there is a list, and it cannot be read.
func openCallerAccess(dataDir string) (access *ipc.CallerAccess, failed bool) {
	if !isLocalSystemProcess() {
		return nil, false
	}
	allowedSIDs, err := users.Read(dataDir)
	if err != nil {
		allowedSIDs = nil
	}
	return ipc.NewCallerAccess(allowedSIDs, func(sids []string) error {
		return users.Write(dataDir, sids)
	}), err != nil
}

func elevatedAdministrator() bool {
	token := windows.GetCurrentProcessToken()
	if !token.IsElevated() {
		return false
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	member, err := token.IsMember(admins)
	return err == nil && member
}

func allowAccount(sid string) error {
	canonicalSID, valid := users.ValidateSID(sid)
	if !valid {
		return errors.New("invalid account SID")
	}
	if !elevatedAdministrator() {
		return errors.New("administrator rights required")
	}

	// the directory the service really uses: a held name is replaced by one beside it (see subs.ClaimDirectory)
	dataDir, err := subs.ClaimDirectoryForAdministrators(defaultDataDir())
	if err != nil {
		return errors.New("the data directory could not be secured")
	}
	allowedSIDs, err := users.Read(dataDir)
	if err != nil {
		return errors.New("cannot read allowed users")
	}
	if users.Contains(allowedSIDs, canonicalSID) {
		return nil
	}
	allowedSIDs = append(allowedSIDs, canonicalSID)
	if err := users.WriteForAdministrators(dataDir, allowedSIDs); err != nil {
		return errors.New("cannot write allowed users")
	}
	return nil
}

// runAsService reports false when the process was started from a console; then the caller runs in the foreground.
func runAsService(run func(context.Context, <-chan time.Duration) error) (bool, error) {
	if is, err := svc.IsWindowsService(); err != nil || !is {
		return false, err
	}
	return true, svc.Run(serviceName, handler(run))
}

type handler func(context.Context, <-chan time.Duration) error

// Windows starts the service again when it ends with an error (setRecovery), and does not tell one that cannot start from
// one that was stopped by an error after weeks of work. The first would go round every few seconds for ever, so it waits
// before it ends. Variables for the tests.
var (
	startPeriod = 30 * time.Second
	startPause  = 10 * time.Second
)

// stopAsked: a request to stop was on its way when the service said that it is stopping. After that Windows takes no more of
// them, and it must not start again a service that was told to stop.
func stopAsked(requests <-chan svc.ChangeRequest) bool {
	wait := time.After(100 * time.Millisecond)
	for {
		select {
		case request := <-requests:
			if request.Cmd == svc.Stop || request.Cmd == svc.Shutdown {
				return true
			}
		case <-wait:
			return false
		}
	}
}

// Execute ends with code 0 whenever it was told to stop, whatever run says then, and with code 1 after an error of its own.
func (run handler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	powerEvents := make(chan time.Duration, 1)
	go func() { done <- run(ctx, powerEvents) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptPowerEvent}
	started, stopping := time.Now(), false
	var leave <-chan time.Time // set: run has failed at the start, and the service is about to end
	var suspendedAt time.Time
	var pendingSleep time.Duration
	var resumeTimer *time.Timer
	var resumeC <-chan time.Time
	defer func() {
		if resumeTimer != nil {
			resumeTimer.Stop()
		}
		close(powerEvents)
	}()
	for {
		select {
		case err := <-done:
			if err == nil || stopping {
				noteStopped()
				return false, 0
			}
			pause := startPause
			if time.Since(started) >= startPeriod {
				pause = 0
			}
			leave = time.After(pause)
		case <-leave:
			status <- svc.Status{State: svc.StopPending}
			if stopAsked(requests) {
				noteStopped()
				return false, 0
			}
			return true, 1
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				status <- request.CurrentStatus
			case svc.PowerEvent:
				switch request.EventType {
				case 4:
					suspendedAt = time.Now()
					if resumeTimer != nil && !resumeTimer.Stop() {
						select {
						case <-resumeTimer.C:
						default:
						}
					}
					resumeC = nil
				case 7, 18:
					// Windows sends both 18 and 7 for one wake-up: the second finds no suspend time, and must not
					// replace the real length with the "unknown, long" one.
					if !suspendedAt.IsZero() || resumeC == nil {
						pendingSleep = sleptDuration(suspendedAt, time.Now())
					}
					suspendedAt = time.Time{}
					if resumeTimer == nil {
						resumeTimer = time.NewTimer(5 * time.Second)
					} else {
						if !resumeTimer.Stop() {
							select {
							case <-resumeTimer.C:
							default:
							}
						}
						resumeTimer.Reset(5 * time.Second)
					}
					resumeC = resumeTimer.C
				}
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				if leave != nil {
					noteStopped()
					return false, 0
				}
				stopping = true
				cancel()
			}
		case <-resumeC:
			resumeC = nil
			select {
			case powerEvents <- pendingSleep:
			default:
			}
		}
	}
}

// serviceStderrTo: a service's standard error leads nowhere, and some of the runtime's last words (an access violation
// with a broken stack, for one) go only there, not to the crash output. As a service, the standard error handle is the file.
func serviceStderrTo(file *os.File) {
	if is, err := svc.IsWindowsService(); err != nil || !is {
		return
	}
	// Only the handle: the runtime looks it up when it writes. os.Stderr keeps the old one, so the service's ordinary
	// log lines do not fill the file.
	_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(file.Fd()))
	safe.Out = file // a caught panic's stack goes there as well
}

func sleptDuration(suspendedAt, resumedAt time.Time) time.Duration {
	if suspendedAt.IsZero() || resumedAt.Before(suspendedAt) {
		return 120 * time.Second
	}
	return resumedAt.Sub(suspendedAt)
}

// install registers this binary as the LocalSystem service and starts it. The service SID (unrestricted) is what the
// kill switch's firewall rules name to let the service's own sockets through.
func install(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.CreateService(serviceName, exe, serviceConfiguration(), append([]string{"run"}, args...)...)
	if errors.Is(err, windows.ERROR_SERVICE_EXISTS) {
		service, err = manager.OpenService(serviceName)
		if err != nil {
			return err
		}
		configured, configErr := service.Config()
		if configErr != nil {
			_ = service.Close()
			return configErr
		}
		if err := service.UpdateConfig(startable(configured)); err != nil {
			_ = service.Close()
			return err
		}
	} else if err != nil {
		return err
	}
	defer service.Close()
	setRecovery(service) // not fatal if it cannot be set
	if err := service.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return err
	}
	return nil
}

// setRecovery tells Windows to start the service again when it has crashed, and also when it has ended by itself with an
// error, which Windows takes for an ordinary stop unless told otherwise.
//
// The end takes the kill switch's rules with it, and the network is open until the service is back: measured live, the old
// delays (2 s, 10 s, a minute) were exactly how long traffic left outside the tunnel. So it comes back at once; the last
// delay repeats for every later end of the day, and is longer only so that a service that dies at its start does not spin.
func setRecovery(service *mgr.Service) {
	_ = service.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
	}, 24*3600)
	_ = service.SetRecoveryActionsOnNonCrashFailures(true)
}

func serviceConfiguration() mgr.Config {
	return withServiceDependencies(mgr.Config{
		DisplayName: "Mistgate Client",
		Description: "Runs the Mistgate VPN connection for the Mistgate app.",
		StartType:   mgr.StartAutomatic,
		SidType:     windows.SERVICE_SID_TYPE_UNRESTRICTED,
	})
}

func withServiceDependencies(config mgr.Config) mgr.Config {
	config.Dependencies = []string{"BFE", "Tcpip"}
	return config
}

// startable is the configuration of a service that is there already, so that it can be started: whoever runs "install"
// (the installer, or the window's "Fix it") wants it to run, also where something has disabled it.
func startable(config mgr.Config) mgr.Config {
	if config.StartType == mgr.StartDisabled {
		config.StartType = mgr.StartAutomatic
	}
	return withServiceDependencies(config)
}

func allowConsole([]string) error { return errors.New("for macOS only") }

func uninstall([]string) error {
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer service.Close()
	_, _ = service.Control(svc.Stop)
	for range 50 { // the tunnel and the adapter go down with the process: wait for it before the binary is replaced
		if status, err := service.Query(); err != nil || status.State == svc.Stopped {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := service.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return err
	}
	// the service takes its home-network rule away when it stops; this covers a stop that was a crash
	err = proxy.FirewallRule(context.Background(), nil)
	if err != nil { // nothing of ours comes after this to try again
		err = proxy.FirewallRule(context.Background(), nil)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "the firewall rule "+proxy.RuleName+" may still be there:", err)
	}
	return nil
}
