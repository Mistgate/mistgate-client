package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"log/slog"
	"math/rand/v2"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/auto"
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/ipc"
	"github.com/mistgate/mistgate-client/core/internal/probereport"
	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/proxy"
	"github.com/mistgate/mistgate-client/core/internal/safe"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"github.com/mistgate/mistgate-client/core/internal/subs"
	"github.com/mistgate/mistgate-client/core/internal/version"
)

func main() {
	usage := func() {
		fmt.Fprintln(os.Stderr, "usage: mistgate-clientd run [-fake] [-data <dir>] [-verify host:port] | allow <"+accountWord+"> | install [run flags] | uninstall | version")
		os.Exit(2)
	}
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "allow":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: mistgate-clientd allow <"+accountWord+">")
			os.Exit(2)
		}
		if err := allowAccount(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	case "install", "uninstall":
		var err error
		if os.Args[1] == "install" {
			err = install(os.Args[2:])
		} else {
			err = uninstall(os.Args[2:])
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(codeOf(err))
		}
		return
	case "allow-console":
		if len(os.Args) != 2 {
			usage()
		}
		if err := allowConsole(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(codeOf(err))
		}
		return
	case "version":
		fmt.Println(version.Service)
		return
	case "run":
	default:
		usage()
	}
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	fake := flags.Bool("fake", false, "use the in-process fake engine")
	dataDir := flags.String("data", defaultDataDir(), "subscription data directory")
	verify := flags.String("verify", "", "override the tunnel verification target (development only)")
	if err := flags.Parse(os.Args[2:]); err != nil {
		os.Exit(2)
	}

	start := func(ctx context.Context, powerEvents <-chan time.Duration) error {
		return run(ctx, *fake, *dataDir, *verify, powerEvents)
	}
	if asService, err := runAsService(start); asService {
		if err != nil {
			os.Exit(1)
		}
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := start(ctx, nil); err != nil {
		os.Exit(1)
	}
}

// codeError is an error that ends the program with a code of its own.
type codeError struct {
	error
	code int
}

func (e codeError) Unwrap() error { return e.error }

func codeOf(err error) int {
	if coded, ok := errors.AsType[codeError](err); ok {
		return coded.code
	}
	return 1
}

func shouldConnectAtStart(configured settings.Settings) bool {
	// "bypass" needs no server, and without a subscription there is no last one
	return (configured.LastServer != "" || configured.Mode == "bypass") && (configured.Autoconnect || configured.Restore && configured.LastOn)
}

// shouldResumeAtStart: the tunnel was up when the service stopped without being told to disconnect (last_up stays set
// through a crash, a reboot and a service stop), and the kill switch promises the network is not open without it. The
// service then holds the network and reconnects whatever restore and autoconnect say; with the kill switch off there is
// nothing to hold and the two settings decide as before. A connect that never came up leaves the network open, before
// a restart and after it.
func shouldResumeAtStart(configured settings.Settings) bool {
	return configured.LastServer != "" && configured.LastUp && configured.KillSwitchNow() != "off"
}

// savedServerGone: the server the service would connect to is no longer in any subscription (removed, or the list
// replaced). A resume holds the network for a tunnel it cannot bring up, so it does not start. When the profiles cannot
// be read the engine decides, as it does for any connect.
func savedServerGone(configured settings.Settings, profiles func() ([]profile.Profile, error)) bool {
	list, err := profiles()
	if err != nil {
		return false
	}
	_, found := profile.PickForSettings(list, configured.LastServer, "auto", configured.LastSub, configured.Protocol, configured.Game)
	return !found
}

// endedBySubscription: the person left the VPN on, a restart would bring it back (by one of the two settings, or by the
// kill switch, as shouldResumeAtStart does for a tunnel that was up), and the subscription has no path for it now (it ran
// out). The service begins the connect: it ends at once with no_subscription, with the network open but for "always", and then comes
// back by itself when the subscription is renewed, as it would without the restart.
func endedBySubscription(configured settings.Settings, profiles func() ([]profile.Profile, error)) bool {
	kept := configured.Restore || configured.Autoconnect || configured.KillSwitchNow() != "off"
	return configured.LastOn && configured.LastServer != "" && configured.Mode != "bypass" && kept && savedServerGone(configured, profiles)
}

// deadLinksWait is how long a connect waits for all the dead links together.
const deadLinksWait = 3 * time.Second

