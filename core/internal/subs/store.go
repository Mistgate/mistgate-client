package subs

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/mistgate/mistgate-client/core/internal/aside"
	"github.com/mistgate/mistgate-client/core/internal/safe"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/ipcsize"
	"github.com/mistgate/mistgate-client/core/internal/mirrors"
	"github.com/mistgate/mistgate-client/core/internal/profile"
)

const (
	fileName                   = "subscriptions.bin"
	spareName                  = "subscriptions-spare.bin" // the same bytes once more, for when the first cannot be read
	maxBodyBytes               = 4 << 20
	maxPublicSubscriptionBytes = ipcsize.MaxLineBytes / 4
	defaultIntervalHours       = 12
	preConnectWait             = 3 * time.Second
	preConnectFresh            = 5 * time.Minute
)

type Subscription struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	OwnName     string   `json:"own_name,omitempty"` // the person's name for it; Name stays what the panel or the link gave
	Host        string   `json:"host"`
	UpdatedUnix int64    `json:"updated_unix"`
	ExpireUnix  int64    `json:"expire_unix"`
	UsedBytes   int64    `json:"used_bytes"`
	TotalBytes  int64    `json:"total_bytes"`
	Error       string   `json:"error"`
	Notice      string   `json:"notice"`
	Stopped     string   `json:"stopped,omitempty"` // why the panel gives no servers: its status, or app_disabled. It outlives requests without an answer
	Unsupported int      `json:"unsupported"`
	Managed     bool     `json:"managed"`
	Servers     []Server `json:"servers"`
	// The owner removed this device, and the panel has not taken it since. Only a person may ask for that, whatever Error
	// has become meanwhile: nothing refreshes such a subscription by itself, a window neither.
	Removed bool `json:"removed,omitempty"`
	// From a panel's client API only. A Telegram link carries its proxy's secret: it goes to the trusted window and
	// is never logged. DevicesLimit 0: the panel did not say.
	Telegram     []Telegram `json:"telegram,omitempty"`
	DevicesUsed  int        `json:"devices_used,omitempty"`
	DevicesLimit int        `json:"devices_limit,omitempty"`
	Debug        *Debug     `json:"debug,omitempty"` // nil: the panel did not say (a link subscription, an old panel)
	// Block reports (report.go). Probe nil: the panel did not say, or the subscription is not managed. Report is the
	// person's switch (off by default; kept when the panel stops taking reports). ReportLast is set in memory by List only.
	Probe      *Probe      `json:"probe,omitempty"`
	Report     bool        `json:"report"`
	ReportLast *ReportLast `json:"report_last,omitempty"`

	// UnsupportedKinds says what Unsupported was made of: kind -> count, the counts adding up to Unsupported. A kind is
	// the scheme of a link or the type of a profile's proxy, lower case ("trojan", "ss"); a VLESS or TrustTunnel link
	// that failed can have its reason in brackets ("vless (transport)", "trusttunnel (subscription)"). Nothing of the
	// server is in it (see kindCounts). Absent: nothing was unsupported, the subscription is managed, or it was saved by
	// an older build and has not been refreshed since.
	UnsupportedKinds map[string]int `json:"unsupported_kinds,omitempty"`
}

// Telegram is one MTProto proxy of the subscription, as a link Telegram opens. Twins of one server share Node.
type Telegram struct {
	Node       string `json:"node,omitempty"`
	Country    string `json:"country,omitempty"`
	City       string `json:"city,omitempty"`
	Via        string `json:"via,omitempty"`
	ViaCountry string `json:"via_country,omitempty"`
	IPv6       bool   `json:"ipv6,omitempty"`
	Link       string `json:"link"`
}

type Server struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	// From a panel's client API only: the paths of one node share Node. Via is direct, relay or warp.
	Node    string `json:"node,omitempty"`
	Country string `json:"country,omitempty"`
	City    string `json:"city,omitempty"`
	Via     string `json:"via,omitempty"`
	// The panel's path purpose, when it is the whitelist marker.
	Purpose string `json:"purpose,omitempty"`
	IPv6    bool   `json:"ipv6,omitempty"`
	Version string `json:"version,omitempty"` // the AmneziaWG generation of the path ("2.0", "3.1"), when the panel says
	Load    string `json:"load,omitempty"`    // low, medium or high; empty when the panel does not know
	// The owner's names: of the path's profile and of the server. ViaCountry is where a relay path enters.
	Label      string `json:"label,omitempty"`
	NodeLabel  string `json:"node_label,omitempty"`
	ViaCountry string `json:"via_country,omitempty"`
	IPv6Egress *bool  `json:"ipv6_egress,omitempty"` // whether IPv6 leaves through this path; nil: the panel did not say
	// Set when the list is read: the path's entry address is an IPv6 literal and this device has no IPv6, so Auto passes it by.
	NeedsIPv6 bool `json:"needs_ipv6,omitempty"`
	// The subscription asks not to check the server's certificate (Hysteria2 "insecure=1", TrustTunnel
	// "skip_verification"): the window says so on the server's row. Set when the subscription is read, so one saved by a
	// build before 0.1.7 shows it after its next refresh.
	Insecure bool `json:"insecure,omitempty"`
}

type Error struct {
	Code   string
	Notice string
	// For "no_servers": how many links or proxies were left out and of what kinds (Subscription.UnsupportedKinds), so
	// the window can say what the subscription has instead of calling it a bad link.
	Unsupported int
	Kinds       map[string]int
}

func (e *Error) Error() string { return e.Code }

type storedEntry struct {
	Server Server `json:"server"`
	Raw    string `json:"raw"`
}

type storedSubscription struct {
	Subscription
	apiState
	URL           string        `json:"url,omitempty"`
	Entries       []storedEntry `json:"entries"`
	IntervalHours int64         `json:"interval_hours,omitempty"`
}

type diskState struct {
	InstallID     string               `json:"install_id"`
	Subscriptions []storedSubscription `json:"subscriptions"`
	Hwids         map[string]string    `json:"hwids,omitempty"`   // origin of a link -> hwid, never deleted
	Pending       map[string]string    `json:"pending,omitempty"` // link -> device key sent to enrol and not yet confirmed
	Marks         bool                 `json:"marks,omitempty"`   // written by a build that keeps Subscription.Removed
}

type Store struct {
	dir  string
	path string
	mu   sync.RWMutex
	opMu sync.Mutex
	// Online reports network availability; nil means online. Set before Run.
	Online  func() bool
	state   diskState
	loss    aside.Loss // the list was started empty and the person has not been told yet; under mu
	changes chan struct{}
	client  *http.Client
	protect func([]byte) ([]byte, error)
	clock   func() time.Time // nil: time.Now (tests)
	// Direct says that a request now leaves outside the tunnel. Set before Run; nil: never (X-Mistgate-Direct is not sent).
	Direct func() bool
	// Way names how a request leaves now: the network, and whether it goes through the tunnel. Set before Run; nil: always
	// the same way.
	Way func() string
	// ASNSeen is called with the subscription's id when a sync that left outside the tunnel brought an ASN: it is the
	// network the device is in now. It runs in the syncing goroutine and takes no store lock. May be nil.
	ASNSeen func(sub string)
	// IPv6 says that this device reaches IPv6 outside the tunnel. nil: it is taken to (no row is marked needs_ipv6).
	IPv6 func() bool

	backgroundMu         sync.Mutex                // guards cancellation and waiting; after opMu or alone
	backgroundPersonOnly bool                      // a connect does not stop it: the plain fetch, which a connect has never waited for
	backgroundCancel     context.CancelFunc        // stops the background sync that runs now; nil: none to stop
	waiting              int                       // calls a person waits for that want opMu
	routes               map[string]*mirrors.Route // guarded by opMu

	triedBeforeConnect map[string]int64 // id -> unix of the last RefreshBeforeConnect that asked; under mu

	enrolled map[string]time.Time // id -> when a new device key was saved; under mu, in memory only

	reportMu sync.Mutex // after mu, never before it
	reports  map[string]*reportState
}

