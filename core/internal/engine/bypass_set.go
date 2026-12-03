package engine

import "github.com/mistgate/mistgate-bypass/sets"

// bypassSet is the set of strategies in use. ponytail: the one built into the library; delivery of newer ones (signed
// files, the panel's seq) is a step of its own and swaps this for an atomic pointer.
var bypassSet = sets.Embedded

// ServiceDomains is the catalogue for geo.Store.SetServices: the domains of a service of the set, every part.
func ServiceDomains(id string) []string {
	for _, service := range bypassSet().Services {
		if service.ID != id {
			continue
		}
		var domains []string
		for _, part := range service.Parts {
			domains = append(domains, part.Domains...)
		}
		return domains
	}
	return nil
}
