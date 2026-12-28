//go:build windows

package engine

import (
	"encoding/binary"
	"net/netip"
	"slices"

	"golang.org/x/sys/windows"
)

// What Windows is asked, only when somebody asks us; variables for the tests.
var (
	liveOwnerTable = func(udp bool) ([]ownerRow, error) {
		var buf []byte
		return readOwnerTable(udp, &buf)
	}
	liveConnections = readConnections
	livePathOf      = processPath
	liveName        = appName
)

// LiveFlows answers flows.now; state is the session's. Nothing of it is kept or logged.
func (r *Real) LiveFlows(state string) LiveResult {
	r.mu.Lock()
	var bridge *gvisorBridge
	var native []netip.Prefix // AmneziaWG on the adapter itself: its addresses
	if run := r.current; run != nil && run.tunnel != nil {
		run.tunnel.mu.Lock()
		bridge, native = run.tunnel.bridge, run.tunnel.native
		run.tunnel.mu.Unlock()
	}
	r.mu.Unlock()
	up := bridge != nil || native != nil
	closed := false
	if !up {
		closed, _ = firewallCloses()
	}
	result := LiveResult{Source: LiveSource(state, up, closed), Apps: []LiveApp{}}
	count := liveCount{}
	switch result.Source {
	case "tunnel":
		if bridge != nil {
			countFlows(count, bridge.liveFlows())
		} else {
			// Native AmneziaWG: what goes from the adapter's address is in the tunnel. A connection made before it, from
			// another adapter's address, is not.
			countConnections(count, liveVPN, func(local netip.Addr) bool {
				return slices.ContainsFunc(native, func(own netip.Prefix) bool { return own.Addr() == local })
			})
		}
	case "system":
		countConnections(count, liveDirect, func(netip.Addr) bool { return true })
	default:
		return result
	}
	result.Apps = count.apps(liveName)
	return result
}

// pathsByPid asks for each process's path once in one answer.
func pathsByPid() func(uint32) string {
	paths := map[uint32]string{}
	return func(pid uint32) string {
		path, ok := paths[pid]
		if !ok {
			path = livePathOf(pid)
			paths[pid] = path
		}
		return path
	}
}

// countFlows finds the programs of the bridge's flows with one read of each owner table it needs.
func countFlows(count liveCount, flows []liveFlow) {
	var tables [2]map[uint16][]ownerRow // by local port
	var unread [2]bool
	pathOf := pathsByPid()
	for _, flow := range flows {
		i := tableIndex(flow.udp)
		if tables[i] == nil {
			rows, err := liveOwnerTable(flow.udp) // unreadable: the programs are unknown
			unread[i] = err != nil
			tables[i] = make(map[uint16][]ownerRow)
			for _, row := range rows {
				tables[i][row.port] = append(tables[i][row.port], row)
			}
		}
		if flow.udp && !unread[i] && len(tables[i][flow.source.Port()]) == 0 {
			// The program has closed its socket: the bridge keeps the flow until its idle time.
			// ponytail: a port that another program took meanwhile gives it the flow; upgrade = the socket's creation
			// time (MIB_UDPROW_OWNER_MODULE) against the flow's start.
			continue
		}
		path := ""
		if pid, ok := (&snapshot{rows: tables[i][flow.source.Port()]}).find(flow.source); ok {
			path = pathOf(pid)
		}
		count.add(path, flow.route)
	}
}

// countConnections counts Windows' established TCP connections to public addresses, DNS and the service's own left out.
func countConnections(count liveCount, route string, from func(local netip.Addr) bool) {
	connections, _ := liveConnections()
	self := windows.GetCurrentProcessId()
	pathOf := pathsByPid()
	for _, c := range connections {
		if c.pid == self || c.remote.Port() == 53 || !directAddressAllowed(c.remote.Addr()) || !from(c.local) {
			continue
		}
		count.add(pathOf(c.pid), route)
	}
}

// tcpConnection is an established connection of the owner table.
type tcpConnection struct {
	local  netip.Addr
	remote netip.AddrPort
	pid    uint32
}

func readConnections() ([]tcpConnection, error) {
	var buf []byte
	var connections []tcpConnection
	for _, family := range [...]uint32{windows.AF_INET, afInet6} {
		table, err := getOwnerTable(false, family, &buf)
		if err != nil {
			return nil, err
		}
		connections = parseConnections(connections, table, family == afInet6)
	}
	return connections, nil
}

const tcpStateEstablished = 5

// parseConnections appends the established rows of a MIB_TCP{,6}TABLE_OWNER_PID (see parseOwnerTable for the layout).
func parseConnections(connections []tcpConnection, table []byte, v6 bool) []tcpConnection {
	rowSize, localAt, addrLen, remoteAt, remotePortAt, stateAt, pidAt := 24, 4, 4, 12, 16, 0, 20
	if v6 {
		rowSize, localAt, addrLen, remoteAt, remotePortAt, stateAt, pidAt = 56, 0, 16, 24, 44, 48, 52
	}
	if len(table) < 4 {
		return connections
	}
	count := min(int(binary.LittleEndian.Uint32(table)), (len(table)-4)/rowSize)
	for i := 0; i < count; i++ {
		row := table[4+i*rowSize:][:rowSize]
		if binary.LittleEndian.Uint32(row[stateAt:]) != tcpStateEstablished {
			continue
		}
		local, _ := netip.AddrFromSlice(row[localAt : localAt+addrLen])
		remote, _ := netip.AddrFromSlice(row[remoteAt : remoteAt+addrLen])
		connections = append(connections, tcpConnection{
			local:  local.Unmap(),
			remote: netip.AddrPortFrom(remote.Unmap(), binary.BigEndian.Uint16(row[remotePortAt:])),
			pid:    binary.LittleEndian.Uint32(row[pidAt:]),
		})
	}
	return connections
}
