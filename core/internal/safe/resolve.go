package safe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// In Russian networks plain UDP/53 to the well-known public resolvers is redirected to a national one, which answers
// NXDOMAIN (with aa) for blocked names, and a provider's own resolver may lie as well. TCP/53 and DoH to the same
// addresses are not touched, and DoH by address is not cut by the name in the SNI. So when the system and the own
// resolver have nothing, the name is asked by DoH of each of these, then over TCP/53, then the last address that
// worked is used. The sockets are the process's own and bound to no adapter: with a tunnel up they go through it.
// ponytail: serial, each try bounded by fallbackWait; upgrade = race them if a dead network costs too much.
var (
	fallbackServers = []netip.Addr{netip.MustParseAddr("9.9.9.9"), netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}
	fallbackWait    = 3 * time.Second

	// dohLookup and tcpLookup ask one server; variables for the test.
	dohLookup = dohAsk
	tcpLookup = func(ctx context.Context, server netip.Addr, host string) ([]netip.Addr, error) {
		resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(server.String(), "53"))
		}}
		return resolver.LookupNetIP(ctx, "ip", host+".") // absolute: no search suffix of this machine is appended
	}
)

// Fallback asks the public resolvers by DoH and by TCP/53, all at once (a network may cut either), and takes the first
// answer with an address that usable accepts. When none gives one, it returns the address remembered for the name, if
// usable accepts that.
func Fallback(ctx context.Context, host string, usable func(netip.Addr) bool) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, fallbackWait)
	defer cancel()
	lookups := []func(context.Context, netip.Addr, string) ([]netip.Addr, error){dohLookup, tcpLookup}
	answers := make(chan []netip.Addr, len(lookups)*len(fallbackServers))
	for _, lookup := range lookups {
		for _, server := range fallbackServers {
			go func() {
				defer Recover("dns fallback")
				found, err := lookup(ctx, server, host)
				if err != nil {
					found = nil
				}
				answers <- Keep(found, usable)
			}()
		}
	}
	for range cap(answers) {
		if found := <-answers; len(found) != 0 {
			slog.Info("dns fallback answered")
			return found, nil
		}
	}
	if ip, ok := remembered(host); ok && usable(ip) {
		slog.Info("dns fallback: remembered address used")
		return []netip.Addr{ip}, nil
	}
	return nil, errors.New("no address")
}

// Keep is the addresses (unmapped) that usable accepts.
func Keep(addresses []netip.Addr, usable func(netip.Addr) bool) []netip.Addr {
	var kept []netip.Addr
	for _, address := range addresses {
		if address = address.Unmap(); usable(address) {
			kept = append(kept, address)
		}
	}
	return kept
}

// dohAsk is a DoH POST (RFC 8484) to https://<server>/dns-query for the A and the AAAA of the host. The certificate
// is checked: the public resolvers have the address in it.
func dohAsk(ctx context.Context, server netip.Addr, host string) ([]netip.Addr, error) {
	client := &http.Client{Transport: &http.Transport{ForceAttemptHTTP2: true}, // no proxy: the zero Proxy is none
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	name, err := dnsmessage.NewName(strings.TrimSuffix(host, ".") + ".")
	if err != nil {
		return nil, err
	}
	var found []netip.Addr
	var lastErr error
	for _, kind := range []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA} {
		query, err := (&dnsmessage.Message{
			Header:    dnsmessage.Header{RecursionDesired: true},
			Questions: []dnsmessage.Question{{Name: name, Type: kind, Class: dnsmessage.ClassINET}},
		}).Pack()
		if err != nil {
			return nil, err
		}
		got, err := dohOnce(ctx, client, "https://"+net.JoinHostPort(server.String(), "443")+"/dns-query", query)
		found, lastErr = append(found, got...), err
		if err != nil && ctx.Err() != nil {
			break
		}
	}
	if len(found) != 0 {
		return found, nil
	}
	return nil, lastErr
}

func dohOnce(ctx context.Context, client *http.Client, url string, query []byte) ([]netip.Addr, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(query))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/dns-message")
	request.Header.Set("Accept", "application/dns-message")
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("doh request failed") // the client's error names the URL
	}
	defer response.Body.Close()
	if mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type")); response.StatusCode != http.StatusOK || err != nil || mediaType != "application/dns-message" {
		return nil, errors.New("doh bad response")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var message dnsmessage.Message
	if err := message.Unpack(body); err != nil || !message.Response || message.RCode != dnsmessage.RCodeSuccess {
		return nil, errors.New("doh no answer")
	}
	var found []netip.Addr
	for _, answer := range message.Answers {
		switch body := answer.Body.(type) {
		case *dnsmessage.AResource:
			found = append(found, netip.AddrFrom4(body.A))
		case *dnsmessage.AAAAResource:
			found = append(found, netip.AddrFrom16(body.AAAA).Unmap())
		}
	}
	return found, nil
}

// CachePath is the file of the last working address of each host; the service sets it once at start. "": none.
var CachePath string

const (
	cacheMax   = 64
	cacheFresh = 24 * time.Hour
)

// cached is all the file holds of a host: its name, the address and when it was seen working.
type cached struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
	At   int64  `json:"at"`
}

var cacheMu sync.Mutex

func readCache() []cached {
	var list struct {
		Hosts []cached `json:"hosts"`
	}
	if data, err := os.ReadFile(CachePath); err == nil && json.Unmarshal(data, &list) == nil {
		return list.Hosts
	}
	return nil // missing or damaged: start again
}

func remembered(host string) (netip.Addr, bool) {
	if CachePath == "" {
		return netip.Addr{}, false
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	for _, entry := range readCache() {
		if address, err := netip.ParseAddr(entry.IP); err == nil && entry.Name == name {
			return address.Unmap(), true
		}
	}
	return netip.Addr{}, false
}

// Remember writes down the address a host was reached at. The file keeps the newest cacheMax names and is replaced
// whole, so a crash leaves the old one or the new one. It is skipped when the same address was written lately.
// Safe to keep: TLS still checks the name and the node protocols have their own keys.
func Remember(host string, address netip.Addr) {
	if CachePath == "" || !address.IsValid() {
		return
	}
	name, now := strings.ToLower(strings.TrimSuffix(host, ".")), time.Now()
	cacheMu.Lock()
	defer cacheMu.Unlock()
	hosts := []cached{{Name: name, IP: address.Unmap().String(), At: now.Unix()}}
	for _, entry := range readCache() {
		if entry.Name != name {
			hosts = append(hosts, entry)
		} else if entry.IP == hosts[0].IP && now.Sub(time.Unix(entry.At, 0)) < cacheFresh {
			return
		}
	}
	data, err := json.Marshal(struct {
		Hosts []cached `json:"hosts"`
	}{hosts[:min(len(hosts), cacheMax)]})
	if err != nil {
		return
	}
	temp, err := os.CreateTemp(filepath.Dir(CachePath), ".resolved-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(temp.Name())
	if _, err = temp.Write(data); err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		_ = os.Rename(temp.Name(), CachePath)
	}
}
