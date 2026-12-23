package mirrors

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Route remembers one subscription's mirror state. It is not safe for concurrent use.
type Route struct {
	bases   []string
	next    int
	blocked bool
	until   time.Time
	oneWait time.Duration
}

// BaseWait returns the timeout for the next base request.
func (r *Route) BaseWait() time.Duration {
	if r.blocked {
		return BaseWaitBlocked
	}
	return BaseWait
}

// BaseAnswered restores the normal base timeout after a panel answer.
func (r *Route) BaseAnswered() { r.blocked = false }

// Request contains the information needed for a mirror walk.
type Request struct {
	List   *List
	Device string
	Header http.Header
	Limit  int
	All    bool
	Client *http.Client
	Now    func() time.Time
}

// Ask walks the mirrors and remembers the result unless the caller cancels.
func (r *Route) Ask(ctx context.Context, q Request) (Answer, Verdict, bool) {
	next := *r
	a, v, ok := next.ask(ctx, q)
	if ok || ctx.Err() != context.Canceled {
		*r = next
	}
	return a, v, ok
}

func (r *Route) ask(ctx context.Context, q Request) (Answer, Verdict, bool) {
	if q.List == nil || len(q.List.Bases) == 0 || ctx.Err() != nil {
		return Answer{}, Verdict{}, false
	}
	now := time.Now
	if q.Now != nil {
		now = q.Now
	}
	if now().Before(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) || time.Now().Before(r.until) {
		return Answer{}, Verdict{}, false
	}
	if !slices.Equal(r.bases, q.List.Bases) {
		r.bases = slices.Clone(q.List.Bases)
		r.next = 0
	}
	count := len(r.bases)
	if !q.All && count > 3 {
		count = 3
	}
	start := r.next
	var clockAt time.Time
	var clockUnix int64
	retried := false
	for i := 0; i < count; i++ {
		idx := (start + i) % len(r.bases)
		for {
			stamp := now().Unix()
			if !clockAt.IsZero() {
				stamp = clockUnix + int64(time.Since(clockAt)/time.Second)
			}
			a, err := r.try(ctx, q, idx, stamp)
			r.next = (idx + 1) % len(r.bases)
			if err == errTooLarge {
				r.next, r.blocked = idx, true
				return Answer{}, Verdict{Panel: true}, true
			}
			if err != nil {
				if ctx.Err() != nil {
					return Answer{}, Verdict{}, false
				}
				break
			}
			m, code := fields(a)
			if a.Status == 409 && code == "clock" {
				var n int64
				if ctx.Err() == nil && !retried && json.Unmarshal(m["now"], &n) == nil && n > 0 {
					retried = true
					clockUnix = n
					clockAt = time.Now()
					continue
				}
				if ctx.Err() != nil {
					return Answer{}, Verdict{}, false
				}
				break
			}
			r.next = idx
			r.blocked = true
			if a.Status == 429 || a.Status == 503 {
				if d := RetryAfter(a.Header); d > 0 {
					r.until = time.Now().Add(d)
				}
			}
			return a, JudgeOpened(a), true
		}
	}
	return Answer{}, Verdict{}, false
}

// try sends one sealed request and opens its answer.
func (r *Route) try(ctx context.Context, q Request, idx int, stamp int64) (Answer, error) {
	request, key, err := seal(q.List.Key, stamp, q.Device, q.Header)
	if err != nil {
		return Answer{}, err
	}
	wait := r.oneWait
	if wait <= 0 {
		wait = OneWait
	}
	attempt, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	req, err := http.NewRequestWithContext(attempt, http.MethodPost, strings.TrimRight(r.bases[idx], "/")+"/sealed", bytes.NewReader(request))
	if err != nil {
		return Answer{}, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("User-Agent", "Mistgate")
	client := http.Client{}
	if q.Client != nil {
		client = *q.Client
	}
	client.Timeout = wait
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return Answer{}, err
	}
	defer resp.Body.Close()
	// a node may send without end; what is cut off here does not open
	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(q.Limit)+1024*1024))
	if err != nil {
		return Answer{}, err
	}
	return openAnswer(key, raw, q.Limit)
}