func openStore(dir string, protectData, unprotectData func([]byte) ([]byte, error), secureDir func(string) error) (*Store, error) {
	if err := prepareStoreDirectory(dir, secureDir); err != nil {
		return nil, errors.New("cannot create subscription data directory")
	}
	s := &Store{
		dir:     dir,
		path:    filepath.Join(dir, fileName),
		changes: make(chan struct{}, 1),
		client:  safe.FetchClient(15 * time.Second),
		protect: protectData,
	}
	_ = os.Remove(s.asidePath()) // the service was stopped while it removed a subscription
	// what the file at path holds; false: it is damaged, or there is an error
	read := func(path string) (state diskState, data []byte, ok bool, err error) {
		data, err = aside.Read(path)
		if err != nil {
			return state, nil, false, err
		}
		plain, decryptErr := unprotectData(data)
		ok = decryptErr == nil && json.Unmarshal(plain, &state) == nil && validInstallID(state.InstallID)
		if state.Subscriptions == nil {
			state.Subscriptions = []storedSubscription{}
		}
		state.markRemoved()
		return state, data, ok, nil
	}
	state, data, ok, readErr := read(s.path)
	if ok {
		s.noLoss(state)
		s.state = state
		s.fillVersions()
		if spare, err := os.ReadFile(s.sparePath()); err != nil || !bytes.Equal(spare, data) {
			s.keepSpare(data)
		}
		return s, nil
	}
	// A file that is there and cannot be read may be whole: it is not written over, neither is the spare below.
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return nil, errors.New("cannot read subscription store")
	}
	damaged := readErr == nil
	if damaged && aside.Keep(s.path) != nil {
		return nil, errors.New("cannot quarantine unreadable subscription store")
	}
	// The spare has the install id and the device keys too: with new ones the panel would count this PC as one more device.
	spare, _, ok, err := read(s.sparePath())
	if ok {
		slog.Default().With("src", "subs").Warn("subscription store could not be read; the spare copy is used", "missing", !damaged)
		s.noLoss(spare)
		s.state = spare
		s.fillVersions()
		if err := s.save(s.state); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("cannot read the spare copy of the subscription store")
	}
	if err == nil && aside.Keep(s.sparePath()) != nil {
		return nil, errors.New("cannot quarantine unreadable subscription store")
	}
	lost := ""
	if damaged || err == nil {
		slog.Default().With("src", "subs").Warn("subscription store could not be decrypted or parsed; starting empty")
		lost = "all"
	}
	s.loss = aside.Note(s.path, data, lost) // before the empty list is saved: after it no start finds a damaged file
	id, err := installID()
	if err != nil {
		return nil, errors.New("cannot create install id")
	}
	s.state = diskState{InstallID: id, Subscriptions: []storedSubscription{}, Marks: true}
	if err := s.save(s.state); err != nil {
		return nil, err
	}
	s.loss.Rewritten()
	return s, nil
}

func (s *Store) Changes() <-chan struct{} { return s.changes }

// Lost is "all" while the person has not been told that the list was started empty over a damaged file, else "".
func (s *Store) Lost() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loss.Word
}

// LossSeen notes that the person has been told. The list does not change, so Changes() is not signalled.
func (s *Store) LossSeen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loss.Seen()
}

// fillVersions gives stored client API paths the AmneziaWG generation an older build did not keep: the panel answers
// "not changed" to a sync, so the stored copy is all there is until the list changes.
func (s *Store) fillVersions() {
	for i := range s.state.Subscriptions {
		sub := &s.state.Subscriptions[i]
		// A copy kept by a build that did not read ipv6_egress (the panel sends it on every path), or what came after it
		// (syncReads), is taken again in full: "not changed" would never bring the fields that build dropped.
		if sub.Managed && sub.ETag != "" && (sub.Reads != syncReads || !slices.ContainsFunc(sub.Servers, func(server Server) bool { return server.IPv6Egress != nil })) {
			sub.ETag = ""
		}
		versions := make(map[string]string)
		for j := range sub.Entries {
			entry := &sub.Entries[j]
			if entry.Server.Version != "" || entry.Server.Protocol != "awg" || !strings.HasPrefix(entry.Raw, "{") {
				continue
			}
			var path syncPath
			if json.Unmarshal([]byte(entry.Raw), &path) == nil {
				entry.Server.Version = pathVersion(path)
				versions[entry.Server.ID] = entry.Server.Version
			}
		}
		for j := range sub.Servers {
			if version := versions[sub.Servers[j].ID]; version != "" {
				sub.Servers[j].Version = version
			}
		}
	}
}

// ponytail: on a device without IPv6 every read of the list parses the entries once more; cache them if that shows.
func (s *Store) markIPv6(result []Subscription) {
	if s.IPv6 == nil || s.IPv6() {
		return
	}
	profiles, _ := s.profiles()
	for _, p := range profiles {
		if !p.NeedsIPv6() {
			continue
		}
		for i := range result {
			for j := range result[i].Servers {
				if result[i].ID == p.Sub && result[i].Servers[j].ID == p.ID {
					result[i].Servers[j].NeedsIPv6 = true
				}
			}
		}
	}
}

func (s *Store) List() []Subscription {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Subscription, len(s.state.Subscriptions))
	for i, sub := range s.state.Subscriptions {
		result[i] = s.withLast(publicCopy(sub.Subscription))
	}
	s.markIPv6(result)
	return result
}

// Link is the link the user pasted for a url subscription (it carries the token: never log it). Other kinds have none.
func (s *Store) Link(id string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sub := range s.state.Subscriptions {
		if sub.ID != id {
			continue
		}
		if sub.Kind != "url" || sub.URL == "" {
			return "", &Error{Code: "no_link"}
		}
		return sub.URL, nil
	}
	return "", &Error{Code: "unknown_subscription"}
}

func (s *Store) Preview(ctx context.Context, text string) (Subscription, error) {
	if link, ok := subscriptionURL(text); ok {
		if sub, found := s.known(link); found {
			// a plain fetch would make a second device through a mirror, and get the placeholder of an enrolled one directly;
			// Add says what is wrong when there are no servers
			sub.ID = ""
			return sub, nil
		}
	}
	stored, err := s.preview(ctx, text, "")
	return stored.Subscription, err
}

func (s *Store) Add(ctx context.Context, text string) (Subscription, error) {
	added, err := s.add(ctx, text)
	if err == nil {
		s.endLoss()
	}
	return added, err
}

// noLoss: the store opened with its list. A word of an earlier loss stays only while the list is still empty: the service may
// have been stopped while it added a subscription, or the file was put back.
func (s *Store) noLoss(state diskState) {
	s.loss = aside.Note(s.path, nil, "")
	if len(state.Subscriptions) != 0 {
		s.endLoss()
	}
}

// endLoss: the person has a list again, and what was lost is no news any more. Told later, over a list that the person has
// emptied, it would be false: so it is dropped also when that cannot be noted.
func (s *Store) endLoss() {
	if err := s.LossSeen(); err != nil {
		slog.Default().With("src", "subs").Warn("the word of the lost subscriptions stays on the disk", "error", err)
		s.mu.Lock()
		s.loss = aside.Loss{}
		s.mu.Unlock()
	}
}

