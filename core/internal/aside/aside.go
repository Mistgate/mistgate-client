// Package aside keeps a file that could not be read whole, before it is written over, and notes what the damage cost
// until the person knows of it.
package aside

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var pause = time.Sleep // the tests' own

// Read is os.ReadFile that tries three times more: another program may hold the file for a moment. That there is no file
// is said at once.
func Read(path string) (data []byte, err error) {
	err = again(func() error {
		data, err = os.ReadFile(path)
		return err
	})
	return data, err
}

// Replace is os.Rename that tries three times more: Windows does not put a file in the place of one that an antivirus or a
// backup holds, and what the person has just changed would not be saved.
func Replace(from, to string) error {
	return again(func() error { return os.Rename(from, to) })
}

func again(do func() error) error {
	err := do()
	for try := 0; try < 3 && err != nil && !errors.Is(err, os.ErrNotExist); try++ {
		pause(200 * time.Millisecond)
		err = do()
	}
	return err
}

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
	if write(to, data) != nil {
		return errors.New("cannot keep the damaged file")
	}
	return nil
}

// write puts data at path whole or not at all, under another name until it is on the disk: half a copy would hold the
// place of a good one for ever.
func write(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".aside-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return Replace(temp.Name(), path)
}
