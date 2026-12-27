package geo

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

type SiteSet struct {
	domains map[string]struct{}
}

func (s *SiteSet) Match(name string) bool {
	if s == nil {
		return false
	}
	name, ok := normalizeSiteDomain(name)
	if !ok {
		return false
	}
	for start := 0; ; {
		if _, exists := s.domains[name[start:]]; exists {
			return true
		}
		dot := strings.IndexByte(name[start:], '.')
		if dot < 0 {
			return false
		}
		start += dot + 1
	}
}

func (s *SiteSet) Len() int {
	if s == nil {
		return 0
	}
	return len(s.domains)
}

func (s *SiteSet) add(domain string) {
	if s.domains == nil {
		s.domains = make(map[string]struct{})
	}
	s.domains[domain] = struct{}{}
}

// openZones are the zones where anyone anywhere registers names. Such a zone alone in a downloaded list would send a large
// part of the internet one way, so the line is left out. The zones of a country, a city, a company or a language (.ua,
// .moscow, .рф, .сайт, .онлайн, .орг) are what lists name on purpose. The small open zones are not all here. A person's own entry is not asked about here.
var openZones = func() map[string]bool {
	zones := make(map[string]bool)
	for _, zone := range strings.Fields(`com net org info biz name pro mobi
		app dev xyz online site website shop store club top vip icu fun space cloud tech live life world today news blog
		media digital agency group network systems services solutions email link click host page work win bid loan men
		stream download games game chat social video art design studio one zone center company global plus run
		xn--j1aef xn--tckwe xn--mk1bu44c xn--fhbei xn--11b4c3d xn--42c2d9a xn--9dbq2a xn--pssy2u`) {
		zones[zone] = true
	}
	return zones
}()

func parseSites(data []byte) (*SiteSet, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), maxFileBytes)
	set := &SiteSet{domains: make(map[string]struct{})}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.IndexFunc(line, unicode.IsSpace) >= 0 {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+.") || strings.HasPrefix(line, "*."):
			line = line[2:]
		case strings.HasPrefix(line, "."):
			line = line[1:]
		case strings.HasPrefix(line, "+") || strings.HasPrefix(line, "*"):
			continue
		}
		if domain, ok := normalizeSiteDomain(line); ok && !openZones[domain] {
			set.add(domain)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, errors.New("site list is too large or unreadable")
	}
	if set.Len() == 0 {
		return nil, errors.New("site list has no valid domains")
	}
	return set, nil
}

func normalizeSiteDomain(value string) (string, bool) {
	value = strings.TrimSuffix(value, ".")
	for i := 0; i < len(value); i++ {
		if value[i] >= utf8.RuneSelf {
			// An IDN is kept and matched in its punycode form, the one names carry on the wire. Names from the wire
			// are ASCII, so this does not run per DNS question.
			ascii, err := idna.Lookup.ToASCII(value)
			if err != nil {
				return "", false
			}
			value = ascii
			break
		}
	}
	value = strings.ToLower(value)
	if value == "" || len(value) > 253 || strings.ContainsAny(value, " /:\\?#@") {
		return "", false
	}
	// Labels are walked in place: this runs for every DNS question, and strings.Split allocates.
	for start, i := 0, 0; i <= len(value); i++ {
		if i < len(value) && value[i] != '.' {
			continue
		}
		label := value[start:i]
		start = i + 1
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for _, r := range label {
			if r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' {
				continue
			}
			return "", false
		}
	}
	return value, true
}

// DisplaySite is a stored name as answers give it: punycode labels in UTF-8, by the IDNA profile entries are checked
// with, so every answer shows a name the same way. One IDNA cannot read back stays as stored.
func DisplaySite(name string) string {
	if !strings.Contains(name, "xn--") {
		return name
	}
	if display, err := idna.Lookup.ToUnicode(name); err == nil {
		return display
	}
	return name
}

// NormalizeSite is the check every site entry passes: a host name, or an https URL of one.
func NormalizeSite(value string) (string, bool) { return normalizeUserSite(value) }

