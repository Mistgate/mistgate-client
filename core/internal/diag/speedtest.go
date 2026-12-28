package diag

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/safe"
)

// "Measure the speed": the person asks for it, it takes the person's traffic, and the window watches it run. The network
// check keeps its own small measurement (speed.go).

const (
	// SpeedTestDownLimit and SpeedTestUpLimit are all that one measurement may ask of the host.
	SpeedTestDownLimit = 200_000_000
	SpeedTestUpLimit   = 60_000_000
	SpeedTestLimitMB   = (SpeedTestDownLimit + SpeedTestUpLimit) / 1_000_000

	speedTestConnections = 4
	speedTestDownTime    = 8 * time.Second
	speedTestUpTime      = 4 * time.Second
	speedTestDownChunk   = 8 << 20 // the host refuses requests above about 10 MB
	speedTestHost        = "https://speed.cloudflare.com"
	speedTestWatch       = 100 * time.Millisecond // how often the reasons to stop are looked at

	// An upload piece is counted when the host has answered for it, so the wait for the answer is lost to the line. A
	// piece that was answered for quickly is followed by one twice as large.
	speedTestUpFirst = 32 << 10
	speedTestUpMost  = 8 << 20
	speedTestUpQuick = 500 * time.Millisecond
	speedTestUpWarm  = time.Second // the pieces grow in this time, and tell less than the line can

	speedTestLeast    = 2 * time.Second // a shorter time is no measurement, where the host has cut it short
	speedTestFallTime = 4 * time.Second // and under this, speedStats cannot tell a fall
)

var (
	// ErrSpeedNoResult: a measurement beside the VPN is only there to compare with a finished one through it.
	ErrSpeedNoResult = errors.New("no measurement through the VPN to compare with")
	// ErrSpeedNoTunnel is what DialVPN answers when there is no tunnel.
	ErrSpeedNoTunnel = errors.New("no tunnel")

	errSpeedRefused = errors.New("the test host refused")
)

// SpeedTestResult is a completed measurement.
type SpeedTestResult struct {
	Verdict   string  `json:"verdict"`
	DownMbps  float64 `json:"down_mbps"`
	UpMbps    float64 `json:"up_mbps"`
	FirstMbps float64 `json:"first_mbps"`
	LastMbps  float64 `json:"last_mbps"`
	Server    string  `json:"server,omitempty"`
}

// SpeedTestState is the full state sent over IPC.
type SpeedTestState struct {
	State        string           `json:"state"`
	Error        string           `json:"error"`
	Direct       bool             `json:"direct"`
	Stage        string           `json:"stage"`
	NowMbps      float64          `json:"now_mbps"`
	Via          *SpeedTestResult `json:"via"`
	DirectResult *SpeedTestResult `json:"direct_result"`
	LimitMB      int              `json:"limit_mb"`
}

// SpeedTestConfig is what a measurement needs to know of the service. The unexported fields are for the tests.
type SpeedTestConfig struct {
	// DialVPN is the only way of a measurement through the VPN (the engine's DialVPN).
	DialVPN func(ctx context.Context, host string, port uint16) (net.Conn, error)
	// Connected is the server the tunnel is up to, its id and its name; no id without a tunnel. Names repeat, ids do not.
	Connected func() (id, name string)
	// Session changes with every new connection, to the same server too.
	Session    func() string
	NetworkKey func() string
	// Blocked: the protection has the internet closed now, or will not let anything go beside the VPN.
	Blocked func() bool
	Logger  *slog.Logger

	host             string
	physical         func() (dialContextFunc, error)
	downTime, upTime time.Duration
	tick, watch      time.Duration
	downLimit        int
	upLimit          int
	downChunk        int
	now              func() time.Time // the clock of the numbers
}

