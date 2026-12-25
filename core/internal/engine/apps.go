package engine

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/mistgate/mistgate-client/core/internal/geo"
)

// AppInfo is one row of the window's list of programs (apps.list).
type AppInfo struct {
	Path    string `json:"path"` // lower case, backslashes: the form the rules store
	Name    string `json:"name"`
	File    string `json:"file,omitempty"` // the exe that is there now, when an update has moved it from Path
	Running bool   `json:"running"`
}

const maxAppRows = 300

// mergeApps joins the running programs with the ones the rules name, so a chosen program that is not running stays in the
// list; one that an update has moved to another folder is the same program (geo.AppKey). Running ones come first, then by name. Past the cap the unnamed running programs go first: a program the user
// chose must not fall out of the list. nameOf gives the name of a program that is not running.
func mergeApps(running []AppInfo, named []string, nameOf func(string) string) []AppInfo {
	rows := make([]AppInfo, 0, len(running)+len(named))
	chosen := make(map[string]struct{}, len(named))
	stored := make(map[string][]string, len(named)) // by key; two when the two lists name different versions
	for _, p := range named {
		if _, dup := chosen[p]; !dup {
			chosen[p] = struct{}{}
			key := geo.AppKey(p)
			stored[key] = append(stored[key], p)
		}
	}
	seen := make(map[string]struct{}, len(running)+len(named))
	for _, app := range running {
		key := geo.AppKey(app.Path)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if len(stored[key]) == 0 {
			rows = append(rows, app)
		}
		for _, p := range stored[key] { // under the path the rule has, so that the window finds it chosen
			row := app
			if row.Path = p; p != app.Path {
				row.File = app.Path
			}
			rows = append(rows, row)
		}
	}
	for key, paths := range stored {
		if _, dup := seen[key]; !dup {
			for _, p := range paths {
				rows = append(rows, AppInfo{Path: p, Name: nameOf(p)})
			}
		}
	}
	slices.SortFunc(rows, func(a, b AppInfo) int {
		if a.Running != b.Running {
			if a.Running {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.Path, b.Path)
	})
	if drop := len(rows) - maxAppRows; drop > 0 {
		kept := rows[:0]
		for i := len(rows) - 1; i >= 0; i-- { // the tail of the sort goes first
			if _, ok := chosen[rows[i].Path]; !ok && drop > 0 {
				rows[i].Path = ""
				drop--
			}
		}
		for _, row := range rows {
			if row.Path != "" {
				kept = append(kept, row)
			}
		}
		rows = kept[:min(len(kept), maxAppRows)]
	}
	return rows
}

// baseName is the file name of a Windows path without its extension.
func baseName(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	return strings.TrimSuffix(path.Base(p), path.Ext(p))
}
