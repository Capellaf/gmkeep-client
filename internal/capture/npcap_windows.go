package capture

import "github.com/google/gopacket/pcap"

func loadPcap() error { return pcap.LoadWinPCAP() }
