package protocol

type Bitfield []byte

func NewBitfield(numPieces int) Bitfield {
	if numPieces <= 0 {
		return Bitfield{}
	}
	return make(Bitfield, (numPieces+7)/8)
}

func (bf Bitfield) HasPiece(index int) bool {
	if index < 0 {
		return false
	}
	byteIdx := index / 8
	if byteIdx >= len(bf) {
		return false
	}
	offset := index % 8
	return bf[byteIdx]>>(7-offset)&1 != 0
}

func (bf Bitfield) SetPiece(index int) {
	if index < 0 {
		return
	}
	byteIdx := index / 8
	if byteIdx >= len(bf) {
		return
	}
	offset := index % 8
	bf[byteIdx] |= 1 << (7 - offset)
}

func (bf Bitfield) DoneCount(numPieces int) int {
	count := 0
	for i := 0; i < numPieces; i++ {
		if bf.HasPiece(i) {
			count++
		}
	}
	return count
}

func (bf Bitfield) Clone() Bitfield {
	out := make(Bitfield, len(bf))
	copy(out, bf)
	return out
}
