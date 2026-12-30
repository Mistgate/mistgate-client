package session

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/aside"
)

const (
	historyFile = "server-history.json"
	historyKeep = 7 * 24 * time.Hour
	historyMax  = 100
)

// History is every move of a session from one server to another in the last 7 days, 100 at most: what "the server has
// changed" is told from. It names servers as the list does and nothing else: no addresses, no sites. It is on the disk of a
// PC; without a directory (a router, whose flash is not for this) it lives as long as the process.
//
// It goes into no report and no debug log for now, see debugPreview in package ipc.
type History struct {
	// SubOf is the subscription of a path, "" when it is in none; Subs are the subscriptions there are. Moves of a
	// subscription that was removed go with it. Without them all moves stay. They only look at what is in memory. Set both
	// before the first move.
	SubOf func(path string) string
	Subs  func() []string
	Now   func() time.Time // time.Now when nil

	path  string // "" keeps it in memory
	io    sync.Mutex
	mu    sync.Mutex
	kept  historyKept
	dirty bool
}

type historyKept struct {
	Since int64  `json:"since"` // when it began
	Last  uint64 `json:"last"`  // the number of the last move
	Moves []Move `json:"moves"` // the oldest first
}

// Move is one of them. N orders them: the clock may have been set meanwhile.
type Move struct {
	N    uint64   `json:"n"`
	Unix int64    `json:"unix"`
	From MovePath `json:"from"`
	To   MovePath `json:"to"`
	// Reason is Switched.Reason, "upgrade" for a move to a quicker path, "return" for one back from the path for allowlists; "" when
	// nothing failed or it is not known.
	Reason string `json:"reason"`
	// By is "person" (they connected while the session was there) or "service". Auto: Auto picked the path it went to.
	By   string `json:"by"`
	Auto bool   `json:"auto"`
}

type MovePath struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Sub      string `json:"sub"`
}

// Moves is what the window gets: the newest first. Nothing is missing from SinceUnix on.
type Moves struct {
	Kept      string `json:"kept"` // disk, memory
	SinceUnix int64  `json:"since_unix"`
	Moves     []Move `json:"moves"`
}

// OpenHistory reads the history of dir, "" for one in memory only. A damaged file begins a new history. One that another
// program holds may be whole: it is left alone, and the moves of this run stay in memory.
func OpenHistory(dir string) *History {
	h := &History{}
	if dir != "" {
		h.path = filepath.Join(dir, historyFile)
		data, err := aside.Read(h.path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("the history of the servers could not be read, it is not written in this run")
			h.path = ""
		} else if err == nil && json.Unmarshal(data, &h.kept) != nil {
			slog.Warn("the history of the servers is damaged, a new one begins")
			h.kept = historyKept{}
		}
	}
	if h.kept.Since == 0 {
		h.kept.Since = time.Now().Unix()
		h.dirty = true
	}
	return h
}

func (h *History) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *History) pathOf(id, name, protocol string) MovePath {
	path := MovePath{ID: id, Name: name, Protocol: protocol}
	if h.SubOf != nil {
		path.Sub = h.SubOf(id)
	}
	return path
}

// add is called by the session's actor: the file is written elsewhere.
func (h *History) add(from, to MovePath, reason, by string, picked bool) {
	h.mu.Lock()
	h.kept.Last++
	h.kept.Moves = append(h.kept.Moves, Move{N: h.kept.Last, Unix: h.now().Unix(), From: from, To: to, Reason: reason, By: by, Auto: picked})
	h.dirty = true
	h.prune()
	h.mu.Unlock()
	go h.Flush()
}

// prune drops what is too old, too much or of a subscription that is gone. The caller holds mu.
func (h *History) prune() {
	before := len(h.kept.Moves)
	oldest := h.now().Add(-historyKeep).Unix()
	// A clock that runs ahead drops moves too early. Since keeps that when it is right again, and does not go back with a
	// clock that is behind: what it says may be too little, never too much.
	h.kept.Since = max(h.kept.Since, oldest)
	var subs []string
	if h.Subs != nil {
		subs = h.Subs()
	}
	h.kept.Moves = slices.DeleteFunc(h.kept.Moves, func(m Move) bool {
		return m.Unix < oldest || h.Subs != nil && !(slices.Contains(subs, m.From.Sub) && slices.Contains(subs, m.To.Sub))
	})
	if over := len(h.kept.Moves) - historyMax; over > 0 {
		h.kept.Since = max(h.kept.Since, h.kept.Moves[over-1].Unix+1)
		h.kept.Moves = slices.Delete(h.kept.Moves, 0, over)
	}
	h.dirty = h.dirty || len(h.kept.Moves) != before
}

// Moves is the history as it is now.
func (h *History) Moves() Moves {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune()
	now := h.now()
	out := Moves{Kept: "memory", SinceUnix: min(h.kept.Since, now.Unix()), Moves: []Move{}}
	if h.path != "" {
		out.Kept = "disk"
	}
	for _, move := range slices.Backward(h.kept.Moves) {
		if move.Unix <= now.Unix() { // noted while the clock was ahead: its time would be a wrong one
			out.Moves = append(out.Moves, move)
		}
	}
	if h.dirty {
		go h.Flush()
	}
	return out
}

// Flush drops what is not to be kept any more and writes what has changed. The service calls it when it stops.
func (h *History) Flush() {
	h.io.Lock()
	defer h.io.Unlock()
	h.mu.Lock()
	h.prune()
	if h.path == "" || !h.dirty {
		h.mu.Unlock()
		return
	}
	data, err := json.Marshal(h.kept)
	h.dirty = false
	h.mu.Unlock()
	if err == nil {
		err = writeWhole(h.path, data, aside.Replace)
	}
	if err != nil {
		h.mu.Lock()
		h.dirty = true // the next change tries again
		h.mu.Unlock()
	}
}

// writeWhole replaces the file: a crash leaves the old one or the new one. replace is os.Rename, or aside.Replace that waits
// for a program which holds the old one.
func writeWhole(path string, data []byte, replace func(from, to string) error) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".session-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err = temp.Write(data); err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return replace(temp.Name(), path)
}