// SpeedTest owns one measurement and its publication queue.
type SpeedTest struct {
	config   SpeedTestConfig
	publish  func(SpeedTestState)
	mu       sync.Mutex
	state    SpeedTestState // without the results: see view
	via      *speedSaved
	direct   *speedSaved
	run      *speedRun // nil: none is running
	pending  []speedSnapshot
	dispatch bool
}

// speedSaved is a finished result, and the server and the network it was made with. It is not changed once made.
type speedSaved struct {
	result          SpeedTestResult
	server, network string
}

type speedSnapshot struct {
	state       SpeedTestState
	via, direct *speedSaved
}

type speedRun struct {
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex
	conns   []net.Conn
	stopped bool
	release func() bool // of the watch on the run's owner
}

// keep holds on to a connection of the run, so that stop closes it; after stop it is closed at once.
func (r *speedRun) keep(conn net.Conn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		_ = conn.Close()
		return context.Canceled
	}
	r.conns = append(r.conns, conn)
	return nil
}

func (r *speedRun) stop() {
	r.cancel()
	r.release()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	for _, conn := range r.conns {
		_ = conn.Close()
	}
	r.conns = nil
}

func NewSpeedTest(config SpeedTestConfig, publish func(SpeedTestState)) *SpeedTest {
	if config.Connected == nil {
		config.Connected = func() (string, string) { return "", "" }
	}
	if config.Session == nil {
		config.Session = func() string { return "" }
	}
	if config.NetworkKey == nil {
		config.NetworkKey = func() string { return "" }
	}
	if config.Blocked == nil {
		config.Blocked = func() bool { return true }
	}
	if config.physical == nil {
		config.physical = speedPhysical
	}
	config.host = cmp.Or(config.host, speedTestHost)
	config.downTime = cmp.Or(config.downTime, speedTestDownTime)
	config.upTime = cmp.Or(config.upTime, speedTestUpTime)
	config.tick = cmp.Or(config.tick, speedBucket)
	config.watch = cmp.Or(config.watch, speedTestWatch)
	config.downLimit = cmp.Or(config.downLimit, SpeedTestDownLimit)
	config.upLimit = cmp.Or(config.upLimit, SpeedTestUpLimit)
	config.downChunk = cmp.Or(config.downChunk, speedTestDownChunk)
	if config.now == nil {
		config.now = time.Now
	}
	return &SpeedTest{config: config, publish: publish, state: SpeedTestState{State: "idle"}}
}

