package diag

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mistgate/mistgate-client/core/internal/safe"
	"github.com/mistgate/mistgate-client/core/internal/stun"
	"golang.org/x/net/dns/dnsmessage"
)

type dnsAnswer struct {
	Addresses []netip.Addr
	Answered  bool
	NXDomain  bool
}

var dnsQueryID atomic.Uint32

func checkSTUN(ctx context.Context, physical interfaceInfo, config Config) []uint16 {
	if len(config.STUNServers) == 0 {
		return nil
	}
	conn, err := listenPacketBound(ctx, physical, "udp4")
	if err != nil {
		return nil
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Now()) })
	defer stop()
	type pendingRequest struct {
		server int
		addr   *net.UDPAddr
		data   []byte
	}
	requests := make([]pendingRequest, 0, len(config.STUNServers))
	for i, endpoint := range config.STUNServers {
		host, port, err := parseEndpoint(endpoint, 3478)
		if err != nil {
			continue
		}
		resolveCtx, cancel := context.WithTimeout(ctx, config.DNSTimeout)
		ip, err := resolveHost(resolveCtx, host, physical, config)
		cancel()
		if err != nil {
			continue
		}
		request, err := stun.MakeRequest()
		if err != nil {
			continue
		}
		requests = append(requests, pendingRequest{i, &net.UDPAddr{IP: net.IP(ip.AsSlice()), Port: int(port)}, request})
	}
	if len(requests) == 0 {
		return nil
	}
	answers := make(map[int]uint16, len(requests))
	for attempt := 0; attempt < 2; attempt++ {
		pending := make(map[string]pendingRequest)
		for _, request := range requests {
			if _, answered := answers[request.server]; answered {
				continue
			}
			if attempt == 1 {
				data, err := stun.MakeRequest()
				if err != nil {
					continue
				}
				request.data = data
			}
			if _, err := conn.WriteTo(request.data, request.addr); err == nil {
				pending[string(request.data[8:20])] = request
			}
		}
		if len(pending) == 0 {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(config.STUNTimeout))
		for len(pending) > 0 && ctx.Err() == nil {
			buffer := make([]byte, 2048)
			count, _, err := conn.ReadFrom(buffer)
			if err != nil {
				break
			}
			packet := buffer[:count]
			if len(packet) < 20 {
				continue
			}
			key := string(packet[8:20])
			request, ok := pending[key]
			if !ok {
				continue
			}
			if mapped, ok := stun.ParseResponse(request.data, packet); ok {
				answers[request.server] = mapped.Port
				delete(pending, key)
			}
		}
	}
	ports := make([]uint16, 0, len(answers))
	for _, request := range requests {
		if port, ok := answers[request.server]; ok {
			ports = append(ports, port)
		}
	}
	return ports
}

func checkDNS(ctx context.Context, physical interfaceInfo, config Config) (map[string]dnsAnswer, map[string]dnsAnswer) {
	local := make(map[string]dnsAnswer, len(config.DNSNames))
	doh := make(map[string]dnsAnswer, len(config.DNSNames))
	if len(config.DNSNames) == 0 {
		return local, doh
	}
	type localResult struct {
		name   string
		answer dnsAnswer
	}
	localResults := make(chan localResult, len(config.DNSNames))
	var wait sync.WaitGroup
	for _, name := range config.DNSNames {
		wait.Add(1)
		go func(name string) {
			defer wait.Done()
			defer safe.Recover("diag")
			queryCtx, cancel := context.WithTimeout(ctx, config.DNSTimeout)
			defer cancel()
			localResults <- localResult{name, localDNSAnswer(queryCtx, name, physical)}
		}(name)
	}
	wait.Wait()
	close(localResults)
	for item := range localResults {
		local[strings.ToLower(item.name)] = item.answer
	}
	if len(config.DoHResolvers) == 0 {
		return local, doh
	}
	type dohResult struct {
		index  int
		answer dnsAnswer
	}
	probeResults := make(chan dohResult, len(config.DoHResolvers))
	name := config.DNSNames[0]
	for i, resolver := range config.DoHResolvers {
		go func(i int, resolver string) {
			answer := dnsAnswer{}
			defer safe.Recover("diag")
			defer func() { probeResults <- dohResult{i, answer} }()
			queryCtx, cancel := context.WithTimeout(ctx, config.DoHTimeout)
			defer cancel()
			var err error
			answer, err = dohDNSAnswer(queryCtx, resolver, name, physical)
			if err != nil {
				answer = dnsAnswer{}
			}
		}(i, resolver)
	}
	probes := make([]dnsAnswer, len(config.DoHResolvers))
	for range config.DoHResolvers {
		select {
		case item := <-probeResults:
			probes[item.index] = item.answer
		case <-ctx.Done():
			return local, doh
		}
	}
	selected := -1
	for i, answer := range probes {
		if answer.Answered {
			selected = i
			break
		}
	}
	if selected < 0 {
		// Public DoH resolvers are themselves blocked on many networks. With the VPN up the tunnel is the trusted path.
		return local, tunnelDNSAnswers(ctx, config)
	}
	doh[strings.ToLower(name)] = probes[selected]
	resolver := config.DoHResolvers[selected]
	dohResults := make(chan localResult, len(config.DNSNames)-1)
	for _, name := range config.DNSNames[1:] {
		wait.Add(1)
		go func(name string) {
			defer wait.Done()
			defer safe.Recover("diag")
			queryCtx, cancel := context.WithTimeout(ctx, config.DoHTimeout)
			defer cancel()
			answer, err := dohDNSAnswer(queryCtx, resolver, name, physical)
			if err != nil {
				answer = dnsAnswer{}
			}
			dohResults <- localResult{name, answer}
		}(name)
	}
	wait.Wait()
	close(dohResults)
	for item := range dohResults {
		doh[strings.ToLower(item.name)] = item.answer
	}
	return local, doh
}

