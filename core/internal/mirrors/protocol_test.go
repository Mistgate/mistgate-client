package mirrors

import (
	"bytes"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

func TestVectors(t *testing.T) {
	var v struct {
		Private   string `json:"panel_private_key"`
		Key       string `json:"mirrors_key"`
		AnswerKey string `json:"answer_key"`
		Request   string `json:"request"`
		Plain     string `json:"request_plaintext"`
		Answers   []struct {
			Name, Answer, Body string
			Opens              bool
			Status             int
			Headers            map[string]string
		} `json:"answers"`
	}
	data, err := os.ReadFile("testdata/mirrors-client-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	decode := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	priv, err := ecdh.X25519().NewPrivateKey(decode(v.Private))
	if err != nil {
		t.Fatal(err)
	}
	pk, err := hpke.NewDHKEMPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	open := func(raw []byte) ([]byte, []byte) {
		rec, err := hpke.NewRecipient(raw[:32], pk, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte("mg-client-sealed/1"))
		if err != nil {
			t.Fatal(err)
		}
		plain, err := rec.Open(nil, raw[32:])
		if err != nil {
			t.Fatal(err)
		}
		key, err := rec.Export("mg-client-sealed/1 answer", 32)
		if err != nil {
			t.Fatal(err)
		}
		return plain, key
	}
	plain, key := open(decode(v.Request))
	if !bytes.Equal(bytes.TrimSpace(plain), []byte(v.Plain)) || !bytes.Equal(key, decode(v.AnswerKey)) {
		t.Fatal("request vector mismatch")
	}
	for _, a := range v.Answers {
		t.Run(a.Name, func(t *testing.T) {
			raw := decode(a.Answer)
			got, err := openAnswer(key, raw, 4<<20)
			if (err == nil) != a.Opens {
				t.Fatalf("opens=%v: %v", a.Opens, err)
			}
			if err == nil {
				if got.Status != a.Status || string(got.Body) != a.Body {
					t.Fatalf("answer mismatch: %d %q", got.Status, got.Body)
				}
				for k, value := range a.Headers {
					if got.Header.Get(k) != value {
						t.Fatalf("header %s", k)
					}
				}
				for i := range raw {
					if _, err := openAnswer(key, raw[:i], 4<<20); err == nil {
						t.Fatalf("truncation %d opened", i)
					}
				}
			}
		})
	}
	a, ak, err := seal(v.Key, 1782000000, "device", http.Header{"User-Agent": {"Mistgate/test"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := seal(v.Key, 1782000000, "device", nil)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, b) {
		t.Fatal("repeated seal")
	}
	plain, key = open(a)
	if len(plain)%1024 != 0 || !bytes.Equal(ak, key) {
		t.Fatal("sealed request mismatch")
	}
}