// Start begins a measurement through the VPN, or beside it (direct). While one runs, its state is the answer. A run
// that this call begins is cancelled when owner ends: the window that asked for it is gone.
func (t *SpeedTest) Start(owner context.Context, direct bool) (SpeedTestState, error) {
	server, _ := t.config.Connected()
	network := t.config.NetworkKey()
	t.mu.Lock()
	if t.run != nil {
		snapshot := t.snapshotLocked()
		t.mu.Unlock()
		return t.view(snapshot), nil
	}
	if direct && (t.via == nil || t.via.server != server || t.via.network != network) {
		t.mu.Unlock()
		return SpeedTestState{}, ErrSpeedNoResult
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &speedRun{ctx: ctx, cancel: cancel}
	run.release = context.AfterFunc(owner, func() { t.cancelRun(run) })
	t.run = run
	t.state = SpeedTestState{State: "running", Direct: direct, Stage: "down"}
	flush := t.queueLocked()
	snapshot := t.snapshotLocked()
	t.mu.Unlock()
	if flush {
		t.flush()
	}
	go t.measure(run, direct)
	return t.view(snapshot), nil
}

// Cancel stops the running measurement at once: its connections are closed, and it gives no number.
func (t *SpeedTest) Cancel() SpeedTestState { return t.cancelRun(nil) }

// cancelRun cancels only, or whatever runs when only is nil.
func (t *SpeedTest) cancelRun(only *speedRun) SpeedTestState {
	t.mu.Lock()
	run := t.run
	if only != nil && run != only {
		run = nil
	}
	flush := false
	if run != nil {
		t.run = nil
		t.state = SpeedTestState{State: "failed", Error: "cancelled", Direct: t.state.Direct}
		flush = t.queueLocked()
	}
	snapshot := t.snapshotLocked()
	t.mu.Unlock()
	if run != nil {
		run.stop()
		t.log("failed: error=cancelled")
	}
	if flush {
		t.flush()
	}
	return t.view(snapshot)
}

func (t *SpeedTest) Get() SpeedTestState {
	t.mu.Lock()
	snapshot := t.snapshotLocked()
	t.mu.Unlock()
	return t.view(snapshot)
}

func (t *SpeedTest) snapshotLocked() speedSnapshot {
	return speedSnapshot{state: t.state, via: t.via, direct: t.direct}
}

// view is the state as it may be told: a result of another server or network is not given. Not under mu: it asks the
// session.
func (t *SpeedTest) view(snapshot speedSnapshot) SpeedTestState {
	state := snapshot.state
	state.LimitMB = SpeedTestLimitMB
	if snapshot.via == nil {
		return state
	}
	server, _ := t.config.Connected()
	network := t.config.NetworkKey()
	if snapshot.via.server != server || snapshot.via.network != network {
		return state
	}
	via := snapshot.via.result
	state.Via = &via
	if snapshot.direct != nil && snapshot.direct.network == network {
		direct := snapshot.direct.result
		state.DirectResult = &direct
	}
	return state
}

func (t *SpeedTest) queueLocked() bool {
	if t.publish == nil {
		return false
	}
	t.pending = append(t.pending, t.snapshotLocked())
	if t.dispatch {
		return false
	}
	t.dispatch = true
	return true
}

func (t *SpeedTest) flush() {
	for {
		t.mu.Lock()
		if len(t.pending) == 0 {
			t.dispatch = false
			t.mu.Unlock()
			return
		}
		snapshot := t.pending[0]
		t.pending = t.pending[1:]
		t.mu.Unlock()
		t.publish(t.view(snapshot))
	}
}

// progress tells how the run goes, unless it is no longer the run.
func (t *SpeedTest) progress(run *speedRun, stage string, now float64) {
	t.mu.Lock()
	if t.run != run {
		t.mu.Unlock()
		return
	}
	t.state.Stage, t.state.NowMbps = stage, round1(now)
	flush := t.queueLocked()
	t.mu.Unlock()
	if flush {
		t.flush()
	}
}

// finish ends a run: a result, or the error code and no number at all. A cancelled run has ended already.
func (t *SpeedTest) finish(run *speedRun, code string, saved *speedSaved) {
	run.stop()
	t.mu.Lock()
	if t.run != run {
		t.mu.Unlock()
		return
	}
	t.run = nil
	direct := t.state.Direct
	t.state = SpeedTestState{State: "done", Direct: direct}
	switch {
	case code != "":
		t.state.State, t.state.Error = "failed", code
	case direct:
		t.direct = saved
	default:
		t.via, t.direct = saved, nil
	}
	flush := t.queueLocked()
	t.mu.Unlock()
	if flush {
		t.flush()
	}
	if code != "" {
		t.log(fmt.Sprintf("failed: error=%s direct=%t", code, direct))
		return
	}
	r := saved.result
	t.log(fmt.Sprintf("done: direct=%t verdict=%s down=%.1f up=%.1f first=%.1f last=%.1f", direct, r.Verdict, r.DownMbps, r.UpMbps, r.FirstMbps, r.LastMbps))
}

// log takes the verdict and the numbers only: no addresses and no names.
func (t *SpeedTest) log(text string) {
	if t.config.Logger != nil {
		t.config.Logger.Info("speed test " + text)
	}
}

// speedPhysical dials on the physical interface, past the tunnel.
func speedPhysical() (dialContextFunc, error) {
	physical, err := physicalNetwork()
	if err != nil || physical.Index == 0 {
		return nil, errors.New("offline")
	}
	return physicalDialer(physical), nil
}

func (t *SpeedTest) measure(run *speedRun, direct bool) {
	var saved *speedSaved
	code := "no_answer"
	defer func() { t.finish(run, code, saved) }()
	defer safe.Recover("speed")

	server, name := t.config.Connected()
	session, network := t.config.Session(), t.config.NetworkKey()
	// check says why the run may not go on, "" when it may. A run beside the VPN goes on only as long as the VPN it is
	// compared with does.
	check := func() string {
		if id, _ := t.config.Connected(); server == "" || id != server || t.config.Session() != session {
			return "vpn_down"
		}
		moved := t.config.NetworkKey() != network
		switch {
		case !direct && moved:
			return "vpn_down"
		case direct && t.config.Blocked():
			return "blocked"
		case moved:
			return "offline"
		}
		return ""
	}
	if why := check(); why != "" {
		code = why
		return
	}
	var dial dialContextFunc
	if direct {
		var err error
		if dial, err = t.config.physical(); err != nil {
			code = "offline"
			return
		}
	} else {
		dial = throughTunnel(t.config.DialVPN)
	}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true) // four requests are four connections
	transport := &http.Transport{
		Proxy:               nil,
		DisableCompression:  true,
		TLSHandshakeTimeout: 2 * freezeConnect,
		MaxIdleConnsPerHost: speedTestConnections,
		Protocols:           protocols,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if run.ctx.Err() != nil {
				return nil, context.Canceled
			}
			if why := check(); why != "" {
				return nil, errors.New(why)
			}
			// a dial the transport has left behind (another connection came free first) ends with the run too
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			defer context.AfterFunc(run.ctx, cancel)()
			conn, err := dial(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return conn, run.keep(conn)
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	down, elapsed, why := t.stage(run, client, "down", check)
	if why != "" {
		code = why
		return
	}
	var result SpeedTestResult
	result.Verdict, result.DownMbps, result.FirstMbps, result.LastMbps = down.downResult(elapsed)
	if result.Verdict == "failed" {
		return
	}
	t.progress(run, "up", 0)
	up, took, why := t.stage(run, client, "up", check)
	if why != "" {
		code = why
		return
	}
	if up.upFailed(took) {
		return
	}
	result.UpMbps = round1(up.upMbps())
	result.DownMbps = round1(result.DownMbps)
	result.FirstMbps, result.LastMbps = round1(result.FirstMbps), round1(result.LastMbps)
	if !direct {
		result.Server = name
	}
	if why := check(); why != "" {
		code = why
		return
	}
	code, saved = "", &speedSaved{result: result, server: server, network: network}
}

// speedNumbers is speedStats for a run that may be over in under a second (the volume used up, the host refusing):
// after the first bucket there are then only a few last bytes over a few milliseconds, so no ramp-up is dropped.
func speedNumbers(buckets []int, elapsed time.Duration) (verdict string, down, first, last float64) {
	verdict, down, first, last = speedStats(buckets, elapsed)
	if elapsed < 2*speedBucket {
		down = mbps(bytesIn(buckets, 0, len(buckets)), elapsed)
	}
	return verdict, down, first, last
}

// speedMeter counts what one stage moves. The fields are read without mu once the workers have left.
type speedMeter struct {
	now         func() time.Time
	mu          sync.Mutex
	left        int // what may still be asked for
	start, last time.Time
	total       int
	buckets     []int
	per         [speedTestConnections]int // of the download
	// lost: connections that were delivering and dropped out. cut and cutElapsed: what had come when the first one did.
	lost       int
	cut        []int
	cutElapsed time.Duration
	// share of the speed that the lost ones carried, each as of when it was lost; gone is what they had brought
	share float64
	gone  int
	// pieces of the upload that the host has answered for, the sizes of those on the way, and when the stage stopped
	pieces  []speedPiece
	flying  [speedTestConnections]int
	stopped time.Time
	// empty is closed when a connection finds no volume left. The stage ends there: the pieces still on the way come
	// over fewer and fewer connections, and one slow end would be the last seconds of a fast line, as with a shaper.
	empty chan struct{}
	full  bool
	// early: the stage was over before its time and its volume, the host having refused every connection
	early bool
	// broke: the last connection to leave was cut off, not refused by the host
	broke    bool
	refused  bool
	noTunnel bool
}

type speedPiece struct {
	connection, size  int
	started, answered time.Time
}

// take reserves up to n bytes of the volume: what is asked of the host counts, whether it arrives or not.
func (m *speedMeter) take(n int) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n = min(n, m.left)
	m.left -= n
	if n == 0 && !m.full {
		m.full, m.broke = true, false
		close(m.empty)
	}
	return n
}

// fly notes the upload piece that a connection has on the way.
func (m *speedMeter) fly(connection, size int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flying[connection] = size
}

// confirm counts an upload piece the host has answered for, and gives the time it took.
func (m *speedMeter) confirm(connection, size int, started time.Time) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if m.start.IsZero() || started.Before(m.start) {
		m.start = started
	}
	m.pieces = append(m.pieces, speedPiece{connection, size, started, now})
	m.flying[connection] = 0
	m.total += size
	m.last = now
	return now.Sub(started)
}

