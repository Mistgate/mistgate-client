//go:build windows

package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func dnsAnswerA(t *testing.T, query []byte, address string) []byte {
	t.Helper()
	var p dnsmessage.Parser
	header, err := p.Start(query)
	if err != nil {
		t.Fatal(err)
	}
	question, err := p.Question()
	if err != nil {
		t.Fatal(err)
	}
	header.Response = true
	b := dnsmessage.NewBuilder(nil, header)
	_ = b.StartQuestions()
	_ = b.Question(question)
	_ = b.StartAnswers()
	_ = b.AResource(dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.AResource{A: netip.MustParseAddr(address).As4()})
	out, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type fakeStep struct {
	calls  atomic.Int32
	answer func(query []byte) []byte
}

func (s *fakeStep) ask(_ context.Context, query []byte) []byte {
	s.calls.Add(1)
	return s.answer(query)
}

func TestStubAnswer(t *testing.T) {
	query := dnsQuery(t, 1, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	for address, want := range map[string]bool{"0.0.0.0": true, "127.0.0.1": true, "10.1.2.3": true, "198.18.0.5": true, "93.184.215.14": false} {
		if got := stubAnswer(dnsAnswerA(t, query, address)); got != want {
			t.Errorf("stubAnswer(%s) = %t", address, got)
		}
	}
	if stubAnswer(query) || stubAnswer([]byte{1, 2}) {
		t.Error("a question or garbage counted as a stub answer")
	}
}

func TestDNSChainOrderStubsAndStick(t *testing.T) {
	query := dnsQuery(t, 7, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	dead := &fakeStep{answer: func([]byte) []byte { return nil }}
	stub := &fakeStep{answer: func(q []byte) []byte { return dnsAnswerA(t, q, "0.0.0.0") }}
	good := &fakeStep{answer: func(q []byte) []byte { return dnsAnswerA(t, q, "93.184.215.14") }}
	chain := &dnsChain{steps: []dnsStep{dead, stub, good}}
	if answer := chain.exchange(context.Background(), query); answer == nil || stubAnswer(answer) {
		t.Fatalf("answer = %v", answer)
	}
	if dead.calls.Load() != 1 || stub.calls.Load() != 1 || good.calls.Load() != 1 {
		t.Fatalf("first: %d %d %d", dead.calls.Load(), stub.calls.Load(), good.calls.Load())
	}
	// the step that answered is asked first now
	_ = chain.exchange(context.Background(), query)
	if dead.calls.Load() != 1 || good.calls.Load() != 2 {
		t.Fatalf("second: %d %d", dead.calls.Load(), good.calls.Load())
	}
	// and only for a while
	chain.until = time.Now().Add(-time.Second)
	_ = chain.exchange(context.Background(), query)
	if dead.calls.Load() != 2 {
		t.Fatalf("after the stick: %d", dead.calls.Load())
	}
	if (&dnsChain{steps: []dnsStep{dead, stub}}).exchange(context.Background(), query) != nil {
		t.Fatal("no real answer, yet one came back")
	}
}

func TestNoTunnelOutbound(t *testing.T) {
	good := &fakeStep{answer: func(q []byte) []byte {
		answer := dnsAnswerA(t, q, "93.184.215.14")
		answer[0], answer[1] = 0, 0 // a resolver may answer with id 0
		return answer
	}}
	out := noTunnelOutbound{chain: &dnsChain{steps: []dnsStep{good}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := out.DialTCP(ctx, netip.MustParseAddrPort("192.0.2.1:443")); err != ErrNoTunnel {
		t.Fatalf("DialTCP 443: %v", err)
	}

	// UDP: the answer comes back from where the question went, with the question's id
	flow, err := out.ListenUDP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := flow.WriteTo([]byte("x"), netip.MustParseAddrPort("192.0.2.1:443")); err != ErrNoTunnel {
		t.Fatalf("WriteTo 443: %v", err)
	}
	server := netip.MustParseAddrPort("198.18.0.2:53")
	query := dnsQuery(t, 0x1234, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	if err := flow.WriteTo(query, server); err != nil {
		t.Fatal(err)
	}
	answer, from, err := flow.ReadFrom()
	if err != nil || from != server || answer[0] != 0x12 || answer[1] != 0x34 || stubAnswer(answer) {
		t.Fatalf("ReadFrom = %v, %v, %v", answer, from, err)
	}
	_ = flow.Close()
	if _, _, err := flow.ReadFrom(); err == nil {
		t.Fatal("a closed flow reads")
	}

	// TCP: two questions on one connection
	conn, err := out.DialTCP(ctx, netip.MustParseAddrPort("198.18.0.2:53"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	for _, id := range []uint16{1, 2} {
		query := dnsQuery(t, id, "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
		if _, err := conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(query))), query...)); err != nil {
			t.Fatal(err)
		}
		var size [2]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			t.Fatal(err)
		}
		answer := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(conn, answer); err != nil {
			t.Fatal(err)
		}
		if binary.BigEndian.Uint16(answer) != id || !bytes.Equal(answer[12:len(query)], query[12:]) {
			t.Fatalf("tcp answer %d = %v", id, answer)
		}
	}
}
