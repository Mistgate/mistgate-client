//go:build windows

package netcfg

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

var ErrNoRoute = errors.New("no route for server bypass")

var adapterGUID = windows.GUID{
	Data1: 0x4d697374,
	Data2: 0x6761,
	Data3: 0x7465,
	Data4: [8]byte{0x9a, 0x71, 0x42, 0x6f, 0x8c, 0x19, 0x53, 0x2d},
}

var dnsBehaviorWarning sync.Once

type Config struct {
	MTU       int
	Addresses []netip.Prefix
	DNS       []netip.Addr
	// The server's address, which keeps its route through the physical interface. Invalid: there is no one server
	// (bypass, or the DNS tunnel, whose sockets are all bound to the physical interface).
	Bypass netip.Addr
}

type Adapter struct {
	mu           sync.Mutex
	device       *sessionDevice
	luid         winipcfg.LUID
	closed       bool
	configured   bool
	bypassPrefix netip.Prefix
	bypassNext   netip.Addr
	bypassLUID   winipcfg.LUID
	hasBypass    bool
	noIPv6       bool // the adapter has no IPv6 interface: IPv6 is turned off in Windows
}

var persistentDevice struct {
	sync.Mutex
	pump   *devicePump
	active *Adapter
	luid   winipcfg.LUID
}

type adapterDevice interface {
	tun.Device
	LUID() uint64
}

// a test takes the place of Windows
var openDevice = func(mtu int) (adapterDevice, error) { return newRingDevice("Mistgate", &adapterGUID, mtu) }

func Create(mtu int) (*Adapter, error) {
	persistentDevice.Lock()
	defer persistentDevice.Unlock()
	var closeErr error
	if persistentDevice.active != nil {
		closeErr = persistentDevice.active.Close()
	}
	if pump := persistentDevice.pump; pump != nil && pump.gone.Load() { // removed or disabled in Windows, or its driver replaced
		select {
		case <-pump.ended:
		case <-time.After(pumpEnds):
			return nil, errors.New("the lost Wintun adapter is still being closed")
		}
		slog.Warn("netcfg: the adapter is gone from Windows, making a new one", "clearing", closeErr)
		persistentDevice.pump, persistentDevice.active, closeErr = nil, nil, nil // of one that is gone nothing is left to clear
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close previous Wintun session: %w", closeErr)
	}
	if persistentDevice.pump == nil {
		device, err := openDevice(mtu)
		if err != nil {
			slog.Error("netcfg: no Wintun adapter", "error", err)
			return nil, errors.New("cannot create Wintun adapter")
		}
		persistentDevice.luid = winipcfg.LUID(device.LUID()) // before the pump, which closes a device that is gone
		persistentDevice.pump = newDevicePump(device)
	}
	adapter := &Adapter{
		device: persistentDevice.pump.newSession(mtu),
		luid:   persistentDevice.luid,
	}
	persistentDevice.active = adapter
	return adapter, nil
}

func (a *Adapter) Device() tun.Device { return a.device }

func (a *Adapter) LUID() uint64 { return uint64(a.luid) }

