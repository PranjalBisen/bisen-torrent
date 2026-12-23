package protocol

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
)

func TestBitfield(t *testing.T) {
	const numPieces = 10
	bf := NewBitfield(numPieces)
	if len(bf) != 2 {
		t.Fatalf("len = %d, want 2", len(bf))
	}

	for _, idx := range []int{0, 7, 8, numPieces - 1} {
		bf.SetPiece(idx)
	}
	for _, idx := range []int{0, 7, 8, 9} {
		if !bf.HasPiece(idx) {
			t.Fatalf("expected piece %d to be set", idx)
		}
	}
	for _, idx := range []int{1, 6, -1, 10, 99} {
		if bf.HasPiece(idx) {
			t.Fatalf("expected piece %d to be false", idx)
		}
	}

	// Out-of-bounds SetPiece must be a no-op
	bf.SetPiece(-1)
	bf.SetPiece(99)

	// Padding bits (10..15) should not count in DoneCount(numPieces)
	bf[1] |= 0x01
	if got := bf.DoneCount(numPieces); got != 4 {
		t.Fatalf("DoneCount = %d, want 4", got)
	}

	clone := bf.Clone()
	clone.SetPiece(3)
	if bf.HasPiece(3) {
		t.Fatalf("mutating clone affected original")
	}
	t.Logf("Bitfield bytes=%08b %08b done=%d/%d", bf[0], bf[1], bf.DoneCount(numPieces), numPieces)
}

func TestPipeRoundTrip(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	infoHash := [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
	peerID := [20]byte{'-', 'B', 'T', '0', '0', '0', '1', '-', 9, 8, 7, 6, 5, 4, 3, 2, 1, 0, 1, 2}

	bf := NewBitfield(10)
	bf.SetPiece(0)
	bf.SetPiece(9)
	block := []byte("hello bittorrent block")

	errCh := make(chan error, 1)
	go func() {
		packets := [][]byte{
			NewHandshake(infoHash, peerID).Serialize(),
			FormatBitfield(bf).Serialize(),
			FormatHave(3).Serialize(),
			FormatRequest(2, 16384, 16384).Serialize(),
			FormatPiece(2, 16384, block).Serialize(),
			(*Message)(nil).Serialize(),
		}
		for _, p := range packets {
			if _, err := c1.Write(p); err != nil {
				errCh <- err
				return
			}
		}
		errCh <- nil
	}()

	hs, err := ReadHandshake(c2)
	if err != nil {
		t.Fatalf("ReadHandshake: %v", err)
	}
	if hs.Pstr != protocolStr || hs.InfoHash != infoHash || hs.PeerID != peerID {
		t.Fatalf("handshake mismatch: %+v", hs)
	}
	t.Logf("Handshake OK: len=68 pstr=%q", hs.Pstr)

	msgBF, err := ReadMessage(c2)
	if err != nil || msgBF.ID != MsgBitfield || !bytes.Equal(msgBF.Payload, bf) {
		t.Fatalf("bitfield mismatch: msg=%+v err=%v", msgBF, err)
	}

	msgHave, err := ReadMessage(c2)
	if err != nil {
		t.Fatalf("ReadMessage have: %v", err)
	}
	idx, err := ParseHave(msgHave)
	if err != nil || idx != 3 {
		t.Fatalf("have mismatch: idx=%d err=%v", idx, err)
	}

	msgReq, err := ReadMessage(c2)
	if err != nil {
		t.Fatalf("ReadMessage req: %v", err)
	}
	rIdx, rBegin, rLen, err := ParseRequest(msgReq)
	if err != nil || rIdx != 2 || rBegin != 16384 || rLen != 16384 {
		t.Fatalf("request mismatch: %d %d %d err=%v", rIdx, rBegin, rLen, err)
	}

	msgPiece, err := ReadMessage(c2)
	if err != nil {
		t.Fatalf("ReadMessage piece: %v", err)
	}
	pIdx, pBegin, pBlock, err := ParsePiece(msgPiece)
	if err != nil || pIdx != 2 || pBegin != 16384 || !bytes.Equal(pBlock, block) {
		t.Fatalf("piece mismatch: %d %d %q err=%v", pIdx, pBegin, pBlock, err)
	}

	keepAlive, err := ReadMessage(c2)
	if err != nil || keepAlive != nil {
		t.Fatalf("expected nil keep-alive, got %+v err=%v", keepAlive, err)
	}

	if err := <-errCh; err != nil {
		t.Fatalf("sender error: %v", err)
	}
	t.Logf("Wire messages OK: Bitfield, Have(%d), Request(%d,%d,%d), Piece(%dB), KeepAlive", idx, rIdx, rBegin, rLen, len(pBlock))
}

func TestRejectOversizedMessage(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	go func() {
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], MaxMessageSize+1)
		c1.Write(hdr[:])
	}()

	_, err := ReadMessage(c2)
	if err == nil {
		t.Fatalf("expected error for oversized message")
	}
	t.Logf("Rejected oversized message => %v", err)
}
