package p2p

import (
	"context"
	"net"
	"sync"
	"time"

	"bisen-torrent/protocol"
)

type uploadConn struct {
	conn    net.Conn
	writeMu sync.Mutex
}

func (uc *uploadConn) writeMsg(msg *protocol.Message) error {
	uc.writeMu.Lock()
	defer uc.writeMu.Unlock()
	_ = uc.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, err := uc.conn.Write(msg.Serialize())
	return err
}

func (n *Node) addUpload(uc *uploadConn) {
	n.uploadMu.Lock()
	n.uploadConns = append(n.uploadConns, uc)
	n.uploadMu.Unlock()
}

func (n *Node) removeUpload(uc *uploadConn) {
	n.uploadMu.Lock()
	for i, c := range n.uploadConns {
		if c == uc {
			n.uploadConns = append(n.uploadConns[:i], n.uploadConns[i+1:]...)
			break
		}
	}
	n.uploadMu.Unlock()
}

func (n *Node) snapshotUploads() []*uploadConn {
	n.uploadMu.Lock()
	defer n.uploadMu.Unlock()
	conns := make([]*uploadConn, len(n.uploadConns))
	copy(conns, n.uploadConns)
	return conns
}

func (n *Node) closeAllUploads() {
	for _, uc := range n.snapshotUploads() {
		_ = uc.conn.Close()
	}
}

func (n *Node) broadcastHave(index int) {
	msg := protocol.FormatHave(index)
	for _, uc := range n.snapshotUploads() {
		_ = uc.writeMsg(msg)
	}
}

func (n *Node) handleUpload(ctx context.Context, wg *sync.WaitGroup, conn net.Conn) {
	defer wg.Done()
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	hs, err := protocol.ReadHandshake(conn)
	if err != nil || hs.InfoHash != n.tf.InfoHash || hs.PeerID == n.id {
		return
	}
	if _, err := conn.Write(protocol.NewHandshake(n.tf.InfoHash, n.id).Serialize()); err != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})

	uc := &uploadConn{conn: conn}
	if err := uc.writeMsg(protocol.FormatBitfield(n.cloneBF())); err != nil {
		return
	}
	n.addUpload(uc)
	defer n.removeUpload(uc)

	for {
		if ctx.Err() != nil {
			return
		}
		msg, err := protocol.ReadMessage(conn)
		if err != nil {
			return
		}
		if msg == nil || msg.ID != protocol.MsgRequest {
			continue
		}

		index, begin, length, err := protocol.ParseRequest(msg)
		if err != nil || index < 0 || index >= len(n.tf.PieceHashes) || begin < 0 || length <= 0 || length > blockSize {
			continue
		}
		offset, size := n.pieceBounds(index)
		if begin > size || length > size-begin || !n.hasPiece(index) {
			continue
		}

		block := make([]byte, length)
		if _, err := n.file.ReadAt(block, offset+int64(begin)); err != nil {
			return
		}
		if !sleepCtx(ctx, n.delay) {
			return
		}
		if err := uc.writeMsg(protocol.FormatPiece(index, begin, block)); err != nil {
			return
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