func (s *Store) add(ctx context.Context, text string) (Subscription, error) {
	// the wait for the lock is in it: the window does not know about the lock
	ctx, cancel := context.WithTimeout(ctx, mirrors.TotalWait)
	defer cancel()
	if err := s.personLock(ctx); err != nil {
		return Subscription{}, err
	}
	defer s.opMu.Unlock()

	if link, ok := subscriptionURL(text); ok {
		if sub, found := s.known(link); found {
			return s.refresh(ctx, sub.ID, true)
		}
	}

	var id, sameLink string
	var rotated *storedSubscription // a managed subscription of the same panel whose link the panel has rotated
	if rawURL, ok := subscriptionURL(text); ok {
		s.mu.RLock()
		for _, sub := range s.state.Subscriptions {
			if sub.Kind != "url" {
				continue
			}
			if sub.URL == rawURL {
				id, sameLink, rotated = sub.ID, "", nil
				break
			}
			if sameLink == "" && bareLink(sub.URL) == bareLink(rawURL) {
				id, sameLink = sub.ID, sub.URL
			}
			if sub.Error == "link_changed" && sub.Key != "" && originOf(sub.URL) == originOf(rawURL) {
				copied := cloneStored(sub)
				rotated = &copied
			}
		}
		s.mu.RUnlock()
	}
	if sameLink != "" { // the link as it was first given: an enrolment that has begun is kept under it
		text, rotated = sameLink, nil
	}
	if rotated != nil {
		id = rotated.ID
	}
	if id == "" {
		var err error
		id, err = randomHex(8)
		if err != nil {
			return Subscription{}, &Error{Code: "service_error"}
		}
	}
	was, _ := s.stored(id)
	var stored storedSubscription
	var err error
	if rotated != nil {
		rawURL, _ := subscriptionURL(text)
		stored, err = s.reenrol(ctx, rawURL, *rotated)
	} else if stored, err = s.preview(ctx, text, id); err != nil {
		return publicCopy(stored.Subscription), err
	}
	stored.ID = id
	stored.keepRemoved(was)

	s.mu.Lock()
	candidate := cloneState(s.state)
	hadKey := ""
	for i := range candidate.Subscriptions {
		if candidate.Subscriptions[i].ID == id {
			hadKey, stored.OwnName = candidate.Subscriptions[i].Key, candidate.Subscriptions[i].OwnName
			candidate.Subscriptions = append(candidate.Subscriptions[:i], candidate.Subscriptions[i+1:]...)
			break
		}
	}
	candidate.Subscriptions = append(candidate.Subscriptions, stored)
	if stored.Key != "" {
		delete(candidate.Pending, stored.URL)
	}
	saveErr := s.save(candidate)
	if saveErr == nil {
		s.state = candidate
		s.noteKey(id, hadKey, stored.Key)
	}
	s.mu.Unlock()
	if saveErr != nil {
		return Subscription{}, saveErr
	}
	s.changed()
	return publicCopy(stored.Subscription), err
}

// Shown is the subscription as a window gets it: under the person's own name, if there is one.
func (sub Subscription) Shown() Subscription {
	if sub.OwnName != "" {
		sub.Name, sub.OwnName = sub.OwnName, ""
	}
	return sub
}

// Rename gives a subscription the person's own name; an empty one, or the name it has anyway, takes that away.
func (s *Store) Rename(id, name string) (Subscription, error) {
	s.mu.Lock()
	candidate := cloneState(s.state)
	for i := range candidate.Subscriptions {
		sub := &candidate.Subscriptions[i]
		if sub.ID != id {
			continue
		}
		if name = shortText(name); name == sub.Name {
			name = ""
		}
		renamed := sub.OwnName != name
		if renamed {
			sub.OwnName = name
			if err := s.save(candidate); err != nil {
				s.mu.Unlock()
				return Subscription{}, err
			}
			s.state = candidate
		}
		result := publicCopy(sub.Subscription)
		s.mu.Unlock()
		if renamed {
			s.changed()
		}
		return s.withLast(result), nil
	}
	s.mu.Unlock()
	return Subscription{}, &Error{Code: "unknown_subscription"}
}

func (s *Store) Remove(id string) error {
	_ = s.personLock(context.Background())
	defer s.opMu.Unlock()
	delete(s.routes, id)
	var base, key string
	s.mu.RLock()
	for _, sub := range s.state.Subscriptions {
		if sub.ID == id {
			base, key = sub.Base, sub.Key
		}
	}
	s.mu.RUnlock()
	if key != "" {
		s.leave(base, key)
	}
	s.mu.Lock()
	candidate := cloneState(s.state)
	for i, sub := range candidate.Subscriptions {
		if sub.ID == id {
			candidate.Subscriptions = append(candidate.Subscriptions[:i], candidate.Subscriptions[i+1:]...)
			delete(candidate.Pending, sub.URL)
			// The spare goes first, to a name that no start reads: whatever stops the service between the writes, it brings
			// nothing back. A spare that another program holds stays, and the removal goes on.
			moved := os.Rename(s.sparePath(), s.asidePath()) == nil
			if err := s.save(candidate); err != nil {
				// It is not removed. The spare goes back as it was, for the store itself may be damaged by now: a rename
				// needs neither its bytes nor room on the disk.
				if moved && os.Rename(s.asidePath(), s.sparePath()) != nil {
					slog.Default().With("src", "subs").Warn("the spare copy of the subscription store could not be put back")
				}
				s.mu.Unlock()
				return err
			}
			_ = os.Remove(s.asidePath())
			s.state = candidate
			delete(s.enrolled, id)
			s.mu.Unlock()
			s.forgetReport(id)
			s.changed()
			return nil
		}
	}
	s.mu.Unlock()
	return &Error{Code: "unknown_subscription"}
}

func (s *Store) Refresh(ctx context.Context, id string) (Subscription, error) {
	// the wait for the lock is in it: the window does not know about the lock
	ctx, cancel := context.WithTimeout(ctx, mirrors.TotalWait)
	defer cancel()
	if err := s.personLock(ctx); err != nil {
		return Subscription{}, err
	}
	defer s.opMu.Unlock()
	return s.refresh(ctx, id, true)
}

// RefreshQuietly is Refresh for a request nobody waits for: one that got no answer changes nothing and writes nothing (a
// router keeps the store in flash memory). An answer that says what became of the device is kept as ever.
func (s *Store) RefreshQuietly(ctx context.Context, id string) error {
	_, err := s.inBackground(ctx, id, false)
	return err
}

// RefreshInBackground is Refresh for the app itself: it asks fewer mirrors and gives way to a person.
func (s *Store) RefreshInBackground(ctx context.Context, id string) (Subscription, error) {
	return s.inBackground(ctx, id, true)
}

// LeftAlone says whether the service asks nothing of the link by itself now.
func (s *Store) LeftAlone(id string) bool {
	sub, ok := s.stored(id)
	return ok && leftAlone(sub, s.now().Unix())
}

// Resync is Refresh for a session that could reach no server, and says how it ended: "changed" when the panel gave other
// paths (the ETag is not asked: it covers more of the answer than the paths), "same" for a 304 or the same paths, "failed"
// when it gave nothing.
func (s *Store) Resync(ctx context.Context, id string) string {
	raws := s.pathRaws(id) // before the wait for the lock: what a person's refresh brings meanwhile is new to the session too
	_, err := s.inBackground(ctx, id, true)
	// A stop that keeps the plain servers brings new ones too; none at all, of a blocked or a removed device, are no paths.
	// Without a stop they are a change: the subscription has ended, and the session has to learn that to come back later.
	if now, ok := s.stored(id); ok && (len(now.Entries) > 0 || !now.Halt) && !slices.Equal(s.pathRaws(id), raws) {
		return "changed"
	} else if err != nil {
		return "failed"
	}
	return "same"
}

func (s *Store) pathRaws(id string) (raws []string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sub := range s.state.Subscriptions {
		if sub.ID == id {
			for _, entry := range sub.Entries {
				raws = append(raws, entry.Raw)
			}
			return raws
		}
	}
	return nil
}

