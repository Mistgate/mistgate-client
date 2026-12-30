package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestKillSwitchPlatformPolicy(t *testing.T) {
	for _, platform := range []string{"darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			dir := t.TempDir()
			store, err := OpenForPlatform(dir, platform)
			if err != nil {
				t.Fatal(err)
			}
			want := "while"
			if platform == "darwin" {
				want = "off"
			}
			if got := store.Get().KillSwitch; got != want {
				t.Fatalf("default = %q, want %q", got, want)
			}
			for _, mode := range []string{"while", "always"} {
				before := store.Get()
				_, err = store.Set(map[string]json.RawMessage{"kill_switch": json.RawMessage("\"" + mode + "\""), "lan": json.RawMessage("false")})
				if platform == "windows" {
					if err != nil || store.Get().KillSwitch != mode {
						t.Fatalf("Windows %s: %v", mode, err)
					}
				} else if !errors.Is(err, ErrKillSwitchUnsupported) || store.Get() != before {
					t.Fatalf("protected write %s changed settings or returned wrong error: %v", mode, err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, fileName), []byte(`{"kill_switch":"always","last_up":true}`), 0600); err != nil {
				t.Fatal(err)
			}
			store, err = OpenForPlatform(dir, platform)
			if err != nil {
				t.Fatal(err)
			}
			effective := "always"
			if platform == "darwin" {
				effective = "off" // there is no protection, and nobody may be told that there is
			}
			if got := store.Get(); got.KillSwitch != effective || !got.LastUp {
				t.Fatalf("a saved always reads as %+v, want %q", got, effective)
			}
			if _, err := store.Set(map[string]json.RawMessage{"lan": json.RawMessage("false")}); err != nil || store.Get().KillSwitch != effective {
				t.Fatalf("unrelated write: %v, %q", err, store.Get().KillSwitch)
			}
			if later, err := OpenForPlatform(dir, "windows"); err != nil || later.Get().KillSwitch != "always" {
				t.Fatalf("the file lost the person's word: %v", err)
			}
			if _, err := store.Set(map[string]json.RawMessage{"kill_switch": json.RawMessage(`"off"`)}); err != nil || store.Get().KillSwitch != "off" {
				t.Fatalf("explicit opt-out: %v", err)
			}
			store, err = OpenForPlatform(dir, platform)
			if err != nil || store.Get().KillSwitch != "off" {
				t.Fatalf("opt-out did not persist: %v", err)
			}
		})
	}
}