func (m *speedMeter) add(connection, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if m.start.IsZero() {
		m.start = now
	}
	i := int(now.Sub(m.start) / speedBucket)
	for len(m.buckets) <= i {
		m.buckets = append(m.buckets, 0)
	}
	m.buckets[i] += n
	m.per[connection] += n
	m.total += n
	m.last = now
}

// drop notes a connection that stops before the stage is over.
func (m *speedMeter) drop(connection int, delivered bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.full {
		return
	}
	refused := errors.Is(err, errSpeedRefused)
	m.broke, m.refused = !refused, m.refused || refused
	m.noTunnel = m.noTunnel || errors.Is(err, ErrSpeedNoTunnel)
	m.flying[connection] = 0
	if delivered {
		if m.lost == 0 {
			m.cut, m.cutElapsed = slices.Clone(m.buckets), m.now().Sub(m.start)
		}
		m.lost++
		// those still here have run as long as each other, so what each has brought tells what it carries
		if here := m.total - m.gone; here > 0 {
			m.share += (1 - m.share) * float64(m.per[connection]) / float64(here)
		}
		m.gone += m.per[connection]
	}
}

// downResult judges a download that took elapsed. A connection that dropped out takes its share of the speed with it,
// and that is the host's doing, not a shaper's: a fall is told only when it is more than that share. Otherwise only the
// time when all of them ran is judged, where it is long enough; where it is not, nothing is said of a fall.
func (m *speedMeter) downResult(elapsed time.Duration) (verdict string, down, first, last float64) {
	if m.early && elapsed < speedTestLeast {
		return "failed", 0, 0, 0
	}
	verdict, down, first, last = speedNumbers(m.buckets, elapsed)
	// Under speedFailed bytes is no measurement. A line that is merely very slow, with every connection still there, is
	// one, though too short to look for a fall in.
	if verdict == "failed" && !m.broke && !m.refused && round1(down) > 0 {
		return "short", down, first, last
	}
	left := 1 - m.share
	if m.lost > 0 && !(verdict == "throttled" && last < 0.4*first*left) {
		if v, d, f, l := speedNumbers(m.cut, m.cutElapsed); m.cutElapsed >= speedTestLeast && v != "failed" {
			verdict, down, first, last, elapsed = v, d, f, l, m.cutElapsed
		} else if verdict != "failed" {
			verdict = "short"
		}
	}
	if verdict != "failed" && elapsed < speedTestFallTime {
		verdict = "short" // a fall was not looked for
	}
	return verdict, down, first, last
}

