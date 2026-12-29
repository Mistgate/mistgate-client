package ipc

import (
	"encoding"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/debugsend"
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"github.com/mistgate/mistgate-client/core/internal/engine"
	"github.com/mistgate/mistgate-client/core/internal/geo"
	"github.com/mistgate/mistgate-client/core/internal/proxy"
	"github.com/mistgate/mistgate-client/core/internal/session"
	"github.com/mistgate/mistgate-client/core/internal/settings"
	"github.com/mistgate/mistgate-client/core/internal/subs"
)

// "Hide personal info" in the window puts dots in the place of every text of the service whose field it does not know as a
// code. Then a new code that is also a word of the screens ("part", "off") would take that word off them. So a new text field
// is to be sorted: a code goes into CODES or WORDS of ui/src/live-hide.ts, one that may say something of the person into personal.
func TestTextFieldsAreSortedForHiding(t *testing.T) {
	const personal = "apps file ips kv last_server last_sub link msg note own_name password site sites src"
	source, err := os.ReadFile("../../../ui/src/live-hide.ts")
	if err != nil {
		t.Fatal(err)
	}
	lists := regexp.MustCompile(`(?s)const (?:CODES|WORDS|VERSIONS|NAMES|COVERED) = new (?:Set|Map)\(.*?\);`).FindAllString(string(source), -1)
	if len(lists) != 5 {
		t.Fatalf("found %d of the 5 lists in live-hide.ts", len(lists))
	}
	sorted := map[string]bool{}
	for _, name := range regexp.MustCompile(`[a-z_]+`).FindAllString(strings.Join(lists, " ")+personal, -1) {
		sorted[name] = true
	}
	texts, seen := reflect.TypeFor[encoding.TextMarshaler](), map[reflect.Type]bool{}
	var walk func(of reflect.Type, name string)
	walk = func(of reflect.Type, name string) {
		switch kind := of.Kind(); {
		case kind == reflect.String || kind == reflect.Interface || of.Implements(texts):
			if !sorted[name] {
				t.Errorf("the text field %q is not sorted for “Hide personal info”: see the comment of this test", name)
			}
		case kind == reflect.Pointer || kind == reflect.Slice || kind == reflect.Array || kind == reflect.Map:
			walk(of.Elem(), name)
		case kind == reflect.Struct && !seen[of]:
			seen[of] = true
			for i := range of.NumField() {
				field := of.Field(i)
				tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
				if tag != "-" && tag != "catalog" && tag != "targets" { // the last two are lists of the app's own
					walk(field.Type, tag)
				}
			}
		}
	}
	// what the methods and the events carry, but for the few answers that are put together by hand
	for _, answer := range []any{session.Status{}, session.Moves{}, settings.Settings{}, subs.Subscription{}, geo.Routes{}, geo.Lists{}, geo.Check{}, diag.State{}, diag.SpeedTestState{},
		engine.BypassState{}, engine.LiveResult{}, engine.AppInfo{}, proxy.State{}, damagedState{}, ServerHost{}, LogEntry{}, debugsend.Line{}, RPCError{}} {
		walk(reflect.TypeOf(answer), "")
	}
}
