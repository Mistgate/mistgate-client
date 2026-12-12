//go:build cgo

package subs

import (
	"os"
	"strings"
	"testing"
)

func TestKeychainStatusErrorExplainsACLMismatch(t *testing.T) {
	for _, code := range []int32{-25308, -25293} {
		err := keychainStatusError(code)
		if !strings.Contains(err.Error(), "ACL") {
			t.Fatalf("status %d: %q missing ACL hint", code, err)
		}
	}
	if err := keychainStatusError(-50); strings.Contains(err.Error(), "ACL") {
		t.Fatalf("unexpected ACL hint for -50: %q", err)
	}
}

func TestSystemKeychainKeyRequiresRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("skipping non-root check when running as root")
	}
	key, err := systemKeychainKey(true)
	if err == nil || !strings.Contains(err.Error(), "root daemon") {
		t.Fatalf("systemKeychainKey(true) as non-root: key=%v, err=%v", key, err)
	}
	if key != ([32]byte{}) {
		t.Fatalf("non-zero key returned on failure")
	}
}
