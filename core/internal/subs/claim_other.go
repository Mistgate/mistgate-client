//go:build !windows && !darwin

package subs

// ClaimDirectory is a matter of Windows and macOS: the directory is used as it is.
func ClaimDirectory(path string) (string, error) { return path, nil }

// ClaimDirectoryForAdministrators is a matter of Windows and macOS.
func ClaimDirectoryForAdministrators(path string) (string, error) { return path, nil }
