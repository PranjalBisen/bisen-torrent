package p2p

import (
	"math/rand"

	"bisen-torrent/protocol"
)

const (
	stateMissing    uint8 = 0
	stateInProgress uint8 = 1
	stateDone       uint8 = 2
)

func (n *Node) Progress() (done, total int) {
	n.stateMu.Lock()
	defer n.stateMu.Unlock()
	return n.doneCount, len(n.pieceState)
}

func (n *Node) IsDone() bool {
	done, total := n.Progress()
	return done == total
}

func (n *Node) pieceBounds(index int) (int64, int) {
	offset := int64(index) * int64(n.tf.PieceLength)
	size := n.tf.PieceLength
	if offset+int64(size) > n.tf.Length {
		size = int(n.tf.Length - offset)
	}
	return offset, size
}

func (n *Node) hasPiece(index int) bool {
	n.bfMu.RLock()
	defer n.bfMu.RUnlock()
	return n.myBF.HasPiece(index)
}

func (n *Node) setMyPiece(index int) {
	n.bfMu.Lock()
	n.myBF.SetPiece(index)
	n.bfMu.Unlock()
}

func (n *Node) cloneBF() protocol.Bitfield {
	n.bfMu.RLock()
	defer n.bfMu.RUnlock()
	return n.myBF.Clone()
}

func (n *Node) claimPiece(peerHas func(int) bool) (int, bool) {
	n.stateMu.Lock()
	defer n.stateMu.Unlock()

	total := len(n.pieceState)
	start := rand.Intn(total)
	for k := 0; k < total; k++ {
		i := (start + k) % total
		if n.pieceState[i] == stateMissing && peerHas(i) {
			n.pieceState[i] = stateInProgress
			return i, true
		}
	}
	return -1, false
}

func (n *Node) markPieceDone(index int) (int, int) {
	n.stateMu.Lock()
	defer n.stateMu.Unlock()

	if n.pieceState[index] != stateDone {
		n.pieceState[index] = stateDone
		n.doneCount++
	}
	return n.doneCount, len(n.pieceState)
}

func (n *Node) releasePiece(index int) {
	n.stateMu.Lock()
	defer n.stateMu.Unlock()

	if n.pieceState[index] == stateInProgress {
		n.pieceState[index] = stateMissing
	}
}
