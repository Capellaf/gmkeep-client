// Package capture reads the Albion Online game traffic passively. On Windows
// it uses a native raw socket (SIO_RCVALL, needs administrator) and falls back
// to Npcap; it never sends anything.
package capture

import (
	"encoding/binary"
	"fmt"
	"net"
	"runtime/debug"
	"time"
)

// Handler receives the UDP/TCP payload of one game packet. Each capture
// source gets its own Handler, so a Photon parser is never shared.
type Handler func(ts time.Time, from string, payload []byte)

// OnError receives capture errors and recovered panics. The capture keeps
// running after each one. Set it before opening a capture.
var OnError = func(err error) {}

func reportError(err error) { OnError(err) }

// safeHandle runs handle and turns a panic (for example, a malformed packet
// in the parser) into an error, so one bad packet never ends the capture.
func safeHandle(handle Handler, ts time.Time, from string, payload []byte) {
	defer func() {
		if r := recover(); r != nil {
			reportError(fmt.Errorf("packet from %s (%d bytes): panic: %v\n%s", from, len(payload), r, debug.Stack()))
		}
	}()
	handle(ts, from, payload)
}

// Source describes one opened capture.
type Source struct {
	Method string // "socket" or "npcap"
	Name   string
}

// ExtractIPv4 returns the source address and the UDP/TCP payload of an IPv4
// packet when either port equals port.
func ExtractIPv4(pkt []byte, port uint16) (from string, payload []byte, ok bool) {
	if len(pkt) < 20 || pkt[0]>>4 != 4 {
		return "", nil, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	total := int(binary.BigEndian.Uint16(pkt[2:4]))
	if ihl < 20 || len(pkt) < ihl {
		return "", nil, false
	}
	// Coalesced receives can report 0 or a short total length; trust the buffer then.
	if total < ihl || total > len(pkt) {
		total = len(pkt)
	}
	// Skip non-first fragments: they carry no transport header.
	if binary.BigEndian.Uint16(pkt[6:8])&0x1fff != 0 {
		return "", nil, false
	}
	from = net.IP(pkt[12:16]).String()
	body := pkt[ihl:total]
	switch pkt[9] {
	case 17: // UDP
		if len(body) < 8 {
			return "", nil, false
		}
		src, dst := binary.BigEndian.Uint16(body[0:2]), binary.BigEndian.Uint16(body[2:4])
		if src != port && dst != port {
			return "", nil, false
		}
		return from, body[8:], len(body) > 8
	case 6: // TCP
		if len(body) < 20 {
			return "", nil, false
		}
		src, dst := binary.BigEndian.Uint16(body[0:2]), binary.BigEndian.Uint16(body[2:4])
		if src != port && dst != port {
			return "", nil, false
		}
		off := int(body[12]>>4) * 4
		if off < 20 || off >= len(body) {
			return "", nil, false
		}
		return from, body[off:], true
	}
	return "", nil, false
}