// refresh takes the subscription anew. noteFailure: an attempt that got no answer leaves its error in the subscription.
func (s *Store) refresh(ctx context.Context, id string, noteFailure bool) (Subscription, error) {
	s.mu.RLock()
	var current storedSubscription
	found := false
	for _, sub := range s.state.Subscriptions {
		if sub.ID == id {
			current, found = cloneStored(sub), true
			break
		}
	}
	s.mu.RUnlock()
	if !found {
		return Subscription{}, &Error{Code: "unknown_subscription"}
	}
	if current.Kind != "url" {
		return publicCopy(current.Subscription), nil
	}

	var next storedSubscription
	var err error
	if current.Key != "" {
		syncCtx, done := s.interruptible(ctx, false)
		next, err = s.syncNow(syncCtx, current)
		stopped := err != nil && syncCtx.Err() == context.Canceled
		done()
		if stopped { // it got no answer because nobody waits for it any more: nothing is known, nothing is written
			return publicCopy(current.Subscription), context.Canceled
		}
		if err != nil && (current.Error == "device_blocked" || next.Error == "device_blocked") {
			if next, err = s.afterBlock(ctx, current, next, err); err == context.Canceled {
				return publicCopy(current.Subscription), err
			}
		}
		if err != nil && !noteFailure && next.Halt == current.Halt && next.Key == current.Key {
			return publicCopy(current.Subscription), err
		}
	} else if next, err = s.loadAgain(ctx, current); err != nil {
		if err == context.Canceled { // stopped, for a person or by one: nothing is known, nothing is written
			return publicCopy(current.Subscription), err
		}
		code := errorCode(err)
		removed := !next.taken && (next.Removed || current.removed() || next.Error == "device_removed")
		dies := code == "bad_link" && !unanswered(next.Error) && !current.Halt && current.Error != "device_blocked" // an answer, and its wait begins
		if !noteFailure && !dies && next.Halt == current.Halt {
			return publicCopy(current.Subscription), err
		}
		// no answer, or a placeholder of a panel that gave none to the enrolment: nothing is known of the link or the device
		silent := unanswered(code) || unanswered(next.Error)
		switch {
		case next.taken && current.removed(): // the service finishes it, with the key that waits
			code = next.Error
		case silent && (current.Halt && current.Error != "device_blocked" || current.Dead > 0): // what it said last stands, and so does the wait
			code, next.Halt, next.RetryUnix, next.Dead, next.NextUnix = current.Error, current.Halt, current.RetryUnix, current.Dead, current.NextUnix
		case !silent && code == "bad_link" && (current.Halt || current.Error == "device_blocked"): // it is asked about once a day
			next.Halt = true
			if next.RetryUnix = current.RetryUnix; !retryWaits(current, s.now().Unix()) {
				next.RetryUnix = s.now().Add(retryAfterRefusal).Unix()
			}
		case !silent && code == "bad_link":
			next.Dead, next.NextUnix = current.Dead, current.NextUnix
			if now := s.now(); !deadLinkWaits(current, now.Unix()) { // asked sooner, by a person or a connect, it is the same answer
				next.Dead++
				next.NextUnix = now.Add(min(deadLinkFirst<<min(current.Dead, 10), deadLinkMost)).Unix()
			}
		}
		if current.Error == "device_blocked" && !next.Halt { // no word on the device: the block stands, and so does the pause
			code, next.Halt, next.RetryUnix = current.Error, true, current.RetryUnix
			if s.askedInEarnest(ctx) {
				next.RetryUnix = s.now().Add(retryAfterRefusal).Unix()
			} else if unanswered(next.Error) { // a connect that had no time for the enrolment: the background has it
				next.RetryUnix = s.now().Unix()
			}
		}
		changed := false
		s.mu.Lock()
		candidate := cloneState(s.state)
		for i := range candidate.Subscriptions {
			if candidate.Subscriptions[i].ID == id {
				if candidate.Subscriptions[i].Error != code || next.Notice != "" && candidate.Subscriptions[i].Notice != next.Notice || candidate.Subscriptions[i].Halt != next.Halt || candidate.Subscriptions[i].RetryUnix != next.RetryUnix || candidate.Subscriptions[i].Dead != next.Dead || candidate.Subscriptions[i].NextUnix != next.NextUnix || candidate.Subscriptions[i].Removed != removed {
					candidate.Subscriptions[i].Error = code
					candidate.Subscriptions[i].Halt, candidate.Subscriptions[i].RetryUnix = next.Halt, next.RetryUnix
					candidate.Subscriptions[i].Dead, candidate.Subscriptions[i].NextUnix = next.Dead, next.NextUnix
					candidate.Subscriptions[i].Removed = removed
					if next.Notice != "" {
						candidate.Subscriptions[i].Notice = next.Notice
					}
					if saveErr := s.save(candidate); saveErr != nil {
						s.mu.Unlock()
						return publicCopy(current.Subscription), saveErr
					}
					s.state = candidate
					changed = true
				}
				current = cloneStored(candidate.Subscriptions[i])
				break
			}
		}
		s.mu.Unlock()
		if changed {
			s.changed()
		}
		return publicCopy(current.Subscription), err
	} else {
		next.keepRemoved(current)
	}
	next.ID = id
	s.mu.Lock()
	candidate := cloneState(s.state)
	for i := range candidate.Subscriptions {
		if candidate.Subscriptions[i].ID == id {
			// the person may have used the switch, or given a name, while the sync ran
			next.Report, next.OwnName = candidate.Subscriptions[i].Report, candidate.Subscriptions[i].OwnName
			candidate.Subscriptions[i] = next
			break
		}
	}
	if next.Key != "" && candidate.Pending[next.URL] == next.Key { // another one is of an enrolment without an answer yet
		delete(candidate.Pending, next.URL)
	}
	if saveErr := s.save(candidate); saveErr != nil {
		s.mu.Unlock()
		return publicCopy(current.Subscription), saveErr
	}
	s.state = candidate
	s.noteKey(id, current.Key, next.Key)
	s.mu.Unlock()
	s.changed()
	return publicCopy(next.Subscription), err
}

func (s *Store) Profiles() ([]profile.Profile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.profiles()
}

func (s *Store) profiles() ([]profile.Profile, error) {
	profiles := make([]profile.Profile, 0)
	for _, sub := range s.state.Subscriptions {
		for _, entry := range sub.Entries {
			p := profile.Profile{ID: entry.Server.ID, Name: entry.Server.Name, Protocol: entry.Server.Protocol, Sub: sub.ID, Via: entry.Server.Via, Purpose: entry.Server.Purpose, PanelDNS: sub.DNS, PanelSplit: sub.DNSSplit, PanelBlockAds: sub.DNSBlockAds, PanelBlockMax: sub.DNSBlockMax, PanelDoH: sub.DNSDoH, PanelDoHIPs: sub.DNSDoHIPs,
				NoIPv6: entry.Server.IPv6Egress != nil && !*entry.Server.IPv6Egress || sub.DNSIPv4Only}
			var err error
			switch {
			case strings.HasPrefix(entry.Raw, "{"):
				err = pathProfile(entry.Raw, &p)
				if p.DNST != nil {
					p.Purpose, p.PanelDNST = profile.PurposeWhitelist, sub.DNSTunnel // never an ordinary path, even from an older store
				}
			case entry.Server.Protocol == "hysteria2":
				if strings.Contains(entry.Raw, "://") {
					p.Hy2, err = profile.ParseHy2(entry.Raw)
				} else {
					p.Hy2, _, err = parseMihomoEntry(entry.Raw, entry.Server.Protocol)
				}
			case entry.Server.Protocol == "vless":
				if strings.Contains(strings.SplitN(entry.Raw, "\n", 2)[0], "://") {
					p.VLESS, err = profile.ParseVLESSLink(entry.Raw)
				} else { // a Mihomo profile's proxy
					p.VLESS, err = parseVLESSEntry(entry.Raw)
				}
			case entry.Server.Protocol == "trusttunnel":
				p.TT, err = profile.ParseTrustTunnel(entry.Raw)
			case entry.Server.Protocol == "awg":
				if strings.HasPrefix(strings.TrimSpace(entry.Raw), "[Interface]") {
					p.AWG, err = profile.ParseAWG(entry.Raw)
				} else {
					_, p.AWG, err = parseMihomoEntry(entry.Raw, entry.Server.Protocol)
				}
			default:
				err = errors.New("unsupported profile protocol")
			}
			if err != nil {
				continue // one entry this build cannot read (kept by another build) must not take the rest away
			}
			profiles = append(profiles, p)
		}
	}
	return profiles, nil
}

