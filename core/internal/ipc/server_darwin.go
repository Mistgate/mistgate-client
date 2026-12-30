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

	"github.com/mistgate/mistgate-client/core/internal/subs"
)

// SocketPath is the installed service's, in its own folder, where only root can make a name: in /var/run the system's
// "daemon" group can too, and could put another file in the socket's place. The window also asks the kernel that the other
// end is root's.
const SocketPath = "/Library/Mistgate/mistgate.sock"

// socketPath: a service that is not root (development) listens in the account's own temporary folder.
func socketPath() string {
	if os.Geteuid() == 0 {
		return SocketPath
	}
	return filepath.Join(os.TempDir(), "mistgate-client.sock")
}

func runPipeServer(ctx context.Context, server *Server) error {
	if os.Geteuid() == 0 {
		if err := subs.ClaimFolder(filepath.Dir(SocketPath)); err != nil {
			return fmt.Errorf("the folder of the IPC socket: %w", err)
		}
	}
	listener, lock, err := listenSocket(socketPath())
	if err != nil {
		return err
	}
	defer lock.Close() // after the socket is gone: serveSocket takes it away
	return serveSocket(ctx, server, listener)
}

// listenSocket takes the place of a socket that a killed service left behind, and of nothing else. The lock is held as
// long as the service runs, so a socket that is there while we have it is nobody's. Every account may connect to root's
// socket, as each caller is checked by its account; a developer's is for the developer.
func listenSocket(path string) (_ *net.UnixListener, _ *os.File, err error) {
	lock, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			_ = lock.Close()
		}
	}()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, nil, fmt.Errorf("another service runs: %w", err)
	}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, nil, err
	case info.Mode()&os.ModeSocket == 0:
		return nil, nil, errors.New("the IPC path is taken by something that is not a socket")
	default:
		if err := os.Remove(path); err != nil {
			return nil, nil, err
		}
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, nil, err
	}
	mode := os.FileMode(0600)
	if os.Geteuid() == 0 {
		mode = 0666
	}
	if err := os.Chmod(path, mode); err != nil {
		_ = listener.Close()
		return nil, nil, err
	}
	return listener, lock, nil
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
	// Any account can make these happen, as often as it likes: they must not fill the log.
	var toldFailure, toldRefusal time.Time
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			// One caller's doing (a name of its own that is too long is EINVAL here), or no descriptors for a while: the
			// service and its tunnel go on.
			if now := time.Now(); now.Sub(toldFailure) >= time.Minute {
				toldFailure = now
				logger.Warn("IPC connection not taken", "error", err)
			}
			if !errors.Is(err, unix.EINVAL) { // which is the caller's, and must not keep the others waiting
				time.Sleep(100 * time.Millisecond)
			}
			continue
		}
		// before a slot is taken: an account that may not connect must not use them up
		uid, pid, err := peerOf(conn)
		if err != nil || !server.admits(uid) {
			_ = conn.Close()
			if now := time.Now(); now.Sub(toldRefusal) >= time.Minute {
				toldRefusal = now
				logger.Warn("IPC caller refused", "trusted", false, "error", err)
			}
			continue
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
			trusted, err := server.trusts(uid, pid, servicePath, logger)
			if !server.admits(uid) { // the first account was recorded meanwhile, and it is another one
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

// admits: the account is the boundary, and one that is not admitted gets no answer. A service that is not root is a
// developer's own, for the developer.
func (s *Server) admits(uid uint32) bool {
	if s.callerAccess == nil {
		return uid == uint32(os.Geteuid())
	}
	return s.callerAccess.AdmitsUser(uid)
}

// trusts looks at the program of an admitted account. It is a second look, which a program of the same account can get
// around (see docs/ipc.md).
func (s *Server) trusts(uid uint32, pid int, servicePath string, logger *slog.Logger) (bool, error) {
	callerPath, err := programPath(pid)
	if err != nil {
		return false, err
	}
	app := isMacApp(callerPath, servicePath, developmentClient())
	if s.callerAccess == nil {
		return app, nil
	}
	trusted, writeErr := s.callerAccess.TrustsUser(uid, app)
	if writeErr != nil {
		logger.Warn("IPC allow-list write failed", "code", "write_failed")
	}
	return trusted, nil
}

func developmentClient() string {
	if os.Geteuid() == 0 {
		return ""
	}
	return strings.TrimSpace(os.Getenv("MISTGATE_DEV_CLIENT"))
}

// peerOf asks the kernel who has connected.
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
