package geo

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mistgate/mistgate-client/core/internal/aside"
)

const (
	maxCollections = 200 // per selection, like the two below
	maxSites       = 500
	maxApps        = 200 // programs
	maxAppPath     = 512 // bytes of one path
)

type Selection struct {
	Collections []string `json:"collections"`
	Sites       []string `json:"sites"`
	// Apps are full paths of programs (lower case, backslashes), whose connections follow the selection. Not for block.
	Apps []string `json:"apps"`
}

type Rules struct {
	Direct Selection `json:"direct"`
	VPN    Selection `json:"vpn"`
	Block  Selection `json:"block"`
	// Sites and services that get a bypass strategy at once. No programs. A file written before it has none.
	Bypass Selection `json:"bypass"`
}

type SiteCollection struct {
	ID          string `json:"id"`
	Available   bool   `json:"available"`
	Entries     int    `json:"entries"`
	UpdatedUnix int64  `json:"updated_unix"`
}

type SiteRules struct {
	Direct    *SiteSet
	VPN       *SiteSet
	Block     *SiteSet
	Bypass    *SiteSet // read after every other rule: block, direct and vpn win
	HasDirect bool
	HasVPN    bool
	HasBypass bool
	HasBlock  bool // the user's block rules, or what the panel blocks (flows are read for their names then)
	// The panel's ad list when its preset blocks ads and the list is loaded, else nil. ByName checks it first, in every mode.
	Ads *SiteSet
	// The panel's preset blocks the messenger Max. Read as early as Ads.
	BlockMax bool
	// The lists the panel's DNS split names, by collection id; only InPanelSite reads them.
	Panel map[string]*SiteSet
	// Programs by normalised path. Only the direct set counts in smart and only the VPN set in selected.
	DirectApps map[string]struct{}
	VPNApps    map[string]struct{}
}

var ErrBadRules = errors.New("bad route rules")

func emptySelection() Selection {
	return Selection{Collections: []string{}, Sites: []string{}, Apps: []string{}}
}

func emptyRules() Rules {
	return Rules{Direct: emptySelection(), VPN: emptySelection(), Block: emptySelection(), Bypass: emptySelection()}
}

func (s *Store) loadRules() error {
	s.rules = emptyRules()
	data, err := aside.Read(s.routesPath)
	if errors.Is(err, os.ErrNotExist) {
		s.loss = aside.Note(s.routesPath, nil, "")
		return nil
	}
	// A file that cannot be read may be whole: taken for damaged, it would be written over by the next change.
	if err != nil {
		return errors.New("cannot read route rules")
	}
	var rules Rules
	var kind *json.UnmarshalTypeError // a value of another kind costs only itself: the rest has been read
	err = json.Unmarshal(data, &rules)
	if err == nil || errors.As(err, &kind) {
		lost := err != nil
		// An entry that this version refuses costs that entry, not the whole file.
		for _, selection := range []*Selection{&rules.Direct, &rules.VPN, &rules.Block, &rules.Bypass} {
			apps := maxApps
			if selection == &rules.Block || selection == &rules.Bypass {
				apps = 0
			}
			selection.Collections = usable(selection.Collections, maxCollections, validCollection, &lost)
			selection.Sites = usable(selection.Sites, maxSites, func(site string) bool { _, ok := normalizeUserSite(site); return ok }, &lost)
			selection.Apps = usable(selection.Apps, apps, func(app string) bool { _, ok := normalizeAppPath(app); return ok }, &lost)
		}
		if rules, err = normalizeRules(settleVersions(rules)); err == nil {
			s.rules = rules
		}
		if !lost && err == nil {
			s.loss = aside.Note(s.routesPath, data, "")
			return nil
		}
	}
	s.damaged = true
	slog.Default().With("src", "geo").Warn("the route rules could not be read whole: what can be read of them is kept")
	lost := "all"
	for _, selection := range []Selection{s.rules.Direct, s.rules.VPN, s.rules.Block, s.rules.Bypass} {
		if len(selection.Collections)+len(selection.Sites)+len(selection.Apps) != 0 {
			lost = "part"
		}
	}
	s.loss = aside.Note(s.routesPath, data, lost)
	return nil
}