// RefreshBeforeConnect is the quick refresh as a person connects, so the connect uses what the panel gives now. It
// waits at most preConnectWait (a blocked panel must not hold the connect), asks no mirror, and asks nothing when the
// subscription was refreshed or asked within preConnectFresh (the panel limits how often a link is fetched), when the
// panel stopped it or removed this device (but for a block, which the owner may have lifted), or when a refresh runs now that is not to be interrupted.
func (s *Store) RefreshBeforeConnect(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(ctx, preConnectWait)
	defer cancel()
	fresh := int64(preConnectFresh / time.Second)
	stale := func() bool {
		s.mu.RLock()
		defer s.mu.RUnlock()
		now := s.now().Unix()
		for _, sub := range s.state.Subscriptions {
			if sub.ID == id {
				return sub.Kind == "url" && !sub.removed() && (!sub.Halt || sub.Error == "device_blocked") &&
					!within(now, sub.UpdatedUnix, fresh) && !within(now, s.triedBeforeConnect[id], fresh)
			}
		}
		return false
	}
	// before the lock: a connect that has nothing to ask interrupts nothing
	if !stale() || !s.connectLock(ctx) {
		return
	}
	defer s.opMu.Unlock()
	if !stale() { // the refresh it waited for has brought it
		return
	}
	s.mu.Lock()
	if s.triedBeforeConnect == nil {
		s.triedBeforeConnect = make(map[string]int64)
	}
	s.triedBeforeConnect[id] = s.now().Unix()
	s.mu.Unlock()
	_, _ = s.refresh(context.WithValue(ctx, askerKey{}, beforeConnect), id, true)
}

// Renewal is what tells a renewed subscription from an unchanged one: a digest of its paths with their keys ("" when it
// has none), its plan (the end and the traffic limit), whether that plan holds now, and the unix of the last successful
// refresh. A failed refresh changes none of it. The subscription is the one that has the server, else id; with neither it
// is every subscription together, as it is for the choice of a server: valid when one of them is.
func (s *Store) Renewal(serverID, id string) (paths, plan string, valid bool, synced int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id = s.owner(serverID, id)
	digest, found := sha256.New(), false
	for _, sub := range s.state.Subscriptions {
		if id != "" && sub.ID != id {
			continue
		}
		for _, entry := range sub.Entries {
			path := entry.Raw
			if sub.Key == "" {
				path = entry.Server.ID // of all but the name: providers write the traffic that is left into it
			}
			_, _ = io.WriteString(digest, path+"\n")
			found = true
		}
		// to the hour: some providers count the end from the moment of the request, and it is another one at every refresh
		plan += strconv.FormatInt(sub.ExpireUnix/3600, 10) + "/" + strconv.FormatInt(sub.TotalBytes, 10) + " "
		ended := sub.ExpireUnix > 0 && sub.ExpireUnix <= s.now().Unix() || sub.TotalBytes > 0 && sub.UsedBytes >= sub.TotalBytes
		valid = valid || !ended && !sub.Halt
		if sub.UpdatedUnix <= s.now().Unix() { // else of a clock that was wrong: it would be newer than every refusal
			synced = max(synced, sub.UpdatedUnix)
		}
	}
	if found {
		paths = hex.EncodeToString(digest.Sum(nil))
	}
	return paths, plan, valid, synced
}

// owner is the subscription that has the server, else id. The caller holds mu.
func (s *Store) owner(serverID, id string) string {
	for _, sub := range s.state.Subscriptions {
		if serverID != "" && slices.ContainsFunc(sub.Servers, func(server Server) bool { return server.ID == serverID }) {
			return sub.ID
		}
	}
	return id
}

// Enrolled is when a new key of this device was saved for the subscription that has the server, else for id; zero when
// none was since the store was opened. The servers hear of the key from the panel, so they may refuse it for a moment.
func (s *Store) Enrolled(serverID, id string) time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enrolled[s.owner(serverID, id)]
}

// noteKey is called under mu as a subscription is saved: a device key it did not have is a new enrolment.
func (s *Store) noteKey(id, had, key string) {
	if key == "" || key == had {
		return
	}
	if s.enrolled == nil {
		s.enrolled = make(map[string]time.Time)
	}
	s.enrolled[id] = time.Now() // not the store's clock: this one goes on when the PC's time is changed
}

const refreshTick = 10 * time.Minute

// quiet is a panel that gives nothing: how many automatic requests in a row, until when it is left alone, the way
// (Store.Way) the requests went, and the UpdatedUnix of the subscription: another one is a request that went through.
type quiet struct {
	failed  int
	until   time.Time
	way     string
	updated int64
}

// Run asks for the subscriptions that are due. A panel that gives nothing of use is asked after 10 minutes, then after 20,
// 40 and so on, up to the subscription's usual interval (longestQuiet). Only these requests wait: a person, a connect and
// the session ask as ever, and the count is kept in memory only. It starts anew when somebody's request goes through, when
// there is no network at the time of a request, and when the requests take another way than before: another network, the VPN up or down.
func (s *Store) Run(ctx context.Context) {
	silent := make(map[string]quiet)
	online := func() bool { return s.Online == nil || s.Online() }
	refreshDue := func() {
		due := s.due(time.Now().Unix())
		maps.DeleteFunc(silent, func(id string, _ quiet) bool { return !slices.Contains(due, id) })
		for _, id := range due {
			if ctx.Err() != nil {
				return
			}
			// looked at before each request: those before it may have taken long
			had, way := online(), ""
			if s.Way != nil {
				way = s.Way()
			}
			sub, _ := s.stored(id)
			was := silent[id]
			if !had || was.way != way || was.updated != sub.UpdatedUnix {
				was = quiet{way: way, updated: sub.UpdatedUnix}
			}
			if time.Until(was.until) > refreshTick/2 { // the nearest turn: the timer is not exact
				continue
			}
			// the one before it may have taken long, and a person may have refreshed or stopped this one meanwhile
			if !slices.Contains(s.due(time.Now().Unix()), id) {
				continue
			}
			_, err := s.RefreshInBackground(ctx, id)
			if err == nil || !had || !online() { // no network, before it or after
				delete(silent, id)
				continue
			}
			was.failed++
			was.until = time.Now().Add(min(refreshTick<<min(was.failed-1, 10), s.longestQuiet(id)))
			silent[id] = was
		}
	}
	refreshDue()
	ticker := time.NewTicker(refreshTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refreshDue()
		}
	}
}

// longestQuiet is the usual interval of a subscription, a day at most.
func (s *Store) longestQuiet(id string) time.Duration {
	sub, _ := s.stored(id)
	seconds := sub.SyncEvery
	if sub.Key == "" || seconds < 1 {
		seconds = sub.IntervalHours * 3600
		if seconds < 1 {
			seconds = defaultIntervalHours * 3600
		}
	}
	return time.Duration(min(seconds, 24*3600)) * time.Second
}

