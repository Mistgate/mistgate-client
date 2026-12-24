package mirrors

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// Verdict describes whether an answer came from the panel and can be used.
type Verdict struct {
	Panel  bool
	Accept bool
	Code   string
}

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
var integerPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

func fields(a Answer) (map[string]json.RawMessage, string) {
	var m map[string]json.RawMessage
	if json.Unmarshal(a.Body, &m) != nil {
		return nil, ""
	}
	var code string
	if json.Unmarshal(m["error"], &code) != nil || !codePattern.MatchString(code) {
		code = ""
	}
	return m, code
}

func version(m map[string]json.RawMessage) (bool, bool) {
	raw := string(m["v"])
	if !integerPattern.MatchString(raw) {
		return false, false
	}
	return true, raw == "1"
}

// JudgeBase identifies panel answers from the base.
func JudgeBase(a Answer) Verdict {
	m, code := fields(a)
	if a.Status == 200 {
		if ok, one := version(m); ok {
			if one {
				return Verdict{Panel: true, Accept: true}
			}
			return Verdict{Panel: true, Code: "unsupported_format"}
		}
		return Verdict{}
	}
	if a.Status == 304 {
		return Verdict{Panel: true}
	}
	if a.Status >= 400 && a.Status < 500 && a.Status != 404 && code != "" {
		return Verdict{Panel: true, Code: code}
	}
	if a.Status >= 500 && a.Status < 600 && (code == "retry" || code == "internal") {
		return Verdict{Panel: true, Code: code}
	}
	return Verdict{}
}

// JudgeOpened judges an authenticated mirror answer.
func JudgeOpened(a Answer) Verdict {
	m, code := fields(a)
	if a.Status == 200 {
		if ok, one := version(m); ok && one {
			return Verdict{Panel: true, Accept: true}
		} else if ok {
			return Verdict{Panel: true, Code: "unsupported_format"}
		}
		return Verdict{Panel: true}
	}
	return Verdict{Panel: true, Code: code}
}

// RetryAfter reads the delay in seconds, capped at one day.
func RetryAfter(h http.Header) time.Duration {
	s := h.Get("Retry-After")
	if s == "" {
		return 0
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n > 86400 {
		return 24 * time.Hour
	}
	return time.Duration(n) * time.Second
}
