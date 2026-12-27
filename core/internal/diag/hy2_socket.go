//go:build windows || darwin

package diag

import "syscall"

// geckoSocket is what goes under the Gecko obfuscation: timedConn, and the calls that lead to the socket itself. The
// obfuscation offers them whatever it wraps, and quic-go gives the connection up at once when they fail. The other two
// kinds do without: what they wrap decides whether they offer them.
type geckoSocket struct {
	*timedConn
	udpSocket
}

type udpSocket interface {
	SyscallConn() (syscall.RawConn, error)
	SetReadBuffer(bytes int) error
	SetWriteBuffer(bytes int) error
}
