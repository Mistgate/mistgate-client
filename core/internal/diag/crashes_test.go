package diag

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCrashesOfTheLastSevenDays(t *testing.T) {
	dir, now := t.TempDir(), time.Unix(1_800_000_000, 0)
	open := func() *CrashLog {
		c := OpenCrashLog(dir)
		c.Now = func() time.Time { return now }
		return c
	}
	if got := open().Get(); got != nil {
		t.Fatalf("no crashes: %+v", got)
	}
	open().Add(false)
	first := now.Unix()
	now = now.Add(6 * 24 * time.Hour)
	open().Add(false) // each run of the service opens the log anew
	if got := open().Get(); got == nil || !slices.Equal(got.Unix, []int64{now.Unix(), first}) || got.Often {
		t.Fatalf("two crashes: %+v", got)
	}
	now = now.Add(2 * 24 * time.Hour)
	c := open()
	if got := c.Get(); got == nil || len(got.Unix) != 1 || got.Unix[0] == first {
		t.Fatalf("one is 8 days old: %+v", got)
	}
	c.Prune()
	if data, _ := os.ReadFile(filepath.Join(dir, crashFile)); string(data) != `{"unix":[1800518400],"often":false}` {
		t.Fatalf("on the disk: %s", data)
	}
	now = now.Add(-3 * 24 * time.Hour) // the clock was ahead when it was noted
	if got := c.Get(); got != nil {
		t.Fatalf("a crash in the future: %+v", got)
	}
}

func TestOftenIsOfTheLastCrashAndOfItsDay(t *testing.T) {
	c, now := OpenCrashLog(t.TempDir()), time.Unix(1_800_000_000, 0)
	c.Now = func() time.Time { return now }
	c.Add(true)
	if !c.Get().Often {
		t.Fatal("many in a row")
	}
	now = now.Add(25 * time.Hour)
	if got := c.Get(); got == nil || got.Often {
		t.Fatalf("a day later: %+v", got)
	}
	c.Add(true)
	c.Add(false)
	if c.Get().Often {
		t.Fatal("the last one came alone")
	}
}

func TestTheCrashLogIsBoundedAndOutlivesABrokenFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, crashFile), []byte(`{"unix":[1`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := OpenCrashLog(dir)
	for range crashMax + 5 {
		c.Add(true)
	}
	if got := OpenCrashLog(dir).Get(); got == nil || len(got.Unix) != crashMax {
		t.Fatalf("kept: %+v", got)
	}
}

func TestOnlyGetTellsOfTheCrashes(t *testing.T) {
	var crashes *Crashes
	runner := NewRunner(Config{Crashes: func() *Crashes { return crashes }}, nil)
	if data, _ := json.Marshal(runner.Get()); string(data) != `{"state":"idle","step":0,"pct":0,"error":"","result":null}` {
		t.Fatalf("none: %s", data)
	}
	crashes = &Crashes{Unix: []int64{7, 5}, Often: true}
	if data, _ := json.Marshal(runner.Get()); string(data) != `{"state":"idle","step":0,"pct":0,"error":"","result":null,"crashes":{"unix":[7,5],"often":true}}` {
		t.Fatalf("two: %s", data)
	}
}
