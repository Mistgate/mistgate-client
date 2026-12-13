package subs

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestKeyFileStoreRoundTripAndReadOnce(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	keyPath := filepath.Join(dir, keyFileName)
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("key mode = %o, want 0600", info.Mode().Perm())
	}
	if info.Size() != keySize {
		t.Fatalf("key size = %d, want %d", info.Size(), keySize)
	}

	const auth = "fake-private-auth"
	added, err := store.Add(context.Background(), "hy2://"+auth+"@node.example:443#Node")
	if err != nil {
		t.Fatal(err)
	}
	storePath := filepath.Join(dir, fileName)
	encrypted, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(encrypted, []byte(storeEnvelope)) || bytes.Contains(encrypted, []byte(auth)) {
		t.Fatal("store was not encrypted")
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := reopened.Profiles()
	if err != nil || len(profiles) != 1 || profiles[0].Hy2.Auth != auth || profiles[0].Sub != added.ID {
		t.Fatalf("could not recover original subscription: profiles=%+v err=%v", profiles, err)
	}

	// Key is read once in Open; removing the key file on disk does not break subsequent saves on the open store.
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Remove(added.ID); err != nil {
		t.Fatalf("save after key removal failed: %v", err)
	}
	if got := reopened.List(); len(got) != 0 {
		t.Fatalf("expected empty list after Remove, got %d", len(got))
	}
}

func TestKeyFileStoreQuarantinesDamagedStore(t *testing.T) {
	srcDir := t.TempDir()
	src, err := Open(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.Add(context.Background(), "hy2://fake-auth@node.example:443#Node"); err != nil {
		t.Fatal(err)
	}
	keyBytes, err := os.ReadFile(filepath.Join(srcDir, keyFileName))
	if err != nil {
		t.Fatal(err)
	}
	validBin, err := os.ReadFile(filepath.Join(srcDir, fileName))
	if err != nil {
		t.Fatal(err)
	}

	// Ciphertext sealed under a different valid 32-byte key.
	var otherKey [keySize]byte
	otherKey[0] = 0x5a
	otherBlock, err := aes.NewCipher(otherKey[:])
	if err != nil {
		t.Fatal(err)
	}
	otherGCM, err := cipher.NewGCMWithRandomNonce(otherBlock)
	if err != nil {
		t.Fatal(err)
	}
	wrongKeyBin := otherGCM.Seal([]byte(storeEnvelope), nil, []byte(`{"install_id":"0000000000000000","subscriptions":[]}`), []byte(storeEnvelope))

	flippedEnv := append([]byte(nil), validBin...)
	flippedEnv[len(storeEnvelope)-1] ^= 0x03
	flippedCipher := append([]byte(nil), validBin...)
	flippedCipher[len(flippedCipher)-1] ^= 0x01

	cases := []struct {
		name string
		data []byte
	}{
		{name: "plaintext_legacy", data: []byte(`{"install_id":"legacy","subscriptions":[]}`)},
		{name: "truncated", data: append([]byte(storeEnvelope), []byte("short")...)},
		{name: "tampered_envelope", data: flippedEnv},
		{name: "tampered_ciphertext", data: flippedCipher},
		{name: "wrong_key", data: wrongKeyBin},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, keyFileName), keyBytes, 0600); err != nil {
				t.Fatal(err)
			}
			binPath := filepath.Join(dir, fileName)
			if err := os.WriteFile(binPath, tc.data, 0600); err != nil {
				t.Fatal(err)
			}

			store, err := Open(dir)
			if err != nil {
				t.Fatalf("Open(%s) failed: %v", tc.name, err)
			}
			if len(store.List()) != 0 {
				t.Fatalf("expected empty recovered store, got %d", len(store.List()))
			}
			bad, err := os.ReadFile(filepath.Join(dir, "subscriptions.bad"))
			if err != nil || !bytes.Equal(bad, tc.data) {
				t.Fatalf("quarantined %s mismatch: err=%v", tc.name, err)
			}
			fresh, err := os.ReadFile(binPath)
			if err != nil || !bytes.HasPrefix(fresh, []byte(storeEnvelope)) {
				t.Fatalf("recreated store %s not encrypted: err=%v", tc.name, err)
			}
		})
	}
}

func TestKeyFileStoreFailsClosedWhenKeyUnusable(t *testing.T) {
	const existingCiphertext = "encrypted-subscription-bytes"

	cases := []struct {
		name  string
		setup func(t *testing.T, keyPath string)
	}{
		{
			name: "symlink",
			setup: func(t *testing.T, keyPath string) {
				target := filepath.Join(filepath.Dir(keyPath), "other.key")
				if err := os.WriteFile(target, make([]byte, keySize), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, keyPath); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "directory",
			setup: func(t *testing.T, keyPath string) {
				if err := os.Mkdir(keyPath, 0700); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "empty_key",
			setup: func(t *testing.T, keyPath string) {
				if err := os.WriteFile(keyPath, nil, 0600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "short_key",
			setup: func(t *testing.T, keyPath string) {
				if err := os.WriteFile(keyPath, make([]byte, 16), 0600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "oversized_key",
			setup: func(t *testing.T, keyPath string) {
				if err := os.WriteFile(keyPath, make([]byte, keySize+1), 0600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "unreadable_mode",
			setup: func(t *testing.T, keyPath string) {
				if os.Geteuid() == 0 {
					t.Skip("root ignores 0000 file mode")
				}
				if err := os.WriteFile(keyPath, make([]byte, keySize), 0000); err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			binPath := filepath.Join(dir, fileName)
			if err := os.WriteFile(binPath, []byte(existingCiphertext), 0600); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, filepath.Join(dir, keyFileName))

			store, err := Open(dir)
			if store != nil || err == nil {
				t.Fatalf("Open(%s) = (%v, %v), want error", tc.name, store, err)
			}
			got, readErr := os.ReadFile(binPath)
			if readErr != nil || string(got) != existingCiphertext {
				t.Fatalf("subscriptions.bin modified on %s: %v", tc.name, readErr)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "subscriptions.bad")); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("unexpected quarantine on %s: %v", tc.name, statErr)
			}
		})
	}
}

func TestKeyFileTightensPermissiveMode(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, keyFileName)
	if err := os.WriteFile(keyPath, bytes.Repeat([]byte{0x2a}, keySize), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %o, want 0600", info.Mode().Perm())
	}
}

func TestKeyFileCreationRace(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, keyFileName)
	const workers = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	keys := make([][keySize]byte, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			keys[idx], errs[idx] = loadOrCreateKey(keyPath)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d failed: %v", i, errs[i])
		}
		if keys[i] != keys[0] {
			t.Fatalf("worker %d got mismatched key", i)
		}
	}
}

func TestKeyFileStoreConcurrentProtect(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 80)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				sealed, sealErr := store.protect([]byte(`{"install_id":"concurrent"}`))
				if sealErr != nil {
					errs <- sealErr
					return
				}
				if !bytes.HasPrefix(sealed, []byte(storeEnvelope)) {
					errs <- errors.New("missing store envelope prefix")
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
