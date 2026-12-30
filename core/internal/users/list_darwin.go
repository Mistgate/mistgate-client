package users

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// ReadUIDs loads the list of the allowed accounts. A missing file is an empty list; a line that names no person's
// account is passed over, and a file without a single account is a damaged one: nobody writes an empty list.
func ReadUIDs(directory string) ([]uint32, error) {
	lines, err := readLines(directory)
	if err != nil {
		return nil, err
	}
	var uids []uint32
	for _, line := range lines {
		if uid, ok := ParseUID(strings.TrimSpace(line)); ok && !slices.Contains(uids, uid) {
			uids = append(uids, uid)
		}
	}
	if len(uids) == 0 && lines != nil {
		return nil, errors.New("the list of accounts is damaged")
	}
	return uids, nil
}

// ChangeUIDs is the one way to change the list: the service and `allow` are two processes, and one must not write over what
// the other has just added. It returns the list as it is then.
func ChangeUIDs(directory string, change func([]uint32) []uint32) ([]uint32, error) {
	lock, err := os.OpenFile(filepath.Join(directory, fileName+".lock"), os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return nil, err
	}
	uids, err := ReadUIDs(directory)
	if err != nil {
		return nil, err
	}
	changed := change(slices.Clone(uids))
	if slices.Equal(changed, uids) {
		return uids, nil
	}
	return changed, writeUIDs(directory, changed)
}

// writeUIDs replaces the list atomically. The file is its owner's alone (0600).
func writeUIDs(directory string, uids []uint32) error {
	lines := make([]string, 0, len(uids))
	for _, uid := range uids {
		lines = append(lines, strconv.FormatUint(uint64(uid), 10))
	}
	return writeLines(directory, lines)
}
