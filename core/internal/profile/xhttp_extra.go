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

// SetXHTTPExtra reads Xray's "extra" of an xhttp link. What this build cannot carry is refused: the server would not answer.
func (p *VLESS) SetXHTTPExtra(raw []byte) error {
	var e struct {
		Headers             map[string]string `json:"headers"`
		NoGRPCHeader        bool              `json:"noGRPCHeader"`
		XPaddingObfsMode    bool              `json:"xPaddingObfsMode"`
		XPaddingKey         string            `json:"xPaddingKey"`
		XPaddingHeader      string            `json:"xPaddingHeader"`
		XPaddingPlacement   string            `json:"xPaddingPlacement"`
		XPaddingMethod      string            `json:"xPaddingMethod"`
		UplinkHTTPMethod    string            `json:"uplinkHTTPMethod"`
		SessionIDPlacement  string            `json:"sessionIDPlacement"`
		SessionIDKey        string            `json:"sessionIDKey"`
		SessionPlacement    string            `json:"sessionPlacement"` // the two names of older versions, and of Mihomo
		SessionKey          string            `json:"sessionKey"`
		SeqPlacement        string            `json:"seqPlacement"`
		SeqKey              string            `json:"seqKey"`
		UplinkDataPlacement string            `json:"uplinkDataPlacement"`
		UplinkDataKey       string            `json:"uplinkDataKey"`
		UplinkChunkSize     json.RawMessage   `json:"uplinkChunkSize"`
		ScMaxEachPostBytes  json.RawMessage   `json:"scMaxEachPostBytes"`
	}
	bad := refuse(ReasonTransport, "unsupported VLESS xhttp settings")
	if json.Unmarshal(raw, &e) != nil {
		return bad
	}
	out := XHTTPExtra{
		Headers: e.Headers, NoGRPCHeader: e.NoGRPCHeader, UplinkMethod: strings.ToUpper(e.UplinkHTTPMethod),
		SessionPlacement: cmp.Or(e.SessionIDPlacement, e.SessionPlacement), SessionKey: cmp.Or(e.SessionIDKey, e.SessionKey),
		SeqPlacement: e.SeqPlacement, SeqKey: e.SeqKey, DataPlacement: e.UplinkDataPlacement, DataKey: e.UplinkDataKey,
	}
	if e.XPaddingObfsMode {
		out.PaddingObfs, out.PaddingKey, out.PaddingHeader = true, e.XPaddingKey, e.XPaddingHeader
		out.PaddingPlacement, out.PaddingMethod = e.XPaddingPlacement, e.XPaddingMethod
	}
	var ok1, ok2 bool
	out.ChunkSize, ok1 = sizeRange(e.UplinkChunkSize)
	out.MaxEachPostBytes, ok2 = sizeRange(e.ScMaxEachPostBytes)
	packets := p.Mode == "packet-up"
	if !ok1 || !ok2 || len(out.Headers) > 32 ||
		!oneOf(out.PaddingPlacement, "", "cookie", "header", "query", "queryInHeader") || !oneOf(out.PaddingMethod, "", "repeat-x", "tokenish") ||
		!oneOf(out.SessionPlacement, "", "path", "cookie", "header", "query") || !oneOf(out.SeqPlacement, "", "path", "cookie", "header", "query") ||
		!(oneOf(out.DataPlacement, "", "auto", "body") || packets && oneOf(out.DataPlacement, "cookie", "header")) ||
		!(oneOf(out.UplinkMethod, "", "POST", "PUT", "PATCH", "DELETE") || packets && out.UplinkMethod == "GET") {
		return bad
	}
	for _, name := range []string{out.PaddingKey, out.PaddingHeader, out.SessionKey, out.SeqKey, out.DataKey} {
		if name != "" && !validToken(name) {
			return bad
		}
	}
	for name, value := range out.Headers {
		if !validToken(name) || strings.EqualFold(name, "host") || len(value) > 8<<10 || strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			return bad
		}
	}
	p.XHTTP = &out
	return nil
}

func oneOf(value string, allowed ...string) bool {
	for _, a := range allowed {
		if value == a {
			return true
		}
	}
	return false
}

// sizeRange reads a number or "from-to" in either order, as text or not. Nothing and 0 are the default.
func sizeRange(raw json.RawMessage) ([2]int32, bool) {
	text := strings.Trim(string(raw), `"`)
	if text == "" || text == "null" {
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
	if value == "" || len(value) > 64 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.", c) >= 0) {
			return false
		}
	}
	return true
}