// Lost says what the person has not been told yet of a damaged routes.json: "all" (no rule is left), "part" or "".
func (s *Store) Lost() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loss.Word
}

// LossSeen notes that the person has been told. No rule changes, so Changes() is not signalled.
func (s *Store) LossSeen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loss.Seen()
}

// usable is what can be used of a saved list. lost is set when something is left out.
func usable(values []string, most int, valid func(string) bool, lost *bool) []string {
	kept := make([]string, 0, len(values))
	for _, value := range values {
		if len(kept) < most && valid(value) {
			kept = append(kept, value)
		} else {
			*lost = true
		}
	}
	return kept
}

func (s *Store) GetRules() Rules {
	if s == nil {
		return emptyRules()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneRules(s.rules)
}

func (s *Store) SetRules(rules Rules) (Rules, bool, error) {
	if s == nil {
		return Rules{}, false, errors.New("route rules store unavailable")
	}
	normalized, err := normalizeRules(rules)
	if err != nil {
		return s.GetRules(), false, err
	}
	s.mu.Lock()
	if sameRules(s.rules, normalized) {
		current := cloneRules(s.rules)
		s.mu.Unlock()
		return current, false, nil
	}
	data, err := json.Marshal(normalized)
	if err == nil && s.damaged {
		if err := aside.Keep(s.routesPath); err != nil {
			slog.Default().With("src", "geo").Warn("no copy of the damaged route rules", "error", err)
		}
	}
	if err == nil {
		err = writeAtomic(s.routesPath, data)
	}
	if err != nil {
		current := cloneRules(s.rules)
		s.mu.Unlock()
		return current, false, errors.New("cannot save route rules")
	}
	if s.damaged {
		s.loss.Rewritten()
	}
	s.rules, s.damaged = normalized, false
	s.releaseSites()
	s.mu.Unlock()
	s.rebuildSiteRules()
	s.signalChange()
	return cloneRules(normalized), true, nil
}

// namedSites are the lists the rules or the panel name. s.mu is held.
func (s *Store) namedSites() map[string]bool {
	named := make(map[string]bool)
	for _, collection := range slices.Concat(ruleCollections(s.rules), s.panelSites) {
		named[collection] = true
	}
	return named
}

// releaseSites lets go of a list neither the rules nor the panel name: it can be megabytes. s.mu is held.
func (s *Store) releaseSites() {
	named := s.namedSites()
	s.forgetPauses(named)
	for collection := range s.siteSets {
		if !named[collection] {
			delete(s.siteSets, collection)
			delete(s.siteLoaded, collection)
			delete(s.errs, collection)
		}
	}
}

const (
	maxPanelSites = 16
	adsList       = "geosite:category-ads-all" // what the panel's block_ads names
)

// MaxDomains are the names the panel's block_max stands for, with what is under them: the messenger's site, and the host it
// reports to. The same ones as in the panel's rules for other apps: nothing else of VK, and not sferum.ru.
var MaxDomains = []string{"max.ru", "oneme.ru"}

// SetPanelSites names the geosite lists the panel's DNS split points at (what the profile just started carries): they
// are loaded from the cache and downloaded when stale, as the rules' lists are, and InPanelSite reads them. A list the
// rules also name is shared. blockAds adds the panel's ad list, which SiteRules.Ads then carries; blockMax is SiteRules.BlockMax.
// ponytail: refreshed when the profile starts, the routes are read or a download lands, not on a timer (but for one that failed).
func (s *Store) SetPanelSites(collections []string, blockAds, blockMax bool) {
	if s == nil {
		return
	}
	if blockAds {
		collections = append([]string{adsList}, collections...) // first: the cap must not cut it
	}
	var named []string
	for _, collection := range collections {
		if _, _, ok := siteCachePath(s.dir, collection); ok && strings.HasPrefix(collection, "geosite:") && !slices.Contains(named, collection) && len(named) < maxPanelSites {
			named = append(named, collection)
		}
	}
	s.mu.Lock()
	changed := !slices.Equal(s.panelSites, named) || s.blockAds != blockAds || s.blockMax != blockMax
	s.panelSites, s.blockAds, s.blockMax = named, blockAds, blockMax
	s.releaseSites()
	s.mu.Unlock()
	for _, collection := range named {
		_, _ = s.Sites(collection) // reads the cache, starts a download when it is stale
	}
	if changed {
		s.rebuildSiteRules()
		s.signalChange()
	}
}

// InPanelSite says whether a lower-case name is in a list the panel named and the store has loaded. It only reads.
func (r *SiteRules) InPanelSite(collection, name string) bool {
	return r != nil && r.Panel[collection].Match(name)
}

func (s *Store) ActiveSiteRules() *SiteRules {
	if s == nil {
		return nil
	}
	return s.siteRules.Load()
}

func (s *Store) rebuildSiteRules() {
	s.rulesCompileMu.Lock()
	defer s.rulesCompileMu.Unlock()
	rules := s.GetRules()
	direct := &SiteSet{domains: make(map[string]struct{})}
	vpn := &SiteSet{domains: make(map[string]struct{})}
	block := &SiteSet{domains: make(map[string]struct{})}
	add := func(target *SiteSet, selection Selection) {
		for _, domain := range selection.Sites {
			target.add(domain)
		}
		for _, collection := range selection.Collections {
			if set, ok := s.Sites(collection); ok {
				for domain := range set.domains {
					target.add(domain)
				}
			}
		}
	}
	add(direct, rules.Direct)
	add(vpn, rules.VPN)
	add(block, rules.Block)
	bypass := &SiteSet{domains: make(map[string]struct{})}
	add(bypass, rules.Bypass)
	s.mu.Lock()
	panelNames, blockAds, blockMax := slices.Clone(s.panelSites), s.blockAds, s.blockMax
	s.mu.Unlock()
	panel := make(map[string]*SiteSet, len(panelNames))
	for _, collection := range panelNames {
		if set, ok := s.Sites(collection); ok {
			panel[collection] = set
		}
	}
	var ads *SiteSet
	if blockAds {
		ads = panel[adsList]
	}
	s.siteRules.Store(&SiteRules{
		Panel:      panel,
		Ads:        ads,
		BlockMax:   blockMax,
		Direct:     direct,
		VPN:        vpn,
		Block:      block,
		Bypass:     bypass,
		HasBypass:  len(rules.Bypass.Collections)+len(rules.Bypass.Sites) != 0,
		HasDirect:  len(rules.Direct.Collections)+len(rules.Direct.Sites) != 0,
		HasVPN:     len(rules.VPN.Collections)+len(rules.VPN.Sites) != 0,
		HasBlock:   len(rules.Block.Collections)+len(rules.Block.Sites) != 0 || ads.Len() != 0 || blockMax,
		DirectApps: appSet(rules.Direct.Apps),
		VPNApps:    appSet(rules.VPN.Apps),
	})
}

// AppKey is what a program's rule is compared by: its path without the version that an update changes, so that the rule
// outlives the update. That is the folder app-1.2.3 right above the exe (Discord, Figma and others with the same updater)
// and the package folder of a Store app. All the rest of the path must be the same, or another program would get the rule.
func AppKey(path string) string {
	parts := strings.Split(path, `\`)
	if len(parts) >= 2 {
		if i := len(parts) - 2; strings.HasPrefix(parts[i], "app-") && dottedVersion(parts[i][len("app-"):]) {
			parts[i] = "app-*"
		}
	}
	if len(parts) >= 4 && len(parts[0]) == 2 && parts[0][1] == ':' {
		i := 1
		if parts[i] == "program files" {
			i++
		}
		if i+2 < len(parts) && parts[i] == "windowsapps" {
			pkg := strings.Split(parts[i+1], "_")
			if len(pkg) == 5 && pkg[0] != "" && pkg[2] != "" && pkg[4] != "" {
				if dottedVersion(pkg[1]) {
					pkg[1] = "*"
					parts[i+1] = strings.Join(pkg, "_")
					return strings.Join(parts, `\`)
				}
			}
		}
	}
	return strings.Join(parts, `\`)
}

// dottedVersion: 1.0.9200, and not the 1 or 1-test that a person may have put into the name of a folder.
func dottedVersion(s string) bool {
	return strings.Contains(s, ".") && s[0] >= '0' && s[0] <= '9' && strings.Trim(s, "0123456789.") == ""
}

func appSet(paths []string) map[string]struct{} {
	set := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		set[AppKey(path)] = struct{}{}
	}
	return set
}

func (s *Store) signalChange() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

// settleVersions is for a routes.json from before one rule spoke for every version of a program. Where its lists name
// different versions, the direct rule may be the stale one that did nothing any more: it is dropped, so that the program
// does not leave the VPN by itself. The same path in both lists is a choice for each mode and stays.
func settleVersions(rules Rules) Rules {
	direct := make(map[string]bool)
	for _, app := range rules.Direct.Apps {
		path, _ := normalizeAppPath(app)
		direct[path] = true
	}
	stale := make(map[string]bool)
	for _, app := range rules.VPN.Apps {
		if path, ok := normalizeAppPath(app); ok && !direct[path] {
			stale[AppKey(path)] = true
		}
	}
	rules.Direct.Apps = slices.DeleteFunc(slices.Clone(rules.Direct.Apps), func(app string) bool {
		path, ok := normalizeAppPath(app)
		return ok && stale[AppKey(path)]
	})
	return rules
}

func normalizeRules(rules Rules) (Rules, error) {
	direct, err := normalizeSelection(rules.Direct, true)
	if err != nil {
		return Rules{}, err
	}
	vpn, err := normalizeSelection(rules.VPN, true)
	if err != nil {
		return Rules{}, err
	}
	// one program is one path in both lists, whichever versions they were given: the window shows it as one tile
	for i, app := range vpn.Apps {
		for _, same := range direct.Apps {
			if AppKey(same) == AppKey(app) {
				vpn.Apps[i] = same
			}
		}
	}
	slices.Sort(vpn.Apps)
	block, err := normalizeSelection(rules.Block, false)
	if err != nil {
		return Rules{}, err
	}
	bypass, err := normalizeSelection(rules.Bypass, false)
	if err != nil {
		return Rules{}, err
	}
	return Rules{Direct: direct, VPN: vpn, Block: block, Bypass: bypass}, nil
}

func normalizeSelection(selection Selection, allowApps bool) (Selection, error) {
	if len(selection.Collections) > maxCollections || len(selection.Sites) > maxSites || len(selection.Apps) > maxApps || len(selection.Apps) != 0 && !allowApps {
		return Selection{}, ErrBadRules
	}
	collections := make([]string, 0, len(selection.Collections))
	seen := make(map[string]struct{}, len(selection.Collections))
	for _, collection := range selection.Collections {
		if !validCollection(collection) {
			return Selection{}, ErrBadRules
		}
		if _, ok := seen[collection]; !ok {
			seen[collection] = struct{}{}
			collections = append(collections, collection)
		}
	}
	sites := make([]string, 0, len(selection.Sites))
	seen = make(map[string]struct{}, len(selection.Sites))
	for _, site := range selection.Sites {
		domain, ok := normalizeUserSite(site)
		if !ok {
			return Selection{}, ErrBadRules
		}
		if _, ok := seen[domain]; !ok {
			seen[domain] = struct{}{}
			sites = append(sites, domain)
		}
	}
	apps := make([]string, 0, len(selection.Apps))
	seen = make(map[string]struct{}, len(selection.Apps))
	for _, app := range selection.Apps {
		path, ok := normalizeAppPath(app)
		if !ok {
			return Selection{}, ErrBadRules
		}
		key := AppKey(path)
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			apps = append(apps, path)
		}
	}
	slices.Sort(apps)
	return Selection{Collections: collections, Sites: sites, Apps: apps}, nil
}

// normalizeAppPath accepts the full path of an exe on a drive letter and returns it in the form flows are compared in
// (lower case, backslashes). The path comes from the window, so everything a file name cannot hold is refused.
func normalizeAppPath(value string) (string, bool) {
	if len(value) > maxAppPath || !utf8.ValidString(value) || strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl) || strings.ContainsAny(value, `<>"|?*`) {
		return "", false
	}
	path := strings.ReplaceAll(strings.ToLower(value), "/", `\`)
	if len(path) < 8 || path[0] < 'a' || path[0] > 'z' || path[1] != ':' || path[2] != '\\' || !strings.HasSuffix(path, ".exe") { // 8 = the shortest, c:\a.exe
		return "", false
	}
	parts := strings.Split(path[3:], `\`)
	for i, part := range parts {
		// no empty or dot parts, no stream (":") and no trailing dot or space, which Windows would drop silently
		if part == "" || part == "." || part == ".." || strings.Contains(part, ":") || strings.HasSuffix(part, " ") || i < len(parts)-1 && strings.HasSuffix(part, ".") {
			return "", false
		}
	}
	if parts[len(parts)-1] == ".exe" {
		return "", false
	}
	return path, true
}

func normalizeUserSite(value string) (string, bool) {
	if strings.TrimSpace(value) != value {
		return "", false
	}
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Port() != "" {
			return "", false
		}
		value = parsed.Hostname()
	}
	return normalizeSiteDomain(value)
}

func cloneRules(rules Rules) Rules {
	return Rules{
		Direct: cloneSelection(rules.Direct),
		VPN:    cloneSelection(rules.VPN),
		Block:  cloneSelection(rules.Block),
		Bypass: cloneSelection(rules.Bypass),
	}
}

func cloneSelection(s Selection) Selection {
	return Selection{Collections: append([]string{}, s.Collections...), Sites: append([]string{}, s.Sites...), Apps: append([]string{}, s.Apps...)}
}

func sameRules(a, b Rules) bool {
	return sameSelection(a.Direct, b.Direct) && sameSelection(a.VPN, b.VPN) && sameSelection(a.Block, b.Block) && sameSelection(a.Bypass, b.Bypass)
}

func sameSelection(a, b Selection) bool {
	return sameStrings(a.Collections, b.Collections) && sameStrings(a.Sites, b.Sites) && sameStrings(a.Apps, b.Apps)
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func ruleCollections(rules Rules) []string {
	seen := make(map[string]struct{})
	var collections []string
	for _, collection := range slices.Concat(rules.Direct.Collections, rules.VPN.Collections, rules.Block.Collections, rules.Bypass.Collections) {
		if _, ok := seen[collection]; !ok {
			seen[collection] = struct{}{}
			collections = append(collections, collection)
		}
	}
	return collections
}

// A collection is a list that is downloaded ("geosite:", "list:") or a service of the bypass catalogue ("service:<id>").
func validCollection(collection string) bool {
	if _, ok := serviceID(collection); ok {
		return true
	}
	_, _, ok := siteCachePath("", collection)
	return ok
}

func serviceID(collection string) (string, bool) {
	id, ok := strings.CutPrefix(collection, "service:")
	if !ok || id == "" || len(id) > 32 {
		return "", false
	}
	for _, c := range []byte(id) {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return "", false
		}
	}
	return id, true
}

// SetServices gives the catalogue: the domains of a service by its id (nil for one it does not know). The catalogue
// lives outside this package; a new one is given by calling this again.
func (s *Store) SetServices(domains func(id string) []string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.services = domains
	s.mu.Unlock()
	s.rebuildSiteRules()
	s.signalChange()
}

// serviceSet reads a service's domains from the catalogue now: nothing is cached but the result. s.mu is held.
func (s *Store) serviceSet(collection, id string) *SiteSet {
	delete(s.siteSets, collection)
	if s.services == nil {
		return nil
	}
	var set *SiteSet
	for _, domain := range s.services(id) {
		if domain, ok := normalizeSiteDomain(domain); ok {
			if set == nil {
				set = &SiteSet{}
			}
			set.add(domain)
		}
	}
	if set != nil {
		s.siteSets[collection] = set
	}
	return set
}
