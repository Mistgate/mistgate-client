package mirrors

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func testKeys(t *testing.T) (string, hpke.PrivateKey) {
	t.Helper()
	var v struct {
		Private string `json:"panel_private_key"`
		Key     string `json:"mirrors_key"`
	}
	b, e := os.ReadFile("testdata/mirrors-client-vectors.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(b, &v); e != nil {
		t.Fatal(e)
	}
	raw, e := base64.RawURLEncoding.DecodeString(v.Private)
	if e != nil {
		t.Fatal(e)
	}
	p, e := ecdh.X25519().NewPrivateKey(raw)
	if e != nil {
		t.Fatal(e)
	}
	k, e := hpke.NewDHKEMPrivateKey(p)
	if e != nil {
		t.Fatal(e)
	}
	return v.Key, k
}
func panelOpen(t *testing.T, r *http.Request, priv hpke.PrivateKey) ([]byte, []byte, []byte) {
	t.Helper()
	raw, e := io.ReadAll(r.Body)
	if e != nil || len(raw) < 32 {
		t.Fatalf("request: %v", e)
	}
	rec, e := hpke.NewRecipient(raw[:32], priv, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte("mg-client-sealed/1"))
	if e != nil {
		t.Fatal(e)
	}
	p, e := rec.Open(nil, raw[32:])
	if e != nil {
		t.Fatal(e)
	}
	k, e := rec.Export("mg-client-sealed/1 answer", 32)
	if e != nil {
		t.Fatal(e)
	}
	return raw, p, k
}
func testEncrypt(t *testing.T, key, plain []byte) []byte {
	t.Helper()
	b, e := aes.NewCipher(key)
	if e != nil {
		t.Fatal(e)
	}
	g, e := cipher.NewGCM(b)
	if e != nil {
		t.Fatal(e)
	}
	nonce := make([]byte, 12)
	return g.Seal(nonce, nonce, plain, nil)
}
func testPacked(t *testing.T, data []byte) []byte {
	t.Helper()
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	if _, e := w.Write(data); e != nil {
		t.Fatal(e)
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	p := make([]byte, 4)
	binary.BigEndian.PutUint32(p, uint32(z.Len()))
	return append(p, z.Bytes()...)
}
func panelAnswer(t *testing.T, key []byte, status int, headers map[string]string, body []byte) []byte {
	t.Helper()
	h, e := json.Marshal(struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
	}{status, headers})
	if e != nil {
		t.Fatal(e)
	}
	p := make([]byte, 4)
	binary.BigEndian.PutUint32(p, uint32(len(h)))
	p = append(p, h...)
	p = append(p, body...)
	return testEncrypt(t, key, testPacked(t, p))
}
func requestFor(key string, bases ...string) Request {
	return Request{List: &List{Key: key, Bases: bases}, Device: "device-secret", Header: http.Header{"X-Mistgate-Caps": {"mirrors=2"}, "If-None-Match": {"\"tag\""}, "User-Agent": {"device-agent"}}, Limit: 4 << 20, Client: &http.Client{Transport: &http.Transport{TLSClientConfig: testTLS()}}, Now: func() time.Time { return time.Unix(1800000000, 0) }}
}

func TestAnswerExamples(t *testing.T) {
	var data struct {
		Examples []struct {
			Name, From, Body string
			Status           int
			BodyBytes        int `json:"body_bytes"`
			Headers          map[string]string
			Expect           struct {
				Next   string
				Accept bool
				Error  string
			}
		}
	}
	b, e := os.ReadFile("testdata/mirrors-client-answers.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(b, &data); e != nil {
		t.Fatal(e)
	}
	if len(data.Examples) != 39 {
		t.Fatalf("examples: %d", len(data.Examples))
	}
	key, priv := testKeys(t)
	for _, ex := range data.Examples {
		t.Run(ex.Name, func(t *testing.T) {
			if ex.Expect.Next != "stop" && ex.Expect.Next != "mirrors" {
				t.Fatalf("unknown next %q", ex.Expect.Next)
			}
			body := []byte(ex.Body)
			if ex.BodyBytes > 0 {
				if ex.BodyBytes < len(body) {
					t.Fatal("invalid body_bytes")
				}
				body = append(body, bytes.Repeat([]byte(" "), ex.BodyBytes-len(body))...)
			}
			var v Verdict
			var stop bool
			switch ex.From {
			case "base":
				if len(body) <= 4<<20 {
					v = JudgeBase(Answer{Status: ex.Status, Body: body})
					stop = v.Panel
				}
			case "mirror":
				calls := 0
				second := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(502) }))
				defer second.Close()
				first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _, k := panelOpen(t, r, priv)
					_, _ = w.Write(panelAnswer(t, k, ex.Status, ex.Headers, body))
				}))
				defer first.Close()
				_, v, _ = new(Route).Ask(context.Background(), requestFor(key, first.URL, second.URL))
				stop = calls == 0
			default:
				t.Fatalf("unknown from %q", ex.From)
			}
			wantCode := ex.Expect.Error
			if wantCode == "fetch_failed" {
				wantCode = ""
			}
			wantAccept := ex.Expect.Accept
			if ex.From == "base" && ex.Expect.Error == "fetch_failed" {
				wantAccept = true
			}
			if stop != (ex.Expect.Next == "stop") || v.Accept != wantAccept || v.Code != wantCode {
				t.Errorf("stop=%v verdict=%+v; want next=%s accept=%v code=%q", stop, v, ex.Expect.Next, ex.Expect.Accept, ex.Expect.Error)
			}
		})
	}
}

