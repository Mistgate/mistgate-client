package netcfg

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
)

// windowsAdapter is an adapter that Windows can lose: its reads end with the error put into end.
type windowsAdapter struct {
	luid   uint64
	end    chan error
	closed atomic.Bool
	wrote  atomic.Int32
}

func (d *windowsAdapter) File() *os.File                         { return nil }
func (d *windowsAdapter) Read([][]byte, []int, int) (int, error) { return 0, <-d.end }
func (d *windowsAdapter) Write(bufs [][]byte, _ int) (int, error) {
	if d.closed.Load() {
		return 0, os.ErrClosed
	}
	d.wrote.Add(1)
	return len(bufs), nil
}
func (d *windowsAdapter) MTU() (int, error)        { return 1500, nil }
func (d *windowsAdapter) Name() (string, error)    { return "test", nil }
func (d *windowsAdapter) Events() <-chan tun.Event { return nil }
func (d *windowsAdapter) Close() error             { d.closed.Store(true); return nil }
func (d *windowsAdapter) BatchSize() int           { return 1 }
func (d *windowsAdapter) LUID() uint64             { return d.luid }

// windowsWithAdapters gives an adapter for each call; refuse makes the next calls fail. No interface has these LUIDs, so
// nothing of the computer's network is touched.
func windowsWithAdapters(t *testing.T) (made *[]*windowsAdapter, refuse *bool) {
	made, refuse = new([]*windowsAdapter), new(bool)
	was := openDevice
	openDevice = func(int) (adapterDevice, error) {
		if *refuse {
			return nil, errors.New("refused")
		}
		d := &windowsAdapter{luid: uint64(len(*made) + 1), end: make(chan error, 1)}
		*made = append(*made, d)
		return d, nil
	}
	persistentDevice.pump, persistentDevice.active = nil, nil
	t.Cleanup(func() { openDevice, persistentDevice.pump, persistentDevice.active = was, nil, nil })
	return made, refuse
}

func created(t *testing.T) *Adapter {
	t.Helper()
	adapter, err := Create(1500)
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

// ends makes the adapter's reads end so, and waits until that is known.
func (d *windowsAdapter) ends(t *testing.T, with error) {
	t.Helper()
	pump := persistentDevice.pump
	d.end <- with
	for range 100 {
		if len(d.end) == 0 && pump.gone.Load() == errors.Is(with, os.ErrClosed) {
			time.Sleep(20 * time.Millisecond)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the end of the reads was not noticed")
}

func TestALostAdapterIsReplaced(t *testing.T) {
	made, refuse := windowsWithAdapters(t)
	first := created(t)
	(*made)[0].ends(t, os.ErrClosed)
	*refuse = true
	if _, err := Create(1500); err == nil {
		t.Fatal("an adapter where Windows gave none")
	}
	if !(*made)[0].closed.Load() {
		t.Error("the lost adapter was not closed")
	}
	*refuse = false
	second := created(t)
	if len(*made) != 2 || second.LUID() == first.LUID() {
		t.Fatalf("%d adapters were made, the LUID is %d after %d", len(*made), second.LUID(), first.LUID())
	}
	if _, err := second.Device().Write([][]byte{make([]byte, 64)}, 0); err != nil || (*made)[1].wrote.Load() != 1 {
		t.Errorf("a packet does not reach the new adapter: %v", err)
	}
	if _, err := first.Device().Write([][]byte{make([]byte, 64)}, 0); err == nil {
		t.Error("the session before still writes")
	}
}

// To close an adapter that lives takes Windows down (see ringDevice): one that still may is never closed.
func TestALivingAdapterIsNeverClosed(t *testing.T) {
	for name, end := range map[string]error{"at work": nil, "a read failed": errors.New("invalid data")} {
		t.Run(name, func(t *testing.T) {
			made, _ := windowsWithAdapters(t)
			created(t)
			if end != nil {
				(*made)[0].ends(t, end)
			}
			persistentDevice.active = nil // its Close asks Windows to clear an interface that is not there
			created(t)
			if len(*made) != 1 || (*made)[0].closed.Load() {
				t.Errorf("%d adapters were made, the first was closed: %v", len(*made), (*made)[0].closed.Load())
			}
		})
	}
}