// newSession is the session with its two looks at the subscription a target belongs to.
func newSession(eng engine.Engine, store *subs.Store, configured func() settings.Settings, routes session.RouteState) *session.Manager {
	manager := session.NewManager(eng, configured, routes)
	lastSub := func(target engine.Target) string {
		if target.Sub != "" {
			return target.Sub
		}
		return configured().LastSub
	}
	manager.BeforeConnect = func(ctx context.Context, target engine.Target) {
		list := store.List()
		if sub := subscriptionOf(list, target.Server, lastSub(target)); sub != "" {
			store.RefreshBeforeConnect(ctx, sub)
			return
		}
		if configured().Mode == "bypass" { // it uses no subscription
			return
		}
		// Auto among all: a dead link that works again could stay unknown for a day, so each of them is asked
		list = slices.DeleteFunc(list, func(sub subs.Subscription) bool { return sub.Error != "bad_link" })
		end := time.Now().Add(deadLinksWait)
		for i, sub := range list {
			if ctx.Err() != nil {
				return
			}
			// an equal share of the time that is left: one that does not answer must not take it from the others
			share, cancel := context.WithTimeout(ctx, time.Until(end)/time.Duration(len(list)-i))
			store.RefreshBeforeConnect(share, sub.ID)
			cancel()
		}
	}
	manager.SubState = func(target engine.Target) (state session.SubState) {
		state.Paths, state.Plan, state.Valid, state.Synced = store.Renewal(target.Server, lastSub(target))
		state.Enrolled = store.Enrolled(target.Server, lastSub(target))
		return state
	}
	return manager
}

// openHistory is the history of the moves between servers, tied to the subscriptions: it goes with them.
func openHistory(dataDir string, store *subs.Store) *session.History {
	history := session.OpenHistory(dataDir)
	history.SubOf = func(path string) string { return subscriptionOf(store.List(), path, "") }
	history.Subs = func() (ids []string) {
		for _, sub := range store.List() {
			ids = append(ids, sub.ID)
		}
		return ids
	}
	history.Flush() // the last run may have ended before the moves of a removed subscription were off the disk
	return history
}

// keepLastUp writes last_up from the session's own states: connected sets it, a session that ended in an error (the
// network is open then) clears it. "off" is left alone: the service says it when it stops too, and a disconnect the
// person asked for clears the flag where it is handled. "blocked" keeps it: the network is held, as it will be again.
// up hears what came up.
func keepLastUp(statuses <-chan session.Event, store *settings.Store, up func(bypass bool)) {
	for event := range statuses {
		status, ok := event.Data.(session.Status)
		if !ok || status.State != "connected" && status.State != "error" {
			continue
		}
		if status.State == "connected" {
			up(status.Route == "bypass")
		}
		store.SetLastUp(status.State == "connected")
	}
}

// A panel that issued a new key leaves a connected client with auth_rejected until its next scheduled sync, and the
// session would give up first. One sync of that subscription fetches the new profiles for the next attempt. The same
// goes for a session that no server answers: the paths may have changed. The panel allows 30 requests an hour per
// device: one in this window is at most 6, and both causes share it.
const refreshAfterRejection = 10 * time.Minute

// The server may take the renewed key back only after the panel says that it was renewed, and the next refresh of the
// subscription's own may be hours away. So a session that a refusal ended gets one more refresh, a little after the pause
// the session keeps between its attempts; a key that stays refused, no more than one an hour.
const (
	onceMoreAfter = session.RefusalRetry + 30*time.Second
	onceMoreEvery = time.Hour
)

// subscriptionOf is the subscription of the server a status names; the one the person connected through when the status
// names none (a first connect that failed).
func subscriptionOf(list []subs.Subscription, serverID, lastSub string) string {
	for _, sub := range list {
		if serverID != "" && slices.ContainsFunc(sub.Servers, func(server subs.Server) bool { return server.ID == serverID }) {
			return sub.ID
		}
	}
	return lastSub
}

