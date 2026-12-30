//go:build !windows

package proxy

// Elsewhere the bind alone tells, and no port is reserved. The service runs on Windows only so far: another system may
// let us in beside a program that listens on every address, as Windows does.
func taken(bool, int) bool { return false }

func keptByWindows(error) bool { return false }
