package users

import (
	"errors"
	"slices"
	"strconv"
	"strings"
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

// WriteUIDs replaces the list atomically. The file is its owner's alone (0600).
func WriteUIDs(directory string, uids []uint32) error {
	lines := make([]string, 0, len(uids))
	for _, uid := range uids {
		lines = append(lines, strconv.FormatUint(uint64(uid), 10))
	}
	return writeLines(directory, lines)
}