// refreshOnRejection asks for a refresh of the subscription when a connect or reconnect is refused for its key, or when
// no server answered (noAnswer), at most once per window for each subscription. refresh must not wait for the network:
// this loop drains the session's events.
func refreshOnRejection(statuses <-chan session.Event, subOf func(serverID string) string, refresh func(sub string, noAnswer bool), now func() time.Time) {
	last := make(map[string]time.Time)
	for event := range statuses {
		status, ok := event.Data.(session.Status)
		if !ok || status.Error != "auth_rejected" && status.Error != "no_server_answers" ||
			status.State != "reconnecting" && status.State != "error" && status.State != "blocked" {
			continue
		}
		sub := subOf(status.ServerID)
		if at, asked := last[sub]; sub == "" || asked && now().Sub(at) < refreshAfterRejection {
			continue
		}
		last[sub] = now()
		refresh(sub, status.Error == "no_server_answers")
	}
}

// askForSession is the refresh of refreshOnRejection. A session that no server answered hears that it began and how it ended.
func askForSession(ctx context.Context, store *subs.Store, manager *session.Manager) func(sub string, noAnswer bool) {
	return func(sub string, noAnswer bool) {
		go func() {
			if !noAnswer {
				_, _ = store.RefreshInBackground(ctx, sub) // the store tells the session when the profiles changed
				return
			}
			if !store.LeftAlone(sub) { // else nothing is asked, and it hears only the end
				manager.Resync("running")
			}
			manager.Resync(store.Resync(ctx, sub))
		}()
	}
}

// refreshOnceMore asks for one refresh of the subscription some time after a refusal that ended the session, and not
// oftener than `every` while the key stays refused and the subscription stays as it was (look gives its id and a mark of
// what it is): after a renewal the server may be late again, and that is worth a request of its own. It is called off by a connection, a disconnect and any new attempt;
// `wanted` is asked last: under the kill switch a disconnect looks like an ended session (blocked, kill_switch). refresh
// must not wait for the network: this loop drains the session's events.
func refreshOnceMore(statuses <-chan session.Event, look func(serverID string) (sub, mark string), wanted func() bool, refresh func(sub string), after, every time.Duration) {
	var timer *time.Timer // nil: none is set
	var due <-chan time.Time
	var sub, mark, askedMark string
	var asked time.Time
	callOff := func() {
		if timer != nil {
			timer.Stop()
			timer, due = nil, nil
		}
	}
	defer callOff()
	for {
		select {
		case event, open := <-statuses:
			if !open {
				return
			}
			status, ok := event.Data.(session.Status)
			if !ok {
				continue
			}
			switch status.State {
			case "connected":
				callOff()
				asked = time.Time{}
			case "off", "connecting", "reconnecting", "paused":
				callOff()
			case "error", "blocked":
				if status.Error != "auth_rejected" || timer != nil {
					continue
				}
				if sub, mark = look(status.ServerID); sub != "" && (asked.IsZero() || mark != askedMark || time.Since(asked) >= every) {
					timer = time.NewTimer(after)
					due = timer.C
				}
			}
		case <-due:
			timer, due = nil, nil
			if wanted() {
				asked, askedMark = time.Now(), mark
				refresh(sub)
			}
		}
	}
}

// reportFindings is one tick of the hourly report of what Auto learned: only while the tunnel is up on a path Auto picked
// (a path the person named says nothing about Auto), and only when the network is known. The switch, the panel's
// consent and what is new are for send. The call may take the network, so it never runs in the session's actor.
func reportFindings(ctx context.Context, status func() (session.Status, error), subOf func(serverID string) string,
	netKey func() (key, kind string), send func(ctx context.Context, sub, key string, mobile bool)) {
	st, err := status()
	if err != nil || st.State != "connected" || !st.Auto {
		return
	}
	key, kind := netKey()
	if sub := subOf(st.ServerID); sub != "" && key != "" {
		send(ctx, sub, key, kind == "mobile")
	}
}

// everyHour runs tick about once an hour (70 to 130 %, by chance, so that the clients of one panel do not report
// together) until ctx ends. The first tick is one interval after the start.
func everyHour(ctx context.Context, tick func()) {
	for {
		timer := time.NewTimer(time.Hour * time.Duration(70+rand.N(61)) / 100)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			tick()
		}
	}
}

// keepCrashOutput: a service has no console, so what the runtime says when it dies (the panic and the goroutines'
// stacks) goes to crash.log in the data directory. The file is started again once it is over 256 KiB.
func keepCrashOutput(dataDir string) {
	path := filepath.Join(dataDir, "crash.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(path); err == nil && info.Size() > 256<<10 {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	if file, err := os.OpenFile(path, flags, 0600); err == nil {
		_ = debug.SetCrashOutput(file, debug.CrashOptions{})
		serviceStderrTo(file)
	}
}

