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
	if data, _ := os.ReadFile(filepath.Join(dir, crashFile)); string(data) != `{"unix":[1800518400],"often":0}` {
		t.Fatalf("on the disk: %s", data)
	}
}

// Of a clock that was ahead: not shown, and it does not come up when its time comes.
func TestACrashInTheFuture(t *testing.T) {
	c, now := OpenCrashLog(t.TempDir()), time.Unix(1_800_000_000, 0)
	c.Now = func() time.Time { return now }
	c.Add(true)
	now = now.Add(-3 * time.Hour)
	if got := c.Get(); got != nil {
		t.Fatalf("shown: %+v", got)
	}
	c.Add(false) // the clock may be behind now, so nothing is lost yet
	if got := c.Get(); got == nil || got.Often {
		t.Fatalf("this one came alone: %+v", got)
	}
	now = now.Add(4 * time.Hour)
	if got := c.Get(); got == nil || !slices.Equal(got.Unix, []int64{1_800_000_000, 1_800_000_000 - 3*3600}) || !got.Often {
		t.Fatalf("the clock was behind: %+v", got)
	}
	now = now.Add(-2 * time.Hour)
	c.Prune()
	now = now.Add(4 * time.Hour)
	if got := c.Get(); got == nil || len(got.Unix) != 1 || got.Often {
		t.Fatalf("it came up later: %+v", got)
	}
}

func TestACrashThatCouldNotBeWrittenIsWrittenLater(t *testing.T) {
	dir := t.TempDir()
	c := OpenCrashLog(dir)
	block := filepath.Join(dir, crashFile+".tmp")
	if err := os.Mkdir(block, 0o700); err != nil {
		t.Fatal(err)
	}
	c.Add(false)
	if OpenCrashLog(dir).Get() != nil {
		t.Fatal("the disk takes it")
	}
	_ = os.Remove(block)
	c.Prune()
	if OpenCrashLog(dir).Get() == nil {
		t.Fatal("lost with this run")
	}
}

func TestOftenLastsADay(t *testing.T) {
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
	now = now.Add(12 * time.Minute)
	c.Add(false) // one more, alone: it still keeps stopping
	if !c.Get().Often {
		t.Fatal("one more crash made it well")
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
