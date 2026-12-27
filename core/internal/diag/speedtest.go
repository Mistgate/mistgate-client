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
	speedTestUpChunk     = 256 << 10
	speedTestHost        = "https://speed.cloudflare.com"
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
	// Connected names the server the tunnel is up to, "" without a tunnel.
	Connected func() string
	// Session changes with every new connection, to the same server too.
	Session    func() string
	NetworkKey func() string
	// Blocked: the protection has the internet closed now, or will not let anything go beside the VPN.
	Blocked func() bool
	Logger  *slog.Logger

	host             string
	physical         func() (dialContextFunc, error)
	downTime, upTime time.Duration
	tick             time.Duration
	downLimit        int
	upLimit          int
	downChunk        int
	warp             time.Duration // the clock of the numbers goes this many times faster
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

// speedSaved is a finished result and the network it was made on. It is not changed once made.
type speedSaved struct {
	result  SpeedTestResult
	network string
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
		config.Connected = func() string { return "" }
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
	config.downLimit = cmp.Or(config.downLimit, SpeedTestDownLimit)
	config.upLimit = cmp.Or(config.upLimit, SpeedTestUpLimit)
	config.downChunk = cmp.Or(config.downChunk, speedTestDownChunk)
	config.warp = cmp.Or(config.warp, 1)
	return &SpeedTest{config: config, publish: publish, state: SpeedTestState{State: "idle"}}
}

