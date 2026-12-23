package p2p

import (
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"bisen-torrent/peers"
	"bisen-torrent/protocol"
)

func (n *Node) trackerLoop(ctx context.Context, wg *sync.WaitGroup) {
	poll := func() time.Duration {
		list, intervalSec, err := n.tf.AnnouncePeer(n.id, n.port, "")
		if err != nil {
			log.Printf("[%d] tracker error: %v", n.port, err)
			return defaultInterval
		}
		if !n.IsDone() {
			for _, p := range list {
				if n.tryConnect(p.String()) {
					wg.Add(1)
					go n.downloadWorker(ctx, wg, p)
				}
			}
		}
		if intervalSec <= 0 {
			return defaultInterval
		}
		return time.Duration(intervalSec) * time.Second
	}

	timer := time.NewTimer(poll())
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			_, _, _ = n.tf.AnnouncePeer(n.id, n.port, "stopped")
			return
		case <-timer.C:
			timer.Reset(poll())
		}
	}
}

func (n *Node) tryConnect(addr string) bool {
	n.peersMu.Lock()
	defer n.peersMu.Unlock()
	if n.connected[addr] {
		return false
	}
	n.connected[addr] = true
	return true
}

func (n *Node) disconnect(addr string) {
	n.peersMu.Lock()
	delete(n.connected, addr)
	n.peersMu.Unlock()
}

func (n *Node) downloadWorker(ctx context.Context, wg *sync.WaitGroup, peer peers.Peer) {
	addr := peer.String()
	defer wg.Done()
	defer n.disconnect(addr)

	if ctx.Err() != nil || n.IsDone() {
		return
	}

	conn, err := net.DialTimeout("tcp", addr, dialTimeout)
	if err != nil {
		return
	}
	defer conn.Close()

	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	if _, err := conn.Write(protocol.NewHandshake(n.tf.InfoHash, n.id).Serialize()); err != nil {
		return
	}
	hs, err := protocol.ReadHandshake(conn)
	if err != nil || hs.InfoHash != n.tf.InfoHash || hs.PeerID == n.id {
		return
	}
	msg, err := protocol.ReadMessage(conn)
	if err != nil || msg == nil || msg.ID != protocol.MsgBitfield {
		return
	}
	_ = conn.SetDeadline(time.Time{})

	numPieces := len(n.tf.PieceHashes)
	peerBF := protocol.NewBitfield(numPieces)
	copy(peerBF, msg.Payload)
	var peerBFMu sync.Mutex

	pieceCh := make(chan *protocol.Message, maxBacklog*2)
	stopReader := make(chan struct{})
	var dead atomic.Bool
	defer close(stopReader)

	go func() {
		defer dead.Store(true)
		defer close(pieceCh)
		for {
			m, err := protocol.ReadMessage(conn)
			if err != nil {
				return
			}
			if m == nil {
				continue
			}
			switch m.ID {
			case protocol.MsgHave:
				idx, err := protocol.ParseHave(m)
				if err != nil || idx < 0 || idx >= numPieces {
					continue
				}
				peerBFMu.Lock()
				peerBF.SetPiece(idx)
				peerBFMu.Unlock()
			case protocol.MsgPiece:
				select {
				case pieceCh <- m:
				case <-stopReader:
					return
				}
			}
		}
	}()

	peerHas := func(i int) bool {
		peerBFMu.Lock()
		defer peerBFMu.Unlock()
		return peerBF.HasPiece(i)
	}

	log.Printf("[%d] connected to %s", n.port, addr)

	for ctx.Err() == nil && !n.IsDone() && !dead.Load() {
		idx, ok := n.claimPiece(peerHas)
		if !ok {
			if !sleepCtx(ctx, idleSleep) {
				return
			}
			continue
		}

		buf, err := n.downloadPiece(ctx, conn, idx, pieceCh)
		if err != nil {
			n.releasePiece(idx)
			if ctx.Err() == nil {
				log.Printf("[%d] lost %s, released piece #%d (%v)", n.port, addr, idx, err)
			}
			return
		}
		if sha1.Sum(buf) != n.tf.PieceHashes[idx] {
			n.releasePiece(idx)
			log.Printf("[%d] hash mismatch on piece #%d from %s", n.port, idx, addr)
			return
		}

		offset, _ := n.pieceBounds(idx)
		if _, err := n.file.WriteAt(buf, offset); err != nil {
			n.releasePiece(idx)
			log.Printf("[%d] write error on piece #%d: %v", n.port, idx, err)
			return
		}

		n.setMyPiece(idx)
		done, total := n.markPieceDone(idx)
		log.Printf("[%d] piece #%d from %s (%d/%d)", n.port, idx, addr, done, total)
		n.broadcastHave(idx)

		if done == total {
			log.Printf("[%d] DONE (%d/%d) — staying online to seed", n.port, done, total)
			return
		}
	}
}

func (n *Node) downloadPiece(ctx context.Context, conn net.Conn, index int, pieceCh <-chan *protocol.Message) ([]byte, error) {
	_, size := n.pieceBounds(index)
	numBlocks := (size + blockSize - 1) / blockSize
	buf := make([]byte, size)
	received := make([]bool, numBlocks)

	nextBlock, backlog, gotBlocks := 0, 0, 0

	for gotBlocks < numBlocks {
		for backlog < maxBacklog && nextBlock < numBlocks {
			begin := nextBlock * blockSize
			length := min(blockSize, size-begin)
			_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if _, err := conn.Write(protocol.FormatRequest(index, begin, length).Serialize()); err != nil {
				return nil, err
			}
			nextBlock++
			backlog++
		}

		timer := time.NewTimer(blockTimeout)
		select {
		case msg, ok := <-pieceCh:
			timer.Stop()
			if !ok {
				return nil, io.EOF
			}
			pIdx, pBegin, block, err := protocol.ParsePiece(msg)
			if err != nil {
				return nil, err
			}
			if pIdx != index {
				continue
			}
			if pBegin < 0 || pBegin%blockSize != 0 || pBegin/blockSize >= numBlocks {
				return nil, fmt.Errorf("invalid block offset %d", pBegin)
			}
			wantLen := min(blockSize, size-pBegin)
			if len(block) != wantLen {
				return nil, fmt.Errorf("block len %d, want %d", len(block), wantLen)
			}
			bIdx := pBegin / blockSize
			if !received[bIdx] {
				copy(buf[pBegin:pBegin+wantLen], block)
				received[bIdx] = true
				gotBlocks++
				backlog--
			}
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
			return nil, fmt.Errorf("block timeout")
		}
	}

	return buf, nil
}
