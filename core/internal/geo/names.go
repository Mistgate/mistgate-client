package geo

import (
	"slices"
	"strings"
)

// What the site rules alone say about a name.
type RuleVerdict uint8

const (
	NoRule RuleVerdict = iota
	RuleDirect
	RuleVPN
	RuleBlock
	// The name is in the bypass selection and no other rule spoke. Not a route yet: callers that do not know it keep
	// deciding as with NoRule.
	RuleBypass
)

// ByName is the name half of every routing decision (flows and DNS questions use it alike). What the panel blocks
// (Max, its ad list) is blocked in every mode; then the user's block wins; then smart reads only the direct sites and selected only the VPN sites.
// Other modes have no forwarder, so no other rule applies there.
func (r *SiteRules) ByName(mode, name string) RuleVerdict {
	if r == nil {
		return NoRule
	}
	if r.BlockMax && maxDomain(name) != "" || r.Ads.Len() != 0 && r.Ads.Match(name) {
		return RuleBlock
	}
	if mode != "smart" && mode != "selected" {
		return NoRule
	}
	// Len first: an empty set cannot match, and Match would normalise the name for nothing.
	if r.Block.Len() != 0 && r.Block.Match(name) {
		return RuleBlock
	}
	if mode == "smart" && r.Direct.Len() != 0 && r.Direct.Match(name) {
		return RuleDirect
	}
	if mode == "selected" && r.VPN.Len() != 0 && r.VPN.Match(name) {
		return RuleVPN
	}
	// The VPN selection wins over the bypass even in smart, which does not read it otherwise.
	if r.Bypass.Len() != 0 && r.Bypass.Match(name) && !(r.VPN.Len() != 0 && r.VPN.Match(name)) {
		return RuleBypass
	}
	return NoRule
}

// maxDomain is the one of MaxDomains that a name is or is under, else empty.
func maxDomain(name string) string {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	for _, domain := range MaxDomains {
		if name == domain || strings.HasSuffix(name, "."+domain) {
			return domain
		}
	}
	return ""
}

// smartVPN are services that smart sends through the VPN whatever the address says: their servers often sit inside the
// region (YouTube's caches at the provider, Discord's nearest voice servers), so the address list lets them go direct, where
// the provider slows or cuts them. The user's direct selection and the bypass still win over it.
// ponytail: a fixed list; upgrade = a geosite collection the panel names, when one more service needs it.
var smartVPN = []string{
	"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com", "ggpht.com", "youtube-nocookie.com", "youtubei.googleapis.com",
	"discord.com", "discord.gg", "discord.media", "discordapp.com", "discordapp.net", "discord.co", "discordcdn.com", "discord.dev",
}

// SmartVPN reports whether a host name belongs to a service that smart keeps in the VPN (see smartVPN).
func SmartVPN(name string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	for _, s := range smartVPN {
		if name == s || strings.HasSuffix(name, "."+s) {
			return true
		}
	}
	return false
}

// The routes of DecideName and Check.Route, and the reasons of DecideName.
const (
	NameDirect = "direct"
	NameVPN    = "vpn"
	NameBlock  = "block"

	byMode    = "mode"
	byRules   = "rules" // Check splits it into site and collection
	byRegion  = "region"
	byDefault = "default"
)

// DecideName is what the forwarder decides for a host name alone, without an address. In smart mode "vpn by default"
// only means that no name rule applies: the address of the flow still decides there.
// bypass: the bypass is in force for direct flows; a name of the bypass selection then goes direct in smart.
func DecideName(name, mode, region string, rules *SiteRules, bypass bool) (route, by string) {
	verdict := rules.ByName(mode, name)
	if verdict == RuleBlock {
		return NameBlock, byRules
	}
	if mode != "smart" && mode != "selected" {
		return NameVPN, byMode
	}
	switch verdict {
	case RuleDirect:
		return NameDirect, byRules
	case RuleVPN:
		return NameVPN, byRules
	case RuleBypass:
		if bypass && mode == "smart" {
			return NameDirect, byRules
		}
	}
	if mode == "selected" {
		return NameDirect, byDefault
	}
	if RegionTLD(region, name) {
		return NameDirect, byRegion
	}
	return NameVPN, byDefault
}

type regionInfo struct {
	ownDNS bool     // direct names are asked at the resolver of the person's network when the panel gives none
	tlds   []string // punycode and UTF-8 forms
}

