//go:build windows

package main

// Windows network readings: adapter byte counters, the adapter in use and its router,
// ping (ICMP, with a TCP fallback) and the Wi-Fi signal. None of it needs admin rights.

import (
	"encoding/binary"
	"net"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"network-monitor/internal/netmon"
)

var (
	iphlpapi         = windows.NewLazySystemDLL("iphlpapi.dll")
	pIcmpCreateFile  = iphlpapi.NewProc("IcmpCreateFile")
	pIcmpCloseHandle = iphlpapi.NewProc("IcmpCloseHandle")
	pIcmpSendEcho    = iphlpapi.NewProc("IcmpSendEcho")

	wlanapi             = windows.NewLazySystemDLL("wlanapi.dll")
	pWlanOpenHandle     = wlanapi.NewProc("WlanOpenHandle")
	pWlanCloseHandle    = wlanapi.NewProc("WlanCloseHandle")
	pWlanEnumInterfaces = wlanapi.NewProc("WlanEnumInterfaces")
	pWlanQueryInterface = wlanapi.NewProc("WlanQueryInterface")
	pWlanFreeMemory     = wlanapi.NewProc("WlanFreeMemory")
)

// ---------- adapter counters ----------

const (
	flagHardware = 0x01
	flagFilter   = 0x02
)

// readCounters returns the byte counters of the physical adapters. Virtual adapters and
// filter layers are skipped so the same traffic is not counted twice (VPN traffic is
// still counted, on the physical adapter that carries it).
func readCounters() []netmon.Counter {
	var t *windows.MibIfTable2
	if err := windows.GetIfTable2Ex(windows.MibIfEntryNormal, &t); err != nil || t == nil {
		return nil
	}
	defer windows.FreeMibTable(unsafe.Pointer(t))
	var out []netmon.Counter
	for _, r := range unsafe.Slice(&t.Table[0], t.NumEntries) {
		f := r.InterfaceAndOperStatusFlags
		if f&flagHardware == 0 || f&flagFilter != 0 || r.Type == windows.IF_TYPE_SOFTWARE_LOOPBACK {
			continue
		}
		out = append(out, netmon.Counter{ID: r.InterfaceLuid, Rx: r.InOctets, Tx: r.OutOctets})
	}
	return out
}

// ---------- adapter in use ----------

// adapter is the network connection that carries internet traffic.
type adapter struct {
	Name     string
	WiFi     bool
	Rx, Tx   uint64 // link speed, bits per second
	Gateway  net.IP // IPv4 router, may be nil
	IP       net.IP // this PC IPv4 address, may be nil
	GUIDName string // "{...}", used to match the Wi-Fi interface
}

// activeAdapter returns the adapter used to reach the internet, or nil when offline.
func activeAdapter() *adapter {
	var best uint32
	if err := windows.GetBestInterfaceEx(&windows.SockaddrInet4{Addr: [4]byte{1, 1, 1, 1}}, &best); err != nil {
		return nil
	}
	size := uint32(32 << 10)
	for try := 0; try < 3; try++ {
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_INCLUDE_GATEWAYS, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return nil
		}
		for a := first; a != nil; a = a.Next {
			if a.IfIndex != best || a.OperStatus != windows.IfOperStatusUp {
				continue
			}
			out := &adapter{Name: windows.UTF16PtrToString(a.FriendlyName), WiFi: a.IfType == windows.IF_TYPE_IEEE80211,
				Rx: a.ReceiveLinkSpeed, Tx: a.TransmitLinkSpeed, GUIDName: windows.BytePtrToString(a.AdapterName)}
			for u := a.FirstUnicastAddress; u != nil; u = u.Next {
				if ip := u.Address.IP().To4(); ip != nil {
					out.IP = ip
					break
				}
			}
			for g := a.FirstGatewayAddress; g != nil; g = g.Next {
				if ip := g.Address.IP().To4(); ip != nil {
					out.Gateway = ip
					break
				}
			}
			return out
		}
		return nil
	}
	return nil
}

// ---------- ping ----------

type icmpReply struct {
	Address  uint32
	Status   uint32
	RTT      uint32
	DataSize uint16
	Reserved uint16
	Data     uintptr
	TTL      byte
	TOS      byte
	Flags    byte
	OptSize  byte
	OptData  uintptr
}

// ping sends one echo request and returns the round trip time.
func ping(ip net.IP, timeout time.Duration) (time.Duration, bool) {
	v4 := ip.To4()
	if v4 == nil {
		return 0, false
	}
	h, _, _ := pIcmpCreateFile.Call()
	if h == 0 || h == ^uintptr(0) {
		return 0, false
	}
	defer pIcmpCloseHandle.Call(h)
	data := []byte("network-monitor ping of 32 bytes")
	reply := make([]byte, 256)
	n, _, _ := pIcmpSendEcho.Call(h, uintptr(binary.LittleEndian.Uint32(v4)),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0,
		uintptr(unsafe.Pointer(&reply[0])), uintptr(len(reply)), uintptr(timeout.Milliseconds()))
	if n == 0 {
		return 0, false
	}
	r := (*icmpReply)(unsafe.Pointer(&reply[0]))
	if r.Status != 0 {
		return 0, false
	}
	return time.Duration(r.RTT) * time.Millisecond, true
}

const probeTimeout = 1500 * time.Millisecond

// prober checks the internet and the router. It is used from one goroutine at a time.
type prober struct {
	answered map[string]bool // targets that have replied to ping at least once
}