// tunnelDNSAnswers asks public resolvers from ordinary sockets: with the VPN up they leave through the tunnel.
// Without the VPN there is no trusted path here, and the check stays "unknown".
func tunnelDNSAnswers(ctx context.Context, config Config) map[string]dnsAnswer {
	trusted := make(map[string]dnsAnswer, len(config.DNSNames))
	if config.Tunnel == nil || !config.Tunnel() {
		return trusted
	}
	type result struct {
		name   string
		answer dnsAnswer
	}
	results := make(chan result, len(config.DNSNames))
	for _, name := range config.DNSNames {
		go func(name string) {
			answer := result{name: name}
			defer safe.Recover("diag")
			defer func() { results <- answer }()
			query, id, err := makeDNSQuery(name)
			if err != nil {
				return
			}
			for _, server := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
				queryCtx, cancel := context.WithTimeout(ctx, config.DNSTimeout)
				conn, err := (&net.Dialer{}).DialContext(queryCtx, "udp", server)
				if err == nil {
					deadline, _ := queryCtx.Deadline()
					_ = conn.SetDeadline(deadline)
					buffer := make([]byte, 1500)
					if _, err = conn.Write(query); err == nil {
						var n int
						if n, err = conn.Read(buffer); err == nil {
							if parsed, parseErr := parseDNSAnswer(buffer[:n], id); parseErr == nil && parsed.Answered {
								_ = conn.Close()
								cancel()
								answer.answer = parsed
								return
							}
						}
					}
					_ = conn.Close()
				}
				cancel()
			}
		}(name)
	}
	for range config.DNSNames {
		if item := <-results; item.answer.Answered {
			trusted[strings.ToLower(item.name)] = item.answer
		}
	}
	return trusted
}

func localDNSAnswer(ctx context.Context, name string, physical interfaceInfo) dnsAnswer {
	if len(physical.DNS) == 0 {
		return dnsAnswer{}
	}
	query, id, err := makeDNSQuery(name)
	if err != nil {
		return dnsAnswer{}
	}
	queryCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	answers := make(chan dnsAnswer, len(physical.DNS))
	for _, server := range physical.DNS {
		go func(server netip.Addr) {
			answer := dnsAnswer{}
			defer safe.Recover("diag")
			defer func() { answers <- answer }()
			response, err := dnsExchange(queryCtx, server, query, physical)
			if err == nil {
				answer, err = parseDNSAnswer(response, id)
			}
		}(server)
	}
	for range physical.DNS {
		select {
		case answer := <-answers:
			if answer.Answered {
				return answer
			}
		case <-ctx.Done():
			return dnsAnswer{}
		}
	}
	return dnsAnswer{}
}

func dnsReplacementCounts(local, doh map[string]dnsAnswer) (checked, replaced int) {
	repeated := make(map[string]bool)
	for name, answer := range local {
		if len(answer.Addresses) != 1 {
			continue
		}
		for other, otherAnswer := range local {
			if name != other && len(otherAnswer.Addresses) == 1 && answer.Addresses[0] == otherAnswer.Addresses[0] {
				repeated[name] = true
				break
			}
		}
	}
	for name, trusted := range doh {
		if len(trusted.Addresses) == 0 {
			continue
		}
		answer := local[name]
		if !answer.Answered {
			continue
		}
		checked++
		if answer.NXDomain || len(answer.Addresses) == 0 || hasBogon(answer.Addresses) || repeated[name] {
			replaced++
		}
	}
	return checked, replaced
}

var bogonPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

func hasBogon(addresses []netip.Addr) bool {
	for _, address := range addresses {
		if !address.Is4() {
			continue
		}
		for _, prefix := range bogonPrefixes {
			if prefix.Contains(address) {
				return true
			}
		}
	}
	return false
}

func dnsVerdict(local, doh map[string]dnsAnswer, checked, replaced int) string {
	if checked == 0 || replaced == 0 && len(doh) == 0 {
		return "unknown"
	}
	if replaced > 0 {
		return "replaced"
	}
	return "ok"
}

func makeDNSQuery(name string) ([]byte, uint16, error) { return buildDNSQuery(name, false) }

// buildDNSQuery makes an A question; nsid adds an OPT record asking for the resolver's NSID (EDNS option 3, empty).
func buildDNSQuery(name string, nsid bool) ([]byte, uint16, error) {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".") + "."
	questionName, err := dnsmessage.NewName(name)
	if err != nil {
		return nil, 0, err
	}
	id := uint16(dnsQueryID.Add(1))
	builder := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, RecursionDesired: true})
	if err := builder.StartQuestions(); err != nil {
		return nil, 0, err
	}
	if err := builder.Question(dnsmessage.Question{Name: questionName, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}); err != nil {
		return nil, 0, err
	}
	if nsid {
		if err := builder.StartAdditionals(); err != nil {
			return nil, 0, err
		}
		header := dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("."), Class: 1232} // the class of an OPT record is the UDP size
		if err := builder.OPTResource(header, dnsmessage.OPTResource{Options: []dnsmessage.Option{{Code: 3}}}); err != nil {
			return nil, 0, err
		}
	}
	query, err := builder.Finish()
	return query, id, err
}

func parseDNSAnswer(message []byte, id uint16) (dnsAnswer, error) {
	var parser dnsmessage.Parser
	header, err := parser.Start(message)
	if err != nil {
		return dnsAnswer{}, err
	}
	if header.ID != id || !header.Response {
		return dnsAnswer{}, errors.New("DNS response mismatch")
	}
	answer := dnsAnswer{NXDomain: header.RCode == dnsmessage.RCodeNameError}
	if header.RCode != dnsmessage.RCodeSuccess && !answer.NXDomain {
		return answer, nil
	}
	if err := parser.SkipAllQuestions(); err != nil && !errors.Is(err, dnsmessage.ErrSectionDone) {
		return dnsAnswer{}, err
	}
	resources, err := parser.AllAnswers()
	if err != nil {
		return dnsAnswer{}, err
	}
	answer.Answered = true
	for _, resource := range resources {
		if value, ok := resource.Body.(*dnsmessage.AResource); ok {
			answer.Addresses = append(answer.Addresses, netip.AddrFrom4(value.A))
		}
	}
	return answer, nil
}

func dohDNSAnswer(ctx context.Context, endpoint, name string, physical interfaceInfo) (dnsAnswer, error) {
	query, id, err := makeDNSQuery(name)
	if err != nil {
		return dnsAnswer{}, err
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" || parsed.Scheme != "https" {
		return dnsAnswer{}, errors.New("invalid DoH endpoint")
	}
	values := parsed.Query()
	values.Set("dns", base64.RawURLEncoding.EncodeToString(query))
	parsed.RawQuery = values.Encode()
	response, err := dohRequest(ctx, parsed.String(), physical)
	if err != nil {
		return dnsAnswer{}, err
	}
	return parseDNSAnswer(response, id)
}

func checkForeign(ctx context.Context, physical interfaceInfo, config Config) (total, open int) {
	total = len(config.ForeignHosts)
	if total == 0 {
		return total, 0
	}
	results := make(chan bool, total)
	for _, host := range config.ForeignHosts {
		go func(host string) {
			ok := false
			defer safe.Recover("diag")
			defer func() { results <- ok }()
			probeCtx, cancel := context.WithTimeout(ctx, config.ForeignTimeout)
			defer cancel()
			ok = tlsProbe(probeCtx, host, physical, config)
		}(host)
	}
	for range config.ForeignHosts {
		select {
		case ok := <-results:
			if ok {
				open++
			}
		case <-ctx.Done():
			return total, open
		}
	}
	return total, open
}

func foreignVerdictMessage(total, open int) string {
	return fmt.Sprintf("total=%d open=%d", total, open)
}

