package protocol

import (
	"encoding/binary"
	"fmt"
	"io"
)

const (
	MsgHave        byte   = 4
	MsgBitfield    byte   = 5
	MsgRequest     byte   = 6
	MsgPiece       byte   = 7
	MaxMessageSize uint32 = 1 << 20 // 1 MiB safety cap
)

type Message struct {
	ID      byte
	Payload []byte
}

func (m *Message) Serialize() []byte {
	if m == nil {
		return make([]byte, 4) // keep-alive
	}
	length := uint32(1 + len(m.Payload))
	buf := make([]byte, 4+length)
	binary.BigEndian.PutUint32(buf[0:4], length)
	buf[4] = m.ID
	copy(buf[5:], m.Payload)
	return buf
}

func ReadMessage(r io.Reader) (*Message, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return nil, err
	}
	length := binary.BigEndian.Uint32(lenBuf[:])
	if length == 0 {
		return nil, nil // keep-alive
	}
	if length > MaxMessageSize {
		return nil, fmt.Errorf("message too large: %d", length)
	}

	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return &Message{
		ID:      body[0],
		Payload: body[1:],
	}, nil
}

func FormatBitfield(bf Bitfield) *Message {
	return &Message{ID: MsgBitfield, Payload: bf.Clone()}
}

func FormatHave(index int) *Message {
	payload := make([]byte, 4)
	binary.BigEndian.PutUint32(payload, uint32(index))
	return &Message{ID: MsgHave, Payload: payload}
}

func ParseHave(msg *Message) (int, error) {
	if msg == nil || msg.ID != MsgHave {
		return 0, fmt.Errorf("expected MsgHave")
	}
	if len(msg.Payload) != 4 {
		return 0, fmt.Errorf("invalid have length: %d", len(msg.Payload))
	}
	return int(binary.BigEndian.Uint32(msg.Payload)), nil
}

func FormatRequest(index, begin, length int) *Message {
	payload := make([]byte, 12)
	binary.BigEndian.PutUint32(payload[0:4], uint32(index))
	binary.BigEndian.PutUint32(payload[4:8], uint32(begin))
	binary.BigEndian.PutUint32(payload[8:12], uint32(length))
	return &Message{ID: MsgRequest, Payload: payload}
}

func ParseRequest(msg *Message) (index, begin, length int, err error) {
	if msg == nil || msg.ID != MsgRequest {
		return 0, 0, 0, fmt.Errorf("expected MsgRequest")
	}
	if len(msg.Payload) != 12 {
		return 0, 0, 0, fmt.Errorf("invalid request length: %d", len(msg.Payload))
	}
	index = int(binary.BigEndian.Uint32(msg.Payload[0:4]))
	begin = int(binary.BigEndian.Uint32(msg.Payload[4:8]))
	length = int(binary.BigEndian.Uint32(msg.Payload[8:12]))
	return index, begin, length, nil
}

func FormatPiece(index, begin int, block []byte) *Message {
	payload := make([]byte, 8+len(block))
	binary.BigEndian.PutUint32(payload[0:4], uint32(index))
	binary.BigEndian.PutUint32(payload[4:8], uint32(begin))
	copy(payload[8:], block)
	return &Message{ID: MsgPiece, Payload: payload}
}

func ParsePiece(msg *Message) (index, begin int, block []byte, err error) {
	if msg == nil || msg.ID != MsgPiece {
		return 0, 0, nil, fmt.Errorf("expected MsgPiece")
	}
	if len(msg.Payload) < 8 {
		return 0, 0, nil, fmt.Errorf("invalid piece length: %d", len(msg.Payload))
	}
	index = int(binary.BigEndian.Uint32(msg.Payload[0:4]))
	begin = int(binary.BigEndian.Uint32(msg.Payload[4:8]))
	block = msg.Payload[8:]
	return index, begin, block, nil
}