// due lists the URL subscriptions whose automatic refresh is due. Subscriptions stopped by the panel's answer wait for
// a refresh by hand, except those with a RetryUnix, which come due once when it passes.
func (s *Store) due(now int64) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var ids []string
	for _, sub := range s.state.Subscriptions {
		halted := sub.Halt && (sub.RetryUnix == 0 || retryWaits(sub, now))
		if sub.Error == "device_blocked" { // an older build wrote no time
			halted = retryWaits(sub, now)
		}
		if sub.Kind != "url" || halted || leftAlone(sub, now) {
			continue
		}
		hours := sub.IntervalHours
		if hours < 1 {
			hours = defaultIntervalHours
		}
		const hour = int64(time.Hour / time.Second)
		done := (now-sub.UpdatedUnix)/hour < hours && (sub.UpdatedUnix-now)/hour < min(hours, 24)
		if sub.Key != "" && !syncWaits(sub, now) || sub.Key == "" && (sub.Halt || sub.Error == "device_blocked" || sub.UpdatedUnix == 0 || !done) {
			ids = append(ids, sub.ID)
		}
	}
	return ids
}

// waits says whether a saved time is still ahead. One further away than the longest wait of its kind is of a clock that was
// wrong, and no wait: the panel is asked, and its answer sets the time anew; while it gives none, it is asked
// as after a wait that has passed. The hour is for a clock that is adjusted.
func waits(until, now int64, longest time.Duration) bool {
	return now < until && until-now <= int64((longest+time.Hour)/time.Second)
}

// within: the two times are less than that far apart, whichever is later.
func within(a, b, seconds int64) bool { return max(a-b, b-a) < seconds }

// leftAlone says whether nothing that the app does by itself may ask the link now. The owner removed the device: the panel
// makes it anew at any request that names it, an enrolment or not, and that is for a person. Or the link is dead, and its
// wait is not over. A stop on a live link holds the timer alone (due): a session without a server may ask for other paths.
func leftAlone(sub storedSubscription, now int64) bool {
	stopped := sub.Key == "" && sub.Halt && sub.Error == "bad_link" && retryWaits(sub, now)
	return sub.removed() || stopped || deadLinkWaits(sub, now)
}

// deadLinkWaits is the wait of a dead link that nothing else had stopped.
func deadLinkWaits(sub storedSubscription, now int64) bool {
	return sub.Dead > 0 && waits(sub.NextUnix, now, deadLinkMost)
}

// retryWaits is the pause of a refusal or a block. What they stop stays stopped after it, until the panel says otherwise.
func retryWaits(sub storedSubscription, now int64) bool {
	return waits(sub.RetryUnix, now, retryAfterRefusal)
}

// syncWaits: the panel's interval with its random part, or the wait it asked for, which is a day at most.
func syncWaits(sub storedSubscription, now int64) bool {
	return waits(sub.NextUnix, now, max(time.Duration(sub.SyncEvery+sub.SyncEvery/10+1)*time.Second, 24*time.Hour))
}

func (s *Store) preview(ctx context.Context, text, id string) (storedSubscription, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return storedSubscription{}, &Error{Code: "bad_link"}
	}
	if strings.HasPrefix(text, "http://") {
		return storedSubscription{}, &Error{Code: "insecure_link"}
	}
	if rawURL, ok := subscriptionURL(text); ok {
		return s.loadURL(ctx, rawURL, id)
	}
	if strings.Contains(text, "[Interface]") {
		if _, err := profile.ParseAWG(text); err != nil {
			return storedSubscription{}, &Error{Code: "bad_link"}
		}
		server := Server{ID: serverID(id, text), Name: "AmneziaWG", Protocol: "awg"}
		sub := Subscription{ID: id, Kind: "awg", Name: "AmneziaWG", UpdatedUnix: time.Now().Unix(), Servers: []Server{server}}
		return storedSubscription{Subscription: sub, Entries: []storedEntry{{Server: server, Raw: text}}, IntervalHours: defaultIntervalHours}, nil
	}
	servers, entries, unsupported, kinds, parseErr := parseEntries(text, id)
	if parseErr != nil {
		return storedSubscription{}, parseErr
	}
	servers, entries, unsupported, kinds = capServers(servers, entries, unsupported, kinds)
	sub := Subscription{ID: id, Kind: "links", Name: "Servers", UpdatedUnix: time.Now().Unix(), Unsupported: unsupported, UnsupportedKinds: kinds, Servers: servers}
	return storedSubscription{Subscription: sub, Entries: entries, IntervalHours: defaultIntervalHours}, nil
}

// loadURL fetches the plain subscription. On a panel that announces the Client API (and for a saved subscription, not
// a preview) it goes on to enrol; an error comes back only when the plain answer itself is unusable.
func (s *Store) loadURL(ctx context.Context, rawURL, id string) (storedSubscription, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return storedSubscription{}, &Error{Code: "bad_link"}
	}
	interruptCtx, done := s.interruptible(ctx, true) // the fetch only: an enrolment that has begun is finished
	defer done()
	requestCtx, cancel := context.WithTimeout(interruptCtx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return storedSubscription{}, &Error{Code: "bad_link"}
	}
	// the hwid of this panel from the first contact on, so that enrol later takes over the device this fetch makes
	hwid, err := s.enrolHwid(originOf(rawURL))
	if err != nil {
		return storedSubscription{}, &Error{Code: "service_error"}
	}
	request.Header.Set("User-Agent", plainUserAgent())
	request.Header.Set("x-hwid", hwid)
	request.Header.Set("x-device-os", "Windows")
	request.Header.Set("X-Mistgate-Caps", capsHeader)
	client := *s.client
	client.Timeout = 15 * time.Second
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) > 5 || request.URL.Scheme != "https" {
			return errors.New("invalid subscription redirect")
		}
		request.Header.Del("Referer") // Go puts the address there, and the subscription's holds its token
		// the device id of this panel is not for another host
		if !strings.EqualFold(request.URL.Host, via[0].URL.Host) {
			request.Header.Del("x-hwid")
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		if interruptCtx.Err() == context.Canceled {
			return storedSubscription{}, context.Canceled
		}
		if response != nil { // it has answered, with a redirect that is not followed (CheckRedirect)
			return storedSubscription{}, &Error{Code: "server_error"}
		}
		return storedSubscription{}, &Error{Code: s.fetchCode(err)}
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
		return storedSubscription{}, &Error{Code: "bad_link"}
	case http.StatusOK:
	default:
		return storedSubscription{}, &Error{Code: "server_error"} // it has answered, so it is not silent
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBodyBytes+1))
	if interruptCtx.Err() == context.Canceled {
		return storedSubscription{}, context.Canceled
	}
	if err != nil || len(body) > maxBodyBytes {
		return storedSubscription{}, &Error{Code: "fetch_failed"}
	}
	name := responseName(response.Header.Get("profile-title"), parsed.Host)
	used, total, expire := parseUserInfo(response.Header.Get("subscription-userinfo"))
	sub := Subscription{
		ID: id, Kind: "url", Name: name, Host: shortText(parsed.Host), UpdatedUnix: time.Now().Unix(),
		ExpireUnix: expire, UsedBytes: used, TotalBytes: total, Notice: responseNotice(response.Header.Get("Announce")),
	}
	servers, entries, unsupported, kinds, err := parseURLBody(string(body), id)
	servers, entries, unsupported, kinds = capServers(servers, entries, unsupported, kinds)
	sub.Name, sub.Notice = shortText(sub.Name), shortNotice(sub.Notice)
	var coded *Error
	if err != nil && errors.As(err, &coded) && coded.Notice != "" {
		sub.Notice = shortNotice(coded.Notice)
	}
	if err == nil {
		sub.Unsupported, sub.UnsupportedKinds, sub.Servers = unsupported, kinds, servers
	}
	plain := storedSubscription{Subscription: sub, URL: rawURL, Entries: entries, IntervalHours: parseInterval(response.Header.Get("profile-update-interval"))}
	if id != "" && strings.TrimSpace(response.Header.Get("Mistgate-Client-Api")) == "1" {
		managed := s.manage(ctx, plain)
		if managed.Key != "" || err == nil {
			return managed, nil
		}
		plain.Error, plain.Halt, plain.RetryUnix, plain.taken, plain.Removed = managed.Error, managed.Halt, managed.RetryUnix, managed.taken, managed.Removed // the plain answer is a placeholder; enrol said not to try again
		if noRetryCodes[managed.Error] {
			err = &Error{Code: managed.Error} // what the person needs to hear is the refusal, not how the placeholder reads
			plain.Notice = shortNotice(responseNotice(response.Header.Get("Announce")))
		}
	}
	return plain, err
}

