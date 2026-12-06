package capture

import (
	"errors"
	"fmt"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcap"
)

const snapLen = 262144

// ErrNoNpcap means the Npcap (wpcap.dll) library is not installed.
var ErrNoNpcap = errors.New("npcap not installed")

// OpenNpcap opens every IPv4, non-loopback interface through Npcap/libpcap.
func OpenNpcap(port uint16, newHandler func() Handler) ([]Source, error) {
	if err := loadPcap(); err != nil {
		return nil, ErrNoNpcap
	}
	devices, err := pcap.FindAllDevs()
	if err != nil {
		return nil, err
	}
	var sources []Source
	for _, d := range devices {
		if d.Flags&0x1 != 0 || !hasIPv4(d) { // 0x1 = PCAP_IF_LOOPBACK
			continue
		}
		h, err := pcap.OpenLive(d.Name, snapLen, false, pcap.BlockForever)
		if err != nil {
			continue
		}
		if err := h.SetBPFFilter(fmt.Sprintf("udp port %d or tcp port %d", port, port)); err != nil {
			h.Close()
			continue
		}
		go readPcap(h, newHandler())
		sources = append(sources, Source{Method: "npcap", Name: d.Description + " " + d.Name})
	}
	if len(sources) == 0 {
		return nil, errors.New("no interface could be opened")
	}
	return sources, nil
}

func readPcap(h *pcap.Handle, handle Handler) {
	defer h.Close()
	src := gopacket.NewPacketSource(h, h.LinkType())
	for pkt := range src.Packets() {
		var from string
		var payload []byte
		if ip, ok := pkt.Layer(layers.LayerTypeIPv4).(*layers.IPv4); ok {
			from = ip.SrcIP.String()
		}
		if udp, ok := pkt.Layer(layers.LayerTypeUDP).(*layers.UDP); ok {
			payload = udp.Payload
		} else if tcp, ok := pkt.Layer(layers.LayerTypeTCP).(*layers.TCP); ok {
			payload = tcp.Payload
		}
		if len(payload) > 0 {
			safeHandle(handle, pkt.Metadata().Timestamp, from, payload)
		}
	}
}

func hasIPv4(d pcap.Interface) bool {
	for _, a := range d.Addresses {
		if a.IP.To4() != nil {
			return true
		}
	}
	return false
}