// probe pings the targets and the router. When no ping is answered (some networks block
// it) a TCP connection to port 443 decides whether the internet is reachable.
func (p *prober) probe(targets []string, a *adapter) netmon.Probe {
	if p.answered == nil {
		p.answered = map[string]bool{}
	}
	res := netmon.Probe{Connected: a != nil}
	if a == nil {
		res.Sent, res.Lost = 1, 1
		return res
	}
	type reply struct {
		target string
		rtt    time.Duration
		ok     bool
	}
	replies := make([]reply, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies[i].target = t
			if addr, err := net.ResolveIPAddr("ip4", t); err == nil {
				replies[i].rtt, replies[i].ok = ping(addr.IP, probeTimeout)
			}
		}()
	}
	if a.Gateway != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res.GatewayRTT, res.GatewayOK = ping(a.Gateway, probeTimeout)
		}()
	}
	wg.Wait()
	for _, r := range replies {
		if r.ok {
			p.answered[r.target] = true
			if !res.OK || r.rtt < res.RTT {
				res.OK, res.RTT = true, r.rtt
			}
		}
	}
	// only targets known to answer count towards packet loss
	for _, r := range replies {
		if p.answered[r.target] {
			res.Sent++
			if !r.ok {
				res.Lost++
			}
		}
	}
	if !res.OK {
		if rtt, ok := dialAny(targets, probeTimeout); ok {
			res.OK, res.RTT, res.Sent, res.Lost = true, rtt, 1, 0
		} else if res.Sent == 0 {
			res.Sent, res.Lost = 1, 1
		}
	}
	return res
}

// dialAny times a TCP connection to port 443 of whichever target connects first.
func dialAny(targets []string, timeout time.Duration) (time.Duration, bool) {
	ch := make(chan time.Duration, len(targets))
	for _, t := range targets {
		go func() {
			start := time.Now()
			c, err := net.DialTimeout("tcp", net.JoinHostPort(t, "443"), timeout)
			if err != nil {
				ch <- -1
				return
			}
			d := time.Since(start)
			c.Close()
			ch <- d
		}()
	}
	for range targets {
		if d := <-ch; d >= 0 {
			return d, true
		}
	}
	return 0, false
}

// ---------- Wi-Fi ----------

const (
	opCurrentConnection = 7
	opChannel           = 8
	opRSSI              = 0x10000102
	wlanConnected       = 1
)

type wlanInterfaceInfo struct {
	GUID        windows.GUID
	Description [256]uint16
	State       uint32
}

type wlanInterfaceList struct {
	Count, Index uint32
	First        wlanInterfaceInfo
}

type wlanConnection struct {
	State   uint32
	Mode    uint32
	Profile [256]uint16
	SSIDLen uint32
	SSID    [32]byte
	BSSType uint32
	BSSID   [6]byte
	PhyType uint32
	PhyIdx  uint32
	Quality uint32
	RxRate  uint32 // kbps
	TxRate  uint32 // kbps
	// security attributes follow and are not needed
}

// wifiInfo is the current Wi-Fi connection.
type wifiInfo struct {
	SSID    string
	Signal  int // percent
	RSSI    int // dBm, 0 when unknown
	Channel int
	RxKbps  uint32
	TxKbps  uint32
	Denied  bool // Windows refused: location access is turned off
}

type wlanClient struct{ handle uintptr }

func (w *wlanClient) query(guid *windows.GUID, op uintptr) (unsafe.Pointer, uint32, uintptr) {
	var size uint32
	var data unsafe.Pointer
	r, _, _ := pWlanQueryInterface.Call(w.handle, uintptr(unsafe.Pointer(guid)), op, 0,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&data)), 0)
	if r != 0 {
		return nil, 0, r
	}
	return data, size, 0
}

func (w *wlanClient) number(guid *windows.GUID, op uintptr) (int32, bool) {
	p, size, _ := w.query(guid, op)
	if p == nil {
		return 0, false
	}
	defer pWlanFreeMemory.Call(uintptr(p))
	if size < 4 {
		return 0, false
	}
	return *(*int32)(p), true
}

// read returns the connected Wi-Fi interface, or nil when there is none.
func (w *wlanClient) read() *wifiInfo {
	if wlanapi.Load() != nil { // no Wi-Fi service on this PC
		return nil
	}
	if w.handle == 0 {
		var version uint32
		if r, _, _ := pWlanOpenHandle.Call(2, 0, uintptr(unsafe.Pointer(&version)), uintptr(unsafe.Pointer(&w.handle))); r != 0 {
			w.handle = 0
			return nil
		}
	}
	var list *wlanInterfaceList
	if r, _, _ := pWlanEnumInterfaces.Call(w.handle, 0, uintptr(unsafe.Pointer(&list))); r != 0 || list == nil {
		pWlanCloseHandle.Call(w.handle, 0) // the service may have restarted: reopen next time
		w.handle = 0
		return nil
	}
	defer pWlanFreeMemory.Call(uintptr(unsafe.Pointer(list)))
	for _, it := range unsafe.Slice(&list.First, list.Count) {
		if it.State != wlanConnected {
			continue
		}
		guid := it.GUID
		p, size, code := w.query(&guid, opCurrentConnection)
		if p == nil {
			if code == uintptr(windows.ERROR_ACCESS_DENIED) {
				return &wifiInfo{Denied: true}
			}
			continue
		}
		defer pWlanFreeMemory.Call(uintptr(p))
		if uintptr(size) < unsafe.Sizeof(wlanConnection{}) {
			continue
		}
		c := (*wlanConnection)(p)
		n := min(int(c.SSIDLen), len(c.SSID))
		info := &wifiInfo{SSID: string(c.SSID[:n]), Signal: int(c.Quality), RxKbps: c.RxRate, TxKbps: c.TxRate}
		if v, ok := w.number(&guid, opRSSI); ok {
			info.RSSI = int(v)
		}
		if v, ok := w.number(&guid, opChannel); ok {
			info.Channel = int(v)
		}
		return info
	}
	return nil
}