func parseURLBody(body, id string) ([]Server, []storedEntry, int, kindCounts, error) {
	body = strings.TrimSpace(body)
	if !strings.Contains(body, "://") {
		if decoded, err := decodeSubscription(body); err == nil {
			decodedBody := strings.TrimSpace(string(decoded))
			if strings.Contains(decodedBody, "://") && !mihomoProxiesKey.MatchString(decodedBody) {
				body = decodedBody
			}
		}
	}
	if strings.Contains(body, "://") && !mihomoProxiesKey.MatchString(body) {
		return parseEntries(body, id)
	}
	if strings.HasPrefix(body, "{") || strings.HasPrefix(body, "[") {
		return nil, nil, 0, nil, &Error{Code: "unsupported_format"}
	}
	return parseMihomoProfile(body, id)
}

var linkStart = regexp.MustCompile(`\s+([a-zA-Z][a-zA-Z0-9+.-]*://)`)
var mihomoProxiesKey = regexp.MustCompile(`(?m)^proxies\s*:`)

func parseEntries(text, id string) ([]Server, []storedEntry, int, kindCounts, error) {
	servers := make([]Server, 0)
	entries := make([]storedEntry, 0)
	seen := make(map[string]bool)
	unsupported, count, kinds := 0, 0, kindCounts{}
	// a single-line field turns a pasted list into one line: a new link starts wherever whitespace is followed by a scheme
	for _, line := range strings.Split(linkStart.ReplaceAllString(text, "\n$1"), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" {
			continue
		}
		scheme, _, ok := strings.Cut(line, "://")
		if !ok {
			continue
		}
		count++
		protocol := strings.ToLower(scheme)
		var err error
		var hy2 *profile.Hy2
		var tt *profile.TrustTunnel
		switch protocol {
		case "hysteria2", "hy2":
			protocol = "hysteria2"
			hy2, err = profile.ParseHy2(line)
		case "vless":
			_, err = profile.ParseVLESSLink(line)
		case "tt":
			protocol = "trusttunnel"
			tt, err = profile.ParseTrustTunnel(line)
		default:
			err = errors.New("unsupported link")
		}
		if err != nil {
			unsupported++
			if protocol == "vless" {
				kinds.add(vlessKind(err), 1)
			} else if protocol == "trusttunnel" {
				kinds.add(profile.TrustTunnelKind(err), 1)
			} else {
				kinds.add(protocol, 1)
			}
			continue
		}
		name := linkFragment(line)
		if tt != nil {
			name = shortText(tt.Name)
			if name == "" {
				name = "TrustTunnel"
			}
		}
		entry := strings.SplitN(line, "#", 2)[0]
		server := Server{ID: serverID(id, entry), Name: name, Protocol: protocol, Insecure: hy2 != nil && hy2.Insecure || tt != nil && tt.Insecure}
		if seen[server.ID] {
			continue
		}
		seen[server.ID] = true
		servers = append(servers, server)
		entries = append(entries, storedEntry{Server: server, Raw: line})
	}
	if count == 0 {
		return nil, nil, unsupported, kinds, &Error{Code: "bad_link"}
	}
	if len(entries) == 0 {
		return nil, nil, unsupported, kinds, &Error{Code: "no_servers", Unsupported: unsupported, Kinds: kinds}
	}
	return servers, entries, unsupported, kinds, nil
}

// kindCounts is Subscription.UnsupportedKinds while it is being counted. The kinds go to the window and can be shown
// to the person, so a name is let in only if it looks like a kind (lower case words, at most 40 characters, nothing
// like a host, key or path) and there are at most 12 of them; whatever does not fit is counted as "other".
type kindCounts map[string]int

const maxKinds = 12

var kindName = regexp.MustCompile(`^[a-z0-9][a-z0-9 ()+._-]{0,39}$`)

func (k kindCounts) add(kind string, n int) {
	if !kindName.MatchString(kind) || k[kind] == 0 && kind != "other" && len(k) >= maxKinds-1 {
		kind = "other"
	}
	k[kind] += n
}

// vlessKind is how a vless that failed is counted: "vless" and the reason from profile's fixed set.
func vlessKind(err error) string { return "vless (" + profile.VLESSReason(err) + ")" }

func linkFragment(line string) string {
	_, fragment, ok := strings.Cut(line, "#")
	if !ok {
		return ""
	}
	if decoded, err := url.PathUnescape(fragment); err == nil {
		return decoded
	}
	return fragment
}

func subscriptionURL(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if strings.ContainsAny(text, "\r\n") {
		return "", false
	}
	return text, strings.HasPrefix(text, "https://")
}

// bareLink is a link without its fragment, a name some app has added: no server ever sees it.
func bareLink(link string) string {
	link, _, _ = strings.Cut(link, "#")
	return link
}

func decodeSubscription(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		if decoded, err := encoding.DecodeString(value); err == nil {
			return decoded, nil
		}
	}
	return nil, errors.New("invalid base64")
}

func parseUserInfo(value string) (used, total, expire int64) {
	values := make(map[string]int64)
	for _, part := range strings.Split(value, ";") {
		key, raw, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && n >= 0 {
			values[strings.ToLower(strings.TrimSpace(key))] = n
		}
	}
	upload, download := values["upload"], values["download"]
	if upload <= int64(^uint64(0)>>1)-download {
		used = upload + download
	} else {
		used = int64(^uint64(0) >> 1)
	}
	return used, values["total"], values["expire"]
}

func responseName(value, fallback string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "base64:") {
		if decoded, err := decodeSubscription(strings.TrimPrefix(value, "base64:")); err == nil {
			value = string(decoded)
		} else {
			value = ""
		}
	}
	if value == "" {
		return fallback
	}
	return strings.ToValidUTF8(value, "�")
}

func responseNotice(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "base64:") {
		decoded, err := decodeSubscription(strings.TrimPrefix(value, "base64:"))
		if err != nil {
			return ""
		}
		value = string(decoded)
	}
	return strings.Join(strings.Fields(strings.ToValidUTF8(value, "�")), " ")
}

func parseInterval(value string) int64 {
	hours, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return defaultIntervalHours
	}
	if hours < 1 {
		return 1
	}
	return hours
}

// fetchCode says why nothing came from the panel. A closed port, a broken connection and a name that is not found look the
// same with the network and without it: "offline" is only said where there is none.
func (s *Store) fetchCode(err error) string {
	code := fetchErrorCode(err)
	if code == "offline" && s.Online != nil && s.Online() {
		return "fetch_failed"
	}
	return code
}

func fetchErrorCode(err error) string {
	var timeout interface{ Timeout() bool }
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return "fetch_failed"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "offline"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return "offline"
	}
	return "fetch_failed"
}

