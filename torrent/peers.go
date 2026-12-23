package torrent

import (
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
)

type Peer struct {
	IP   net.IP
	Port uint16
}

func (p Peer) String() string {
	return net.JoinHostPort(p.IP.String(), strconv.Itoa(int(p.Port)))
}

func MarshalPeers(list []Peer) ([]byte, error) {
	out := make([]byte, len(list)*6)
	for i, p := range list {
		ip4 := p.IP.To4()
		if ip4 == nil {
			return nil, fmt.Errorf("invalid IPv4: %v", p.IP)
		}
		copy(out[i*6:i*6+4], ip4)
		binary.BigEndian.PutUint16(out[i*6+4:i*6+6], p.Port)
	}
	return out, nil
}

func UnmarshalPeers(bin []byte) ([]Peer, error) {
	if len(bin)%6 != 0 {
		return nil, fmt.Errorf("peers bytes len %d not multiple of 6", len(bin))
	}
	count := len(bin) / 6
	peers := make([]Peer, count)
	for i := 0; i < count; i++ {
		ip := make(net.IP, 4)
		copy(ip, bin[i*6:i*6+4])
		port := binary.BigEndian.Uint16(bin[i*6+4 : i*6+6])
		peers[i] = Peer{IP: ip, Port: port}
	}
	return peers, nil
}
