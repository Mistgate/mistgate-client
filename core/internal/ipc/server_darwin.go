package ipc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// SocketPath is the installed service's. Only root (and the system's "daemon" group) can make a name in /var/run, and the
// window also asks the kernel that the other end is root's.
const SocketPath = "/var/run/mistgate.sock"

// socketPath: a service that is not root (development) listens in the account's own temporary folder.
func socketPath() string {
	if os.Geteuid() == 0 {
		return SocketPath
	}
	return filepath.Join(os.TempDir(), "mistgate-client.sock")
}

func runPipeServer(ctx context.Context, server *Server) error {
	listener, err := listenSocket(socketPath())
	if err != nil {
		return err
	}
	return serveSocket(ctx, server, listener)
}

// listenSocket takes the place of a socket that a killed service left behind, and of nothing else. Every account may
// connect to root's socket, as each caller is checked by its account; a developer's is for the developer.
func listenSocket(path string) (*net.UnixListener, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	case info.Mode()&os.ModeSocket == 0:
		return nil, errors.New("the IPC path is taken by something that is not a socket")
	default:
		conn, dialErr := net.DialTimeout("unix", path, time.Second)
		if dialErr == nil {
			_ = conn.Close()
			return nil, errors.New("another service answers on the IPC socket")
		}
		if !errors.Is(dialErr, unix.ECONNREFUSED) {
			return nil, dialErr
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	mode := os.FileMode(0600)
	if os.Geteuid() == 0 {
		mode = 0666
	}
	if err := os.Chmod(path, mode); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return listener, nil
}

func serveSocket(ctx context.Context, server *Server, listener *net.UnixListener) error {
	logger := server.Logger
	if logger == nil {
		logger = slog.Default()
	}
	defer listener.Close()
	servicePath, err := programPath(os.Getpid())
	if err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { _ = listener.Close() })()

	var clients sync.WaitGroup
	defer clients.Wait()
	slots := newPipeConnectionSlots()
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		permit, acquired := slots.acquire()
		if !acquired {
			_ = conn.Close()
			continue
		}
		clients.Add(1)
		go func() {
			defer clients.Done()
			holdsPermit := true
			defer func() { slots.release(permit, holdsPermit) }()
			admitted, trusted, err := server.checkPeer(conn, servicePath, logger)
			if !admitted {
				logger.Warn("IPC caller refused", "trusted", false)
				_ = conn.Close()
				return
			}
			if trusted {
				slots.releasePermit(permit)
				holdsPermit = false
			} else if promoted, ok := slots.promoteUntrusted(permit); !ok {
				_ = conn.Close()
				return
			} else {
				permit = promoted
			}
			if err != nil {
				logger.Warn("IPC caller check failed", "trusted", false) // no path: it may name the person
			} else {
				logger.Info("IPC caller checked", "trusted", trusted)
			}
			server.ServeConn(ctx, conn, trusted)
		}()
	}
}

// checkPeer asks the kernel who has connected. The account is the boundary: one that is not admitted gets no answer. The
// program is a second look, which a program of the same account can get around (see docs/ipc.md).
func (s *Server) checkPeer(conn *net.UnixConn, servicePath string, logger *slog.Logger) (admitted, trusted bool, err error) {
	uid, pid, err := peerOf(conn)
	if err != nil {
		return false, false, err
	}
	own := s.callerAccess == nil && uid == uint32(os.Geteuid()) // not root: a developer's own service, for the developer
	if !own && (s.callerAccess == nil || !s.callerAccess.AdmitsUser(uid)) {
		return false, false, nil
	}
	callerPath, err := programPath(pid)
	if err != nil {
		return true, false, err
	}
	app := isMacApp(callerPath, servicePath, developmentClient())
	if own {
		return true, app, nil
	}
	trusted, writeErr := s.callerAccess.TrustsUser(uid, app)
	if writeErr != nil {
		logger.Warn("IPC allow-list write failed", "code", "write_failed")
	}
	return true, trusted, nil
}

func developmentClient() string {
	if os.Geteuid() == 0 {
		return ""
	}
	return strings.TrimSpace(os.Getenv("MISTGATE_DEV_CLIENT"))
}

func peerOf(conn *net.UnixConn) (uid uint32, pid int, err error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, 0, err
	}
	controlErr := raw.Control(func(fd uintptr) {
		var cred *unix.Xucred
		if cred, err = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED); err != nil {
			return
		}
		uid = cred.Uid
		pid, err = unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	})
	return uid, pid, errors.Join(controlErr, err)
}

// programPath is the file a process runs, as the kernel has it (proc_pidpath, without cgo).
func programPath(pid int) (string, error) {
	const (
		pidInfo     = 2  // PROC_INFO_CALL_PIDINFO
		pidPathInfo = 11 // PROC_PIDPATHINFO
	)
	var buffer [4096]byte // PROC_PIDPATHINFO_MAXSIZE
	_, _, errno := unix.Syscall6(unix.SYS_PROC_INFO, pidInfo, uintptr(pid), pidPathInfo, 0, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	if errno != 0 {
		return "", fmt.Errorf("the caller's program is unknown: %w", errno)
	}
	name, _, _ := bytes.Cut(buffer[:], []byte{0})
	if len(name) == 0 {
		return "", errors.New("the caller's program is unknown")
	}
	return string(name), nil
}