func (s *Store) Sites(collection string) (*SiteSet, bool) {
	if s == nil {
		return nil, false
	}
	if id, ok := serviceID(collection); ok {
		s.mu.Lock()
		set := s.serviceSet(collection, id)
		s.mu.Unlock()
		return set, set != nil
	}
	path, _, ok := siteCachePath(s.dir, collection)
	if !ok {
		return nil, false
	}
	s.mu.Lock()
	if !s.siteLoaded[collection] {
		s.siteLoaded[collection] = true
		if info, err := os.Stat(path); err == nil && info.Size() <= maxFileBytes {
			if data, err := os.ReadFile(path); err == nil {
				if set, parseErr := parseSites(data); parseErr == nil {
					s.siteSets[collection] = set
				}
			}
		}
	}
	set := s.siteSets[collection]
	info, statErr := os.Stat(path)
	stale := statErr != nil || time.Since(info.ModTime()) >= maxAge
	if stale && !s.siteRefreshing[collection] && !s.waits(collection) {
		s.siteRefreshing[collection] = true
		go s.refreshSites(collection, path)
	}
	s.mu.Unlock()
	return set, set != nil
}

func (s *Store) siteSet(collection string) (*SiteSet, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := s.siteSets[collection]
	return set, set != nil
}

func (s *Store) sitePath(collection string) string {
	path, _, _ := siteCachePath(s.dir, collection)
	return path
}

func siteCachePath(dir, collection string) (string, string, bool) {
	kind, value, ok := strings.Cut(collection, ":")
	if !ok {
		return "", "", false
	}
	switch kind {
	case "geosite":
		if !validGeoSiteName(value) {
			return "", "", false
		}
		return filepath.Join(dir, "site-"+value+".list"), value, true
	case "list":
		if !validSiteURL(value) {
			return "", "", false
		}
		sum := sha256.Sum256([]byte(value))
		return filepath.Join(dir, "list-"+hex.EncodeToString(sum[:8])+".list"), value, true
	default:
		return "", "", false
	}
}

func validGeoSiteName(name string) bool {
	if len(name) < 1 || len(name) > 48 {
		return false
	}
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '!' || r == '@' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func validSiteURL(value string) bool {
	if len(value) > 512 {
		return false
	}
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil
}

func (s *Store) refreshSites(collection, path string) {
	defer func() {
		s.mu.Lock()
		s.siteRefreshing[collection] = false
		s.mu.Unlock()
	}()
	if s.download(collection, func(ctx context.Context) bool { return s.pullSites(ctx, collection, path, false) }) {
		s.rebuildSiteRules()
		s.signalChange()
	}
}

// pullSites downloads one site collection now and swaps it in; a failure keeps the old copy and is remembered.
func (s *Store) pullSites(ctx context.Context, collection, path string, manual bool) bool {
	way := s.wayNow() // before the request: it may change meanwhile
	data, set, err := s.fetchSites(ctx, collection)
	if err == nil && !manual {
		s.mu.Lock()
		old := s.siteSets[collection]
		s.mu.Unlock()
		if jumped(old.Len(), set.Len(), 20) { // as for a region list
			err = errBadList
		}
	}
	if err == nil && s.save(path, data) != nil {
		err = errWriteFailed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.errs[collection] = err.Error()
		s.failed(collection, way)
		return false
	}
	delete(s.errs, collection)
	delete(s.pauses, collection)
	s.siteSets[collection] = set
	s.siteLoaded[collection] = true
	return true
}

func (s *Store) fetchSites(ctx context.Context, collection string) ([]byte, *SiteSet, error) {
	_, value, ok := siteCachePath(s.dir, collection)
	if !ok {
		return nil, nil, errFetchFailed
	}
	urls := []string{value}
	if strings.HasPrefix(collection, "geosite:") {
		urls = []string{fmt.Sprintf(s.sitePrimaryURL, value), fmt.Sprintf(s.siteFallbackURL, value)}
	}
	failure := errFetchFailed
	for _, rawURL := range urls {
		data, err := s.fetchURL(ctx, rawURL)
		if err != nil {
			continue
		}
		set, err := parseSites(data)
		if err == nil {
			return data, set, nil
		}
		failure = errBadList
	}
	return nil, nil, failure
}

func (s *Store) fetchURL(ctx context.Context, rawURL string) ([]byte, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("invalid site URL")
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.New("invalid site URL")
	}
	request.Header.Set("User-Agent", userAgent)
	client := *s.client
	client.Timeout = fetchTimeout
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 5 {
			return errors.New("invalid site redirect")
		}
		req.Header.Del("Referer") // Go puts the address there, and a person's own list may have a token in it
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("site request failed")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return nil, errors.New("site list is too large or unreadable")
	}
	return data, nil
}
