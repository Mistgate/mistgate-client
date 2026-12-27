package diag

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	crashFile = "service-crashes.json"
	crashKeep = 7 * 24 * time.Hour
	crashMax  = 100
	// "It keeps stopping" is no longer true of a service that has run for a day since.
	oftenFor = 24 * time.Hour
)

// Crashes is when the service was started again after it had ended without being stopped, in the last 7 days.
type Crashes struct {
	Unix  []int64 `json:"unix"` // the newest first, 100 at most
	Often bool    `json:"often,omitempty"`
}

// CrashLog keeps them on the disk: times and nothing else.
type CrashLog struct {
	Now func() time.Time // time.Now when nil

	path string
	mu   sync.Mutex
	kept struct {
		Unix  []int64 `json:"unix"` // the oldest first
		Often bool    `json:"often"`
	}
}

// OpenCrashLog reads the log of dir. A file that cannot be read begins a new one.
func OpenCrashLog(dir string) *CrashLog {
	c := &CrashLog{path: filepath.Join(dir, crashFile)}
	if data, err := os.ReadFile(c.path); err == nil && json.Unmarshal(data, &c.kept) != nil {
		slog.Warn("the times of the service's crashes could not be read, a new list begins")
		c.kept.Unix, c.kept.Often = nil, false
	}
	return c
}

func (c *CrashLog) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Add notes a crash. often: it was one of many in a row, by a clock that nobody sets.
func (c *CrashLog) Add(often bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kept.Unix, c.kept.Often = append(c.kept.Unix, c.now().Unix()), often
	c.prune()
	c.write()
}

// Prune drops from the disk what is older than 7 days.
func (c *CrashLog) Prune() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.prune() {
		c.write()
	}
}

// Get is nil when there were none.
func (c *CrashLog) Get() *Crashes {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	out := &Crashes{}
	for _, at := range slices.Backward(c.kept.Unix) {
		if at <= now.Unix() && now.Sub(time.Unix(at, 0)) < crashKeep { // one in the future was noted by a wrong clock
			out.Unix = append(out.Unix, at)
		}
	}
	if len(out.Unix) == 0 {
		return nil
	}
	out.Often = c.kept.Often && now.Sub(time.Unix(out.Unix[0], 0)) < oftenFor
	return out
}

func (c *CrashLog) prune() bool {
	before, oldest := len(c.kept.Unix), c.now().Add(-crashKeep).Unix()
	c.kept.Unix = slices.DeleteFunc(c.kept.Unix, func(at int64) bool { return at <= oldest })
	c.kept.Unix = c.kept.Unix[max(0, len(c.kept.Unix)-crashMax):]
	return len(c.kept.Unix) != before
}

// write replaces the file: a crash leaves the old one or the new one.
func (c *CrashLog) write() {
	data, _ := json.Marshal(c.kept)
	temp := c.path + ".tmp"
	err := os.WriteFile(temp, data, 0o600)
	if err == nil {
		err = os.Rename(temp, c.path)
	}
	if err != nil {
		slog.Warn("the time of the service's crash could not be saved")
	}
}
