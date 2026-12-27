package proxy

import (
	"encoding/binary"
	"errors"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// keptByWindows: the refusal for a port of the "excluded port ranges", which Hyper-V, WSL and others take at start. bind has
// made sure that nobody listens there: a program that holds its port for itself gives the same error.
func keptByWindows(err error) bool { return errors.Is(err, windows.WSAEACCES) }

// taken says whether a program listens where we would. One on [::] that takes IPv4 too is in this list as 0.0.0.0. When
// the list cannot be read, the bind decides alone.
func taken(lan bool, port int) bool {
	const listeners, rowSize = 3, 24 // TCP_TABLE_OWNER_PID_LISTENER, MIB_TCPROW_OWNER_PID
	size := uint32(16 << 10)
	for range 5 { // the list may grow between two calls
		data := make([]byte, size)
		code, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, listeners, 0)
		if windows.Errno(code) == windows.ERROR_INSUFFICIENT_BUFFER {
			continue
		}
		if code != 0 {
			return false
		}
		for row := range slices.Chunk(data[4:][:int(binary.LittleEndian.Uint32(data))*rowSize], rowSize) {
			address := [4]byte(row[4:8]) // and the port, in network order, at the start of the next field
			if int(binary.BigEndian.Uint16(row[8:])) == port && (lan || address == [4]byte{} || address == [4]byte{127, 0, 0, 1}) {
				return true
			}
		}
		return false
	}
	return false
}