// upFailed: an upload that took this long gives no speed at all. Nothing confirmed for want of time is a speed of 0; a
// host that refused is not: all of the connections before there was time to measure, or with almost nothing confirmed.
func (m *speedMeter) upFailed(took time.Duration) bool {
	return m.early && took < speedTestLeast || m.refused && m.total < speedFailed
}

// upMbps is the speed of the upload. An answer comes for a whole piece, so each connection is told by its own pieces,
// from the first it began after the ramp-up to its last answer, and the connections add up. The piece on the way when
// the stage stopped is never answered for, and a line that fell or stalled would keep the speed from before: so a
// connection is told no faster than if all of that piece had gone out by the stop. Where the connections cannot be told
// apart so (a slow line, one with nothing answered for since the ramp-up, one that dropped out), it is all that was
// confirmed over the time up to the last answer, with the same bound.
func (m *speedMeter) upMbps() float64 {
	if m.total == 0 {
		return 0
	}
	flying := 0
	for _, n := range m.flying {
		flying += n
	}
	whole := min(mbps(m.total, m.last.Sub(m.start)), mbps(m.total+flying, m.stopped.Sub(m.start)))
	if m.lost > 0 || m.refused {
		return whole
	}
	warm := m.start.Add(min(speedTestUpWarm, m.last.Sub(m.start)/3))
	var size [speedTestConnections]int
	var from, to [speedTestConnections]time.Time
	for _, p := range m.pieces { // in the order of the answers
		if i := p.connection; !p.started.Before(warm) {
			if size[i] == 0 {
				from[i] = p.started
			}
			size[i] += p.size
			to[i] = p.answered
		}
	}
	sum := 0.0
	for i := range size {
		if size[i] == 0 {
			return whole
		}
		sum += min(mbps(size[i], to[i].Sub(from[i])), mbps(size[i]+m.flying[i], m.stopped.Sub(from[i])))
	}
	return sum
}

