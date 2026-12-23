package protocol

import (
	"fmt"
	"io"
)

const (
	protocolStr  = "BitTorrent protocol"
	handshakeLen = 49 + len(protocolStr) // 68 bytes
)

type Handshake struct {
	Pstr     string
	InfoHash [20]byte
	PeerID   [20]byte
}

func NewHandshake(infoHash, peerID [20]byte) *Handshake {
	return &Handshake{
		Pstr:     protocolStr,
		InfoHash: infoHash,
		PeerID:   peerID,
	}
}

func (h *Handshake) Serialize() []byte {
	buf := make([]byte, handshakeLen)
	buf[0] = byte(len(h.Pstr))
	pos := 1
	pos += copy(buf[pos:], h.Pstr)
	pos += 8 // reserved bytes (zeros)
	pos += copy(buf[pos:], h.InfoHash[:])
	copy(buf[pos:], h.PeerID[:])
	return buf
}

func ReadHandshake(r io.Reader) (*Handshake, error) {
	var lenBuf [1]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return nil, err
	}
	pstrlen := int(lenBuf[0])
	if pstrlen != len(protocolStr) {
		return nil, fmt.Errorf("invalid pstrlen: %d", pstrlen)
	}

	buf := make([]byte, pstrlen+48)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	pstr := string(buf[:pstrlen])
	if pstr != protocolStr {
		return nil, fmt.Errorf("invalid protocol: %q", pstr)
	}

	var infoHash, peerID [20]byte
	copy(infoHash[:], buf[pstrlen+8:pstrlen+28])
	copy(peerID[:], buf[pstrlen+28:pstrlen+48])

	return &Handshake{
		Pstr:     pstr,
		InfoHash: infoHash,
		PeerID:   peerID,
	}, nil
}
