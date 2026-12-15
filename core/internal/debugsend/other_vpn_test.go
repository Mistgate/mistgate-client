package debugsend

import (
	"github.com/mistgate/mistgate-client/core/internal/diag"
	"testing"
)

func TestOtherVPNLine(t *testing.T) {
	b, err := Build(Input{Parts: []string{"system"}, OtherVPN: diag.OtherVPN{Adapters: []string{"wintun", "happ"}, DefaultRoute: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Lines) != 2 {
		t.Fatalf("lines: %+v", b.Lines)
	}
	l := b.Lines[1]
	if l.Src != "system" || l.Msg != "other vpn" || l.KV["engine"] != "wintun,happ" || l.KV["state"] != "default_route" || l.KV["count"] != "2" {
		t.Fatalf("line: %+v", l)
	}
}
