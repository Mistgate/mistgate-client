//go:build !darwin

package subs

func Open(dir string) (*Store, error) {
	return openStore(dir, protect, unprotect, secureDirectory)
}
