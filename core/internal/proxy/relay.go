package proxy

import (
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

var bufPool = sync.Pool{New: func() any { b := make([]byte, 32<<10); return &b }}

// movement is when data last went through a tunnel, by the clock that nobody sets, and whether a write waits.
type movement struct {
	start   time.Time
	last    atomic.Int64
	writing atomic.Int32
}

func (m *movement) touch()               { m.last.Store(int64(time.Since(m.start))) }
func (m *movement) quiet() time.Duration { return time.Since(m.start) - time.Duration(m.last.Load()) }

// touchWriter notes every write that got through: the idle timer reads it.
type touchWriter struct {
	net.Conn
	moved *movement
}

func (w touchWriter) Write(b []byte) (int, error) {
	w.moved.touch() // its p.idle begins here, however long the tunnel was quiet
	w.moved.writing.Add(1)
	defer w.moved.writing.Add(-1)
	n, err := w.Conn.Write(b)
	if n > 0 {
		w.moved.touch()
	}
	return n, err
}

func copyDirection(dst, src net.Conn, moved *movement) error {
	buffer := bufPool.Get().(*[]byte)
	defer bufPool.Put(buffer)
	// touchWriter has no ReadFrom and src no WriteTo that matters: the copy goes through the pooled buffer
	_, err := io.CopyBuffer(touchWriter{Conn: dst, moved: moved}, src, *buffer)
	return err
}

// relay copies both ways until both are done and returns with both closed. An end of data in one direction is passed
// on as a half-close when the other side can take it, so that a request sent and shut can still be answered. A side
// that cannot (a Hysteria2 stream) leaves the other direction only p.halfCloseIdle without data, and so does the target's
// own end: a client that keeps such a connection in its pool must not hold a stream of the tunnel. A tunnel with no data
// in either direction for p.idle is closed.
func (p *Proxy) relay(client, up net.Conn) {
	moved := &movement{start: time.Now()}
	closeBoth := func() {
		_ = client.Close()
		_ = up.Close()
	}
	var mu sync.Mutex // the limit and the timer
	limit := p.idle
	var timer *time.Timer
	mu.Lock()
	timer = time.AfterFunc(limit, func() {
		mu.Lock()
		defer mu.Unlock()
		wait := limit
		if moved.writing.Load() > 0 {
			wait = p.idle // whoever takes the data is slow, and has not said that it is gone
		}
		quiet := moved.quiet()
		if quiet >= wait {
			go closeBoth()
			return
		}
		timer.Reset(min(limit, wait-quiet))
	})
	mu.Unlock()
	var done sync.WaitGroup
	done.Add(2)
	pump := func(dst, src net.Conn) {
		defer done.Done()
		if err := copyDirection(dst, src, moved); err != nil {
			closeBoth() // a reset, a timeout, or the other side's close: nothing more to say
			return
		}
		if half, ok := dst.(interface{ CloseWrite() error }); ok {
			if err := half.CloseWrite(); !errors.Is(err, errors.ErrUnsupported) && src == client {
				return
			}
		}
		mu.Lock()
		limit = min(limit, p.halfCloseIdle)
		moved.touch()
		timer.Reset(limit)
		mu.Unlock()
	}
	go pump(up, client)
	pump(client, up)
	done.Wait()
	mu.Lock()
	timer.Stop()
	mu.Unlock()
	closeBoth()
}

// idleConn gives a connection a deadline that moves with every read and write, for the requests that go through
// net/http, which does not keep an idle time of its own for a body.
type idleConn struct {
	net.Conn
	idle time.Duration
}

func (c idleConn) Read(b []byte) (int, error) {
	_ = c.Conn.SetReadDeadline(time.Now().Add(c.idle))
	return c.Conn.Read(b)
}

func (c idleConn) Write(b []byte) (int, error) {
	_ = c.Conn.SetWriteDeadline(time.Now().Add(c.idle))
	return c.Conn.Write(b)
}
