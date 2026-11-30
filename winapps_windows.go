//go:build windows

package main

// How much data each app used, as Windows records it (the figures behind Settings >
// Network > Data usage). It needs no administrator rights. The calls go to the Windows
// Runtime directly; the method numbers follow Windows.Networking.winmd.

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"network-monitor/internal/netmon"
)

var (
	combase                    = windows.NewLazySystemDLL("combase.dll")
	pCoIncrementMTAUsage       = combase.NewProc("CoIncrementMTAUsage")
	pRoGetActivationFactory    = combase.NewProc("RoGetActivationFactory")
	pWindowsCreateString       = combase.NewProc("WindowsCreateString")
	pWindowsDeleteString       = combase.NewProc("WindowsDeleteString")
	pWindowsGetStringRawBuffer = combase.NewProc("WindowsGetStringRawBuffer")

	iidNetworkInformation = windows.GUID{Data1: 0x5074f851, Data2: 0x950d, Data3: 0x4165, Data4: [8]byte{0x9c, 0x15, 0x36, 0x56, 0x19, 0x48, 0x1e, 0xea}}
	iidConnectionProfile3 = windows.GUID{Data1: 0x578c2528, Data2: 0x4cd9, Data3: 0x4161, Data4: [8]byte{0x80, 0x45, 0x20, 0x1c, 0xfd, 0x5b, 0x11, 0x5c}}
	iidAsyncInfo          = windows.GUID{Data1: 0x00000036, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
)

const usageWait = 15 * time.Second

// startRuntime keeps the Windows Runtime loaded until the program ends. Starting and
// stopping it around each read could unload code that Windows still has running.
var startRuntime = sync.OnceValue(func() error {
	var cookie uintptr
	if hr, _, _ := pCoIncrementMTAUsage.Call(uintptr(unsafe.Pointer(&cookie))); int32(hr) < 0 {
		return fmt.Errorf("windows error 0x%08X", uint32(hr))
	}
	return nil
})

// comObject is any Windows Runtime object: a pointer to its table of methods.
type comObject struct{ methods *[24]uintptr }

// call runs method n. Pointers passed as uintptr are kept in place for the call.
//
//go:uintptrescapes
func (o *comObject) call(n int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.methods[n], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return fmt.Errorf("windows error 0x%08X", uint32(hr))
	}
	return nil
}

func (o *comObject) release() { _ = o.call(2) }

// object calls a method whose last argument returns an object.
//
//go:uintptrescapes
func (o *comObject) object(n int, args ...uintptr) (*comObject, error) {
	// Windows writes the result to out, so it must not move during the call. Go
	// cannot see that through the argument list, hence the pin.
	out := new(*comObject)
	var pin runtime.Pinner
	pin.Pin(out)
	defer pin.Unpin()
	err := o.call(n, append(args, uintptr(unsafe.Pointer(out)))...)
	if err == nil && *out == nil {
		err = errors.New("windows returned nothing")
	}
	return *out, err
}

func (o *comObject) as(iid *windows.GUID) (*comObject, error) {
	return o.object(0, uintptr(unsafe.Pointer(iid)))
}

// items returns the entries of a list; the caller releases them.
func (o *comObject) items() []*comObject {
	var n uint32
	if o.call(7, uintptr(unsafe.Pointer(&n))) != nil {
		return nil
	}
	var out []*comObject
	for i := uint32(0); i < n; i++ {
		if it, err := o.object(6, uintptr(i)); err == nil {
			out = append(out, it)
		}
	}
	return out
}

func (o *comObject) number(n int) uint64 {
	var v uint64
	_ = o.call(n, uintptr(unsafe.Pointer(&v)))
	return v
}

func (o *comObject) text(n int) string {
	var h uintptr
	if o.call(n, uintptr(unsafe.Pointer(&h))) != nil || h == 0 {
		return ""
	}
	defer pWindowsDeleteString.Call(h)
	var length uint32
	p, _, _ := pWindowsGetStringRawBuffer.Call(h, uintptr(unsafe.Pointer(&length)))
	if p == 0 || length == 0 {
		return ""
	}
	// p points into memory owned by Windows, not by Go
	return windows.UTF16ToString(unsafe.Slice(*(**uint16)(unsafe.Pointer(&p)), length))
}

// await waits for an asynchronous operation and returns its result.
func await(op *comObject, deadline time.Time) (*comObject, error) {
	info, err := op.as(&iidAsyncInfo)
	if err != nil {
		return nil, err
	}
	defer info.release()
	for {
		var status int32 // 0 running, 1 completed
		if err := info.call(7, uintptr(unsafe.Pointer(&status))); err != nil {
			return nil, err
		}
		switch {
		case status == 1:
			return op.object(8)
		case status != 0:
			return nil, fmt.Errorf("windows could not read the usage (status %d)", status)
		case time.Now().After(deadline):
			return nil, errors.New("windows took too long to answer")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// fileTime is a Windows time: 100 ns steps since 1601.
func fileTime(t time.Time) uintptr {
	return uintptr(t.UnixNano()/100 + 116444736000000000)
}

// readAppUsage returns, for each of the start times, what every app used from then until
// now, added up over all the networks this PC has used.
func readAppUsage(now time.Time, froms []time.Time) ([][]netmon.AppUsage, error) {
	if err := startRuntime(); err != nil {
		return nil, err
	}
	class, err := windows.UTF16FromString("Windows.Networking.Connectivity.NetworkInformation")
	if err != nil {
		return nil, err
	}
	var name uintptr
	if hr, _, _ := pWindowsCreateString.Call(uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)-1), uintptr(unsafe.Pointer(&name))); int32(hr) < 0 {
		return nil, fmt.Errorf("windows error 0x%08X", uint32(hr))
	}
	defer pWindowsDeleteString.Call(name)
	var factory *comObject
	if hr, _, _ := pRoGetActivationFactory.Call(name, uintptr(unsafe.Pointer(&iidNetworkInformation)), uintptr(unsafe.Pointer(&factory))); int32(hr) < 0 || factory == nil {
		return nil, fmt.Errorf("network information is not available (0x%08X)", uint32(hr))
	}
	defer factory.release()
	list, err := factory.object(6) // GetConnectionProfiles
	if err != nil {
		return nil, err
	}
	defer list.release()

	// ask for every network and period first, then collect the answers
	type request struct {
		period int
		op     *comObject
	}
	var requests []request
	var failure error
	for _, profile := range list.items() {
		p3, err := profile.as(&iidConnectionProfile3)
		profile.release()
		if err != nil {
			failure = err
			continue
		}
		for i, from := range froms {
			// the last value is NetworkUsageStates{DoNotCare, DoNotCare}
			op, err := p3.object(6, fileTime(from), fileTime(now), 0)
			if err != nil {
				failure = err
				continue
			}
			requests = append(requests, request{i, op})
		}
		p3.release()
	}
	out := make([][]netmon.AppUsage, len(froms))
	deadline := time.Now().Add(usageWait)
	answered := 0
	for _, r := range requests {
		result, err := await(r.op, deadline)
		r.op.release()
		if err != nil {
			failure = err
			continue
		}
		answered++
		for _, it := range result.items() {
			// 6 BytesSent, 7 BytesReceived, 8 AttributionId, 9 AttributionName
			out[r.period] = append(out[r.period], netmon.AppUsage{Name: netmon.AppName(it.text(9), it.text(8)), Up: it.number(6), Down: it.number(7)})
			it.release()
		}
		result.release()
	}
	if answered == 0 && failure != nil {
		return nil, failure
	}
	return out, nil
}
