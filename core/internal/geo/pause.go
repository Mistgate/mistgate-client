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
}

// attempt is what a download knew when it began: the way, and how many times the person had asked for the list.
type attempt struct {
	way   string
	asked int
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

// lookAgain comes when the pause p ends; it does nothing if the list was downloaded meanwhile, or nothing names it now.
func (s *Store) lookAgain(id string, p *pause) {
	s.mu.Lock()
	current := s.pauses[id] == p
	if current && !s.namedSites()[id] { // taken out while its download was under way
		delete(s.pauses, id)
		current = false
	}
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
	s.mu.Lock()
	asked := s.asked[id] // first: the way may take a moment, and the person's Update may come in it
	s.mu.Unlock()
	return attempt{s.wayNow(), asked} // the way now: it may change during the request
}

// failed makes the next wait of a list longer. s.mu is held.
func (s *Store) failed(id string, a attempt) {
	if s.asked[id] != a.asked {
		// The person's Update came meanwhile: its own result counts. Its wait may have ended while this download stood in
		// the way of the next one.
		if p := s.pauses[id]; p != nil {
			s.lookLater(id, p)
		}
		return
	}
	wait := s.firstPause
	if p := s.pauses[id]; p != nil {
		wait = min(2*p.wait, longestPause)
	}
	p := &pause{until: s.now().Add(wait), wait: wait, way: a.way}
	s.pauses[id] = p
	s.lookLater(id, p)
}

// lookLater looks at a site list when its pause ends: it may not be looked at again for the whole session. A country's
// list is looked at with the flows. s.mu is held.
func (s *Store) lookLater(id string, p *pause) {
	if !strings.HasPrefix(id, "region:") {
		time.AfterFunc(max(0, p.until.Sub(s.now()))+time.Second, func() { s.lookAgain(id, p) })
	}
}

// askedFor ends the waits of the lists the person asks for. s.mu is held.
func (s *Store) askedFor(ids []string) {
	for _, id := range ids {
		s.asked[id]++
		delete(s.pauses, id)
	}
}

// forgetPauses drops the waits of site lists that nothing names any more. s.mu is held.
func (s *Store) forgetPauses(named map[string]bool) {
	for id := range s.pauses {
		if !named[id] && !strings.HasPrefix(id, "region:") {
			delete(s.pauses, id)
		}
	}
}
