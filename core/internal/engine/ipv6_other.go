//go:build !windows && !darwin

package engine

// HasIPv6: off Windows and Darwin nothing says otherwise.
func HasIPv6() bool { return true }
