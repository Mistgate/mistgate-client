package subs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/profile"
)

func TestMistManagedOnly(t *testing.T) {
	if !profile.MistAvailable {
		cached := Subscription{Servers: []Server{{Protocol: "mist"}, {Protocol: "vless"}}}
		got := publicCopy(cached)
		if strings.Contains(capsHeader, "mist=1") || len(got.Servers) != 1 || got.Servers[0].Protocol != "vless" || cached.Servers[0].Protocol != "mist" {
			t.Fatal("disabled build advertised or retained Mist, or modified stored paths")
		}
		return
	}
	if !strings.Contains(capsHeader, "; mist=1") {
		t.Fatal("missing Mist capability")
	}
	panel, store, sub := managedStore(t)
	key := strings.Repeat("ab", 32)
	panel.set(func() {
		panel.syncBody = syncDoc("active", apiServer("Berlin", "DE",
			apiPath("mist_ok", "mist", "direct", false, map[string]any{
				"urls":       []string{"https://entry.example.test:443/mist/v1", "https://192.0.2.1:8443/mist/v1"},
				"credential": key, "server_name": "exit.example.test",
			}),
			apiPath("mist_bad", "mist", "direct", false, map[string]any{
				"urls": []string{"http://entry.example.test:443/mist/v1"}, "credential": key,
			}),
		))
	})
	got, err := store.Refresh(t.Context(), sub.ID)
	if err != nil || got.Error != "" || len(got.Servers) != 1 || got.Unsupported != 1 || got.Servers[0].Protocol != "mist" {
		t.Fatal("invalid Mist path should not discard its healthy neighbor")
	}
	if data, _ := json.Marshal(got); strings.Contains(string(data), key) {
		t.Fatal("secret in public subscription")
	}
	p, err := store.Profiles()
	if err != nil || len(p) != 1 || p[0].Mist == nil || p[0].Mist.Credential != key || len(p[0].Mist.Paths) != 2 || p[0].Mist.ServerName != "exit.example.test" {
		t.Fatal("managed Mist profile did not round-trip")
	}
}
