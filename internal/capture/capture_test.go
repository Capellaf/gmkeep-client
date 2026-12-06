package capture

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

func ipv4(proto byte, srcPort, dstPort uint16, payload []byte) []byte {
	var l4 []byte
	if proto == 17 {
		l4 = make([]byte, 8)
	} else {
		l4 = make([]byte, 20)
		l4[12] = 5 << 4
	}
	binary.BigEndian.PutUint16(l4[0:2], srcPort)
	binary.BigEndian.PutUint16(l4[2:4], dstPort)
	l4 = append(l4, payload...)
	h := make([]byte, 20)
	h[0] = 0x45
	binary.BigEndian.PutUint16(h[2:4], uint16(20+len(l4)))
	h[9] = proto
	copy(h[12:16], []byte{5, 188, 125, 10})
	return append(h, l4...)
}

func TestExtractIPv4UDPFromGamePort(t *testing.T) {
	from, p, ok := ExtractIPv4(ipv4(17, 5056, 50000, []byte{1, 2, 3}), 5056)
	if !ok || from != "5.188.125.10" || string(p) != "\x01\x02\x03" {
		t.Fatalf("got %v %q %v", from, p, ok)
	}
}

func TestExtractIPv4TCPToGamePort(t *testing.T) {
	_, p, ok := ExtractIPv4(ipv4(6, 50000, 5056, []byte{9}), 5056)
	if !ok || string(p) != "\x09" {
		t.Fatalf("got %q %v", p, ok)
	}
}

func TestExtractIPv4IgnoresOtherPortsAndFragments(t *testing.T) {
	if _, _, ok := ExtractIPv4(ipv4(17, 443, 50000, []byte{1}), 5056); ok {
		t.Fatal("other port accepted")
	}
	frag := ipv4(17, 5056, 50000, []byte{1})
	binary.BigEndian.PutUint16(frag[6:8], 10)
	if _, _, ok := ExtractIPv4(frag, 5056); ok {
		t.Fatal("non-first fragment accepted")
	}
	if _, _, ok := ExtractIPv4([]byte{0x60, 0, 0}, 5056); ok {
		t.Fatal("short/IPv6 accepted")
	}
}

func TestSafeHandleRecoversPanic(t *testing.T) {
	var got error
	prev := OnError
	OnError = func(err error) { got = err }
	defer func() { OnError = prev }()
	safeHandle(func(time.Time, string, []byte) { panic("bad packet") }, time.Now(), "1.2.3.4", []byte{1, 2})
	if got == nil || !strings.Contains(got.Error(), "bad packet") {
		t.Fatalf("expected recovered panic, got %v", got)
	}
}
