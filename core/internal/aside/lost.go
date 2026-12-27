package aside

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// The mark "x.lost" beside "x.json" says what the damage of the file cost and whether the person knows of it, so that it
// is told once, and is not forgotten when the service starts again before it was told. It holds one of these words and
// the sha256 of the damaged content.
const (
	markAll  = "all"
	markPart = "part"
	markSeen = "seen"
)

// Loss is what a store has to tell the person of its damaged file.
type Loss struct {
	Word string // "all" or "part"; "": nothing to tell
	path string // of the file
	mark string // and of its mark
	sum  string // of the damaged content
}

// Note is called by a store as it opens. lost says what the damage of data took, "all" or "part"; it is "" for a file
// that is whole or not there.
func Note(path string, data []byte, lost string) Loss {
	l := Loss{path: path, mark: strings.TrimSuffix(path, filepath.Ext(path)) + ".lost"}
	word, sum := readMark(l.mark)
	if lost == "" {
		if word != markSeen {
			l.Word, l.sum = word, sum
		} else if err := os.Remove(l.mark); err != nil { // the next damage is told of, though it may look the same
			slog.Warn("the mark of a damaged file could not be removed", "error", err)
		}
		return l
	}
	l.sum = fingerprint(data)
	if word == markSeen && sum == l.sum {
		return l
	}
	l.Word = lost
	if word == markAll {
		l.Word = markAll // what was not told yet does not get smaller
	}
	if err := l.write(l.Word); err != nil {
		slog.Warn("the loss in a damaged file could not be noted", "error", err)
	}
	return l
}

// Seen notes that the person knows. The fingerprint stays while the file is as it was, so that it is not told of again.
// Over a file that was written since, it would only hide the next damage of the same look: an empty file, or zeros.
func (l *Loss) Seen() error {
	if l.Word == "" {
		return nil
	}
	var err error
	if data, readErr := Read(l.path); readErr == nil && fingerprint(data) == l.sum {
		err = l.write(markSeen)
	} else if err = os.Remove(l.mark); errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return errors.New("cannot note that the loss was seen")
	}
	l.Word = ""
	return nil
}

// Rewritten is called once the damaged file has been written over: what the person has seen is of the file before.
func (l *Loss) Rewritten() {
	if l.Word == "" {
		_ = os.Remove(l.mark) // the next start tries again
	}
}

func fingerprint(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (l *Loss) write(word string) error {
	return write(l.mark, []byte(word+" "+l.sum+"\n"))
}

// readMark gives "" for no mark. One that cannot be read or makes no sense counts as "all".
func readMark(path string) (word, sum string) {
	data, err := Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", ""
	}
	fields := strings.Fields(string(data))
	if err != nil || len(fields) == 0 || fields[0] != markAll && fields[0] != markPart && fields[0] != markSeen {
		return markAll, ""
	}
	if len(fields) > 1 {
		sum = fields[1]
	}
	return fields[0], sum
}