// Start begins a measurement through the VPN, or beside it (direct). While one runs, its state is the answer.
func (t *SpeedTest) Start(direct bool) (SpeedTestState, error) {
	server, network := t.config.Connected(), t.config.NetworkKey()
	t.mu.Lock()
	if t.run != nil {
		snapshot := t.snapshotLocked()
		t.mu.Unlock()
		return t.view(snapshot), nil
	}
	if direct && (t.via == nil || t.via.result.Server != server || t.via.network != network) {
		t.mu.Unlock()
		return SpeedTestState{}, ErrSpeedNoResult
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &speedRun{ctx: ctx, cancel: cancel}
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
func (t *SpeedTest) Cancel() SpeedTestState {
	t.mu.Lock()
	run := t.run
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
	server, network := t.config.Connected(), t.config.NetworkKey()
	if snapshot.via.result.Server != server || snapshot.via.network != network {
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

	server, session, network := t.config.Connected(), t.config.Session(), t.config.NetworkKey()
	// check says why the run may not go on, "" when it may
	check := func() string {
		switch {
		case direct && t.config.Blocked():
			return "blocked"
		case direct && t.config.NetworkKey() != network:
			return "offline"
		case !direct && (server == "" || t.config.Connected() != server || t.config.Session() != session || t.config.NetworkKey() != network):
			return "vpn_down"
		}
		return ""
	}
	if code = check(); code != "" {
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

	code = "no_answer"
	down, elapsed, why := t.stage(run, client, "down", check)
	if why != "" {
		code = why
		return
	}
	var result SpeedTestResult
	result.Verdict, result.DownMbps, result.FirstMbps, result.LastMbps = speedNumbers(down.buckets, elapsed)
	if result.Verdict == "throttled" && down.cut != nil {
		// a connection dropped out, the host's doing: only what came with all of them can tell of a shaper
		if verdict, mean, first, last := speedNumbers(down.cut, down.cutElapsed); verdict != "failed" {
			result.Verdict, result.DownMbps, result.FirstMbps, result.LastMbps = verdict, mean, first, last
		} else {
			result.Verdict = "ok"
		}
	}
	if result.Verdict == "failed" {
		return
	}
	t.progress(run, "up", 0)
	up, _, why := t.stage(run, client, "up", check)
	if why != "" {
		code = why
		return
	}
	if up.total < speedFailed {
		return
	}
	// up to the last confirmation: what was on the way when the time ran out is not counted, nor is the time after it
	result.UpMbps = mbps(up.total, up.last.Sub(up.start)*t.config.warp)
	result.DownMbps, result.UpMbps = round1(result.DownMbps), round1(result.UpMbps)
	result.FirstMbps, result.LastMbps = round1(result.FirstMbps), round1(result.LastMbps)
	if !direct {
		result.Server = server
	}
	if code = check(); code != "" {
		return
	}
	saved = &speedSaved{result: result, network: network}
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
	warp        time.Duration
	mu          sync.Mutex
	left        int // what may still be asked for
	start, last time.Time
	total       int
	buckets     []int
	// cut and cutElapsed: what had come when a connection that was delivering dropped out first
	cut        []int
	cutElapsed time.Duration
	// empty is closed when a connection finds no volume left. Nothing counts after that: the pieces still on the way come
	// over fewer and fewer connections, and one slow end would be the last seconds of a fast line, as with a shaper.
	empty chan struct{}
	full  bool
	// broke: the last connection to leave was cut off, not refused by the host
	broke    bool
	noTunnel bool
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

func (m *speedMeter) begin(at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.start.IsZero() || at.Before(m.start) {
		m.start = at
	}
}

func (m *speedMeter) add(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.full {
		return
	}
	now := time.Now()
	if m.start.IsZero() {
		m.start = now
	}
	i := int(now.Sub(m.start) * m.warp / speedBucket)
	for len(m.buckets) <= i {
		m.buckets = append(m.buckets, 0)
	}
	m.buckets[i] += n
	m.total += n
	m.last = now
}

// drop notes a connection that stops before the stage is over.
func (m *speedMeter) drop(delivered bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.full {
		return
	}
	m.broke = !errors.Is(err, errSpeedRefused)
	m.noTunnel = m.noTunnel || errors.Is(err, ErrSpeedNoTunnel)
	if delivered && m.cut == nil {
		m.cut, m.cutElapsed = slices.Clone(m.buckets), time.Since(m.start)*m.warp
	}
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
	meter = &speedMeter{left: limit, warp: t.config.warp, empty: make(chan struct{})}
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
				t.upload(ctx, client, meter, open)
			} else {
				t.download(ctx, client, meter)
			}
		}()
	}
	done := make(chan struct{})
	go func() {
		wait.Wait()
		close(done)
	}()
	ticker := time.NewTicker(t.config.tick)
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
		case now := <-ticker.C:
			if why = check(); why != "" {
				cancel()
				<-done
				return meter, 0, why
			}
			// now_mbps is the mean of the last second
			samples = append(samples, sample{now, meter.moved()})
			for len(samples) > 2 && now.Sub(samples[1].at)*t.config.warp >= time.Second {
				samples = samples[1:]
			}
			from := samples[0]
			t.progress(run, name, mbps(meter.moved()-from.total, now.Sub(from.at)*t.config.warp))
		}
	}
	expired, end := errors.Is(ctx.Err(), context.DeadlineExceeded), time.Now()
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
		end = meter.last // the volume is used up, or the host has refused them all
	}
	if !meter.start.IsZero() {
		elapsed = end.Sub(meter.start) * t.config.warp
	}
	return meter, elapsed, ""
}

// download asks for one piece after another. An answer that is refused or short is not asked again.
func (t *SpeedTest) download(ctx context.Context, client *http.Client, meter *speedMeter) {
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
					meter.add(n)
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
				meter.drop(delivered, err)
			}
			return
		}
	}
}

// upload sends one small piece after another and counts each when the host has answered for it.
func (t *SpeedTest) upload(ctx context.Context, client *http.Client, meter *speedMeter, answered func()) {
	delivered := false
	for ctx.Err() == nil {
		size := meter.take(speedTestUpChunk)
		if size == 0 {
			return
		}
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
				meter.drop(delivered, err)
			}
			return
		}
		delivered = true
		meter.begin(time.Unix(0, body.start.Load()))
		meter.add(size)
		answered()
	}
}