func (a *Adapter) Configure(cfg Config) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return errors.New("Wintun adapter is closed")
	}
	if a.configured {
		return errors.New("Wintun adapter is already configured")
	}
	if cfg.MTU < 576 {
		return errors.New("invalid Wintun configuration")
	}
	hasIPv4 := false
	for _, prefix := range cfg.Addresses {
		if !prefix.IsValid() {
			return errors.New("invalid Wintun address")
		}
		hasIPv4 = hasIPv4 || prefix.Addr().Is4()
	}
	if !hasIPv4 {
		return errors.New("Wintun configuration has no IPv4 address")
	}
	if err := setInterface(a.luid, windows.AF_INET, cfg.MTU); err != nil {
		return fmt.Errorf("configure Wintun IPv4 interface: %w", err)
	}
	// With IPv6 turned off in Windows (DisabledComponents) the adapter has no IPv6 interface, and every IPv6 step
	// below would fail and take the IPv4 tunnel down with it. Nothing on the machine can use IPv6 then, so it is left out.
	if _, err := a.luid.IPInterface(windows.AF_INET6); err != nil {
		slog.Info("netcfg: the adapter has no IPv6, IPv6 left out", "error", err)
		a.noIPv6 = true
		cfg = withoutIPv6(cfg)
	} else if err := setInterface(a.luid, windows.AF_INET6, cfg.MTU); err != nil {
		return fmt.Errorf("configure Wintun IPv6 interface: %w", err)
	}
	if err := a.luid.SetIPAddresses(cfg.Addresses); err != nil {
		return fmt.Errorf("assign Wintun addresses: %w", err)
	}
	if cfg.Bypass.IsValid() {
		if err := a.addBypass(cfg.Bypass); err != nil {
			return err
		}
	}
	for _, prefix := range tunnelRoutes(!a.noIPv6) {
		nextHop := netip.IPv4Unspecified()
		if prefix.Addr().Is6() {
			nextHop = netip.IPv6Unspecified()
		}
		if err := a.luid.AddRoute(prefix, nextHop, 0); err != nil && !alreadyExists(err) {
			return fmt.Errorf("add Wintun route: %w", err)
		}
	}
	dns4, dns6 := splitDNS(cfg.DNS)
	if err := a.luid.SetDNS(windows.AF_INET, dns4, []string{"."}); err != nil {
		return fmt.Errorf("configure Wintun IPv4 DNS: %w", err)
	}
	if len(dns6) > 0 {
		if err := a.luid.SetDNS(windows.AF_INET6, dns6, []string{"."}); err != nil {
			return fmt.Errorf("configure Wintun IPv6 DNS: %w", err)
		}
	}
	if err := quietDNS(a.luid); err != nil {
		dnsBehaviorWarning.Do(func() {
			slog.Warn("could not disable DNS registration behaviors on Wintun", "error", err)
		})
	}
	a.configured = true
	return nil
}

// tunnelRoutes cover every address in two halves per family, so they win over the default route without replacing it.
func tunnelRoutes(ipv6 bool) []netip.Prefix {
	routes := []netip.Prefix{netip.MustParsePrefix("0.0.0.0/1"), netip.MustParsePrefix("128.0.0.0/1")}
	if ipv6 {
		routes = append(routes, netip.MustParsePrefix("::/1"), netip.MustParsePrefix("8000::/1"))
	}
	return routes
}

// withoutIPv6 is cfg with its IPv6 addresses and DNS servers dropped.
func withoutIPv6(cfg Config) Config {
	var addresses []netip.Prefix
	for _, prefix := range cfg.Addresses {
		if prefix.Addr().Is4() {
			addresses = append(addresses, prefix)
		}
	}
	dns, _ := splitDNS(cfg.DNS)
	cfg.Addresses, cfg.DNS = addresses, dns
	return cfg
}

func quietDNS(luid winipcfg.LUID) error {
	guid, err := luid.GUID()
	if err != nil {
		return err
	}
	return winipcfg.SetInterfaceDnsSettings(*guid, &winipcfg.DnsInterfaceSettings{
		Version: winipcfg.DnsInterfaceSettingsVersion1,
		Flags: winipcfg.DnsInterfaceSettingsFlagRegistrationEnabled |
			winipcfg.DnsInterfaceSettingsFlagRegisterAdapterName |
			winipcfg.DnsInterfaceSettingsFlagEnableLLMNR |
			winipcfg.DnsInterfaceSettingsFlagQueryAdapterName,
		RegistrationEnabled: 0,
		RegisterAdapterName: 0,
		EnableLLMNR:         0,
		QueryAdapterName:    0,
	})
}

