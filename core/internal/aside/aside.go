// Package aside keeps a file that could not be read whole, before it is written over.
package aside

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// names are the copies of one file, in the order they are taken. The first two stay as they are and only the last is
// written over: a machine whose fault comes back at every start would otherwise lose the one copy that is worth having.
var names = []string{".bad", ".bad2", ".bad3"}

// Keep copies "x.json", as it is on the disk now, to "x.bad" beside it. A content that is kept already is not kept twice,
// and no file is nothing to keep.
func Keep(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("cannot read the damaged file")
	}
	base := strings.TrimSuffix(path, filepath.Ext(path))
	to := ""
	for _, name := range names {
		kept, err := os.ReadFile(base + name)
		if err == nil && bytes.Equal(kept, data) {
			return nil
		}
		if errors.Is(err, os.ErrNotExist) && to == "" {
			to = base + name
		}
	}
	if to == "" {
		to = base + names[len(names)-1]
	}
	file, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return errors.New("cannot keep the damaged file")
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return errors.New("cannot keep the damaged file")
	}
	return nil
}