func (m *speedMeter) moved() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.total
}

// stage runs the connections side by side until the time or the volume is used up, and tells what they counted and how
// long it took. why is the error code of a stage that gives no number.
func (t *SpeedTest) stage(run *speedRun, client *http.Client, name string, check func() string) (meter *speedMeter, elapsed time.Duration, why string) {
	limit, length := t.config.downLimit, t.config.downTime
	if name == "up" {
		limit, length = t.config.upLimit, t.config.upTime
	}
	ctx, cancel := context.WithTimeout(run.ctx, length)
	defer cancel()
	meter = &speedMeter{now: t.config.now, left: limit, empty: make(chan struct{})}
	// The upload's other connections wait for the first answer: four chunks at once would all be on the way when the
	// time is up on a slow line, and nothing would be confirmed.
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	if name == "down" {
		open()
	}
	var wait sync.WaitGroup
	for i := range speedTestConnections {
		wait.Add(1)
		go func() {
			defer wait.Done()
			defer safe.Recover("speed")
			if i == 0 {
				defer open()
			} else {
				select {
				case <-gate:
				case <-ctx.Done():
					return
				}
			}
			if name == "up" {
				t.upload(ctx, client, meter, i, open)
			} else {
				t.download(ctx, client, meter, i)
			}
		}()
	}
	done := make(chan struct{})
	go func() {
		wait.Wait()
		close(done)
	}()
	watch, ticker := time.NewTicker(t.config.watch), time.NewTicker(t.config.tick)
	defer watch.Stop()
	defer ticker.Stop()
	type sample struct {
		at    time.Time
		total int
	}
	samples := []sample{{at: time.Now()}}
running:
	for {
		select {
		case <-done:
			break running
		case <-meter.empty:
			cancel()
			<-done
			break running
		case <-watch.C:
			if why = check(); why != "" {
				cancel()
				<-done
				return meter, 0, why
			}
		case now := <-ticker.C:
			// now_mbps is the mean of the last second
			samples = append(samples, sample{now, meter.moved()})
			for len(samples) > 2 && now.Sub(samples[1].at) >= time.Second {
				samples = samples[1:]
			}
			from := samples[0]
			t.progress(run, name, mbps(meter.moved()-from.total, now.Sub(from.at)))
		}
	}
	expired, end := ctx.Err() != nil, t.config.now()
	meter.stopped = end
	switch why = check(); {
	case why != "":
		return meter, 0, why
	case run.ctx.Err() != nil:
		return meter, 0, "cancelled"
	case meter.noTunnel:
		return meter, 0, "vpn_down"
	case !expired && meter.broke: // what the run ended on was a broken connection
		return meter, 0, "no_answer"
	}
	if !expired {
		meter.early, end = !meter.full, meter.last // the volume is used up, or the host has refused them all
	}
	if !meter.start.IsZero() {
		elapsed = end.Sub(meter.start)
	}
	return meter, elapsed, ""
}