func setInterface(luid winipcfg.LUID, family winipcfg.AddressFamily, mtu int) error {
	row, err := luid.IPInterface(family)
	if err != nil {
		return err
	}
	row.DadTransmits = 0
	row.RouterDiscoveryBehavior = winipcfg.RouterDiscoveryDisabled
	row.NLMTU = uint32(mtu)
	row.UseAutomaticMetric = false
	row.Metric = 0
	return row.Set()
}

func (a *Adapter) addBypass(destination netip.Addr) error {
	family := winipcfg.AddressFamily(windows.AF_INET)
	if destination.Is6() {
		family = winipcfg.AddressFamily(windows.AF_INET6)
	}
	rows, err := winipcfg.GetIPForwardTable2(family)
	if err != nil {
		return fmt.Errorf("%w: inspect server bypass route table", ErrNoRoute)
	}
	candidates := make([]routeCandidate, 0, len(rows))
	for _, row := range rows {
		if row.InterfaceLUID == a.luid {
			continue
		}
		prefix := row.DestinationPrefix.Prefix().Masked()
		if !prefix.IsValid() || !prefix.Contains(destination) {
			continue
		}
		ipInterface, err := row.InterfaceLUID.IPInterface(family)
		if err != nil {
			continue
		}
		candidates = append(candidates, routeCandidate{
			prefix:          prefix,
			nextHop:         row.NextHop.Addr(),
			metric:          row.Metric,
			interfaceMetric: ipInterface.Metric,
			luid:            row.InterfaceLUID,
		})
	}
	choice, ok := chooseRoute(destination, candidates)
	if !ok {
		return ErrNoRoute
	}
	route := netip.PrefixFrom(destination, destination.BitLen())
	if err := choice.luid.AddRoute(route, choice.nextHop, 0); err != nil && !alreadyExists(err) {
		return fmt.Errorf("add server bypass route: %w", err)
	}
	a.bypassPrefix = route
	a.bypassNext = choice.nextHop
	a.bypassLUID = choice.luid
	a.hasBypass = true
	// ponytail: the route is captured at connect time; a network change needs a reconnect; upgrade = bind outer sockets to the default-route interface with a route monitor (as wireguard-windows does).
	return nil
}

// PhysicalInterfaceIndex4 is the interface the internet is reached through when the tunnel is left out.
func PhysicalInterfaceIndex4() (uint32, error) {
	return PhysicalInterfaceIndexFor(netip.MustParseAddr("1.1.1.1"))
}

// PhysicalDNS4 are the IPv4 DNS servers of the interface PhysicalInterfaceIndex4 names, as Windows has them now; none
// when there is no network.
func PhysicalDNS4() []netip.Addr {
	index, err := PhysicalInterfaceIndex4()
	if err != nil {
		return nil
	}
	luid, err := winipcfg.LUIDFromIndex(index)
	if err != nil {
		return nil
	}
	servers, _ := luid.DNS()
	var out []netip.Addr
	for _, server := range servers {
		if server = server.Unmap(); server.Is4() {
			out = append(out, server)
		}
	}
	return out
}

// PhysicalAddr4 is this machine's IPv4 address on the interface PhysicalInterfaceIndex4 names (the first that is not
// link-local).
func PhysicalAddr4() (netip.Addr, error) {
	index, err := PhysicalInterfaceIndex4()
	if err != nil {
		return netip.Addr{}, err
	}
	iface, err := net.InterfaceByIndex(int(index))
	if err != nil {
		return netip.Addr{}, err
	}
	addresses, err := iface.Addrs()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, item := range addresses {
		if network, ok := item.(*net.IPNet); ok {
			if address, ok := netip.AddrFromSlice(network.IP.To4()); ok && !address.IsLinkLocalUnicast() {
				return address, nil
			}
		}
	}
	return netip.Addr{}, ErrNoRoute
}