// run owns the lifecycle; the context ends it (Ctrl+C in a console, a stop request as a Windows service).
func run(ctx context.Context, useFake bool, dataDir, verify string, powerEvents <-chan time.Duration) error {
	// before anything is written there: a folder planted by another user is not used. When the name is held by a
	// program that cannot be moved aside, the service takes a directory beside it; everything below uses that one.
	dataDir, err := subs.ClaimDirectory(dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "the data directory could not be secured")
		return err
	}
	callerAccess, allowListReadFailed := openCallerAccess(dataDir)
	keepCrashOutput(dataDir)
	safe.CachePath = filepath.Join(dataDir, "resolved-hosts.json") // the last working address of each host
	var eventMu sync.RWMutex
	var eventHub *session.Hub
	logs := ipc.NewLogStore()
	logger := ipc.NewEventLogger(func(data any) {
		eventMu.RLock()
		hub := eventHub
		eventMu.RUnlock()
		if hub != nil {
			hub.Publish("log", data)
		}
	}, logs)
	// the state of the bypass for the window; the engine calls it at most twice a second
	publishBypass := func(state engine.BypassState) {
		eventMu.RLock()
		hub := eventHub
		eventMu.RUnlock()
		if hub != nil {
			hub.Publish("bypass", state)
		}
	}
	slog.SetDefault(logger.With("src", "subs"))
	if allowListReadFailed {
		logger.Warn("IPC allow-list read failed", "code", "read_failed")
	}
	store, err := subs.Open(dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot open the data directory:", err)
		return err
	}
	settingsStore, err := settings.OpenForPlatform(dataDir, runtime.GOOS) // macOS: no kill switch yet
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot open settings:", err)
		return err
	}
	thisRun, last := beginServiceRun()
	defer thisRun.stoppedWith(ctx)()
	crashes := diag.OpenCrashLog(dataDir)
	if last.crashed { // at once: the next run is not told of it
		crashes.Add(last.often)
	}
	geoStore, err := geo.Open(dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot open geo cache:", err)
		return err
	}
	geoStore.SetServices(engine.ServiceDomains) // "service:<id>" in the rules: the services of the bypass set
	slog.SetDefault(logger.With("src", "engine"))
	var eng engine.Engine
	var routeState session.RouteState
	var routes func() geo.Routes
	var check func(string) geo.Check
	var dialVPN func(context.Context, string, uint16) (net.Conn, error)
	var homeAddr func() string
	var bypass ipc.BypassFuncs
	var flows func(state string) engine.LiveResult
	// the list's numbers: a round trip, not a session (VLESS and TrustTunnel: one TCP connect)
	ping := ipc.PingFunc(diag.Latency)
	if useFake {
		// MG_FAKE_BYPASS: how the checks of the bypass end ("", allowlist, closed, exhausted, stalls)
		fake := engine.NewFake(engine.FakeConfig{
			StepDelay: 300 * time.Millisecond,
			Mode:      func() string { return settingsStore.Get().Mode },
			Rules:     geoStore.GetRules,
			OnBypass:  publishBypass,
			Bypass:    os.Getenv("MG_FAKE_BYPASS"),
		})
		eng = fake
		flows = func(state string) engine.LiveResult { // the fake engine carries nothing: the source only
			source := engine.LiveSource(state, state == "connected", state == "blocked")
			return engine.LiveResult{Source: source, Apps: []engine.LiveApp{}}
		}
		dialVPN = fake.DialVPN
		homeAddr = func() string { return "" }
		routeState.Effective = func(configured settings.Settings) string {
			if configured.Mode == "bypass" {
				return "bypass"
			}
			return "all"
		}
		bypass = ipc.BypassFuncs{Get: func() engine.BypassState { return fake.BypassState(true) }, Check: fake.BypassCheck}
		routes = func() geo.Routes {
			configured := settingsStore.Get()
			return geoStore.Routes(configured.RouteMode, configured.RouteRegion, "")
		}
		ping = func(_ context.Context, p profile.Profile, _ time.Duration) (time.Duration, error) {
			return time.Duration(20+crc32.ChecksumIEEE([]byte(p.ID))%180) * time.Millisecond, nil // plausible, stable per server
		}
		check = func(name string) geo.Check {
			configured := settingsStore.Get()
			region := ""
			if geo.ValidRegion(configured.RouteRegion) {
				region = configured.RouteRegion
			}
			return geoStore.CheckName(configured.RouteMode, region, name, false, false)
		}
	} else {
		real := engine.NewReal(store.Profiles, settingsStore.Get, geoStore, verify)
		eng = real
		flows = real.LiveFlows
		real.AllowDest = proxy.AllowedAddr
		real.BypassMemory = filepath.Join(dataDir, "bypass-memory.json")
		real.OnBypass = publishBypass
		bypass = ipc.BypassFuncs{Get: func() engine.BypassState { return real.BypassState(true) }, Check: real.BypassCheck}
		dialVPN = real.DialVPN
		homeAddr = real.HomeAddr
		routeState.Effective = real.EffectiveRoute
		routeState.Path = real.RoutePath
		routeState.Refresh = real.RefreshAutoRegion
		routes = func() geo.Routes { return real.Routes(settingsStore.Get()) }
		check = func(name string) geo.Check { return real.CheckSite(settingsStore.Get(), name) }
	}
	routeState.Snapshot = func() geo.Routes { return routes() }
	// the programs the rules already name stay in the window's list even when they are not running
	apps := func() []engine.AppInfo {
		rules := geoStore.GetRules()
		return engine.ListApps(slices.Concat(rules.Direct.Apps, rules.VPN.Apps))
	}
	memory := auto.Open(dataDir)
	defer memory.Flush() // runs after the manager has closed: its last outcomes are in
	routeState.Auto = session.AutoMemory{
		Paths:      memory,
		NetworkKey: func() (string, string) { return diag.NetworkKey(memory.Salt()) },
		PathIDs: func() []string {
			profiles, _ := store.Profiles()
			ids := make([]string, 0, len(profiles))
			for _, p := range profiles {
				ids = append(ids, p.ID)
			}
			return ids
		},
	}
	history := openHistory(dataDir, store)
	defer history.Flush() // after the manager has closed, as the memory
	routeState.History = history
	routeState.Pauses = session.Pauses{Dir: dataDir, Boot: sinceBoot, Zone: systemZone}
	manager := newSession(eng, store, settingsStore.Get, routeState)
	defer manager.Close()
	manager.Portal = &session.Portal{Ask: diag.AskLogin, NetworkKey: func() string { key, _ := diag.NetworkKey(memory.Salt()); return key }}
	// a sync says it leaves outside the tunnel only with the VPN off: connecting, a held network and a tunnel that is up
	// or coming back all send it through the tunnel or not at all
	way := func() string {
		status, err := manager.Status(ctx)
		switch {
		case err != nil:
			return ""
		case status.State == "off" || status.State == "error" || status.State == "paused":
			return "direct"
		case status.State == "connected":
			return "tunnel"
		}
		return "held"
	}
	store.Direct = func() bool { return way() == "direct" }
	store.Way = func() string { key, _ := diag.NetworkKey(memory.Salt()); return way() + " " + key }
	geoStore.SetWay(store.Way)
	// a path whose address is IPv6 is marked for the window when the device has none
	store.IPv6 = engine.HasIPv6
	store.Online = func() bool { _, kind := diag.NetworkKey(memory.Salt()); return kind != "" || engine.HasIPv6() }
	// the panel's ASN is the network's: note which network the device was in when the sync brought it
	store.ASNSeen = func(sub string) {
		key, _ := diag.NetworkKey(memory.Salt())
		memory.SetASNNet(sub, key)
	}
	go store.Run(ctx) // after Direct is set: the first refresh is already a sync
	if powerEvents != nil {
		go func() {
			for {
				select {
				case asleep, ok := <-powerEvents:
					if !ok {
						return
					}
					manager.NetworkChanged("resume", asleep)
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	eventMu.Lock()
	eventHub = manager.Events()
	eventMu.Unlock()
	if statuses, err := manager.Events().Subscribe([]string{"status"}); err == nil {
		go keepLastUp(statuses.C, settingsStore, thisRun.up) // ends when the manager closes its hub
	}
	subInUse := func(serverID string) string {
		return subscriptionOf(store.List(), serverID, settingsStore.Get().LastSub)
	}
	if statuses, err := manager.Events().Subscribe([]string{"status"}); err == nil {
		go refreshOnceMore(statuses.C, func(serverID string) (sub, mark string) {
			sub = subInUse(serverID)
			paths, plan, valid, _ := store.Renewal(serverID, sub)
			return sub, paths + " " + plan + strconv.FormatBool(valid)
		}, func() bool { return settingsStore.Get().LastOn }, func(sub string) {
			go func() { _ = store.RefreshQuietly(ctx, sub) }()
		}, onceMoreAfter, onceMoreEvery)
	}
	if statuses, err := manager.Events().Subscribe([]string{"status"}); err == nil {
		go refreshOnRejection(statuses.C, subInUse, askForSession(ctx, store, manager), time.Now)
	}
	configured := settingsStore.Get()
	begin, forget := whatConnectsAtStart(configured, last, store.Profiles)
	if last.crashed {
		logger.Warn("the service ended without being stopped", "often", last.often, "vpn_was_up", configured.LastUp, "now", begin)
	}
	if !goOnWithPause(ctx, manager, configured, last) {
		beginAtStart(ctx, manager, begin, forget, settingsStore, thisRun)
	}
	reporter := &probereport.Reporter{Subs: store, Log: logger.With("src", "report"), Memory: memory}
	go everyHour(ctx, func() {
		history.Moves() // drops what is older than 7 days, also when no window asks
		crashes.Prune()
		reportFindings(ctx, func() (session.Status, error) { return manager.Status(ctx) }, func(serverID string) string {
			return subscriptionOf(store.List(), serverID, settingsStore.Get().LastSub)
		}, func() (string, string) { return diag.NetworkKey(memory.Salt()) }, func(ctx context.Context, sub, key string, mobile bool) {
			reporter.SendAuto(ctx, sub, key, mobile, time.Now())
		})
	})
	diagnostics := diag.NewRunner(diag.Config{Profiles: store.Profiles, Tunnel: func() bool {
		status, err := manager.Status(ctx)
		return err == nil && status.State == "connected" && status.Route != "bypass" // a bypass session has no tunnel to check
	}, Connected: func() string {
		// the status carries the profile's name (its id when it has no name), not the id
		if status, err := manager.Status(ctx); err == nil && status.State == "connected" {
			return status.Server
		}
		return ""
	}, NetworkKey: func() string { key, _ := diag.NetworkKey(memory.Salt()); return key }, Crashes: crashes.Get, Logger: logger.With("src", "diag")}, func(state diag.State) {
		manager.Events().Publish("diag", state)
		if state.State == "done" { // a finished check goes to the panel when the person has the switch on
			go reporter.Auto(context.Background(), state.Result)
		}
	})
	// "Measure the speed": only on speed.run, never by itself
	speed := diag.NewSpeedTest(diag.SpeedTestConfig{
		DialVPN: func(ctx context.Context, host string, port uint16) (net.Conn, error) {
			conn, err := dialVPN(ctx, host, port)
			if errors.Is(err, engine.ErrNoTunnel) {
				err = diag.ErrSpeedNoTunnel
			}
			return conn, err
		},
		Connected: func() (string, string) {
			status, err := manager.Status(ctx)
			if err != nil || status.State != "connected" || status.Route == "bypass" { // a bypass session has no tunnel
				return "", ""
			}
			return status.ServerID, status.Server
		},
		Session: func() string {
			status, err := manager.Status(ctx)
			if err != nil {
				return ""
			}
			return strconv.FormatInt(status.SinceUnix, 10)
		},
		NetworkKey: func() string { key, _ := diag.NetworkKey(memory.Salt()); return key },
		Blocked: func() bool {
			status, err := manager.Status(ctx)
			return err != nil || status.InternetClosed(settingsStore.Get().KillSwitchNow())
		},
		Logger: logger.With("src", "diag"),
	}, func(state diag.SpeedTestState) { manager.Events().Publish("speed", state) })
	localProxy := proxy.New(proxy.Config{
		Dir: dataDir, Settings: settingsStore.Get, Dial: dialVPN, Host: homeAddr,
		Firewall: proxy.FirewallRule, Logger: logger.With("src", "proxy"),
	})
	defer localProxy.Close()
	localProxy.Reload()
	if err := ipc.Run(ctx, manager, logger, store, settingsStore, diagnostics, speed, logs, geoStore, routes, check, apps, flows, ping, localProxy, callerAccess, bypass); err != nil {
		logger.With("src", "ipc").Error("service stopped", "error", err)
		return err
	}
	return nil
}
