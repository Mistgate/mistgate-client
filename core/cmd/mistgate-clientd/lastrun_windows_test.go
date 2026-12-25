//go:build windows

package main

import (
	"os"
	"reflect"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestTheMarkIsKeptBetweenRuns(t *testing.T) {
	if os.Getenv("CI") == "" {
		t.Skip("writes to the registry: on CI only")
	}
	const path = `SOFTWARE\MistgateClientRunTest`
	key, err := openRunKey(registry.CURRENT_USER, path)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	want := runMark{Alive: true, Bypass: true, Crashes: []int64{5, 9}}
	saveMark(key, want)
	key.Close()
	if key, err = openRunKey(registry.CURRENT_USER, path); err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	if got := loadMark(key); !reflect.DeepEqual(got, want) {
		t.Fatalf("kept %+v, want %+v", got, want)
	}
	// Windows refuses a lasting key under one that goes with the restart: this is how a volatile one shows
	if sub, _, err := registry.CreateKey(key, "lasting", registry.ALL_ACCESS); err == nil {
		sub.Close()
		_ = registry.DeleteKey(key, "lasting")
		t.Fatal("the key outlives a restart of Windows")
	}
}