// PhysicalInterfaceIndexFor is the interface a destination is reached through when the tunnel is left out.
func PhysicalInterfaceIndexFor(destination netip.Addr) (uint32, error) {
	family := winipcfg.AddressFamily(windows.AF_INET)
	if destination.Is6() {
		family = winipcfg.AddressFamily(windows.AF_INET6)
	}
	rows, err := winipcfg.GetIPForwardTable2(family)
	if err != nil {
		return 0, ErrNoRoute
	}
	tunnel, _ := winipcfg.LUIDFromGUID(&adapterGUID)
	candidates := make([]routeCandidate, 0, len(rows))
	for _, row := range rows {
		if tunnel != 0 && row.InterfaceLUID == tunnel {
			continue
		}
		prefix := row.DestinationPrefix.Prefix().Masked()
		if !prefix.IsValid() || !prefix.Contains(destination) {
			continue
		}
		iface, err := row.InterfaceLUID.IPInterface(family)
		if err != nil {
			continue
		}
		candidates = append(candidates, routeCandidate{
			prefix: prefix, metric: row.Metric, interfaceMetric: iface.Metric, luid: row.InterfaceLUID,
		})
	}
	choice, ok := chooseRoute(destination, candidates)
	if !ok {
		return 0, ErrNoRoute
	}
	iface, err := choice.luid.IPInterface(family)
	if err != nil || iface.InterfaceIndex == 0 {
		return 0, ErrNoRoute
	}
	return iface.InterfaceIndex, nil
}

const routeCacheFor = 2 * time.Second

// routeCache holds the routes of each family (0: IPv4, 1: IPv6), made by physicalCandidates, for the packet path.
var routeCache struct {
	sync.Mutex
	at   [2]time.Time
	rows [2][]routeCandidate
}

// InvalidateRoutes drops the cached routes and the network's DNS resolver: Windows has said that a route or an interface
// changed.
func InvalidateRoutes() {
	forgetOwnDNS()
	routeCache.Lock()
	routeCache.at = [2]time.Time{}
	routeCache.Unlock()
}

// CachedPhysicalInterfaceIndexFor is PhysicalInterfaceIndexFor for the packet path: every direct flow asks, and the
// routing table is read at most once in 2 s per family (or after InvalidateRoutes). The destination is still matched
// against every route, so two destinations with different routes get their own interfaces.
func CachedPhysicalInterfaceIndexFor(destination netip.Addr) (uint32, error) {
	slot, family := 0, winipcfg.AddressFamily(windows.AF_INET)
	if destination.Is6() {
		slot, family = 1, winipcfg.AddressFamily(windows.AF_INET6)
	}
	routeCache.Lock()
	if time.Since(routeCache.at[slot]) >= routeCacheFor {
		rows, err := physicalCandidates(family)
		if err != nil {
			routeCache.Unlock()
			return 0, ErrNoRoute // not kept: the next flow asks again
		}
		routeCache.rows[slot], routeCache.at[slot] = rows, time.Now()
	}
	rows := routeCache.rows[slot]
	routeCache.Unlock()
	choice, ok := chooseRoute(destination, rows)
	if !ok || choice.index == 0 {
		return 0, ErrNoRoute
	}
	return choice.index, nil
}

// physicalCandidates are all routes of a family that do not lead into the tunnel, with the index of their interface.
func physicalCandidates(family winipcfg.AddressFamily) ([]routeCandidate, error) {
	rows, err := winipcfg.GetIPForwardTable2(family)
	if err != nil {
		return nil, err
	}
	tunnel, _ := winipcfg.LUIDFromGUID(&adapterGUID)
	type interfaceInfo struct{ metric, index uint32 }
	interfaces := make(map[winipcfg.LUID]interfaceInfo)
	candidates := make([]routeCandidate, 0, len(rows))
	for _, row := range rows {
		if tunnel != 0 && row.InterfaceLUID == tunnel {
			continue
		}
		prefix := row.DestinationPrefix.Prefix().Masked()
		if !prefix.IsValid() {
			continue
		}
		info, seen := interfaces[row.InterfaceLUID]
		if !seen {
			if iface, err := row.InterfaceLUID.IPInterface(family); err == nil {
				info = interfaceInfo{iface.Metric, iface.InterfaceIndex}
			}
			interfaces[row.InterfaceLUID] = info
		}
		if info.index == 0 {
			continue
		}
		candidates = append(candidates, routeCandidate{prefix: prefix, metric: row.Metric, interfaceMetric: info.metric, luid: row.InterfaceLUID, index: info.index})
	}
	return candidates, nil
}