var regionTable = map[string]regionInfo{
	"ru": {true, []string{"ru", "su", "xn--p1ai", "xn--80adxhks", "xn--d1acj3b", "рф", "москва", "дети"}},
	"by": {true, []string{"by", "xn--90ais", "бел"}},
	"cn": {true, []string{"cn", "xn--fiqs8s", "中国"}},
	"ir": {false, []string{"ir"}},
	"tr": {false, []string{"tr"}},
}

// RegionTLD reports whether a lower-case name is under one of the region's own top-level domains.
func RegionTLD(region, name string) bool {
	info, ok := regionTable[region]
	if !ok {
		return false
	}
	tld := name
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		tld = name[dot+1:]
	}
	return slices.Contains(info.tlds, tld)
}

// AsksOwnDNS says whether the names of the region that go direct are asked at the resolver of the person's network. In the
// other regions such a question goes through the VPN.
func AsksOwnDNS(region string) bool { return regionTable[region].ownDNS }

// Check is the answer of routes.check.
type Check struct {
	Route string `json:"route"` // direct, vpn or block
	By    string `json:"by"`    // mode, site, collection, region or default
	Rule  string `json:"rule"`  // the site entry or collection id that matched; empty otherwise
	DNS   string `json:"dns"`   // where the question about the name goes: direct or vpn (a blocked one is answered here)
	// always: in the bypass selection, a strategy at once; auto: a strategy after a plain attempt failed; never: the
	// route is not direct, the name is an exception (the direct selection), or the bypass is not in force.
	Bypass string `json:"bypass"`
}

// CheckName decides for a name now by the same code as the flows; resolver says that a direct resolver is known,
// bypass that the bypass is in force for direct flows.
func (s *Store) CheckName(mode, region, name string, resolver, bypass bool) Check {
	rules := s.ActiveSiteRules()
	route, by := DecideName(name, mode, region, rules, bypass)
	check := Check{Route: route, By: by, DNS: NameVPN, Bypass: "never"}
	if bypass && route == NameDirect && rules != nil && !rules.Direct.Match(name) {
		check.Bypass = "auto"
		if rules.Bypass.Match(name) {
			check.Bypass = "always"
		}
	}
	if by == byRules {
		check.By, check.Rule = s.matching(route, name)
	}
	if route == NameDirect && resolver {
		check.DNS = NameDirect
	}
	return check
}

// CheckBypassName is routes.check in the mode with no server: every name goes direct but a blocked one, its question
// goes to the service's own resolvers, and the rules read as in smart (the direct selection are the exceptions).
func (s *Store) CheckBypassName(name string) Check {
	rules := s.ActiveSiteRules()
	check := Check{Route: NameDirect, By: byMode, DNS: NameDirect, Bypass: "auto"}
	switch rules.ByName("smart", name) {
	case RuleBlock:
		check.Route, check.DNS, check.Bypass = NameBlock, NameVPN, "never"
	case RuleDirect:
		check.Bypass = "never"
	case RuleBypass:
		check.Bypass = "always"
	default:
		return check
	}
	check.By, check.Rule = s.matching(check.Route, name)
	return check
}

// matching names the entry of the side's selection that matched: a site entry first, else a collection.
func (s *Store) matching(route, name string) (by, rule string) {
	rules := s.GetRules()
	selection := rules.Direct
	switch route {
	case NameBlock:
		active := s.ActiveSiteRules() // ByName reads the panel's blocks first
		if domain := maxDomain(name); active.BlockMax && domain != "" {
			return "site", domain
		}
		if active.Ads.Match(name) {
			return "collection", adsList
		}
		selection = rules.Block
	case NameVPN:
		selection = rules.VPN
	}
	if by, rule := matchingIn(s, selection, name); by != "" {
		return by, rule
	}
	if route == NameDirect { // the direct selection did not have it: a name of the bypass selection (smart)
		if by, rule := matchingIn(s, rules.Bypass, name); by != "" {
			return by, rule
		}
	}
	return "site", "" // the lists changed between the decision and this look
}

func matchingIn(s *Store, selection Selection, name string) (by, rule string) {
	for _, site := range selection.Sites {
		if name == site || strings.HasSuffix(name, "."+site) {
			return "site", DisplaySite(site)
		}
	}
	for _, collection := range selection.Collections {
		if set, ok := s.siteSet(collection); ok && set.Match(name) {
			return "collection", collection
		}
	}
	return "", ""
}
