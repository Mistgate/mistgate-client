package subs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mistgate/mistgate-client/core/internal/ipcsize"
)

func TestANoticeIsWholeUpToTheLimitOfThePanel(t *testing.T) {
	whole := strings.Repeat("я", 1000)
	if got := shortNotice(whole); got != whole {
		t.Errorf("a notice of 1000 characters came out with %d", len([]rune(got)))
	}
	cut := shortNotice(whole + "я")
	if len([]rune(cut)) != 1000 || !strings.HasSuffix(cut, "я…") || shortNotice(cut) != cut {
		t.Errorf("a longer one: %d characters, ends in %q", len([]rune(cut)), string([]rune(cut)[998:]))
	}
}

func TestANoticeKeepsItsParagraphs(t *testing.T) {
	for text, want := range map[string]string{
		"One  line\tof text ":                       "One line of text",
		"\n\n First\r\nsecond\rthird\n":             "First\nsecond\nthird",
		"First\n\n \n\t\nsecond\x00\x1b[31m\u009b.": "First\n\nsecond [31m .",
		"limited\n":         "limited",
		" \n \r\n ":         "",
		"a\u2028b\u2029\vc": "a b c",
	} {
		if got := shortNotice(text); got != want || shortNotice(got) != got {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	whole := strings.Repeat("я\n", 499) + "яя"
	if got := shortNotice(whole); got != whole {
		t.Errorf("1000 characters with their line ends came out with %d", len([]rune(got)))
	}
	if cut := shortNotice(whole + "\nя"); len([]rune(cut)) > 1000 || !strings.HasSuffix(cut, "я…") {
		t.Errorf("a longer one ends in %q", cut[len(cut)-8:])
	}
	// the name of a placeholder is shown in the sheet that adds a link: one line
	if got, _ := refusedProfile([]any{map[string]any{"server": "0.0.0.0", "name": "No\n\naccess"}}); got != "No access" {
		t.Errorf("a refusal: %q", got)
	}
}

func TestProviderFieldsCannotOversizePublicSubscription(t *testing.T) {
	long := strings.Repeat("x", 40000)
	notice, refused := refusedProfile([]any{map[string]any{"server": "0.0.0.0", "name": long}})
	if !refused || len([]rune(notice)) != 500 {
		t.Fatal("provider refusal notice was not bounded")
	}
	servers := make([]Server, maxServers)
	for i := range servers {
		servers[i] = Server{
			ID: long, Name: long, Protocol: long, Node: long, Country: long, City: long, Via: long,
			Version: long, Load: long, Label: long, NodeLabel: long, ViaCountry: "US",
		}
	}
	telegram := make([]Telegram, 40)
	for i := range telegram {
		telegram[i] = Telegram{Node: long, City: long, Via: long, Link: "tg://proxy?server=example&secret=" + strings.Repeat("a", 2100)}
	}
	request := &DebugRequest{ID: long, Level: long, Note: long, ExpiresUnix: 1<<62 - 1}
	sub := Subscription{
		ID: long, Kind: long, Name: long, Host: long, Error: long, Notice: long,
		Servers: servers, Telegram: telegram, Debug: &Debug{Intake: true, Request: request},
		ReportLast: &ReportLast{Error: long}, UnsupportedKinds: map[string]int{long: 1, "vless (transport)": 1},
	}
	store := &Store{state: diskState{Subscriptions: []storedSubscription{{Subscription: sub}}}}
	listed := store.List()
	line, err := json.Marshal(map[string]any{"id": 1, "result": map[string]any{"subs": listed}})
	if err != nil {
		t.Fatal("could not encode the bounded subscription list")
	}
	if len(line) > ipcsize.MaxLineBytes {
		t.Fatalf("public subscription list is %d bytes; limit is %d", len(line), ipcsize.MaxLineBytes)
	}
	if len(listed) != 1 || len(listed[0].Servers) == 0 || len(listed[0].Servers) >= maxServers {
		t.Fatalf("the public server list was not shortened to fit its bound")
	}
	got := listed[0]
	if len([]rune(got.Host)) > 64 || len([]rune(got.Servers[0].Node)) > 64 || len([]rune(got.Servers[0].Via)) > 64 ||
		len([]rune(got.Telegram[0].Node)) > 64 || len([]rune(got.Telegram[0].Via)) > 64 || len(got.Telegram[0].Link) > 2048 || len([]rune(got.ReportLast.Error)) > 64 {
		t.Fatal("a provider-controlled public field exceeded its bound")
	}
}
