package profile

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
)

// XHTTPExtra is what a server may want of xhttp requests beside the path, host, mode and padding length: with another
// value on its side it answers 400, 413 or not at all. The names are Xray's. An empty value is the default.
type XHTTPExtra struct {
	Headers      map[string]string // what a CDN or a proxy before the server may ask for
	NoGRPCHeader bool

	PaddingObfs                                                bool // the four after it mean something only with it
	PaddingKey, PaddingHeader, PaddingPlacement, PaddingMethod string

	UplinkMethod                 string // "": POST
	SessionPlacement, SessionKey string
	SeqPlacement, SeqKey         string
	DataPlacement, DataKey       string
	ChunkSize, MaxEachPostBytes  [2]int32
}

// SetXHTTPExtra reads Xray's "extra" of an xhttp link. A place that this build does not know is refused: the server would
// not find there what it looks for. What the server does not depend on is left out when it cannot be used.
func (p *VLESS) SetXHTTPExtra(raw []byte) error {
	var e struct {
		Headers             json.RawMessage `json:"headers"`
		XPaddingBytes       looseText       `json:"xPaddingBytes"` // already read of a link
		NoGRPCHeader        looseText       `json:"noGRPCHeader"`
		XPaddingObfsMode    looseText       `json:"xPaddingObfsMode"`
		XPaddingKey         looseText       `json:"xPaddingKey"`
		XPaddingHeader      looseText       `json:"xPaddingHeader"`
		XPaddingPlacement   looseText       `json:"xPaddingPlacement"`
		XPaddingMethod      looseText       `json:"xPaddingMethod"`
		UplinkHTTPMethod    looseText       `json:"uplinkHTTPMethod"`
		SessionIDPlacement  looseText       `json:"sessionIDPlacement"`
		SessionIDKey        looseText       `json:"sessionIDKey"`
		SessionPlacement    looseText       `json:"sessionPlacement"` // the two names of older versions, and of Mihomo
		SessionKey          looseText       `json:"sessionKey"`
		SeqPlacement        looseText       `json:"seqPlacement"`
		SeqKey              looseText       `json:"seqKey"`
		UplinkDataPlacement looseText       `json:"uplinkDataPlacement"`
		UplinkDataKey       looseText       `json:"uplinkDataKey"`
		UplinkChunkSize     looseText       `json:"uplinkChunkSize"`
		ScMaxEachPostBytes  looseText       `json:"scMaxEachPostBytes"`
	}
	bad := refuse(ReasonTransport, "unsupported VLESS xhttp settings")
	if json.Unmarshal(raw, &e) != nil {
		return bad
	}
	out := XHTTPExtra{
		NoGRPCHeader: e.NoGRPCHeader.on(), UplinkMethod: strings.ToUpper(string(e.UplinkHTTPMethod)),
		SessionPlacement: string(cmp.Or(e.SessionIDPlacement, e.SessionPlacement)), SeqPlacement: string(e.SeqPlacement), DataPlacement: string(e.UplinkDataPlacement),
	}
	if e.XPaddingObfsMode.on() {
		out.PaddingObfs, out.PaddingKey, out.PaddingHeader = true, string(e.XPaddingKey), string(e.XPaddingHeader)
		out.PaddingPlacement, out.PaddingMethod = string(e.XPaddingPlacement), string(e.XPaddingMethod)
	}
	if !oneOf(out.SessionPlacement, "", "path") {
		out.SessionKey = string(cmp.Or(e.SessionIDKey, e.SessionKey))
	}
	if !oneOf(out.SeqPlacement, "", "path") {
		out.SeqKey = string(e.SeqKey)
	}
	if key := string(e.UplinkDataKey); oneOf(out.DataPlacement, "cookie", "header") || oneOf(out.DataPlacement, "", "auto") && validToken(key) {
		out.DataKey = key
	}
	if size, ok := sizeRange(e.XPaddingBytes); ok && size[1] <= 65535 && p.XPadding == [2]int32{} {
		p.XPadding = size
	}
	packets := p.Mode == "packet-up"
	if !validToken(out.UplinkMethod) || out.UplinkMethod == "CONNECT" || !packets && oneOf(out.UplinkMethod, "GET", "HEAD") {
		out.UplinkMethod = "" // it cannot be sent; Xray's server does not look at it, but for GET, which is for packets only
	}
	var ok bool
	if out.MaxEachPostBytes, ok = sizeRange(e.ScMaxEachPostBytes); !ok && !oneOf(p.Mode, "stream-up", "stream-one") { // those two make no posts
		return bad
	}
	out.ChunkSize, _ = sizeRange(e.UplinkChunkSize) // the server takes any
	if !oneOf(out.PaddingPlacement, "", "cookie", "header", "query", "queryInHeader") || !oneOf(out.PaddingMethod, "", "repeat-x", "tokenish") ||
		!oneOf(out.SessionPlacement, "", "path", "cookie", "header", "query") || !oneOf(out.SeqPlacement, "", "path", "cookie", "header", "query") ||
		!oneOf(out.DataPlacement, "", "auto", "body") && !(packets && oneOf(out.DataPlacement, "cookie", "header")) {
		return bad
	}
	for _, name := range []string{out.PaddingKey, out.PaddingHeader, out.SessionKey, out.SeqKey, out.DataKey} {
		if name != "" && !validToken(name) {
			return bad
		}
	}
	var headers map[string]looseText // left out when it is something else, as an empty list for no headers
	_ = json.Unmarshal(e.Headers, &headers)
	for name, value := range headers { // the host has its own field; what cannot be sent, no server waits for
		if validToken(name) && !oneOf(strings.ToLower(name), "host", "connection", "upgrade", "transfer-encoding") && !strings.ContainsFunc(string(value), func(r rune) bool { return r < ' ' || r == 0x7f }) {
			if out.Headers == nil {
				out.Headers = make(map[string]string)
			}
			out.Headers[name] = string(value)
		}
	}
	p.XHTTP = &out
	return nil
}

// looseText is a text, a number or a flag: YAML gives 1 and true for what is meant as text. A list or an object is kept as
// a text that no setting can have.
type looseText string

func (l *looseText) UnmarshalJSON(raw []byte) error {
	var text string
	switch {
	case raw[0] == '"':
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
	case raw[0] == '{' || raw[0] == '[':
		text = "\x00"
	case string(raw) != "null":
		text = string(raw)
	}
	*l = looseText(strings.Trim(text, " \t"))
	return nil
}

func (l looseText) on() bool { return oneOf(strings.ToLower(string(l)), "true", "1") }

func oneOf(value string, allowed ...string) bool {
	for _, a := range allowed {
		if value == a {
			return true
		}
	}
	return false
}

// sizeRange reads a number or "from-to" in either order. Nothing and 0 are the default.
func sizeRange(value looseText) ([2]int32, bool) {
	text := strings.ReplaceAll(string(value), " ", "")
	if text == "" {
		return [2]int32{}, true
	}
	from, to, isRange := strings.Cut(text, "-")
	if !isRange {
		to = from
	}
	low, err1 := strconv.ParseInt(from, 10, 32)
	high, err2 := strconv.ParseInt(to, 10, 32)
	if err1 != nil || err2 != nil || low < 0 || high < 0 || (low == 0) != (high == 0) {
		return [2]int32{}, false
	}
	low, high = min(low, high), max(low, high)
	return [2]int32{int32(low), int32(high)}, true
}

// validToken is a name that may stand as a header, a cookie or a query key.
func validToken(value string) bool {
	if value == "" || len(value) > 256 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0) {
			return false
		}
	}
	return true
}
