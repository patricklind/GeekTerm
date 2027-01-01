package nettools

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"runtime"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows has functions for ping that need no special rights.
var (
	iphlpapi         = windows.NewLazySystemDLL("iphlpapi.dll")
	icmpCreateFile   = iphlpapi.NewProc("IcmpCreateFile")
	icmp6CreateFile  = iphlpapi.NewProc("Icmp6CreateFile")
	icmpCloseHandle  = iphlpapi.NewProc("IcmpCloseHandle")
	icmpSendEcho2Ex  = iphlpapi.NewProc("IcmpSendEcho2Ex")
	icmp6SendEcho2   = iphlpapi.NewProc("Icmp6SendEcho2")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	performanceCount = kernel32.NewProc("QueryPerformanceCounter")
	performanceRate  = kernel32.NewProc("QueryPerformanceFrequency")
)

// The results of these functions, from ipexport.h.
const (
	ipSuccess     = 0
	ipUnreachable = 11002 // to 11005: the network, the host, the protocol and the port
	ipExceeded    = 11013
	ipFirst       = 11000
	ipLast        = 11050
)

type pinger struct {
	to   netip.Addr
	size int
	gone atomic.Bool
}

type ipOptions struct {
	ttl, tos, flags, size uint8
	data                  uintptr
}

// The labels of MPLS are not in what these functions give.
func newEchoer(a netip.Addr, size int) (echoer, error) { return &pinger{to: a, size: size}, nil }

// open gives a handle for one packet. Nothing says whether those who wait on
// the same one wait for each other.
func (p *pinger) open() (uintptr, error) {
	create := icmp6CreateFile
	if p.to.Is4() {
		create = icmpCreateFile
	}
	h, _, err := create.Call()
	if windows.Handle(h) == windows.InvalidHandle {
		return 0, err
	}
	return h, nil
}

// ticks is finer than the clock, which can stand still for half a millisecond
// and more.
func ticks() (n int64) {
	_, _, _ = performanceCount.Call(uintptr(unsafe.Pointer(&n)))
	return n
}

func (p *pinger) ask(ctx context.Context, hops int) (answer, error) {
	if p.gone.Load() {
		return answer{}, net.ErrClosed
	}
	// The function waits for the answer, and cannot be broken off.
	type result struct {
		a   answer
		err error
	}
	c := make(chan result, 1)
	go func() {
		a, err := p.echo(hops)
		c <- result{a, err}
	}()
	select {
	case r := <-c:
		return r.a, r.err
	case <-ctx.Done():
		return answer{state: stateLost}, nil
	}
}

func (p *pinger) echo(hops int) (a answer, err error) {
	if hops == 0 {
		hops = 64
	}
	handle, err := p.open()
	if err != nil {
		return a, err
	}
	defer icmpCloseHandle.Call(handle)
	data := request(p.to.Is4(), 0, 0, p.size)[8:]
	options := ipOptions{ttl: uint8(hops)}
	// uint64, so that it lies as the structures want it.
	reply := make([]uint64, 64+len(data)/8)
	size := uintptr(len(reply) * 8)
	var rate int64
	_, _, _ = performanceRate.Call(uintptr(unsafe.Pointer(&rate)))
	wait := uintptr(echoWait.Milliseconds())
	var n uintptr
	var status, told uint32
	began := ticks()
	if p.to.Is4() {
		to := p.to.As4()
		n, _, err = icmpSendEcho2Ex.Call(handle, 0, 0, 0, 0, uintptr(*(*uint32)(unsafe.Pointer(&to))),
			uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&options)), uintptr(unsafe.Pointer(&reply[0])), size, wait)
	} else {
		from := windows.RawSockaddrInet6{Family: windows.AF_INET6}
		to := windows.RawSockaddrInet6{Family: windows.AF_INET6, Addr: p.to.As16(), Scope_id: zone(p.to.Zone())}
		n, _, err = icmp6SendEcho2.Call(handle, 0, 0, 0, uintptr(unsafe.Pointer(&from)), uintptr(unsafe.Pointer(&to)),
			uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&options)), uintptr(unsafe.Pointer(&reply[0])), size, wait)
		runtime.KeepAlive(&from)
		runtime.KeepAlive(&to)
	}
	took := ticks() - began
	runtime.KeepAlive(data)
	runtime.KeepAlive(&options)
	b := unsafe.Slice((*byte)(unsafe.Pointer(&reply[0])), size)
	if n == 0 {
		var code windows.Errno
		if errors.As(err, &code) {
			switch {
			case code >= ipUnreachable && code <= ipUnreachable+3:
				return answer{state: stateRefused}, nil
			case code >= ipFirst && code <= ipLast:
				return answer{state: stateLost}, nil
			case code == windows.ERROR_NETWORK_UNREACHABLE, code == windows.ERROR_HOST_UNREACHABLE:
				return a, errNoWay
			}
		}
		return a, err
	}
	if p.to.Is4() { // ICMP_ECHO_REPLY: address, status, time
		a.from = netip.AddrFrom4([4]byte(b[:4]))
		status, told = *(*uint32)(unsafe.Pointer(&b[4])), *(*uint32)(unsafe.Pointer(&b[8]))
	} else { // ICMPV6_ECHO_REPLY: port, flow, address and scope in 26 bytes, then the same
		a.from = netip.AddrFrom16([16]byte(b[6:22]))
		status, told = *(*uint32)(unsafe.Pointer(&b[28])), *(*uint32)(unsafe.Pointer(&b[32]))
	}
	runtime.KeepAlive(reply)
	switch {
	case status == ipSuccess:
		a.state = stateAnswer
	case status == ipExceeded:
		a.state = stateStep
	case status >= ipUnreachable && status <= ipUnreachable+3:
		a.state = stateRefused
	default:
		return answer{state: stateLost}, nil
	}
	// Windows tells whole milliseconds only. What is measured here is finer, and
	// wrong only when this program had to wait for its turn.
	a.ms = float64(told)
	if rate > 0 {
		if ms := float64(took) * 1000 / float64(rate); ms < a.ms+1 {
			a.ms = float64(int64(ms*1000)) / 1000
		}
	}
	return a, nil
}

func (p *pinger) close() { p.gone.Store(true) }
