package subs

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// ClaimDirectory makes the data directory, for the service's account alone. One that is there must be a real directory of
// that account: a link, or a folder another user has made, is refused. For root every folder on the way has to be one
// where only root can make a name, so nothing can be put in the directory's place later, and nothing has to be moved aside
// as on Windows.
func ClaimDirectory(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", err
	}
	if os.Geteuid() == 0 {
		if err := onlyRootsWay(filepath.Dir(path)); err != nil {
			return "", err
		}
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

// onlyRootsWay looks at the directory and every one above it: real, root's, and closed to the writing of others.
func onlyRootsWay(path string) error {
	for {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if owner, ok := info.Sys().(*syscall.Stat_t); !ok || !info.IsDir() || owner.Uid != 0 || info.Mode().Perm()&0022 != 0 {
			return errors.New("a folder above the data directory is open to other accounts")
		}
		above := filepath.Dir(path)
		if above == path {
			return nil
		}
		path = above
	}
}

// ClaimDirectoryForAdministrators is ClaimDirectory: root is both the service and the administrator.
func ClaimDirectoryForAdministrators(path string) (string, error) { return ClaimDirectory(path) }
