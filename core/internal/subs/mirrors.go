package subs

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/mirrors"
)

// asker is who a sync is for; it decides how many mirrors are asked. It travels in the context (askerKey).
type asker int

const (
	person        asker = iota // waits in the window: every mirror, as time allows
	automatic                  // nobody waits: a few
	beforeConnect              // a connect is held up: none
)

type askerKey struct{}

// mirrorRoute is what is remembered in memory about the mirrors of a subscription. Under opMu.
func (s *Store) mirrorRoute(id string) *mirrors.Route {
	if s.routes == nil {
		s.routes = make(map[string]*mirrors.Route)
	}
	if s.routes[id] == nil {
		s.routes[id] = &mirrors.Route{}
	}
	return s.routes[id]
}

// askMirrors asks for the sync through the mirrors what the base was asked. No X-Mistgate-Direct: the panel would take the
// mirror's network for the person's.
func (s *Store) askMirrors(ctx context.Context, route *mirrors.Route, st storedSubscription, etag string) (mirrors.Answer, mirrors.Verdict, bool) {
	who, _ := ctx.Value(askerKey{}).(asker)
	if who == beforeConnect || ctx.Err() != nil || s.Online != nil && !s.Online() || st.Mirrors == nil {
		return mirrors.Answer{}, mirrors.Verdict{}, false
	}
	h := make(http.Header)
	h.Set("User-Agent", apiUserAgent)
	h.Set("X-Mistgate-Caps", capsHeader)
	if etag != "" {
		h.Set("If-None-Match", etag)
	}
	return route.Ask(ctx, mirrors.Request{List: st.Mirrors, Device: st.Key, Header: h, Limit: maxBodyBytes, All: who == person, Client: s.client})
}

// personLock takes opMu for a call a person waits for. A background sync may hold it for mirrors.TotalWait, almost as long
// as the window waits for its answer, so that one is stopped; everything else (an enrolment above all) is let finish.
// An error: ctx was over before the lock was free, and the lock is not held.
func (s *Store) personLock(ctx context.Context) error {
	s.stopBackground(false)
	s.opMu.Lock()
	s.doneWaiting()
	if err := ctx.Err(); err != nil {
		s.opMu.Unlock()
		return &Error{Code: fetchErrorCode(err)}
	}
	return nil
}

// connectLock is personLock for a connect, which waits only for a background sync to stop, and only as long as ctx.
func (s *Store) connectLock(ctx context.Context) bool {
	if s.opMu.TryLock() {
		return true
	}
	stopped := s.stopBackground(true)
	defer s.doneWaiting()
	for stopped && ctx.Err() == nil {
		if s.opMu.TryLock() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// stopBackground stops the background sync, if one runs, and keeps the next one from starting until doneWaiting.
func (s *Store) stopBackground(connect bool) bool {
	s.backgroundMu.Lock()
	defer s.backgroundMu.Unlock()
	s.waiting++
	if s.backgroundCancel == nil || connect && s.backgroundPersonOnly {
		return false
	}
	s.backgroundCancel()
	return true
}

func (s *Store) doneWaiting() {
	s.backgroundMu.Lock()
	s.waiting--
	s.backgroundMu.Unlock()
}

// inBackground refreshes a subscription for nobody who waits. A person's call or a connect may stop it; it goes on after
// them, unless they brought the answer themselves.
func (s *Store) inBackground(ctx context.Context, id string, noteFailure bool) (Subscription, error) {
	before, _ := s.stored(id)
	for again := false; ; again = true {
		if err := s.backgroundLock(ctx); err != nil {
			return Subscription{}, err
		}
		sub, err := func() (Subscription, error) {
			defer s.opMu.Unlock()
			now, ok := s.stored(id)
			switch {
			case again && ok && now.UpdatedUnix != before.UpdatedUnix && !now.Halt:
				return publicCopy(now.Subscription), nil
			case now.Error == "device_removed", // without its key the refresh would enrol it anew, which is for a person
				deadLinkWaits(now, s.now().Unix()),                                           // whatever the reason to ask: a person or a connect asks sooner
				again && now.Halt && (now.RetryUnix == 0 || retryWaits(now, s.now().Unix())), // a halt that is not due
				again && now.NextUnix != before.NextUnix && syncWaits(now, s.now().Unix()):   // the panel has said when
				return publicCopy(now.Subscription), &Error{Code: now.Error}
			}
			ctx, cancel := context.WithTimeout(context.WithValue(ctx, askerKey{}, automatic), mirrors.TotalWait)
			defer cancel()
			return s.refresh(ctx, id, noteFailure)
		}()
		if err != context.Canceled || ctx.Err() != nil {
			return sub, err
		}
	}
}

// backgroundLock takes opMu when no person waits for it. An error: ctx is over, and the lock is not held.
func (s *Store) backgroundLock(ctx context.Context) error {
	for {
		s.opMu.Lock()
		s.backgroundMu.Lock()
		yield := s.waiting > 0
		s.backgroundMu.Unlock()
		if err := ctx.Err(); err == nil && !yield {
			return nil
		} else if s.opMu.Unlock(); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (s *Store) stored(id string) (storedSubscription, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sub := range s.state.Subscriptions {
		if sub.ID == id {
			return cloneStored(sub), true
		}
	}
	return storedSubscription{}, false
}

// interruptible is the context of one sync: a background one ends when a person comes to wait for opMu.
func (s *Store) interruptible(ctx context.Context, personOnly bool) (context.Context, func()) {
	if who, _ := ctx.Value(askerKey{}).(asker); who != automatic {
		return ctx, func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	s.backgroundMu.Lock()
	defer s.backgroundMu.Unlock()
	s.backgroundCancel = cancel
	s.backgroundPersonOnly = personOnly
	if s.waiting > 0 {
		cancel()
	}
	return ctx, func() {
		s.backgroundMu.Lock()
		s.backgroundCancel = nil
		s.backgroundMu.Unlock()
		cancel()
	}
}

// known is the managed subscription a link belongs to: its own link, or the same one through a mirror of its panel. Any other link
// through a mirror is a stranger's, since the list is only the panel's word. A link stored as a plain one goes before a mirror. The
// fragment, a name some app has added, makes no difference: no server ever sees it.
func (s *Store) known(link string) (Subscription, bool) {
	parse := func(link string) (*url.URL, error) {
		return url.Parse(bareLink(link))
	}
	u, err := parse(link)
	if err != nil {
		return Subscription{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	plain := false
	for _, sub := range s.state.Subscriptions {
		original, err := parse(sub.URL)
		if err == nil && original.String() == u.String() {
			if sub.Key != "" {
				return publicCopy(sub.Subscription), true
			}
			plain = true
		}
	}
	if plain {
		return Subscription{}, false
	}
	for _, sub := range s.state.Subscriptions {
		if sub.Key == "" || sub.Mirrors == nil {
			continue
		}
		original, err := parse(sub.URL)
		if err != nil {
			continue
		}
		for _, base := range sub.Mirrors.Bases {
			if originOf(base) != originOf(link) {
				continue
			}
			candidate := *u
			candidate.Scheme, candidate.Host = original.Scheme, original.Host
			if candidate.String() == original.String() {
				return publicCopy(sub.Subscription), true
			}
		}
	}
	return Subscription{}, false
}