type routeCandidate struct {
	prefix          netip.Prefix
	nextHop         netip.Addr
	metric          uint32
	interfaceMetric uint32
	luid            winipcfg.LUID
	index           uint32 // the interface's index; set by physicalCandidates only
}

func chooseRoute(destination netip.Addr, candidates []routeCandidate) (routeCandidate, bool) {
	var best routeCandidate
	found := false
	for _, candidate := range candidates {
		if !candidate.prefix.IsValid() || candidate.prefix.Addr().Is4() != destination.Is4() || !candidate.prefix.Contains(destination) {
			continue
		}
		if !found || candidate.prefix.Bits() > best.prefix.Bits() ||
			(candidate.prefix.Bits() == best.prefix.Bits() && routeCost(candidate) < routeCost(best)) {
			best = candidate
			found = true
		}
	}
	return best, found
}

func routeCost(route routeCandidate) uint64 {
	return uint64(route.metric) + uint64(route.interfaceMetric)
}

func alreadyExists(err error) bool {
	return errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_ALREADY_EXISTS)
}

func splitDNS(dns []netip.Addr) (v4, v6 []netip.Addr) {
	for _, address := range dns {
		if address.Is4() {
			v4 = append(v4, address)
		} else if address.Is6() {
			v6 = append(v6, address)
		}
	}
	return v4, v6
}

func (a *Adapter) Counters() (rx, tx uint64) {
	return a.device.rx.Load(), a.device.tx.Load()
}

func (a *Adapter) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil
	}
	a.closed = true
	var closeErr error
	if err := a.device.Close(); err != nil {
		closeErr = errors.Join(closeErr, fmt.Errorf("close Wintun session: %w", err))
	}
	if a.hasBypass {
		err := a.bypassLUID.DeleteRoute(a.bypassPrefix, a.bypassNext)
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			err = nil
		}
		if err != nil {
			closeErr = errors.Join(closeErr, fmt.Errorf("remove server bypass route: %w", err))
		}
	}
	families := []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6}
	if a.noIPv6 {
		families = families[:1]
	}
	for _, family := range families {
		for _, flush := range []struct {
			name string
			fn   func(winipcfg.AddressFamily) error
		}{
			{"routes", a.luid.FlushRoutes},
			{"addresses", a.luid.FlushIPAddresses},
			{"DNS", a.luid.FlushDNS},
		} {
			if err := flush.fn(family); err != nil {
				closeErr = errors.Join(closeErr, fmt.Errorf("flush Wintun %s: %w", flush.name, err))
			}
		}
	}
	return closeErr
}

type devicePump struct {
	native  tun.Device
	mu      sync.Mutex
	current *sessionDevice
	buffer  []byte
	buffers [][]byte
	sizes   []int
	size    int
	slow    *time.Timer
	gone    atomic.Bool   // the driver has closed the ring, as it does when the adapter goes; no other error of a read proves that
	ended   chan struct{} // closed when nothing is read any more, and the device of an adapter that is gone is closed
}

const pumpEnds = 10 * time.Second

func newDevicePump(native tun.Device) *devicePump {
	p := &devicePump{
		native:  native,
		buffer:  make([]byte, 65536),
		buffers: make([][]byte, 1),
		sizes:   make([]int, 1),
		slow:    time.NewTimer(time.Hour),
		ended:   make(chan struct{}),
	}
	p.buffers[0] = p.buffer
	go p.run()
	return p
}

