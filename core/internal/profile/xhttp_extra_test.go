package profile

import (
	"net/url"
	"reflect"
	"testing"
)

func xhttpLink(mode, extra string) (*VLESS, error) {
	return ParseVLESSLink("vless://8f3c1e2a-6b7d-4c9e-a1b2-3c4d5e6f7a8b@edge.example.net:443?type=xhttp&security=tls&mode=" + mode + "&extra=" + url.QueryEscape(extra))
}

func TestWhatTheServerWantsOfXHTTPIsRead(t *testing.T) {
	for extra, want := range map[string]XHTTPExtra{
		`{}`: {},
		`{"headers":{"X-Token":"a b"},"noGRPCHeader":true}`:          {Headers: map[string]string{"X-Token": "a b"}, NoGRPCHeader: true},
		`{"xPaddingKey":"k","xPaddingPlacement":"?"}`:                {}, // means nothing without the mode
		`{"uplinkHTTPMethod":"put"}`:                                 {UplinkMethod: "PUT"},
		`{"uplinkHTTPMethod":"GET"}`:                                 {UplinkMethod: "GET"},
		`{"sessionIDPlacement":"header","sessionIDKey":"S"}`:         {SessionPlacement: "header", SessionKey: "S"},
		`{"sessionPlacement":"cookie","sessionKey":"s"}`:             {SessionPlacement: "cookie", SessionKey: "s"},
		`{"seqPlacement":"query","seqKey":"n"}`:                      {SeqPlacement: "query", SeqKey: "n"},
		`{"uplinkDataPlacement":"header","uplinkDataKey":"D"}`:       {DataPlacement: "header", DataKey: "D"},
		`{"uplinkChunkSize":2048,"scMaxEachPostBytes":"60000-5000"}`: {ChunkSize: [2]int32{2048, 2048}, MaxEachPostBytes: [2]int32{5000, 60000}},
		`{"scMaxEachPostBytes":0,"downloadSettings":{"address":"x"},"scMinPostsIntervalMs":"30","sessionIDTable":"hex"}`: {},
		`{"xPaddingObfsMode":true,"xPaddingKey":"k","xPaddingHeader":"H","xPaddingPlacement":"header","xPaddingMethod":"tokenish"}`: {
			PaddingObfs: true, PaddingKey: "k", PaddingHeader: "H", PaddingPlacement: "header", PaddingMethod: "tokenish"},
	} {
		got, err := xhttpLink("packet-up", extra)
		if err != nil {
			t.Errorf("%s: %v", extra, err)
		} else if !reflect.DeepEqual(*got.XHTTP, want) {
			t.Errorf("%s: %+v, want %+v", extra, *got.XHTTP, want)
		}
	}
}

// A server that wants what this build cannot do would not answer: the link is refused, with a reason that is known already.
func TestWhatCannotBeCarriedIsRefused(t *testing.T) {
	for _, extra := range []string{
		`{"xPaddingObfsMode":true,"xPaddingPlacement":"body"}`, `{"xPaddingObfsMode":true,"xPaddingMethod":"new"}`, `{"sessionIDPlacement":"body"}`,
		`{"seqPlacement":"trailer"}`, `{"uplinkDataPlacement":"query"}`, `{"uplinkHTTPMethod":"CONNECT"}`, `{"headers":{"Host":"a"}}`,
		`{"headers":{"A":"b\r\nC: d"}}`, `{"headers":{"A b":"c"}}`, `{"sessionIDPlacement":"header","sessionIDKey":"a\nb"}`, `{"scMaxEachPostBytes":"0-9"}`,
		`{"scMaxEachPostBytes":-1}`, `{"uplinkChunkSize":"many"}`, `{"sessionIDPlacement":{"a":1}}`,
	} {
		if got, err := xhttpLink("packet-up", extra); got != nil || VLESSReason(err) != ReasonTransport {
			t.Errorf("%s: %v, %v", extra, got, err)
		}
	}
	for _, extra := range []string{`{"uplinkDataPlacement":"cookie"}`, `{"uplinkHTTPMethod":"GET"}`} { // with packets only
		if _, err := xhttpLink("stream-up", extra); err == nil {
			t.Errorf("%s with stream-up", extra)
		}
	}
	for _, extra := range []string{"", "null", "[1]", "{", `"x"`} { // said nothing before, and says nothing now
		if _, err := xhttpLink("auto", extra); err != nil {
			t.Errorf("%q: %v", extra, err)
		}
	}
}

func TestPortLists(t *testing.T) {
	for raw, want := range map[string]struct {
		port  uint16
		ports string
	}{
		"hy2://a@h.test:123,5000-6000":                 {123, "5000-6000"}, // as it was
		"hy2://a@h.test:443,8443":                      {443, "443,8443"},
		"hy2://a@h.test:1234,5000-6000,7044,8000-9000": {1234, "1234,5000-6000,7044,8000-9000"},
		"hy2://a@h.test:1000-2000,3000-4000":           {1000, "1000-2000,3000-4000"},
		"hy2://a@h.test:443?mport=1000-2000,3000":      {443, "1000-2000,3000"},
		"hy2://a@[2001:db8::1]:1000-2000,3000":         {1000, "1000-2000,3000"},
	} {
		if got, err := ParseHy2(raw); err != nil || got.Port != want.port || got.Ports != want.ports {
			t.Errorf("%s: %+v, %v", raw, got, err)
		}
	}
	for _, list := range []string{"", ",", "1,", "0", "0-5", "5-1", "1-70000", "1-2-3", "a", "443,b", "all", "*"} {
		if got, _, err := PortList(list); err == nil {
			t.Errorf("%q is a list: %q", list, got)
		}
	}
}
