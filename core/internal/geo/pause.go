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
	until time.Time
	wait  time.Duration
	way   string
	again *time.Timer // a site list that was looked at during the wait is looked at once more when it ends
}

// attempt is what a download knew when it began.
type attempt struct {
	way    string
	paused *pause
}

// Every automatic download goes through here: a list that fails is not asked for at each look, but after longer and
// longer waits. The waits begin anew when requests take another way (another network, the VPN up or down), and end with a
// good download or the person's Update.
func (s *Store) download(id string, pull func(context.Context) bool) bool {
	way := s.wayNow()
	s.mu.Lock()
	if p := s.pauses[id]; p != nil {
		if left := p.until.Sub(s.now()); p.way == way && left > 0 {
			// A country's list is looked at with the flows. A site list may not be looked at again for the whole session.
			if p.again == nil && !strings.HasPrefix(id, "region:") {
				p.again = time.AfterFunc(left+time.Second, func() { s.lookAgain(id, p) })
			}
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

func (s *Store) lookAgain(id string, p *pause) {
	s.mu.Lock()
	current := s.pauses[id] == p
	p.again = nil
	s.mu.Unlock()
	if current {
		_, _ = s.Sites(id)
	}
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

func (s *Store) begin(id string) attempt {
	way := s.wayNow() // now: it may change during the request
	s.mu.Lock()
	defer s.mu.Unlock()
	return attempt{way, s.pauses[id]}
}

// failed makes the next wait of a list longer. s.mu is held.
func (s *Store) failed(id string, a attempt) {
	p := s.pauses[id]
	if p != a.paused {
		return // the person's Update came meanwhile: its own result counts
	}
	wait := firstPause
	if p != nil {
		wait = min(2*p.wait, longestPause)
	}
	s.pauses[id] = &pause{until: s.now().Add(wait), wait: wait, way: a.way}
}

// forgetPauses drops the waits of site lists that nothing names any more. s.mu is held.
func (s *Store) forgetPauses(named map[string]bool) {
	for id := range s.pauses {
		if !named[id] && !strings.HasPrefix(id, "region:") {
			delete(s.pauses, id)
		}
	}
}
