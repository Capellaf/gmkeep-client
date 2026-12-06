package capture

import (
	"errors"
	"fmt"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	sioRcvall = 0x98000001 // _WSAIOW(IOC_VENDOR, 1)
	rcvallOn  = 1
)

// OpenRawSocket opens one native raw socket per local IPv4 address with
// SIO_RCVALL, which delivers every IP packet of that interface without Npcap.
// It needs administrator rights.
func OpenRawSocket(port uint16, newHandler func() Handler) ([]Source, error) {
	if !IsAdmin() {
		return nil, ErrNotAdmin
	}
	ips, err := localIPv4s()
	if err != nil {
		return nil, err
	}
	var sources []Source
	var lastErr error
	for _, ip := range ips {
		s, err := openRaw(ip)
		if err != nil {
			lastErr = err
			continue
		}
		go readRaw(s, ip, port, newHandler())
		sources = append(sources, Source{Method: "socket", Name: ip.String()})
	}
	if len(sources) == 0 {
		if lastErr == nil {
			lastErr = errors.New("no IPv4 address found")
		}
		return nil, lastErr
	}
	return sources, nil
}

func openRaw(ip net.IP) (windows.Handle, error) {
	s, err := windows.Socket(windows.AF_INET, windows.SOCK_RAW, windows.IPPROTO_IP)
	if err != nil {
		return 0, err
	}
	sa := &windows.SockaddrInet4{}
	copy(sa.Addr[:], ip.To4())
	if err := windows.Bind(s, sa); err != nil {
		windows.Closesocket(s)
		return 0, err
	}
	_ = windows.SetsockoptInt(s, windows.SOL_SOCKET, windows.SO_RCVBUF, 8<<20)
	in := uint32(rcvallOn)
	var ret uint32
	if err := windows.WSAIoctl(s, sioRcvall, (*byte)(unsafe.Pointer(&in)), 4, nil, 0, &ret, nil, 0); err != nil {
		windows.Closesocket(s)
		return 0, err
	}
	return s, nil
}

// readRaw reads one interface until the program ends. A receive error never
// stops the capture: it is reported, and the socket is reopened if errors repeat.
func readRaw(s windows.Handle, ip net.IP, port uint16, handle Handler) {
	buf := make([]byte, 65535)
	failures := 0
	for {
		n, _, err := windows.Recvfrom(s, buf, 0)
		if err != nil {
			if errors.Is(err, windows.WSAEMSGSIZE) {
				continue
			}
			failures++
			reportError(fmt.Errorf("socket %s: %w", ip, err))
			if failures < 3 {
				time.Sleep(200 * time.Millisecond)
				continue
			}
			windows.Closesocket(s)
			for {
				time.Sleep(time.Second)
				ns, oerr := openRaw(ip)
				if oerr == nil {
					s = ns
					failures = 0
					reportError(fmt.Errorf("socket %s: reopened", ip))
					break
				}
				reportError(fmt.Errorf("socket %s: reopen: %w", ip, oerr))
				time.Sleep(4 * time.Second)
			}
			continue
		}
		failures = 0
		if from, payload, ok := ExtractIPv4(buf[:n], port); ok {
			p := make([]byte, len(payload))
			copy(p, payload)
			safeHandle(handle, time.Now(), from, p)
		}
	}
}

func localIPv4s() ([]net.IP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				ips = append(ips, n.IP.To4())
			}
		}
	}
	return ips, nil
}
