package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mistgate/mist/session"
)

// mistLogEvery is how often the peak of connections is logged. A variable for the test.
var mistLogEvery = time.Hour

// mistLog writes what a Mist session went through. Entries are numbered in the order of the profile: the library
// names a path by its host, and an address must not get into the log.
type mistLog struct {
	entries map[string]int // the path's name in the library -> its number
	total   int

	mu            sync.Mutex
	peak, refused int
	since         time.Time
}

func newMistLog(urls []string) *mistLog {
	l := &mistLog{entries: make(map[string]int), total: len(urls), since: time.Now()}
	for i, raw := range urls {
		if u, err := url.Parse(raw); err == nil {
			l.entries[strings.ToLower(u.Host)] = i + 1
		}
	}
	return l
}

func (l *mistLog) switched(ev session.PathSwitch) {
	slog.Info(fmt.Sprintf("Mist: path %d -> %d of %d, cause=%s, recovery_ms=%d",
		l.entries[strings.ToLower(ev.From)], l.entries[strings.ToLower(ev.To)], l.total, ev.Cause, ev.Recovery.Milliseconds()))
}

// dial opens a stream and keeps the count. The library has no peak of its own.
func (o *mistOutbound) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	conn, err := o.client.DialContext(ctx, network, addr)
	full := errors.Is(err, session.ErrCapacity)
	if err == nil || full {
		streams := o.client.Stats().Streams
		o.log.mu.Lock()
		o.log.peak = max(o.log.peak, streams)
		if full {
			o.log.refused++
		}
		o.log.mu.Unlock()
	}
	return conn, err
}

// logPeaks runs until the session ends and then writes the last, shorter period.
func (o *mistOutbound) logPeaks() {
	tick := time.NewTicker(mistLogEvery)
	defer tick.Stop()
	for {
		ended := false
		select {
		case <-tick.C:
		case <-o.client.Done():
			ended = true
		}
		s := o.client.Stats()
		l := o.log
		l.mu.Lock()
		line := fmt.Sprintf("Mist: connections peak=%d limit=%d refused=%d minutes=%d ended=%t",
			max(l.peak, s.Streams), s.StreamLimit, l.refused, int(time.Since(l.since).Round(time.Minute).Minutes()), ended)
		// Connections that stay open belong to the next period too.
		l.peak, l.refused, l.since = s.Streams, 0, time.Now()
		l.mu.Unlock()
		slog.Info(line)
		if ended {
			return
		}
	}
}