// DNSSpoof names a domain whose plain-UDP answer from a public resolver looks forged, and the signs that say so.
type DNSSpoof struct {
	Name  string   `json:"name"`
	Signs []string `json:"signs"`
}

// The signs, as codes the panel and the window read.
const (
	signNXDomainVsDoH = "nxdomain_vs_doh" // plain DNS says NXDOMAIN, DoH gives an address
	signAA            = "aa"              // the NXDOMAIN carries the authoritative-answer flag: a public resolver never sets it
	signNSIDIxRu      = "nsid_ix_ru"      // the EDNS NSID ends in .ix.ru (MSK-IX); the real Google says gpdns-*
)

// spoofResolvers are the public resolvers whose plain UDP/53 is redirected to a national resolver in Russian networks.
var spoofResolvers = []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("1.1.1.1")}

type dnsSigns struct{ NXDomain, AA, NSIDIxRu bool }

// parseDNSSigns reads from a response what tells a forged NXDOMAIN: the flag and the NSID option of the OPT record.
func parseDNSSigns(message []byte, id uint16) (dnsSigns, error) {
	var parser dnsmessage.Parser
	header, err := parser.Start(message)
	if err != nil {
		return dnsSigns{}, err
	}
	if header.ID != id || !header.Response {
		return dnsSigns{}, errors.New("DNS response mismatch")
	}
	signs := dnsSigns{NXDomain: header.RCode == dnsmessage.RCodeNameError, AA: header.Authoritative}
	for _, skip := range []func() error{parser.SkipAllQuestions, parser.SkipAllAnswers, parser.SkipAllAuthorities} {
		if err := skip(); err != nil && !errors.Is(err, dnsmessage.ErrSectionDone) {
			return dnsSigns{}, err
		}
	}
	extra, err := parser.AllAdditionals()
	if err != nil {
		return signs, nil // the flags stand without the OPT record
	}
	for _, resource := range extra {
		opt, ok := resource.Body.(*dnsmessage.OPTResource)
		if !ok {
			continue
		}
		for _, option := range opt.Options {
			if option.Code == 3 && strings.HasSuffix(strings.ToLower(strings.TrimRight(string(option.Data), ".\x00")), ".ix.ru") {
				signs.NSIDIxRu = true
			}
		}
	}
	return signs, nil
}

// spoofCodes: DoH gave an address, and some resolver answered NXDOMAIN with the flag or the NSID. nil when it is not forged.
func spoofCodes(answers []dnsSigns) []string {
	var nx, aa, ix bool
	for _, a := range answers {
		if a.NXDomain {
			nx, aa, ix = true, aa || a.AA, ix || a.NSIDIxRu
		}
	}
	if !nx || !aa && !ix {
		return nil
	}
	codes := []string{signNXDomainVsDoH}
	if aa {
		codes = append(codes, signAA)
	}
	if ix {
		codes = append(codes, signNSIDIxRu)
	}
	return codes
}

// checkDNSSpoof asks 8.8.8.8 and 1.1.1.1 over plain UDP for every name DoH resolved, from the physical adapter.
func checkDNSSpoof(ctx context.Context, physical interfaceInfo, config Config, doh map[string]dnsAnswer) []DNSSpoof {
	type result struct {
		name  string
		signs dnsSigns
		ok    bool
	}
	results := make(chan result, len(doh)*len(spoofResolvers))
	count := 0
	for name, trusted := range doh {
		if len(trusted.Addresses) == 0 {
			continue
		}
		for _, server := range spoofResolvers {
			count++
			go func(name string, server netip.Addr) {
				item := result{name: name}
				defer safe.Recover("diag")
				defer func() { results <- item }()
				query, id, err := buildDNSQuery(name, true)
				if err != nil {
					return
				}
				queryCtx, cancel := context.WithTimeout(ctx, config.DNSTimeout)
				defer cancel()
				response, err := dnsExchange(queryCtx, server, query, physical)
				if err != nil {
					return
				}
				item.signs, err = parseDNSSigns(response, id)
				item.ok = err == nil
			}(name, server)
		}
	}
	byName := make(map[string][]dnsSigns)
	for i := 0; i < count; i++ {
		select {
		case item := <-results:
			if item.ok {
				byName[item.name] = append(byName[item.name], item.signs)
			}
		case <-ctx.Done():
			return nil
		}
	}
	var spoofed []DNSSpoof
	for name, answers := range byName {
		if codes := spoofCodes(answers); codes != nil {
			spoofed = append(spoofed, DNSSpoof{Name: name, Signs: codes})
		}
	}
	slices.SortFunc(spoofed, func(a, b DNSSpoof) int { return strings.Compare(a.Name, b.Name) })
	return spoofed
}