// download asks for one piece after another. An answer that is refused or short is not asked again.
func (t *SpeedTest) download(ctx context.Context, client *http.Client, meter *speedMeter, connection int) {
	buffer := make([]byte, 32<<10)
	delivered := false
	for ctx.Err() == nil {
		want := meter.take(t.config.downChunk)
		if want == 0 {
			return
		}
		got, err := func() (got int, err error) {
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, t.config.host+"/__down?bytes="+strconv.Itoa(want), nil)
			if err != nil {
				return 0, err
			}
			response, err := client.Do(request)
			if err != nil {
				return 0, err
			}
			defer response.Body.Close()
			if response.StatusCode/100 != 2 {
				return 0, errSpeedRefused
			}
			for got < want && err == nil {
				var n int
				if n, err = response.Body.Read(buffer[:min(len(buffer), want-got)]); n > 0 {
					got += n
					meter.add(connection, n)
				}
			}
			switch {
			case got == want:
				_, _ = io.CopyN(io.Discard, response.Body, 1) // to the end, so that the connection is used again
				return got, nil
			case errors.Is(err, io.EOF):
				return got, errSpeedRefused
			}
			return got, err
		}()
		delivered = delivered || got > 0
		if err != nil {
			if ctx.Err() == nil {
				meter.drop(connection, delivered, err)
			}
			return
		}
	}
}

// upload sends one piece after another, growing while they are quick, and counts each when the host has answered for it.
func (t *SpeedTest) upload(ctx context.Context, client *http.Client, meter *speedMeter, connection int, answered func()) {
	delivered := false
	for piece := speedTestUpFirst; ctx.Err() == nil; {
		size := meter.take(piece)
		if size == 0 {
			return
		}
		meter.fly(connection, size)
		body := &zeros{left: size}
		err := func() error {
			request, err := http.NewRequestWithContext(ctx, http.MethodPost, t.config.host+"/__up", body)
			if err != nil {
				return err
			}
			request.ContentLength = int64(size)
			request.Header.Set("Content-Type", "text/plain")
			response, err := client.Do(request)
			if err != nil {
				return err
			}
			defer response.Body.Close()
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
			if response.StatusCode/100 != 2 {
				return errSpeedRefused
			}
			return nil
		}()
		if err != nil {
			if ctx.Err() == nil {
				meter.drop(connection, delivered, err)
			}
			return
		}
		delivered = true
		started := meter.now() // of a host that answered without reading
		if at := body.start.Load(); at != nil {
			started = *at
		}
		piece = nextUpPiece(piece, meter.confirm(connection, size, started))
		answered()
	}
}

// nextUpPiece is the size of the piece after one of this size that was answered for in took.
func nextUpPiece(size int, took time.Duration) int {
	if took < speedTestUpQuick {
		return min(2*size, speedTestUpMost)
	}
	return size
}
