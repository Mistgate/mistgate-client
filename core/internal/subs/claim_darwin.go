package subs

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// ClaimDirectory makes the data directory, for the service's account alone. One that is there must be a real directory of
// that account: a link, or a folder another user has made, is refused. The default place is one where only root can make a
// name (see defaultDataDir), so nothing has to be moved aside as on Windows.
func ClaimDirectory(path string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", err
	}
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	directory, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		return "", err
	}
	defer directory.Close()
	info, err := directory.Stat()
	if err != nil {
		return "", err
	}
	if owner, ok := info.Sys().(*syscall.Stat_t); !ok || owner.Uid != uint32(os.Geteuid()) {
		return "", errors.New("the data directory belongs to another account")
	}
	if info.Mode().Perm() != 0700 {
		if err := directory.Chmod(0700); err != nil {
			return "", err
		}
	}
	return path, nil
}

// ClaimDirectoryForAdministrators is ClaimDirectory: root is both the service and the administrator.
func ClaimDirectoryForAdministrators(path string) (string, error) { return ClaimDirectory(path) }
