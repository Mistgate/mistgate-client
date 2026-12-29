package subs

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/mirrors"
)

type mirrorTestServer struct {
	server    *httptest.Server
	key       *ecdh.PrivateKey
	count     atomic.Int32
	status    int
	rawStatus int
	headers   map[string]string
	body      string
	unopen    bool
	entered   chan struct{}
	release   chan struct{}
	free      func() // closes release, once
	request   chan map[string]any
}

func newMirrorTestServer(t *testing.T) *mirrorTestServer {
	t.Helper()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := &mirrorTestServer{key: key, status: 200, body: `{"v":1,"status":"active","servers":[]}`, request: make(chan map[string]any, 20)}
	m.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.count.Add(1)
		if m.entered != nil {
			select {
			case m.entered <- struct{}{}:
			default:
			}
			select {
			case <-m.release:
			case <-r.Context().Done():
				return
			}
		}
		if m.rawStatus != 0 {
			w.Header().Set("Location", m.server.URL+"/secret-path-mark/redirect")
			w.WriteHeader(m.rawStatus)
			return
		}
		if m.unopen {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"device_removed"}`))
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || len(raw) < 32 {
			return
		}
		priv, err := hpke.NewDHKEMPrivateKey(m.key)
		if err != nil {
			t.Error(err)
			return
		}
		rec, err := hpke.NewRecipient(raw[:32], priv, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte("mg-client-sealed/1"))
		if err != nil {
			t.Error(err)
			return
		}
		plain, err := rec.Open(nil, raw[32:])
		if err != nil {
			t.Error(err)
			return
		}
		var req map[string]any
		if err = json.Unmarshal(plain, &req); err != nil {
			t.Error(err)
			return
		}
		m.request <- req
		k, err := rec.Export("mg-client-sealed/1 answer", 32)
		if err != nil {
			t.Error(err)
			return
		}
		h, _ := json.Marshal(map[string]any{"status": m.status, "headers": m.headers})
		var payload bytes.Buffer
		_ = binary.Write(&payload, binary.BigEndian, uint32(len(h)))
		payload.Write(h)
		payload.WriteString(m.body)
		var z bytes.Buffer
		zw := gzip.NewWriter(&z)
		_, _ = zw.Write(payload.Bytes())
		_ = zw.Close()
		var frame bytes.Buffer
		_ = binary.Write(&frame, binary.BigEndian, uint32(z.Len()))
		frame.Write(z.Bytes())
		block, _ := aes.NewCipher(k)
		g, _ := cipher.NewGCM(block)
		nonce := make([]byte, g.NonceSize())
		_, _ = rand.Read(nonce)
		_, _ = w.Write(g.Seal(nonce, nonce, frame.Bytes(), nil))
	}))
	t.Cleanup(m.server.Close)
	return m
}

func mirrorTestStore(t *testing.T, p *fakePanel, m *mirrorTestServer) *Store {
	t.Helper()
	s := p.openStore(t)
	ipv6 := true
	s.state.Subscriptions = []storedSubscription{{Subscription: Subscription{ID: "test", Kind: "url", Managed: true, UpdatedUnix: 1, Servers: []Server{{ID: "old", IPv6Egress: &ipv6}}}, apiState: apiState{Base: p.server.URL + "/client", Key: "device-key", ETag: `"old"`, Reads: syncReads, SyncEvery: 3600, NextUnix: 123, ASN: 64500, Mirrors: &mirrors.List{Key: base64.RawURLEncoding.EncodeToString(m.key.PublicKey().Bytes()), Bases: []string{m.server.URL + "/secret-path-mark/client"}}}, URL: p.link("token")}}
	if err := s.save(s.state); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMirrorExamples(t *testing.T) {
	var file struct {
		Examples []struct {
			Name, From, Body string
			Status           int
			BodyBytes        int `json:"body_bytes"`
			Headers          map[string]string
			Expect           struct {
				Next, List, Error string
				Accept            bool
			}
		}
	}
	data, err := os.ReadFile("../mirrors/testdata/mirrors-client-answers.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Examples) != 39 {
		t.Fatalf("examples = %d, want 39", len(file.Examples))
	}
	for _, ex := range file.Examples {
		t.Run(ex.Name, func(t *testing.T) {
			p := newPanel(t, false)
			m := newMirrorTestServer(t)
			s := mirrorTestStore(t, p, m)
			before := cloneStored(s.state.Subscriptions[0])
			body := strings.ReplaceAll(ex.Body, "E75P6uryBMf9M1j8nAByGIHRdCeBKCJ-xnTzf3_pe20", base64.RawURLEncoding.EncodeToString(m.key.PublicKey().Bytes()))
			if ex.BodyBytes > len(body) {
				body += strings.Repeat(" ", ex.BodyBytes-len(body))
			}
			if ex.From == "mirror" {
				p.syncStatus = 502
				p.errBody = "proxy"
				m.status = ex.Status
				m.body = body
				m.headers = ex.Headers
			} else {
				p.syncStatus = ex.Status
				p.errBody = body
				if ex.Status == 200 {
					p.syncStatus = 0
					p.syncBody = body
				}
				p.syncRetry = ex.Headers["Retry-After"]
				m.unopen = true
			}
			_, _ = s.Refresh(context.Background(), "test")
			got := s.state.Subscriptions[0]
			wantAsked := ex.From == "mirror" || ex.Expect.Next == "mirrors"
			if (m.count.Load() > 0) != wantAsked {
				t.Errorf("mirror asked = %d, want %v", m.count.Load(), wantAsked)
			}
			switch ex.Expect.List {
			case "keep":
				if !reflect.DeepEqual(got.Mirrors, before.Mirrors) {
					t.Errorf("mirror list changed: %#v", got.Mirrors)
				}
			case "forget":
				if got.Mirrors != nil {
					t.Errorf("mirror list not forgotten: %#v", got.Mirrors)
				}
			case "replace":
				if got.Mirrors == nil || reflect.DeepEqual(got.Mirrors, before.Mirrors) {
					t.Errorf("mirror list not replaced: %#v", got.Mirrors)
				}
			}
			if ex.Expect.Accept {
				if got.UpdatedUnix == before.UpdatedUnix || reflect.DeepEqual(got.Servers, before.Servers) || got.ETag == before.ETag {
					t.Errorf("answer not accepted: updated=%d servers=%v etag=%q", got.UpdatedUnix, got.Servers, got.ETag)
				}
			} else if (ex.Status != 304 && got.UpdatedUnix != before.UpdatedUnix) || (ex.Status == 304 && got.UpdatedUnix == before.UpdatedUnix) || (ex.Expect.Error != "device_removed" && (!reflect.DeepEqual(got.Servers, before.Servers) || got.ETag != before.ETag)) {
				t.Errorf("rejected answer changed subscription: %#v", got.Subscription)
			}
			wantError := ""
			if !ex.Expect.Accept && ex.Status != 304 {
				wantError = "fetch_failed"
				switch ex.Expect.Error {
				case "device_removed", "device_blocked", "unsupported_format":
					wantError = ex.Expect.Error
				case "link_changed":
					if ex.From != "mirror" || ex.Status == 401 {
						wantError = ex.Expect.Error
					}
				}
				if ex.From == "mirror" && m.count.Load() == 0 {
					wantError = "fetch_failed"
				}
			}
			// the contract has one word for silence and for an error; the app tells them apart. The base before a mirror says 502 here
			if wantError == "fetch_failed" && (ex.From == "mirror" || ex.Status >= 400) {
				wantError = "server_error"
			}
			if ex.Expect.Accept && !strings.Contains(ex.Body, `"status":"active"`) {
				wantError = "inactive"
			}
			if got.Error != wantError {
				t.Errorf("public error=%q want %q", got.Error, wantError)
			}
			disk := openTestStore(t, s.dir, p.server).state.Subscriptions[0]
			if !reflect.DeepEqual(got.Mirrors, disk.Mirrors) || got.ETag != disk.ETag || got.UpdatedUnix != disk.UpdatedUnix || got.Error != disk.Error || !reflect.DeepEqual(got.Servers, disk.Servers) {
				t.Errorf("reopened state differs from memory")
			}
		})
	}
}

func TestMirrorModes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		offline bool
		want    int
		call    func(*Store)
	}{
		{"person", false, 5, func(s *Store) { _, _ = s.Refresh(context.Background(), "test") }},
		{"background", false, 3, func(s *Store) { _, _ = s.RefreshInBackground(context.Background(), "test") }},
		{"quiet", false, 3, func(s *Store) { _ = s.RefreshQuietly(context.Background(), "test") }},
		{"resync", false, 3, func(s *Store) { _ = s.Resync(context.Background(), "test") }},
		{"before_connect", false, 0, func(s *Store) { s.RefreshBeforeConnect(context.Background(), "test") }},
		{"offline_person", true, 0, func(s *Store) { _, _ = s.Refresh(context.Background(), "test") }},
		{"offline_background", true, 0, func(s *Store) { _, _ = s.RefreshInBackground(context.Background(), "test") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPanel(t, false)
			m := newMirrorTestServer(t)
			m.unopen = true
			s := mirrorTestStore(t, p, m)
			p.syncStatus = 502
			p.errBody = "proxy"
			bases := make([]string, 5)
			for i := range bases {
				bases[i] = m.server.URL + "/secret-path-mark/client"
			}
			s.state.Subscriptions[0].Mirrors.Bases = bases
			if tc.offline {
				s.Online = func() bool { return false }
			}
			tc.call(s)
			if n := int(m.count.Load()); n != tc.want {
				t.Errorf("requests=%d want %d", n, tc.want)
			}
		})
	}
}

func TestMirrorDirectAndASN(t *testing.T) {
	p := newPanel(t, false)
	m := newMirrorTestServer(t)
	s := mirrorTestStore(t, p, m)
	s.Direct = func() bool { return true }
	p.syncStatus = 502
	p.errBody = "proxy"
	_, err := s.Refresh(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.state.Subscriptions[0].ASN; got != 64500 {
		t.Errorf("ASN=%d", got)
	}
	req := <-m.request
	headers := req["headers"].(map[string]any)
	for k := range headers {
		if strings.EqualFold(k, "X-Mistgate-Direct") {
			t.Errorf("direct header in sealed request: %v", headers)
		}
	}
}

func TestMirrorRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		mirror     bool
		wantMove   bool
	}{
		{"mirror", `{"error":"retry"}`, true, false}, {"panel", `{"error":"retry"}`, false, true}, {"proxy", `Service Unavailable`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPanel(t, false)
			m := newMirrorTestServer(t)
			s := mirrorTestStore(t, p, m)
			p.syncStatus = 503
			p.errBody = tc.body
			p.syncRetry = "600"
			if tc.mirror {
				p.errBody = "proxy"
				m.status = 503
				m.body = tc.body
				m.headers = map[string]string{"Retry-After": "600"}
			} else {
				m.unopen = true
			}
			_, _ = s.Refresh(context.Background(), "test")
			if moved := s.state.Subscriptions[0].NextUnix != 123; moved != tc.wantMove {
				t.Errorf("NextUnix changed=%v want %v", moved, tc.wantMove)
			}
		})
	}
}

func TestMirrorDeviceCodes(t *testing.T) {
	for _, code := range []string{"device_removed", "device_blocked", "link_changed"} {
		t.Run(code, func(t *testing.T) {
			p := newPanel(t, false)
			m := newMirrorTestServer(t)
			s := mirrorTestStore(t, p, m)
			p.syncStatus = 502
			p.errBody = "proxy"
			m.status = 401
			m.body = `{"error":"` + code + `"}`
			_, _ = s.Refresh(context.Background(), "test")
			got := s.state.Subscriptions[0]
			if got.Error != code {
				t.Errorf("error=%q want %q", got.Error, code)
			}
			if (got.Mirrors == nil) != (code == "device_removed") {
				t.Errorf("list=%v", got.Mirrors)
			}
			if !got.Halt {
				t.Error("subscription not halted")
			}
		})
	}
}

func TestMirrorUnopenedAndSecret(t *testing.T) {
	p := newPanel(t, false)
	m := newMirrorTestServer(t)
	m.unopen = true
	s := mirrorTestStore(t, p, m)
	p.syncStatus = 502
	p.errBody = "proxy"
	before := cloneStored(s.state.Subscriptions[0])
	sub, err := s.Refresh(context.Background(), "test")
	if err == nil {
		t.Fatal("unopened answer succeeded")
	}
	got := s.state.Subscriptions[0]
	if got.Key != before.Key || got.Base != before.Base || !reflect.DeepEqual(got.Mirrors, before.Mirrors) {
		t.Error("unopened answer changed credentials or mirrors")
	}
	b, _ := json.Marshal(s.List())
	link, linkErr := s.Link("test")
	for _, v := range []string{string(b), link, sub.Error, err.Error()} {
		if strings.Contains(v, "secret-path-mark") {
			t.Errorf("secret in public output: %q", v)
		}
	}
	if linkErr != nil {
		t.Fatal(linkErr)
	}
}

func TestMirrorBaseConnectionRefused(t *testing.T) {
	for _, opened := range []bool{true, false} {
		t.Run(map[bool]string{true: "mirror_answers", false: "no_answer"}[opened], func(t *testing.T) {
			p := newPanel(t, false)
			m := newMirrorTestServer(t)
			m.unopen = !opened
			s := mirrorTestStore(t, p, m)
			before := cloneStored(s.state.Subscriptions[0])
			p.server.Close()
			sub, err := s.Refresh(context.Background(), "test")
			if opened {
				if err != nil || sub.Error != "" {
					t.Errorf("mirror response: error=%v public=%q", err, sub.Error)
				}
			} else {
				got := s.state.Subscriptions[0]
				if err == nil || got.Base != before.Base || got.Key != before.Key || !reflect.DeepEqual(got.Mirrors, before.Mirrors) || !reflect.DeepEqual(got.Servers, before.Servers) {
					t.Errorf("failed walk changed stored credentials or servers: %v", err)
				}
			}
		})
	}
}

// stalledWalk starts a background walk after one mirror refuses to open its answer.
func TestMirrorEnrolIsNotInterrupted(t *testing.T) {
	p := newPanel(t, false)
	s := p.openStore(t)
	sub, err := s.Add(context.Background(), p.link("token"))
	if err != nil {
		t.Fatal(err)
	}
	p.set(func() {
		p.discover = true
		p.enrolEntered = make(chan struct{}, 1)
		p.enrolRelease = make(chan struct{})
	})
	done := make(chan error, 1)
	go func() { _, err := s.RefreshInBackground(context.Background(), sub.ID); done <- err }()
	select {
	case <-p.enrolEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("enrol not reached")
	}
	person := make(chan struct{})
	go func() { _, _ = s.Refresh(context.Background(), sub.ID); close(person) }()
	for waiting := 0; waiting == 0; time.Sleep(time.Millisecond) {
		s.backgroundMu.Lock()
		waiting = s.waiting
		s.backgroundMu.Unlock()
	}
	select {
	case <-person:
		t.Fatal("person passed a pending enrolment")
	case <-time.After(time.Second):
	}
	close(p.enrolRelease)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("enrol stuck")
	}
	select {
	case <-person:
	case <-time.After(3 * time.Second):
		t.Fatal("person stuck")
	}
	p.mu.Lock()
	n := len(p.enrolKeys)
	p.mu.Unlock()
	if n != 1 {
		t.Errorf("enrol keys=%d", n)
	}
	saved, _ := s.stored(sub.ID)
	if !s.List()[0].Managed || saved.Key == "" {
		t.Error("managed subscription did not keep its key")
	}
}
func TestMirrorConnectDuringPersonRefresh(t *testing.T) {
	p := newPanel(t, false)
	m := newMirrorTestServer(t)
	m.entered = make(chan struct{}, 1)
	m.release = make(chan struct{})
	release := sync.OnceFunc(func() { close(m.release) })
	defer release()
	s := mirrorTestStore(t, p, m)
	p.set(func() { p.syncStatus = 502; p.errBody = "proxy" })
	done := make(chan error, 1)
	go func() { _, e := s.Refresh(context.Background(), "test"); done <- e }()
	select {
	case <-m.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("mirror not reached")
	}
	start := time.Now()
	s.RefreshBeforeConnect(context.Background(), "test")
	if time.Since(start) >= 500*time.Millisecond {
		t.Error("connect waited")
	}
	select {
	case <-done:
		t.Fatal("person walk cut")
	default:
	}
	release()
	select {
	case e := <-done:
		if e != nil {
			t.Error(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("person stuck")
	}
}
func TestMirrorReenrol(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(map[bool]string{true: "same", false: "different"}[same], func(t *testing.T) {
			p := newPanel(t, false)
			m := newMirrorTestServer(t)
			s := mirrorTestStore(t, p, m)
			old := cloneStored(s.state.Subscriptions[0])
			old.Error = "link_changed"
			old.Halt = true
			s.state.Subscriptions[0] = old
			if !same {
				p.enrolBase = p.server.URL + "/other/client"
			}
			p.syncStatus = 304
			_, _ = s.Add(context.Background(), p.link("new-token"))
			got := s.state.Subscriptions[0].Mirrors
			if (got != nil) != same {
				t.Errorf("mirrors=%v same=%v", got, same)
			}
		})
	}
}
func TestMirrorSecretStaysInside(t *testing.T) {
	var logs bytes.Buffer
	oldSlog := slog.Default()
	oldLog := log.Writer()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	log.SetOutput(&logs)
	defer func() { slog.SetDefault(oldSlog); log.SetOutput(oldLog) }()
	for _, mode := range []string{"refused", "unopened", "redirect", "panel500"} {
		t.Run(mode, func(t *testing.T) {
			p := newPanel(t, false)
			m := newMirrorTestServer(t)
			s := mirrorTestStore(t, p, m)
			p.set(func() { p.syncStatus = 502; p.errBody = "proxy" })
			switch mode {
			case "refused":
				m.server.Close()
			case "unopened":
				m.unopen = true
			case "redirect":
				m.rawStatus = 302
			case "panel500":
				p.set(func() { p.syncStatus = 500; p.errBody = `{"error":"server_error"}` })
				m.unopen = true
			}
			sub, err := s.Refresh(context.Background(), "test")
			link, le := s.Link("test")
			preview, pe := s.Preview(context.Background(), p.link("preview"))
			out, _ := json.Marshal([]any{s.List(), link, preview, sub})
			texts := []string{string(out), logs.String()}
			for _, e := range []error{err, le, pe} {
				if e != nil {
					texts = append(texts, e.Error())
				}
			}
			for _, v := range texts {
				for _, secret := range []string{"secret-path-mark", "device-key"} {
					if strings.Contains(v, secret) {
						t.Errorf("secret %q in output %q", secret, v)
					}
				}
			}
		})
	}
}

// stalledWalk is a managed subscription whose panel does not answer, with a background refresh (or work) that hangs in the
// second mirror after the first one failed. done brings the end of the work; the second mirror's release is closed, and the
// work waited for, when the test ends.
func stalledWalk(t *testing.T, work func(context.Context, *Store) error) (*fakePanel, *mirrorTestServer, *Store, <-chan error) {
	t.Helper()
	p := newPanel(t, false)
	first, second := newMirrorTestServer(t), newMirrorTestServer(t)
	first.unopen = true
	second.key = first.key
	second.entered, second.release = make(chan struct{}, 1), make(chan struct{})
	second.free = sync.OnceFunc(func() { close(second.release) })
	s := mirrorTestStore(t, p, first)
	s.state.Subscriptions[0].Mirrors.Bases = append(s.state.Subscriptions[0].Mirrors.Bases, second.server.URL+"/secret-path-mark/client")
	if err := s.save(s.state); err != nil {
		t.Fatal(err)
	}
	p.set(func() { p.syncStatus = 502; p.errBody = "proxy" })
	if work == nil {
		work = func(ctx context.Context, s *Store) error { _, err := s.RefreshInBackground(ctx, "test"); return err }
	}
	ctx, cancel := context.WithCancel(context.Background())
	done, over := make(chan error, 1), make(chan struct{})
	t.Cleanup(func() { cancel(); <-over; second.free() })
	go func() { done <- work(ctx, s); close(over) }()
	hangs(t, second)
	return p, second, s, done
}

func hangs(t *testing.T, m *mirrorTestServer) {
	t.Helper()
	select {
	case <-m.entered:
	case <-time.After(15 * time.Second):
		t.Fatal("the walk did not come to the second mirror")
	}
}

func ends(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		t.Fatal("the background refresh did not end")
		return nil
	}
}

// A call a person waits for does not wait for the walk; the walk goes on after it unless the call brought the answer.
func TestMirrorPersonInterrupts(t *testing.T) {
	for name, call := range map[string]func(*testing.T, *fakePanel, *Store){
		"refresh": func(t *testing.T, p *fakePanel, s *Store) {
			p.set(func() { p.syncStatus = 304 })
			if _, err := s.Refresh(context.Background(), "test"); err != nil {
				t.Error(err)
			}
		},
		"remove": func(t *testing.T, _ *fakePanel, s *Store) {
			if err := s.Remove("test"); err != nil {
				t.Error(err)
			}
		},
		"add": func(t *testing.T, _ *fakePanel, s *Store) {
			if _, err := s.Add(context.Background(), newPanel(t, false).link("another")); err != nil {
				t.Error(err)
			}
		},
		"connect": func(_ *testing.T, _ *fakePanel, s *Store) { s.RefreshBeforeConnect(context.Background(), "test") },
	} {
		t.Run(name, func(t *testing.T) {
			p, second, s, done := stalledWalk(t, nil)
			start := time.Now()
			call(t, p, s)
			if d := time.Since(start); d >= 2*time.Second {
				t.Errorf("the call took %v", d)
			}
			switch name {
			case "refresh":
				if err := ends(t, done); err != nil || second.count.Load() != 1 || len(p.syncAuth) != 2 {
					t.Errorf("after the person's answer: %v, %d requests to the mirror, %d to the panel", err, second.count.Load(), len(p.syncAuth))
				}
			case "remove":
				if err := ends(t, done); err == nil || len(s.List()) != 0 {
					t.Errorf("after the removal: %v, %d subscriptions", err, len(s.List()))
				}
			default:
				hangs(t, second)
			}
		})
	}
}

func TestMirrorInterruptedChangesNothing(t *testing.T) {
	for _, name := range []string{"person", "connect"} {
		t.Run(name, func(t *testing.T) {
			_, second, s, _ := stalledWalk(t, nil)
			before, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			if name == "person" {
				err = s.personLock(context.Background())
			} else if !s.connectLock(context.Background()) {
				err = errors.New("no lock")
			}
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(s.path)
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("the store changed (%v)", err)
			}
			if !reflect.DeepEqual(*s.routes["test"], mirrors.Route{}) {
				t.Error("the route changed")
			}
			if mark := s.Enrolled("", "test"); !mark.IsZero() {
				t.Errorf("a new key is noted: %v", mark)
			}
			s.opMu.Unlock()
			hangs(t, second)
		})
	}
}

func TestMirrorConnectNothingToAsk(t *testing.T) {
	for _, name := range []string{"fresh", "just asked"} {
		t.Run(name, func(t *testing.T) {
			_, second, s, done := stalledWalk(t, nil)
			id := "test"
			if name == "fresh" {
				id = "fresh"
				s.mu.Lock()
				b := cloneStored(s.state.Subscriptions[0])
				b.ID, b.UpdatedUnix = id, time.Now().Unix()
				s.state.Subscriptions = append(s.state.Subscriptions, b)
				s.mu.Unlock()
			} else { // the connect before this one has asked, and the walk goes on
				s.RefreshBeforeConnect(context.Background(), id)
				hangs(t, second)
			}
			n, start := second.count.Load(), time.Now()
			s.RefreshBeforeConnect(context.Background(), id)
			if d := time.Since(start); d >= 500*time.Millisecond {
				t.Errorf("the connect waited %v", d)
			}
			select {
			case <-done:
				t.Error("the walk ended")
			case <-second.entered:
				t.Error("the walk began again")
			case <-time.After(200 * time.Millisecond):
			}
			if second.count.Load() != n {
				t.Error("the walk was stopped")
			}
		})
	}
}

// The next subscription's background refresh does not take the lock before the connect that stopped the first one.
func TestMirrorConnectBeatsTheNextBackground(t *testing.T) {
	_, second, s, _ := stalledWalk(t, nil)
	s.mu.Lock()
	b := cloneStored(s.state.Subscriptions[0])
	b.ID = "second"
	s.state.Subscriptions = append(s.state.Subscriptions, b)
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	over := make(chan struct{})
	t.Cleanup(func() { cancel(); <-over })
	go func() { _, _ = s.RefreshInBackground(ctx, "second"); close(over) }() // waits for the lock already
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	s.RefreshBeforeConnect(context.Background(), "test")
	if d := time.Since(start); d >= time.Second {
		t.Errorf("the connect waited %v", d)
	}
	s.mu.RLock()
	asked := s.triedBeforeConnect["test"]
	s.mu.RUnlock()
	if asked == 0 {
		t.Error("the connect did not ask")
	}
	hangs(t, second)
}

// A session that reached no server hears what came of its request, whoever got the answer.
func TestMirrorResyncAfterInterrupt(t *testing.T) {
	other := `{"v":1,"status":"active","servers":[{"id":"srv","city":"X","country":"DE","paths":[{"id":"pth_new","protocol":"hysteria2","via":"direct","settings":{"server":"new.example.test","port":443,"auth":"a","tls":"ca"}}]}]}`
	for name, tc := range map[string]struct {
		person func(*fakePanel) // what the panel answers to the person's refresh; nil: a connect stops the walk
		want   string
	}{
		"the person's refresh brings other paths": {func(p *fakePanel) { p.syncStatus, p.syncBody = 0, other }, "changed"},
		"the person's refresh brings the same":    {func(p *fakePanel) { p.syncStatus = 304 }, "same"},
		"the person's refresh finds it removed":   {func(p *fakePanel) { p.syncStatus, p.errBody = 401, `{"error":"device_removed"}` }, "failed"},
		"the walk goes on after a connect":        {nil, "changed"},
	} {
		t.Run(name, func(t *testing.T) {
			result := make(chan string, 1)
			p, second, s, done := stalledWalk(t, func(ctx context.Context, s *Store) error {
				s.mu.Lock()
				s.state.Subscriptions[0].Entries = []storedEntry{{Raw: "old path"}}
				s.mu.Unlock()
				result <- s.Resync(ctx, "test")
				return nil
			})
			if tc.person != nil {
				p.set(func() { tc.person(p) })
				_, _ = s.Refresh(context.Background(), "test")
			} else {
				s.RefreshBeforeConnect(context.Background(), "test")
				hangs(t, second)
				second.body = other
				second.free()
			}
			_ = ends(t, done)
			if got := <-result; got != tc.want {
				t.Errorf("resync = %q, want %q", got, tc.want)
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			if len(p.enrolKeys)+len(p.plainHwids) != 0 {
				t.Error("the device was enrolled again by itself")
			}
		})
	}
}

// What a person's refresh learned while the background one waited for the lock holds for that one too.
func TestMirrorBackgroundHeedsThePersonsAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		again bool // the background refresh was stopped by the person's; false: it had not begun
		set   func(*fakePanel)
		syncs int
	}{
		"removed while it waited":   {false, func(p *fakePanel) { p.syncStatus, p.errBody = 401, `{"error":"device_removed"}` }, 1},
		"removed as it was stopped": {true, func(p *fakePanel) { p.syncStatus, p.errBody = 401, `{"error":"device_removed"}` }, 2},
		"told to wait":              {true, func(p *fakePanel) { p.syncStatus, p.errBody, p.syncRetry = 429, `{"error":"too_many_requests"}`, "600" }, 2},
	} {
		t.Run(name, func(t *testing.T) {
			var p *fakePanel
			var s *Store
			var done <-chan error
			if tc.again {
				p, _, s, done = stalledWalk(t, nil)
				p.set(func() { tc.set(p); p.discover = true })
				_, _ = s.Refresh(context.Background(), "test")
			} else {
				p = newPanel(t, true)
				s = mirrorTestStore(t, p, newMirrorTestServer(t))
				p.set(func() { tc.set(p) })
				if err := s.personLock(context.Background()); err != nil {
					t.Fatal(err)
				}
				ended := make(chan error, 1)
				done = ended
				go func() { _, err := s.RefreshInBackground(context.Background(), "test"); ended <- err }()
				time.Sleep(50 * time.Millisecond) // it waits for the lock
				_, _ = s.refresh(context.Background(), "test", true)
				s.opMu.Unlock()
			}
			if err := ends(t, done); err == nil {
				t.Error("the background refresh succeeded")
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			if len(p.syncAuth) != tc.syncs || len(p.enrolKeys)+len(p.plainHwids) != 0 {
				t.Errorf("%d syncs, %d enrols, %d plain requests", len(p.syncAuth), len(p.enrolKeys), len(p.plainHwids))
			}
		})
	}
}

// Run made its list before the person's refresh found the device removed: its turn comes and it is not enrolled again.
func TestMirrorRunHeedsThePersonsAnswer(t *testing.T) {
	p, _, s, _ := stalledWalk(t, func(ctx context.Context, s *Store) error {
		s.mu.Lock()
		s.state.Subscriptions[0].NextUnix = 0
		for _, id := range []string{"second", "third"} {
			sub := cloneStored(s.state.Subscriptions[0])
			sub.ID = id
			s.state.Subscriptions = append(s.state.Subscriptions, sub)
		}
		s.mu.Unlock()
		s.Run(ctx)
		return nil
	})
	p.set(func() { p.syncStatus, p.errBody, p.discover = 401, `{"error":"device_removed"}`, true })
	_, _ = s.Refresh(context.Background(), "second")
	for i := 0; ; i++ {
		if third, _ := s.stored("third"); third.Halt { // its turn is after the second's
			break
		} else if i == 300 {
			t.Fatal("the third subscription was not refreshed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.enrolKeys)+len(p.plainHwids) != 0 {
		t.Errorf("%d enrols, %d plain requests", len(p.enrolKeys), len(p.plainHwids))
	}
}

// The person's refresh brings other paths while the session's own request waits for the lock, and that one fails.
func TestMirrorResyncFailsAfterThePersonsAnswer(t *testing.T) {
	p := newPanel(t, false)
	s := mirrorTestStore(t, p, newMirrorTestServer(t))
	if err := s.personLock(context.Background()); err != nil {
		t.Fatal(err)
	}
	result := make(chan string, 1)
	go func() { result <- s.Resync(context.Background(), "test") }()
	time.Sleep(50 * time.Millisecond) // it waits for the lock
	p.set(func() {
		p.syncBody = `{"v":1,"status":"active","servers":[{"id":"srv","city":"X","country":"DE","paths":[{"id":"pth_new","protocol":"hysteria2","via":"direct","settings":{"server":"new.example.test","port":443,"auth":"a","tls":"ca"}}]}]}`
	})
	if _, err := s.refresh(context.Background(), "test", true); err != nil {
		t.Fatal(err)
	}
	p.set(func() { p.syncStatus, p.errBody = 429, `{"error":"too_many_requests"}` })
	s.opMu.Unlock()
	if got := <-result; got != "changed" {
		t.Errorf("resync = %q", got)
	}
}

// A connect does not ask the mirrors, so the panel's silence is no trouble to show when there are mirrors.
func TestMirrorConnectNotesNoFailure(t *testing.T) {
	for _, known := range []bool{true, false} {
		p, m := newPanel(t, false), newMirrorTestServer(t)
		s := mirrorTestStore(t, p, m)
		want := ""
		if !known {
			s.state.Subscriptions[0].Mirrors = nil
			want = "server_error"
		}
		p.set(func() { p.syncStatus = 502 })
		s.RefreshBeforeConnect(context.Background(), "test")
		if got := s.state.Subscriptions[0].Error; got != want || len(p.syncAuth) != 1 || m.count.Load() != 0 {
			t.Errorf("mirrors known %v: error %q, want %q; %d syncs, %d requests to the mirror", known, got, want, len(p.syncAuth), m.count.Load())
		}
	}
}

// The window waits for the whole call, so the wait for the lock is part of its time.
func TestMirrorWaitForTheLockCounts(t *testing.T) {
	p := newPanel(t, false)
	s := mirrorTestStore(t, p, newMirrorTestServer(t))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	s.opMu.Lock()
	time.AfterFunc(150*time.Millisecond, s.opMu.Unlock)
	if _, err := s.Refresh(ctx, "test"); err == nil {
		t.Error("a refresh out of time succeeded")
	}
	if len(p.syncAuth) != 0 || s.state.Subscriptions[0].Error != "" {
		t.Errorf("%d requests, error %q", len(p.syncAuth), s.state.Subscriptions[0].Error)
	}
	if !s.opMu.TryLock() {
		t.Error("the lock was not given back")
	}
}

func TestMirrorSmallRules(t *testing.T) {
	if !strings.Contains(capsHeader, "; mirrors=2") {
		t.Errorf("caps = %q", capsHeader)
	}
	ctx := context.Background()
	t.Run("the request inside, and the shorter wait for the base", func(t *testing.T) {
		p, m := newPanel(t, false), newMirrorTestServer(t)
		s := mirrorTestStore(t, p, m)
		p.set(func() { p.syncStatus = 502 })
		if _, err := s.Refresh(ctx, "test"); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"If-None-Match": `"old"`, "X-Mistgate-Caps": capsHeader, "User-Agent": apiUserAgent}
		if got := <-m.request; got["key"] != "device-key" || !reflect.DeepEqual(got["headers"], want) {
			t.Errorf("sealed request = %v", got)
		}
		if got := s.routes["test"].BaseWait(); got != mirrors.BaseWaitBlocked {
			t.Errorf("after a mirror: %v", got)
		}
		p.set(func() { p.syncStatus = 304 })
		if _, err := s.Refresh(ctx, "test"); err != nil || s.routes["test"].BaseWait() != mirrors.BaseWait {
			t.Errorf("after the panel: %v, %v", s.routes["test"].BaseWait(), err)
		}
	})
	t.Run("a device code counts from a mirror only with 401", func(t *testing.T) {
		p, m := newPanel(t, false), newMirrorTestServer(t)
		s := mirrorTestStore(t, p, m)
		p.set(func() { p.syncStatus = 502 })
		m.status, m.body = 403, `{"error":"device_removed"}`
		_, _ = s.Refresh(ctx, "test")
		if got := s.state.Subscriptions[0]; got.Key == "" || got.Halt || got.Mirrors == nil || got.Error != "server_error" {
			t.Errorf("after 403: %+v", got.Subscription)
		}
	})
	for field, keep := range map[string]bool{`,"mirrors":{"key":"bad","bases":["https://m.example/client"]}`: true, `,"mirrors":7`: true, `,"mirrors":null`: false, ``: false} {
		t.Run("list"+field, func(t *testing.T) {
			p, m := newPanel(t, false), newMirrorTestServer(t)
			s := mirrorTestStore(t, p, m)
			p.set(func() { p.syncBody = `{"v":1,"status":"active","servers":[]` + field + `}` })
			if _, err := s.Refresh(ctx, "test"); err != nil {
				t.Fatal(err)
			}
			if got := s.state.Subscriptions[0].Mirrors; (got != nil) != keep {
				t.Errorf("list = %v", got)
			}
		})
	}
	t.Run("the panel's own 500 with Retry-After", func(t *testing.T) {
		p, m := newPanel(t, false), newMirrorTestServer(t)
		s := mirrorTestStore(t, p, m)
		p.set(func() { p.syncStatus, p.errBody, p.syncRetry = 500, `{"error":"internal"}`, "7200" })
		_, _ = s.Refresh(ctx, "test")
		if in := s.state.Subscriptions[0].NextUnix - time.Now().Unix(); in < 7000 || in > 7200 || m.count.Load() != 0 {
			t.Errorf("next in %d s, %d requests to the mirror", in, m.count.Load())
		}
	})
}

// keepsItsMirrors is an answer that names the mirrors the store has: without them the list would be forgotten.
func keepsItsMirrors(t *testing.T, s *Store) string {
	t.Helper()
	list, err := json.Marshal(s.state.Subscriptions[0].Mirrors)
	if err != nil {
		t.Fatal(err)
	}
	return `{"v":1,"status":"active","servers":[],"mirrors":` + string(list) + `}`
}

// The time of a new key, by which the session forgives its refusal, is the enrolment's whichever way the sync comes.
func TestMirrorAndTheTimeOfANewKey(t *testing.T) {
	ctx := context.Background()
	closed := func(p *fakePanel, down bool) {
		p.set(func() {
			if p.syncStatus, p.errBody = 0, ""; down {
				p.syncStatus, p.errBody = 502, "proxy"
			}
		})
	}
	t.Run("removed through a mirror, returned by a person", func(t *testing.T) {
		p, m := newPanel(t, true), newMirrorTestServer(t)
		s := mirrorTestStore(t, p, m)
		m.body = keepsItsMirrors(t, s)
		closed(p, true)
		if _, err := s.Refresh(ctx, "test"); err != nil || m.count.Load() != 1 || !s.Enrolled("", "test").IsZero() {
			t.Fatalf("a sync through the mirror: %v, %d requests, mark %v", err, m.count.Load(), s.Enrolled("", "test"))
		}
		m.status, m.body = 401, `{"error":"device_removed"}`
		_, _ = s.Refresh(ctx, "test")
		_, _ = s.RefreshInBackground(ctx, "test")
		if got := s.List()[0]; got.Error != "device_removed" || len(p.enrolKeys) != 0 || !s.Enrolled("", "test").IsZero() {
			t.Fatalf("removed: %q, %d enrolments, mark %v", got.Error, len(p.enrolKeys), s.Enrolled("", "test"))
		}
		closed(p, false)
		if got, err := s.Refresh(ctx, "test"); err != nil || !got.Managed || len(p.enrolKeys) != 1 || s.Enrolled("", "test").IsZero() {
			t.Fatalf("returned: %+v, %v, %d enrolments, mark %v", got, err, len(p.enrolKeys), s.Enrolled("", "test"))
		}
	})
	t.Run("removed through a mirror, returned by a slow panel", func(t *testing.T) {
		t.Parallel()
		p, m := newPanel(t, true), newMirrorTestServer(t)
		s := mirrorTestStore(t, p, m)
		closed(p, true)
		m.status, m.body = 401, `{"error":"device_removed"}`
		_, _ = s.Refresh(ctx, "test")
		closed(p, false)
		p.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/client/sync") {
				time.Sleep(mirrors.BaseWaitBlocked + 500*time.Millisecond) // there is no mirror to go to any more
			}
			p.ServeHTTP(w, r)
		})
		if got, err := s.Refresh(ctx, "test"); err != nil || !got.Managed || s.Enrolled("", "test").IsZero() {
			t.Fatalf("returned: %+v, %v, mark %v", got, err, s.Enrolled("", "test"))
		}
	})
	t.Run("a silent panel holds up the next sync for the short time only", func(t *testing.T) {
		t.Parallel()
		p, m := newPanel(t, true), newMirrorTestServer(t)
		s := mirrorTestStore(t, p, m)
		m.body = keepsItsMirrors(t, s)
		closed(p, true)
		_, _ = s.Refresh(ctx, "test")
		p.server.Config.Handler = http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		start := time.Now()
		if _, err := s.Refresh(ctx, "test"); err != nil || time.Since(start) >= mirrors.BaseWait {
			t.Fatalf("%v after %v", err, time.Since(start))
		}
	})
	t.Run("a new link, its first sync through a mirror", func(t *testing.T) {
		p, m := newPanel(t, true), newMirrorTestServer(t)
		s := mirrorTestStore(t, p, m)
		m.body = keepsItsMirrors(t, s)
		s.state.Subscriptions[0].Error, s.state.Subscriptions[0].Halt = "link_changed", true
		closed(p, true)
		if _, err := s.Add(ctx, p.link("new-token")); err != nil || len(p.enrolKeys) != 1 || m.count.Load() != 1 {
			t.Fatalf("add: %v, %d enrolments, %d requests to the mirror", err, len(p.enrolKeys), m.count.Load())
		}
		mark := s.Enrolled("", "test")
		if _, err := s.Refresh(ctx, "test"); err != nil || mark.IsZero() || !s.Enrolled("", "test").Equal(mark) {
			t.Fatalf("the mark %v, after another sync %v, %v", mark, s.Enrolled("", "test"), err)
		}
	})
}
