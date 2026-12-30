// Package mirrors implements the sealed subscription mirror protocol.
package mirrors

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	// BaseWait is the normal base request timeout.
	BaseWait = 15 * time.Second
	// BaseWaitBlocked shortens base requests after a mirror works.
	BaseWaitBlocked = 5 * time.Second
	// OneWait limits a single mirror request.
	OneWait = 10 * time.Second
	// TotalWait limits the whole sync operation.
	TotalWait = 40 * time.Second
)

var errClosed = errors.New("closed answer")
var errTooLarge = errors.New("answer too large")

// List holds the panel key and its mirror bases.
type List struct {
	Key   string   `json:"key"`
	Bases []string `json:"bases"`
}

// ParseList validates a panel mirror list.
func ParseList(raw json.RawMessage) (*List, bool) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, true
	}
	var l List
	if json.Unmarshal(raw, &l) != nil {
		return nil, false
	}
	k, err := base64.RawURLEncoding.DecodeString(l.Key)
	if err != nil || len(k) != 32 {
		return nil, false
	}
	bases := make([]string, 0, 8)
	for _, b := range l.Bases {
		u, err := url.Parse(b)
		if err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" {
			bases = append(bases, b)
			if len(bases) == 8 {
				break
			}
		}
	}
	if len(bases) == 0 {
		return nil, true
	}
	l.Bases = bases
	return &l, true
}

// Answer is an opened panel response.
type Answer struct {
	Status int
	Header http.Header
	Body   []byte
}

func seal(key string, now int64, device string, header http.Header) ([]byte, []byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil {
		return nil, nil, err
	}
	pub, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return nil, nil, err
	}
	pk, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return nil, nil, err
	}
	inside := struct {
		Time    int64             `json:"time"`
		Key     string            `json:"key"`
		Headers map[string]string `json:"headers"`
	}{now, device, map[string]string{}}
	for k, v := range header {
		if len(v) > 0 {
			inside.Headers[k] = v[0]
		}
	}
	plain, err := json.Marshal(inside)
	if err != nil {
		return nil, nil, err
	}
	plain = append(plain, bytes.Repeat([]byte(" "), (1024-len(plain)%1024)%1024)...)
	if len(plain)+32+16 > 16*1024 {
		return nil, nil, errors.New("request too large")
	}
	enc, sender, err := hpke.NewSender(pk, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte("mg-client-sealed/1"))
	if err != nil {
		return nil, nil, err
	}
	ct, err := sender.Seal(nil, plain)
	if err != nil {
		return nil, nil, err
	}
	k, err := sender.Export("mg-client-sealed/1 answer", 32)
	if err != nil {
		return nil, nil, err
	}
	return append(enc, ct...), k, nil
}

func openAnswer(key, raw []byte, limit int) (Answer, error) {
	if len(key) != 32 || len(raw) < 28 || limit < 0 {
		return Answer{}, errClosed
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return Answer{}, errClosed
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return Answer{}, errClosed
	}
	plain, err := g.Open(nil, raw[:12], raw[12:], nil)
	if err != nil || len(plain) < 4 {
		return Answer{}, errClosed
	}
	n := uint64(binary.BigEndian.Uint32(plain[:4]))
	if n > uint64(len(plain)-4) {
		return Answer{}, errClosed
	}
	z, err := gzip.NewReader(bytes.NewReader(plain[4 : 4+int(n)]))
	if err != nil {
		return Answer{}, errClosed
	}
	unpacked, err := io.ReadAll(io.LimitReader(z, int64(limit)+1))
	_ = z.Close()
	if len(unpacked) > limit {
		return Answer{}, errTooLarge
	}
	if err != nil || len(unpacked) < 4 {
		return Answer{}, errClosed
	}
	hlen := uint64(binary.BigEndian.Uint32(unpacked[:4]))
	if hlen > uint64(len(unpacked)-4) {
		return Answer{}, errClosed
	}
	var h struct {
		Status  int                        `json:"status"`
		Headers map[string]json.RawMessage `json:"headers"`
	}
	if json.Unmarshal(unpacked[4:4+int(hlen)], &h) != nil {
		return Answer{}, errClosed
	}
	result := Answer{Status: h.Status, Header: make(http.Header), Body: unpacked[4+int(hlen):]}
	for name, value := range h.Headers {
		var s string
		if len(value) > 0 && value[0] == '"' && json.Unmarshal(value, &s) == nil {
			result.Header.Set(name, s)
		}
	}
	return result, nil
}
