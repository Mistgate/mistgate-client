package geo

import (
	"context"
	"strings"
	"time"
)

const (
	firstPause   = time.Minute // after a failed download, then twice as long after each one that follows
	longestPause = time.Hour
)

// pause is a list whose downloads fail: when the next one may be made, how long the last wait was, and the way (SetWay)
// the request went. It is kept in memory only, by the list's id as in Store.errs. The times are monotonic: the PC's clock
// may be set meanwhile.
type pause struct {
	until, looked time.Time // looked: when the way was last compared, which is not free
	wait          time.Duration
	way           string
}

// Every automatic download goes through here: a list that fails is not asked for at each look, but after longer and
// longer waits. The waits begin anew when requests take another way (another network, the VPN up or down), and end with a
// good download or the person's Update.
func (s *Store) download(id string, pull func(context.Context) bool) bool {
	way := s.wayNow()
	s.mu.Lock()
	if p := s.pauses[id]; p != nil {
		if p.way == way && s.now().Before(p.until) {
			s.mu.Unlock()
			return false
		}
		if p.way != way {
			delete(s.pauses, id)
		}
	}
	s.mu.Unlock()
	return pull(context.Background())
}

// SetWay names how a request leaves now: the network, and whether it goes through the tunnel. Without it the way is always
// the same. It is never called with mu held.
func (s *Store) SetWay(way func() string) {
	s.mu.Lock()
	s.way = way
	s.mu.Unlock()
}

func (s *Store) wayNow() string {
	s.mu.Lock()
	way := s.way
	s.mu.Unlock()
	if way == nil {
		return ""
	}
	return way()
}

// waits says that a stale list is in its pause and its way was compared within staleCheckEvery: nothing is started for it.
// s.mu is held.
func (s *Store) waits(id string) bool {
	p, now := s.pauses[id], s.now()
	if p == nil || !now.Before(p.until) {
		return false
	}
	if now.Sub(p.looked) < staleCheckEvery {
		return true
	}
	p.looked = now
	return false
}

// failed makes the next wait of a list longer. s.mu is held.
func (s *Store) failed(id, way string) {
	p, now := s.pauses[id], s.now()
	if p == nil {
		p = &pause{}
		s.pauses[id] = p
	}
	p.wait = min(max(2*p.wait, firstPause), longestPause)
	p.until, p.looked, p.way = now.Add(p.wait), now, way
}

// forgetPauses drops the waits of site lists that nothing names any more. s.mu is held.
func (s *Store) forgetPauses(named map[string]bool) {
	for id := range s.pauses {
		if !named[id] && !strings.HasPrefix(id, "region:") {
			delete(s.pauses, id)
		}
	}
}
