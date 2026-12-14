//go:build windows && mistinterop && mistv1

package subs

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

// TestMistInteropStore receives the live panel renderer output from the local
// integration test. The envelope and enrolment are supplied by fakePanel.
func TestMistInteropStore(t *testing.T) {
	if os.Getenv("MIST_INTEROP_CHILD") != "1" {
		t.Skip("requires the local panel fixture")
	}
	var settings [2]map[string]any
	if json.NewDecoder(io.LimitReader(os.Stdin, 32<<10)).Decode(&settings) != nil {
		t.Fatal("missing renderer output")
	}
	var result [2]*profile.Mist
	for i, raw := range settings {
		secret, ok := raw["credential"].(string)
		if !ok || len(secret) != 64 {
			t.Fatal("missing fixture credential")
		}
		p := newPanel(t, true)
		// Keep generated credentials in memory, even in the test directory.
		discard := func([]byte) ([]byte, error) { return []byte("fixture"), nil }
		store, err := openStore(t.TempDir(), discard, discard, func(string) error { return nil })
		if err != nil {
			t.Fatal("open test store")
		}
		store.client = p.server.Client()
		p.set(func() {
			p.store = store
			p.syncBody = syncDoc("active", apiServer("Local", "DE", apiPath("mist_path", "mist", "direct", false, raw)))
		})
		sub, err := store.Add(t.Context(), p.link("local"))
		if err != nil || !sub.Managed || len(sub.Servers) != 1 || sub.Servers[0].Protocol != "mist" {
			t.Fatal("sync rejected panel settings")
		}
		public, err := json.Marshal(sub)
		if err != nil || bytes.Contains(public, []byte(secret)) {
			t.Fatal("public subscription leaked a credential")
		}
		profiles, err := store.Profiles()
		if err != nil || len(profiles) != 1 || profiles[0].Mist == nil || profiles[0].Mist.Credential != secret {
			t.Fatal("store changed the panel credential")
		}
		result[i] = profiles[0].Mist
	}
	// Only public path data crosses stdout. The caller still has the original
	// credentials and restores them after checking this program succeeded.
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal("marshal paths")
	}
	for _, p := range result {
		if bytes.Contains(data, []byte(p.Credential)) {
			t.Fatal("credential serialized")
		}
	}
	if _, err := os.Stdout.Write(append(data, '\n')); err != nil {
		t.Fatal("report paths")
	}
}