func (p *devicePump) run() {
	defer close(p.ended)
	for {
		p.sizes[0] = 0
		n, err := p.native.Read(p.buffers, p.sizes, 0)
		if err != nil {
			if errors.Is(err, os.ErrClosed) {
				p.gone.Store(true)
				// Only now that the driver has let go of it (see ringDevice for what the end of a living session does), and at
				// once: the driver may close our handles itself, and their numbers may soon be of something else.
				_ = p.native.Close()
			} else {
				slog.Error("netcfg: the adapter gives no more packets", "error", err)
			}
			return
		}
		if n == 0 || p.sizes[0] <= 0 || p.sizes[0] > len(p.buffer) {
			continue
		}
		p.size = p.sizes[0]
		p.mu.Lock()
		session := p.current
		p.mu.Unlock()
		if session == nil {
			continue
		}
		select {
		case session.packet <- struct{}{}:
		case <-session.done:
			continue
		}
		p.await(session)
	}
}

// await waits until the packet is taken, and keeps the ring behind it from filling up.
func (p *devicePump) await(session *sessionDevice) {
	for {
		p.slow.Reset(time.Millisecond)
		select {
		case <-session.ack:
			return
		case <-session.done:
			select {
			case <-session.packet:
			default:
				<-session.ack
			}
			return
		case <-p.slow.C:
			if ring, ok := p.native.(*ringDevice); ok {
				ring.thin()
			}
		}
	}
}

func (p *devicePump) newSession(mtu int) *sessionDevice {
	session := &sessionDevice{
		pump:   p,
		mtu:    mtu,
		done:   make(chan struct{}),
		packet: make(chan struct{}, 1),
		ack:    make(chan struct{}, 1),
		events: make(chan tun.Event, 1),
	}
	session.events <- tun.EventUp
	p.mu.Lock()
	p.current = session
	p.mu.Unlock()
	return session
}

type sessionDevice struct {
	pump      *devicePump
	mtu       int
	done      chan struct{}
	packet    chan struct{}
	ack       chan struct{}
	events    chan tun.Event
	closeOnce sync.Once
	rx        atomic.Uint64
	tx        atomic.Uint64
}

func (d *sessionDevice) File() *os.File { return d.pump.native.File() }

func (d *sessionDevice) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	if len(bufs) == 0 || len(sizes) < len(bufs) || offset < 0 {
		return 0, errors.New("invalid Wintun read buffers")
	}
	select {
	case <-d.done:
		return 0, errors.New("Wintun session is closed")
	case <-d.packet:
	}
	defer func() {
		select {
		case d.ack <- struct{}{}:
		default:
		}
	}()
	select {
	case <-d.done:
		return 0, errors.New("Wintun session is closed")
	default:
	}
	if offset > len(bufs[0]) || len(bufs[0])-offset < d.pump.size {
		return 0, nil // no packet of Windows but a piece of a spoilt ring; an error would end the tunnel of amneziawg-go
	}
	size := copy(bufs[0][offset:], d.pump.buffer[:d.pump.size])
	sizes[0] = size
	d.tx.Add(uint64(size))
	return 1, nil
}

func (d *sessionDevice) Write(bufs [][]byte, offset int) (int, error) {
	select {
	case <-d.done:
		return 0, errors.New("Wintun session is closed")
	default:
	}
	n, err := d.pump.native.Write(bufs, offset)
	for i := 0; i < n && i < len(bufs); i++ {
		size := len(bufs[i]) - offset
		if size > 0 {
			d.rx.Add(uint64(size))
		}
	}
	return n, err
}

func (d *sessionDevice) MTU() (int, error) { return d.mtu, nil }

func (d *sessionDevice) Name() (string, error) { return d.pump.native.Name() }

func (d *sessionDevice) Events() <-chan tun.Event { return d.events }

func (d *sessionDevice) Close() error {
	d.closeOnce.Do(func() {
		close(d.done)
		d.pump.mu.Lock()
		if d.pump.current == d {
			d.pump.current = nil
		}
		d.pump.mu.Unlock()
		close(d.events)
	})
	return nil
}

func (d *sessionDevice) BatchSize() int { return 1 }
