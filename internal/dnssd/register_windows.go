//go:build windows

package dnssd

import (
	"fmt"
	"net"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"sharpbridge/internal/config"
)

var (
	dnsapi                  = windows.NewLazySystemDLL("dnsapi.dll")
	procConstructInstance   = dnsapi.NewProc("DnsServiceConstructInstance")
	procServiceRegister     = dnsapi.NewProc("DnsServiceRegister")
	procServiceDeRegister   = dnsapi.NewProc("DnsServiceDeRegister")
	procServiceFreeInstance = dnsapi.NewProc("DnsServiceFreeInstance")
)

const (
	dnsQueryRequestVersion1 = 1
	dnsRequestPending       = 9506
)

// dnsServiceRegisterRequest mirrors DNS_SERVICE_REGISTER_REQUEST.
type dnsServiceRegisterRequest struct {
	Version              uint32
	InterfaceIndex       uint32
	ServiceInstance      uintptr
	RegisterCompletionCb uintptr
	QueryContext         uintptr
	Credentials          windows.Handle
	UnicastEnabled       int32
}

// dnsServiceCancel mirrors DNS_SERVICE_CANCEL.
type dnsServiceCancel struct{ reserved uintptr }

var completionCb = windows.NewCallback(func(status uint32, ctx uintptr, instance uintptr) uintptr {
	if instance != 0 {
		procServiceFreeInstance.Call(instance)
	}
	return 0
})

// Register advertises "<AdvertisedName>._ipp._tcp.local" via the Windows
// DNS-SD API (Windows 10 1809+). It never opens its own UDP 5353 socket.
func Register(cfg config.Config, uuid string) (stop func(), err error) {
	if err := procServiceRegister.Find(); err != nil {
		return nil, fmt.Errorf("DNS-SD API unavailable (needs Windows 10 1809+): %w", err)
	}
	host, _ := os.Hostname()
	host = strings.ToLower(host) + ".local"
	name := cfg.AdvertisedName + "." + ServiceType

	keys, values := splitTXT(TXT(cfg, uuid))
	var ip4 *uint32
	if v, ok := localIPv4(); ok {
		ip4 = &v
	}

	inst, _, _ := procConstructInstance.Call(
		uintptr(unsafe.Pointer(utf16(name))),
		uintptr(unsafe.Pointer(utf16(host))),
		uintptr(unsafe.Pointer(ip4)),
		0,
		uintptr(cfg.Port), 0, 0,
		uintptr(len(keys)),
		uintptr(unsafe.Pointer(&keys[0])),
		uintptr(unsafe.Pointer(&values[0])),
	)
	if inst == 0 {
		return nil, fmt.Errorf("DnsServiceConstructInstance failed")
	}
	req := &dnsServiceRegisterRequest{
		Version:              dnsQueryRequestVersion1,
		ServiceInstance:      inst,
		RegisterCompletionCb: completionCb,
	}
	cancel := &dnsServiceCancel{}
	r, _, _ := procServiceRegister.Call(uintptr(unsafe.Pointer(req)), uintptr(unsafe.Pointer(cancel)))
	if r != dnsRequestPending {
		procServiceFreeInstance.Call(inst)
		return nil, fmt.Errorf("DnsServiceRegister failed: code %d", r)
	}
	return func() {
		procServiceDeRegister.Call(uintptr(unsafe.Pointer(req)), 0)
		procServiceFreeInstance.Call(inst)
	}, nil
}

func utf16(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

func splitTXT(kv []string) (keys, values []*uint16) {
	for _, e := range kv {
		k, v, _ := strings.Cut(e, "=")
		keys = append(keys, utf16(k))
		values = append(values, utf16(v))
	}
	return keys, values
}

// localIPv4 picks this PC's LAN address (a private IPv4 preferred), as an
// IP4_ADDRESS (network byte order in memory).
func localIPv4() (uint32, bool) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return 0, false
	}
	var fallback net.IP
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipn.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		if ip.IsPrivate() {
			return *(*uint32)(unsafe.Pointer(&ip[0])), true
		}
		if fallback == nil {
			fallback = ip
		}
	}
	if fallback == nil {
		return 0, false
	}
	return *(*uint32)(unsafe.Pointer(&fallback[0])), true
}
