package xray_test

import (
	"context"
	"io"
	"net/netip"
	"testing"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/profile"
	"github.com/mistgate/mistgate-client/core/internal/xray"
	"github.com/mistgate/mistgate-client/core/internal/xray/xraytest"
	"github.com/xtls/xray-core/transport/internet/splithttp"
	"google.golang.org/protobuf/proto"
)

// Xray's own server, set in each of the ways: the client that was told of it gets through, and the one that was not does
// not. The second half says that the setting is one a server insists on.
func TestAServerWithItsOwnXHTTPSettings(t *testing.T) {
	echo := netip.MustParseAddrPort(xraytest.TCPEcho(t))
	for name, c := range map[string]struct {
		extra  profile.XHTTPExtra
		breaks bool // a client with the defaults does not get through
	}{
		"padding, header":      {profile.XHTTPExtra{PaddingObfs: true, PaddingPlacement: "header", PaddingHeader: "X-Pad"}, true},
		"padding, cookie":      {profile.XHTTPExtra{PaddingObfs: true, PaddingPlacement: "cookie", PaddingKey: "pad"}, true},
		"padding, query":       {profile.XHTTPExtra{PaddingObfs: true, PaddingPlacement: "query", PaddingKey: "pad", PaddingMethod: "tokenish"}, true},
		"padding, its default": {profile.XHTTPExtra{PaddingObfs: true}, true},
		"session, header":      {profile.XHTTPExtra{SessionPlacement: "header"}, true},
		"session, cookie":      {profile.XHTTPExtra{SessionPlacement: "cookie", SessionKey: "sid"}, true},
		"sequence, header":     {profile.XHTTPExtra{SeqPlacement: "header"}, true},
		"both, query":          {profile.XHTTPExtra{SessionPlacement: "query", SeqPlacement: "query", SessionKey: "a", SeqKey: "b"}, true},
		"data, header":         {profile.XHTTPExtra{DataPlacement: "header", DataKey: "X-D", ChunkSize: [2]int32{1000, 1000}, MaxEachPostBytes: [2]int32{3000, 3000}}, true},
		"data, cookie":         {profile.XHTTPExtra{DataPlacement: "cookie", MaxEachPostBytes: [2]int32{3000, 3000}}, true},
		"small posts":          {profile.XHTTPExtra{MaxEachPostBytes: [2]int32{5000, 5000}}, true},
		"PUT":                  {profile.XHTTPExtra{UplinkMethod: "PUT"}, false},
		"headers":              {profile.XHTTPExtra{Headers: map[string]string{"X-Token": "1"}, NoGRPCHeader: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			q := xraytest.RealityProfile("xhttp", "", "packet-up")
			q.XHTTP = &c.extra
			p := xraytest.Server(t, q, "")
			roundTripTCP(t, start(t, p), echo.Addr().String(), echo.Port(), 64<<10)
			if !c.breaks {
				return
			}
			plain := *p
			plain.XHTTP = nil
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			conn, err := start(t, &plain).DialTCP(ctx, echo.Addr().String(), echo.Port())
			if err != nil {
				return
			}
			defer conn.Close()
			go func() { _, _ = conn.Write(make([]byte, 64<<10)) }()
			done := make(chan error, 1)
			go func() { _, err := io.ReadFull(conn, make([]byte, 64<<10)); done <- err }()
			select {
			case err := <-done:
				if err == nil {
					t.Error("a client that knows nothing of it gets through: the test shows nothing")
				}
			case <-ctx.Done():
			}
		})
	}
}

// The server above is made by the same code as the client, so a mistake in both would not show. These are the values of
// Xray's own loader (infra/conf, SplitHTTPConfig.Build) for the same settings.
func TestXHTTPSettingsAreAsXrayLoadsThem(t *testing.T) {
	load := func(e *profile.XHTTPExtra) *splithttp.Config {
		p := xraytest.RealityProfile("xhttp", "", "packet-up")
		p.Host, p.Port, p.UUID, p.XHTTP = "127.0.0.1", 443, xraytest.UUID, e
		stream, err := xray.StreamConfig(&p)
		if err != nil {
			t.Fatal(err)
		}
		message, err := stream.TransportSettings[0].Settings.GetInstance()
		if err != nil {
			t.Fatal(err)
		}
		return message.(*splithttp.Config)
	}
	if !proto.Equal(load(nil), load(&profile.XHTTPExtra{})) {
		t.Error("a link that says nothing changes the defaults")
	}
	all := load(&profile.XHTTPExtra{Headers: map[string]string{"X-A": "b"}, NoGRPCHeader: true, PaddingObfs: true, PaddingKey: "pk", PaddingHeader: "PH",
		PaddingPlacement: "cookie", PaddingMethod: "tokenish", UplinkMethod: "PUT", SessionPlacement: "query", SessionKey: "sk", SeqPlacement: "cookie",
		SeqKey: "qk", DataPlacement: "header", DataKey: "DK", ChunkSize: [2]int32{100, 200}, MaxEachPostBytes: [2]int32{300, 400}})
	if all.Headers["X-A"] != "b" || !all.NoGRPCHeader || !all.XPaddingObfsMode || all.XPaddingKey != "pk" || all.XPaddingHeader != "PH" ||
		all.XPaddingPlacement != "cookie" || all.XPaddingMethod != "tokenish" || all.UplinkHTTPMethod != "PUT" || all.SessionIDPlacement != "query" ||
		all.SessionIDKey != "sk" || all.SeqPlacement != "cookie" || all.SeqKey != "qk" || all.UplinkDataPlacement != "header" || all.UplinkDataKey != "DK" ||
		all.UplinkChunkSize.From != 100 || all.UplinkChunkSize.To != 200 || all.ScMaxEachPostBytes.From != 300 || all.ScMaxEachPostBytes.To != 400 {
		t.Errorf("%v", all)
	}
	for place, keys := range map[string][3]string{"header": {"X-Session", "X-Seq", "X-Data"}, "cookie": {"x_session", "x_seq", "x_data"}, "query": {"x_session", "x_seq", "X-Data"}} {
		e := profile.XHTTPExtra{SessionPlacement: place, SeqPlacement: place}
		if place != "query" { // not a place for the data
			e.DataPlacement = place
		}
		if got := load(&e); got.SessionIDKey != keys[0] || got.SeqKey != keys[1] || got.UplinkDataKey != keys[2] {
			t.Errorf("%s: %s, %s, %s", place, got.SessionIDKey, got.SeqKey, got.UplinkDataKey)
		}
	}
}
