package engine

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"
	"sync"
)

// flows.now (docs/ipc.md, "What is going on now"): the programs with open connections and the way those go.

// The ways of a connection.
const (
	liveVPN    = "vpn"
	liveDirect = "direct"
	liveBypass = "bypass"
)

// liveMost bounds the programs of one answer.
const liveMost = 100

// LiveApp is one program of the answer; an empty path and name stand for every connection whose program is not known.
type LiveApp struct {
	Path   string `json:"path"` // lower case, as the program rules have it
	Name   string `json:"name"`
	VPN    int    `json:"vpn"`
	Direct int    `json:"direct"`
	Bypass int    `json:"bypass"`
}

// LiveResult is the answer of flows.now. Source: "tunnel", "system" or "none".
type LiveResult struct {
	Source string    `json:"source"`
	Apps   []LiveApp `json:"apps"`
}

// LiveSource says what the answer is counted from. up: there is a tunnel that takes the PC's traffic, whatever the session
// calls its state (it is being checked, or is lost and not taken down yet); closed: the protection keeps the internet shut.
func LiveSource(state string, up, closed bool) string {
	switch {
	case up:
		return "tunnel"
	case state == "connected" || closed:
		return "none"
	}
	return "system" // off, a pause, between two attempts with no kill switch: the internet is open and goes past us
}

// liveFlow is all the bridge notes of an open flow: no destination, no name.
type liveFlow struct {
	source netip.AddrPort // the program's socket: its owner is looked for only when somebody asks
	udp    bool
	route  string
}

// liveSet is the open TCP flows of a bridge (the UDP ones are in its own flows).
type liveSet struct {
	mu   sync.Mutex
	open map[*liveFlow]struct{}
}

// add notes a flow until end is called.
func (s *liveSet) add(flow liveFlow) (end func()) {
	f := &flow
	s.mu.Lock()
	if s.open == nil {
		s.open = make(map[*liveFlow]struct{})
	}
	s.open[f] = struct{}{}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.open, f)
		s.mu.Unlock()
	}
}

func (s *liveSet) list() []liveFlow {
	s.mu.Lock()
	defer s.mu.Unlock()
	flows := make([]liveFlow, 0, len(s.open))
	for f := range s.open {
		flows = append(flows, *f)
	}
	return flows
}

// liveCount is the connections by program path.
type liveCount map[string]*LiveApp

func (c liveCount) add(path, route string) {
	app := c[path]
	if app == nil {
		app = &LiveApp{Path: path}
		c[path] = app
	}
	switch route {
	case liveVPN:
		app.VPN++
	case liveDirect:
		app.Direct++
	case liveBypass:
		app.Bypass++
	}
}

// apps is the answer's list: the most connections first, then by name, the unknown ones last. Past liveMost the smallest
// known programs are left out, never the unknown row.
func (c liveCount) apps(name func(path string) string) []LiveApp {
	list := make([]LiveApp, 0, len(c))
	for path, app := range c {
		if path != "" {
			app.Name = name(path)
		}
		list = append(list, *app)
	}
	total := func(a LiveApp) int { return a.VPN + a.Direct + a.Bypass }
	slices.SortFunc(list, func(a, b LiveApp) int {
		if (a.Path == "") != (b.Path == "") {
			if a.Path == "" {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(total(b), total(a)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Path, b.Path))
	})
	if len(list) > liveMost {
		last := list[len(list)-1]
		list = list[:liveMost]
		if last.Path == "" {
			list[liveMost-1] = last
		}
	}
	return list
}