func TestOpenAnswerMalformed(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	valid := testPacked(t, append([]byte{0, 0, 0, 2}, []byte("{}body")...))
	badlen := append([]byte(nil), valid...)
	binary.BigEndian.PutUint32(badlen, uint32(len(valid)))
	huge := append([]byte(nil), valid...)
	binary.BigEndian.PutUint32(huge, ^uint32(0))
	cases := []struct {
		name  string
		plain []byte
		limit int
		want  error
	}{
		{"gzip length", badlen, 100, errClosed}, {"gzip length overflow", huge, 100, errClosed},
		{"json length", testPacked(t, []byte{0, 0, 0, 9, '{', '}'}), 100, errClosed},
		{"gzip tail ignored", append(append([]byte(nil), valid...), 1, 2, 3), 100, nil},
		{"json length overflow", testPacked(t, []byte{255, 255, 255, 255, '{', '}'}), 100, errClosed},
		{"not json", testPacked(t, []byte{0, 0, 0, 1, '!'}), 100, errClosed},
		{"non-string header ignored", testPacked(t, append([]byte{0, 0, 0, 35}, []byte(`{"status":200,"headers":{"Etag":1}}`)...)), 100, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, e := openAnswer(key, testEncrypt(t, key, tc.plain), tc.limit)
			if e != tc.want {
				t.Errorf("error %v want %v", e, tc.want)
			}
		})
	}
	// A corrupt checksum encountered after the output limit must still report too large.
	p := testPacked(t, bytes.Repeat([]byte("x"), 1000))
	p[len(p)-1] ^= 1
	if _, e := openAnswer(key, testEncrypt(t, key, p), 32); e != errTooLarge {
		t.Errorf("broken after limit: %v", e)
	}
}

func TestRetryAfterTable(t *testing.T) {
	for _, tc := range []struct {
		s string
		d time.Duration
	}{{"", 0}, {"0", 0}, {"5", 5 * time.Second}, {"86400", 24 * time.Hour}, {"86401", 24 * time.Hour}, {strings.Repeat("9", 100), 24 * time.Hour}, {"-1", 0}, {"+1", 0}, {" 1", 0}, {"1.5", 0}, {"Wed, 21 Oct 2015 07:28:00 GMT", 0}} {
		t.Run(tc.s, func(t *testing.T) {
			if got := RetryAfter(http.Header{"Retry-After": {tc.s}}); got != tc.d {
				t.Errorf("got %v want %v", got, tc.d)
			}
		})
	}
}
func TestParseListTable(t *testing.T) {
	key, _ := testKeys(t)
	for _, tc := range []struct {
		name, raw string
		ok        bool
		bases     int
	}{{"absent", "", true, 0}, {"null", "null", true, 0}, {"bad json", "{", false, 0}, {"bad key", `{"key":"bad","bases":["https://a"]}`, false, 0}, {"valid", `{"key":"` + key + `","bases":["https://a/x","http://b","https://u:p@c","https://d?q=1","https://e#f"]}`, true, 1}, {"empty", `{"key":"` + key + `","bases":["http://a"]}`, true, 0}, {"maximum", `{"key":"` + key + `","bases":["https://1","https://2","https://3","https://4","https://5","https://6","https://7","https://8","https://9"]}`, true, 8}} {
		t.Run(tc.name, func(t *testing.T) {
			l, ok := ParseList(json.RawMessage(tc.raw))
			n := 0
			if l != nil {
				n = len(l.Bases)
			}
			if ok != tc.ok || n != tc.bases {
				t.Errorf("ok=%v bases=%d", ok, n)
			}
		})
	}
}

func TestJudgeBase(t *testing.T) {
	panel, accept := Verdict{Panel: true}, Verdict{Panel: true, Accept: true}
	long := strings.Repeat("a", 64)
	for _, tc := range []struct {
		status int
		body   string
		want   Verdict
	}{
		{304, "", panel}, {200, `{"v":1}`, accept}, {200, `{"V":1}`, Verdict{}}, {200, `{"v":1.0}`, Verdict{}}, {200, `{"v":"1"}`, Verdict{}},
		{200, `{"v":null}`, Verdict{}}, {200, `[1]`, Verdict{}}, {200, `{"v":1,"servers":"text"}`, accept},
		{400, `{"error":"` + long + `"}`, Verdict{Panel: true, Code: long}}, {400, `{"error":"` + long + `a"}`, Verdict{}},
		{400, `{"Error":"bad"}`, Verdict{}}, {302, `{"error":"bad"}`, Verdict{}}, {404, `{"error":"bad"}`, Verdict{}},
	} {
		if got := JudgeBase(Answer{Status: tc.status, Body: []byte(tc.body)}); got != tc.want {
			t.Errorf("%d %s: %+v", tc.status, tc.body, got)
		}
	}
}

// A request that already fills its last block gets no block of spaces.
func TestSealPadding(t *testing.T) {
	key, priv := testKeys(t)
	exact := 0
	for n := range 1024 {
		raw, _, err := seal(key, 1800000000, strings.Repeat("d", n), nil)
		if err != nil {
			t.Fatal(err)
		}
		rec, err := hpke.NewRecipient(raw[:32], priv, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte("mg-client-sealed/1"))
		if err != nil {
			t.Fatal(err)
		}
		plain, err := rec.Open(nil, raw[32:])
		if err != nil {
			t.Fatal(err)
		}
		if text := len(bytes.TrimRight(plain, " ")); text%1024 == 0 {
			exact++
			if text != len(plain) {
				t.Errorf("%d bytes padded to %d", text, len(plain))
			}
		}
	}
	if exact != 1 {
		t.Errorf("%d requests of a whole block", exact)
	}
}
