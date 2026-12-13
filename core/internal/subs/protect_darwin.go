package subs

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const (
	storeEnvelope = "mistgate-subs\x01"
	keyFileName   = "subscriptions.key"
	keySize       = 32
)

func Open(dir string) (*Store, error) {
	if err := prepareStoreDirectory(dir, secureDirectory); err != nil {
		return nil, errors.New("cannot create subscription data directory")
	}
	raw, err := loadOrCreateKey(filepath.Join(dir, keyFileName))
	if err != nil {
		return nil, err
	}
	defer clear(raw[:])
	block, err := aes.NewCipher(raw[:])
	if err != nil {
		return nil, fmt.Errorf("create subscription cipher: %w", err)
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("create subscription AEAD: %w", err)
	}
	protect := func(plain []byte) ([]byte, error) {
		return gcm.Seal([]byte(storeEnvelope), nil, plain, []byte(storeEnvelope)), nil
	}
	unprotect := func(data []byte) ([]byte, error) {
		encrypted, ok := bytes.CutPrefix(data, []byte(storeEnvelope))
		if !ok {
			return nil, errors.New("unsupported subscription store format")
		}
		plain, err := gcm.Open(nil, nil, encrypted, []byte(storeEnvelope))
		if err != nil {
			return nil, errors.New("subscription store authentication failed")
		}
		return plain, nil
	}
	return openStore(dir, protect, unprotect, secureDirectory)
}

func loadOrCreateKey(path string) ([keySize]byte, error) {
	key, err := readKeyFile(path)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return [keySize]byte{}, err
	}
	return createKeyFile(path)
}

func readKeyFile(path string) ([keySize]byte, error) {
	var key [keySize]byte
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return key, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return key, fmt.Errorf("stat subscription key: %w", err)
	}
	if !info.Mode().IsRegular() {
		return key, errors.New("subscription key is not a regular file")
	}
	if info.Mode().Perm()&0077 != 0 {
		if err := f.Chmod(0600); err != nil {
			return key, fmt.Errorf("restrict subscription key permissions: %w", err)
		}
	}

	buf, err := io.ReadAll(io.LimitReader(f, keySize+1))
	defer clear(buf)
	if err != nil {
		return key, fmt.Errorf("read subscription key: %w", err)
	}
	if len(buf) != keySize {
		return key, fmt.Errorf("invalid subscription key length %d", len(buf))
	}
	copy(key[:], buf)
	return key, nil
}

func createKeyFile(path string) ([keySize]byte, error) {
	var key [keySize]byte
	if _, err := rand.Read(key[:]); err != nil {
		return key, fmt.Errorf("generate subscription key: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".subscriptions.key-*.tmp")
	if err != nil {
		clear(key[:])
		return [keySize]byte{}, fmt.Errorf("create temporary subscription key: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		clear(key[:])
		return [keySize]byte{}, fmt.Errorf("set subscription key permissions: %w", err)
	}
	if n, err := tmp.Write(key[:]); err != nil || n != len(key) {
		tmp.Close()
		clear(key[:])
		if err == nil {
			err = io.ErrShortWrite
		}
		return [keySize]byte{}, fmt.Errorf("write subscription key: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		clear(key[:])
		return [keySize]byte{}, fmt.Errorf("sync subscription key: %w", err)
	}
	if err := tmp.Close(); err != nil {
		clear(key[:])
		return [keySize]byte{}, fmt.Errorf("close subscription key: %w", err)
	}

	if err := os.Link(tmpPath, path); err != nil {
		clear(key[:])
		if errors.Is(err, os.ErrExist) {
			return readKeyFile(path)
		}
		return [keySize]byte{}, fmt.Errorf("install subscription key: %w", err)
	}
	return key, nil
}
