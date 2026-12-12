package subs

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestKeychainStoreRoundTripAndFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fileName)
	var key [32]byte
	var keyErr error
	created := false
	load := func(create bool) ([32]byte, error) {
		if create {
			if created {
				t.Fatal("attempted to create a key for an existing store")
			}
			created = true
			key[0] = 1
		}
		return key, keyErr
	}
	store, err := openKeychainStore(dir, load)
	if err != nil {
		t.Fatal(err)
	}
	const auth = "fake-private-auth"
	added, err := store.Add(context.Background(), "hy2://"+auth+"@node.example:443#Node")
	if err != nil {
		t.Fatal(err)
	}
	read := func() []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := read()
	if !bytes.HasPrefix(before, []byte(storeEnvelope)) || bytes.Contains(before, []byte(auth)) {
		t.Fatal("store was not encrypted")
	}
	verifyUnchanged := func() {
		t.Helper()
		if !bytes.Equal(read(), before) {
			t.Fatal("store bytes changed")
		}
		if _, err := os.Stat(filepath.Join(dir, "subscriptions.bad")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected quarantine: %v", err)
		}
	}
	keyErr = errors.New("test Keychain unavailable")
	if reopened, err := openKeychainStore(dir, load); reopened != nil || !errors.Is(err, keyErr) {
		t.Fatalf("open during outage: %v", err)
	}
	if err := store.Remove(added.ID); err == nil || len(store.List()) != 1 {
		t.Fatalf("remove during outage: %v", err)
	}
	verifyUnchanged()
	keyErr = nil
	key[0] = 2
	if reopened, err := openKeychainStore(dir, load); reopened != nil || !errors.Is(err, errProtectionUnavailable) {
		t.Fatalf("open with wrong key: %v", err)
	}
	if err := store.Remove(added.ID); err == nil || len(store.List()) != 1 {
		t.Fatalf("remove with wrong key: %v", err)
	}
	verifyUnchanged()
	key[0] = 1
	reopened, err := openKeychainStore(dir, load)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := reopened.Profiles()
	if err != nil || len(profiles) != 1 || profiles[0].Hy2.Auth != auth || profiles[0].Sub != added.ID {
		t.Fatal("could not recover original subscription")
	}
}

func TestKeychainStoreNoPlaintextFallback(t *testing.T) {
	dir := t.TempDir()
	load := func(bool) ([32]byte, error) { return [32]byte{}, errors.New("test Keychain unavailable") }
	if store, err := openKeychainStore(dir, load); store != nil || err == nil {
		t.Fatalf("fresh open without Keychain: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("fresh open wrote files: %v, %v", files, err)
	}
	legacy := openTestStore(t, dir, nil)
	if store, err := openKeychainStore(dir, load); store != nil || err == nil {
		t.Fatalf("accepted plaintext store: %v", err)
	}
	data, err := os.ReadFile(legacy.path)
	if err != nil || !bytes.Contains(data, []byte(legacy.state.InstallID)) {
		t.Fatal("legacy file was modified")
	}
}

func TestOpenFailsClosedWhenKeychainUnavailable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("skipping Keychain unavailability check when running as root")
	}
	dir := t.TempDir()
	store, err := Open(dir)
	if store != nil || !errors.Is(err, errProtectionUnavailable) {
		t.Fatalf("Open(%q) = (%v, %v), want errProtectionUnavailable", dir, store, err)
	}
	if !strings.Contains(err.Error(), "System Keychain") {
		t.Fatalf("Open(%q) error = %q, missing System Keychain reason", dir, err)
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("failed Open wrote directory entries: %v, %v", entries, readErr)
	}

	// Existing encrypted store must return errProtectionUnavailable and stay untouched.
	existing := append([]byte(storeEnvelope), []byte("opaque-ciphertext")...)
	path := filepath.Join(dir, fileName)
	if writeErr := os.WriteFile(path, existing, 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	store, err = Open(dir)
	if store != nil || !errors.Is(err, errProtectionUnavailable) {
		t.Fatalf("Open(existing %q) = (%v, %v), want errProtectionUnavailable", dir, store, err)
	}
	got, readFileErr := os.ReadFile(path)
	if readFileErr != nil || !bytes.Equal(got, existing) {
		t.Fatalf("existing store modified: %v", readFileErr)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "subscriptions.bad")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("unexpected quarantine: %v", statErr)
	}
}

func TestKeychainStoreRejectsTruncatedAndTamperedCiphertext(t *testing.T) {
	srcDir := t.TempDir()
	var key [32]byte
	key[0] = 7
	load := func(bool) ([32]byte, error) { return key, nil }
	src, err := openKeychainStore(srcDir, load)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.Add(context.Background(), "hy2://fake-auth@node.example:443#Node"); err != nil {
		t.Fatal(err)
	}
	valid, err := os.ReadFile(filepath.Join(srcDir, fileName))
	if err != nil {
		t.Fatal(err)
	}

	flippedEnvelope := append([]byte(nil), valid...)
	flippedEnvelope[len(storeEnvelope)-1] ^= 0x03
	flippedBody := append([]byte(nil), valid...)
	flippedBody[len(flippedBody)-1] ^= 0x01

	cases := []struct {
		name string
		data []byte
	}{
		{name: "truncated", data: append([]byte(storeEnvelope), []byte("short")...)},
		{name: "tampered_envelope", data: flippedEnvelope},
		{name: "tampered_ciphertext", data: flippedBody},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, fileName)
			if err := os.WriteFile(path, tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			if reopened, err := openKeychainStore(dir, load); reopened != nil || !errors.Is(err, errProtectionUnavailable) {
				t.Fatalf("openKeychainStore(%s) = (%v, %v), want errProtectionUnavailable", tc.name, reopened, err)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, tc.data) {
				t.Fatalf("%s store file was modified: %v", tc.name, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "subscriptions.bad")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s unexpected quarantine: %v", tc.name, err)
			}
		})
	}
}

func TestKeychainStoreConcurrentProtect(t *testing.T) {
	dir := t.TempDir()
	var key [32]byte
	key[0] = 9
	store, err := openKeychainStore(dir, func(bool) ([32]byte, error) { return key, nil })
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