func errorCode(err error) string {
	var coded *Error
	if errors.As(err, &coded) && coded.Code != "" {
		return coded.Code
	}
	return "fetch_failed"
}

func serverID(subscriptionID, entry string) string {
	sum := sha256.Sum256([]byte(subscriptionID + "\x00" + entry))
	return hex.EncodeToString(sum[:])
}

func installID() (string, error) { return randomHex(16) }

func randomHex(bytes int) (string, error) {
	data := make([]byte, bytes)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

func validInstallID(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16
}

func (s *Store) save(state diskState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return errors.New("cannot encode subscription store")
	}
	data, err = s.protect(data)
	if err != nil {
		return errors.New("cannot protect subscription store")
	}
	if err := s.replace(s.path, data); err != nil {
		return err
	}
	s.keepSpare(data)
	return nil
}

func (s *Store) sparePath() string { return filepath.Join(s.dir, spareName) }

// asidePath is where the spare is while a subscription is removed. It is never read.
func (s *Store) asidePath() string { return s.sparePath() + ".old" }

// keepSpare makes the spare the same as the store that was just read or written. An older one must not stay: it may hold
// a subscription that the person has removed.
func (s *Store) keepSpare(data []byte) {
	if s.replace(s.sparePath(), data) == nil {
		return
	}
	err := os.Remove(s.sparePath())
	slog.Default().With("src", "subs").Warn("the spare copy of the subscription store could not be written", "removed", err == nil || errors.Is(err, os.ErrNotExist))
}

// replace writes a file whole or not at all.
func (s *Store) replace(path string, data []byte) error {
	temp, err := os.CreateTemp(s.dir, ".subscriptions-*.tmp")
	if err != nil {
		return errors.New("cannot write subscription store")
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err = temp.Write(data); err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return errors.New("cannot write subscription store")
	}
	if err := aside.Replace(tempPath, path); err != nil {
		return errors.New("cannot replace subscription store")
	}
	return nil
}

func (s *Store) changed() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

func publicCopy(sub Subscription) Subscription {
	sub.ID = shortTextN(sub.ID, 128)
	sub.Kind = shortText(sub.Kind)
	sub.Name, sub.OwnName = shortText(sub.Name), shortText(sub.OwnName)
	sub.Host = shortText(sub.Host)
	sub.Error = shortText(sub.Error)
	sub.Notice = shortNotice(sub.Notice)
	switch sub.Error {
	case "inactive", "app_disabled":
	case "offline", "fetch_failed", "server_error", "unsupported_format": // nothing new of the subscription: what the panel said last stands
	default: // whatever came after the stop has its own code
		sub.Stopped = ""
	}
	sub.Stopped = shortText(sub.Stopped)
	if sub.Debug != nil { // a copy of its own; a request past its time is not shown
		d := *sub.Debug
		if d.Request != nil && d.Request.ExpiresUnix <= time.Now().Unix() {
			d.Request = nil
		} else if d.Request != nil {
			request := *d.Request
			request.ID, request.Level, request.Note = shortTextN(request.ID, 64), shortText(request.Level), shortTextN(request.Note, 300)
			d.Request = &request
		}
		sub.Debug = &d
	}
	if sub.Probe != nil {
		p := *sub.Probe
		sub.Probe = &p
	}
	if sub.ReportLast != nil {
		last := *sub.ReportLast
		last.Error = shortText(last.Error)
		sub.ReportLast = &last
	}
	sub.UnsupportedKinds = maps.Clone(sub.UnsupportedKinds)
	if sub.UnsupportedKinds != nil {
		keys := make([]string, 0, len(sub.UnsupportedKinds))
		for kind, count := range sub.UnsupportedKinds {
			if kindName.MatchString(kind) && count > 0 {
				keys = append(keys, kind)
			}
		}
		slices.Sort(keys)
		kinds := make(map[string]int, min(len(keys), maxKinds))
		for _, kind := range keys[:min(len(keys), maxKinds)] {
			kinds[shortTextN(kind, 40)] = min(sub.UnsupportedKinds[kind], maxBodyBytes)
		}
		sub.UnsupportedKinds = kinds
	}
	sub.Servers = append([]Server(nil), sub.Servers...)
	if !profile.MistAvailable {
		// A previous experimental build may have cached an active Mist entry.
		sub.Servers = slices.DeleteFunc(sub.Servers, func(s Server) bool { return s.Protocol == "mist" })
	}
	if sub.Servers == nil {
		sub.Servers = []Server{}
	}
	for i := range sub.Servers {
		server := &sub.Servers[i]
		server.ID = shortTextN(server.ID, 128)
		server.Name, server.Protocol = shortText(server.Name), shortText(server.Protocol)
		server.Node, server.Country, server.City = shortText(server.Node), shortText(server.Country), shortText(server.City)
		server.Via, server.Version, server.Load = shortText(server.Via), shortText(server.Version), shortText(server.Load)
		server.Label, server.NodeLabel = shortText(server.Label), shortText(server.NodeLabel)
		server.ViaCountry = countryCode(server.ViaCountry)
	}
	if sub.Telegram != nil {
		telegram := append([]Telegram(nil), sub.Telegram...)
		if len(telegram) > maxTelegram {
			telegram = telegram[:maxTelegram]
		}
		for i := range telegram {
			telegram[i].Node, telegram[i].City, telegram[i].Via = shortText(telegram[i].Node), shortText(telegram[i].City), shortText(telegram[i].Via)
			telegram[i].Country, telegram[i].ViaCountry = countryCode(telegram[i].Country), countryCode(telegram[i].ViaCountry)
			if !telegramLink(telegram[i].Link) {
				telegram[i].Link = ""
			} else {
				telegram[i].Link = shortTextN(telegram[i].Link, 2048)
			}
		}
		sub.Telegram = telegram
	}
	if len(sub.Servers) > 0 {
		servers := sub.Servers
		low, high := 0, len(servers)
		for low < high {
			mid := low + (high-low+1)/2
			sub.Servers = servers[:mid]
			encoded, _ := json.Marshal(sub)
			if len(encoded) <= maxPublicSubscriptionBytes {
				low = mid
			} else {
				high = mid - 1
			}
		}
		sub.Servers = servers[:low]
	}
	return sub
}

// markRemoved finds the removed devices in a file of a build that kept no mark. A person's refresh had put another error in
// the place of device_removed, but only that answer takes the servers of a link without a key away. An unblocked device had
// it too: such a home, still refused, needs one press; the other mistake would enrol a device that the owner removed.
// A stop with servers and no time to ask again was robbed of it by a dead link, or is of v0.1.8 and before, which wrote none,
// at times under the error of a placeholder: it is asked about at once, and once a day from then on.
func (state *diskState) markRemoved() {
	for i := range state.Subscriptions {
		sub := &state.Subscriptions[i]
		if state.Marks || sub.Kind != "url" || sub.Key != "" {
			continue
		}
		if len(sub.Servers) == 0 {
			sub.Removed = true
		} else if sub.Halt && sub.RetryUnix == 0 && !slices.Contains([]string{"device_limit", "device_exists", "device_blocked"}, sub.Error) {
			sub.RetryUnix = 1
		}
	}
	state.Marks = true
}

func cloneState(state diskState) diskState {
	copyState := diskState{InstallID: state.InstallID, Marks: state.Marks, Hwids: maps.Clone(state.Hwids), Pending: maps.Clone(state.Pending), Subscriptions: make([]storedSubscription, len(state.Subscriptions))}
	for i := range state.Subscriptions {
		copyState.Subscriptions[i] = cloneStored(state.Subscriptions[i])
	}
	return copyState
}

func cloneStored(sub storedSubscription) storedSubscription {
	sub.Subscription = publicCopy(sub.Subscription)
	sub.Entries = append([]storedEntry(nil), sub.Entries...)
	return sub
}
