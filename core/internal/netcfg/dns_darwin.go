//go:build cgo

package netcfg

/*
#cgo LDFLAGS: -framework CoreFoundation -framework SystemConfiguration
#include <CoreFoundation/CoreFoundation.h>
#include <SystemConfiguration/SystemConfiguration.h>
#include <stdlib.h>

static int publishDNS(SCDynamicStoreRef store, CFStringRef key, CFArrayRef servers) {
    const void *keys[] = {
        kSCPropNetDNSServerAddresses,
        kSCPropNetDNSSupplementalMatchDomains,
        kSCPropNetDNSSupplementalMatchOrders,
        CFSTR("SupplementalMatchDomainsNoSearch"),
    };
    const void *domain[] = {CFSTR("")}; // wildcard supplemental resolver
    CFArrayRef domains = CFArrayCreate(NULL, domain, 1, &kCFTypeArrayCallBacks);
    int priority = 1;
    int noSearchFlag = 1;
    CFNumberRef order = CFNumberCreate(NULL, kCFNumberIntType, &priority);
    CFNumberRef noSearch = CFNumberCreate(NULL, kCFNumberIntType, &noSearchFlag);
    if (!domains || !order || !noSearch) {
        if (domains) CFRelease(domains);
        if (order) CFRelease(order);
        if (noSearch) CFRelease(noSearch);
        return -1;
    }
    const void *orders[] = {order};
    CFArrayRef orderList = CFArrayCreate(NULL, orders, 1, &kCFTypeArrayCallBacks);
    if (!orderList) {
        CFRelease(noSearch);
        CFRelease(order);
        CFRelease(domains);
        return -1;
    }
    const void *values[] = {servers, domains, orderList, noSearch};
    CFDictionaryRef dns = CFDictionaryCreate(NULL, keys, values, 4,
        &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    if (!dns) {
        CFRelease(orderList);
        CFRelease(noSearch);
        CFRelease(order);
        CFRelease(domains);
        return -1;
    }
    int status = SCDynamicStoreAddTemporaryValue(store, key, dns) ? 0 : SCError();
    CFRelease(dns);
    CFRelease(orderList);
    CFRelease(noSearch);
    CFRelease(order);
    CFRelease(domains);
    return status;
}

static SCDynamicStoreRef createStore(void) {
    return SCDynamicStoreCreate(NULL, CFSTR("Mistgate"), NULL, NULL);
}

static void appendCFString(CFMutableArrayRef array, CFStringRef value) {
    CFArrayAppendValue(array, value);
}

static CFStringRef copyPrimaryPhysicalService(SCDynamicStoreRef store, char *ifaceBuf, size_t ifaceLen) {
    CFDictionaryRef global = SCDynamicStoreCopyValue(store, CFSTR("State:/Network/Global/IPv4"));
    if (!global || CFGetTypeID(global) != CFDictionaryGetTypeID()) {
        if (global) CFRelease(global);
        return NULL;
    }
    CFStringRef iface = CFDictionaryGetValue(global, kSCDynamicStorePropNetPrimaryInterface);
    CFStringRef service = CFDictionaryGetValue(global, kSCDynamicStorePropNetPrimaryService);
    if (!iface || CFGetTypeID(iface) != CFStringGetTypeID() ||
        !service || CFGetTypeID(service) != CFStringGetTypeID() ||
        !CFStringGetCString(iface, ifaceBuf, (CFIndex)ifaceLen, kCFStringEncodingUTF8)) {
        CFRelease(global);
        return NULL;
    }
    CFRetain(service);
    CFRelease(global);
    return service;
}

static CFArrayRef copyDomainDNSServers(SCDynamicStoreRef store, CFStringRef format, CFStringRef service) {
    CFStringRef key = CFStringCreateWithFormat(NULL, NULL, format, service);
    if (!key) return NULL;
    CFDictionaryRef dns = SCDynamicStoreCopyValue(store, key);
    CFRelease(key);
    if (!dns || CFGetTypeID(dns) != CFDictionaryGetTypeID()) {
        if (dns) CFRelease(dns);
        return NULL;
    }
    CFArrayRef servers = CFDictionaryGetValue(dns, kSCPropNetDNSServerAddresses);
    if (!servers || CFGetTypeID(servers) != CFArrayGetTypeID() || CFArrayGetCount(servers) == 0) {
        CFRelease(dns);
        return NULL;
    }
    CFRetain(servers);
    CFRelease(dns);
    return servers;
}

static CFArrayRef copySetupServiceDNSServers(SCDynamicStoreRef store, CFStringRef service) {
    return copyDomainDNSServers(store, CFSTR("Setup:/Network/Service/%@/DNS"), service);
}

static CFArrayRef copyStateServiceDNSServers(SCDynamicStoreRef store, CFStringRef service) {
    return copyDomainDNSServers(store, CFSTR("State:/Network/Service/%@/DNS"), service);
}

static int copyArrayStringAt(CFArrayRef array, CFIndex idx, char *buf, size_t len) {
    CFStringRef val = CFArrayGetValueAtIndex(array, idx);
    if (!val || CFGetTypeID(val) != CFStringGetTypeID()) {
        return 0;
    }
    return CFStringGetCString(val, buf, (CFIndex)len, kCFStringEncodingUTF8) ? 1 : 0;
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"unsafe"
)

const dnsSupported = true

func cfString(s string) C.CFStringRef {
	p := C.CString(s)
	defer C.free(unsafe.Pointer(p))
	return C.CFStringCreateWithCString(0, p, C.kCFStringEncodingUTF8)
}

func setTunnelDNS(ctx context.Context, name string, addrs []netip.Addr) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	store := C.createStore()
	if store == 0 {
		code := C.SCError()
		return nil, fmt.Errorf("open SystemConfiguration: %s (%d)", C.GoString(C.SCErrorString(code)), code)
	}
	key := cfString("State:/Network/Service/com.mistgate.tunnel." + name + "/DNS")
	if key == 0 {
		C.CFRelease(C.CFTypeRef(store))
		return nil, errors.New("allocate dynamic store key")
	}
	servers := C.CFArrayCreateMutable(0, 0, &C.kCFTypeArrayCallBacks)
	if servers == 0 {
		C.CFRelease(C.CFTypeRef(key))
		C.CFRelease(C.CFTypeRef(store))
		return nil, errors.New("allocate DNS server array")
	}
	defer C.CFRelease(C.CFTypeRef(servers))
	for _, addr := range addrs {
		s := cfString(addr.String())
		if s == 0 {
			C.CFRelease(C.CFTypeRef(key))
			C.CFRelease(C.CFTypeRef(store))
			return nil, errors.New("allocate DNS server string")
		}
		C.appendCFString(servers, s)
		C.CFRelease(C.CFTypeRef(s))
	}
	status := C.publishDNS(store, key, C.CFArrayRef(servers))
	if status != 0 {
		C.CFRelease(C.CFTypeRef(key))
		C.CFRelease(C.CFTypeRef(store))
		if status < 0 {
			return nil, errors.New("publish supplemental DNS: allocate dictionary")
		}
		return nil, fmt.Errorf("publish supplemental DNS: %s (%d)", C.GoString(C.SCErrorString(status)), status)
	}
	var once sync.Once
	return func() error {
		once.Do(func() {
			// Remove our temporary key explicitly before closing the session so quick
			// reconnects on the same utunN do not race with async configd cleanup.
			C.SCDynamicStoreRemoveValue(store, key)
			C.CFRelease(C.CFTypeRef(key))
			C.CFRelease(C.CFTypeRef(store))
		})
		return nil
	}, nil
}

// PhysicalDNS4 returns the IPv4 DNS servers of the primary physical network
// service from SystemConfiguration (preferring manual Setup: over State:),
// or nil if unavailable.
func PhysicalDNS4() []netip.Addr {
	store := C.createStore()
	if store == 0 {
		return nil
	}
	defer C.CFRelease(C.CFTypeRef(store))
	var ifaceBuf [128]C.char
	service := C.copyPrimaryPhysicalService(store, &ifaceBuf[0], C.size_t(len(ifaceBuf)))
	if service == 0 {
		return nil
	}
	defer C.CFRelease(C.CFTypeRef(service))
	iface, err := net.InterfaceByName(C.GoString(&ifaceBuf[0]))
	if err != nil || !isPhysicalInterface(iface) {
		return nil
	}
	setup := readCFStringArray(C.copySetupServiceDNSServers(store, service))
	var state []string
	if !hasParsedAddr(setup) {
		state = readCFStringArray(C.copyStateServiceDNSServers(store, service))
	}
	return selectPhysicalDNS4(setup, state)
}

func readCFStringArray(servers C.CFArrayRef) []string {
	if servers == 0 {
		return nil
	}
	defer C.CFRelease(C.CFTypeRef(servers))
	n := C.CFArrayGetCount(servers)
	raw := make([]string, 0, int(n))
	for i := C.CFIndex(0); i < n; i++ {
		var buf [128]C.char
		if C.copyArrayStringAt(servers, i, &buf[0], C.size_t(len(buf))) != 0 {
			raw = append(raw, C.GoString(&buf[0]))
		}
	}
	return raw
}
