package p2p

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"sync"
	"time"

	"bisen-torrent/protocol"
	"bisen-torrent/torrent"
)

const (
	blockSize       = 16384 // 16 KiB
	maxBacklog      = 5
	blockTimeout    = 10 * time.Second
	idleSleep       = 200 * time.Millisecond
	dialTimeout     = 5 * time.Second
	writeTimeout    = 5 * time.Second
	defaultInterval = 5 * time.Second
)

type Node struct {
	tf       torrent.TorrentFile
	id       [20]byte
	port     uint16
	file     *os.File
	delay    time.Duration
	seedMode bool

	bfMu sync.RWMutex
	myBF protocol.Bitfield

	stateMu    sync.Mutex
	pieceState []uint8
	doneCount  int

	peersMu   sync.Mutex
	connected map[string]bool

	uploadMu    sync.Mutex
	uploadConns []*uploadConn
}

func NewNode(tf torrent.TorrentFile, port uint16, outPath string, seedMode bool, delay time.Duration) (*Node, error) {
	if len(tf.PieceHashes) == 0 || tf.PieceLength <= 0 || tf.Length <= 0 {
		return nil, fmt.Errorf("invalid torrent metadata")
	}

	var id [20]byte
	copy(id[:], "-BT0001-")
	if _, err := rand.Read(id[8:]); err != nil {
		return nil, err
	}

	numPieces := len(tf.PieceHashes)
	myBF := protocol.NewBitfield(numPieces)
	pieceState := make([]uint8, numPieces)
	doneCount := 0

	var (
		file *os.File
		err  error
	)

	if seedMode {
		file, err = os.Open(outPath)
		if err != nil {
			return nil, err
		}
		if err := verifySeed(file, tf); err != nil {
			_ = file.Close()
			return nil, err
		}
		for i := 0; i < numPieces; i++ {
			myBF.SetPiece(i)
			pieceState[i] = stateDone
		}
		doneCount = numPieces
	} else {
		file, err = os.Create(outPath)
		if err != nil {
			return nil, err
		}
		if err := file.Truncate(tf.Length); err != nil {
			_ = file.Close()
			return nil, err
		}
	}

	return &Node{
		tf:         tf,
		id:         id,
		port:       port,
		file:       file,
		delay:      delay,
		seedMode:   seedMode,
		myBF:       myBF,
		pieceState: pieceState,
		doneCount:  doneCount,
		connected:  make(map[string]bool),
	}, nil
}

func verifySeed(file *os.File, tf torrent.TorrentFile) error {
	stat, err := file.Stat()
	if err != nil {
		return err
	}
	if stat.Size() != tf.Length {
		return fmt.Errorf("seed size mismatch: got %d, want %d", stat.Size(), tf.Length)
	}
	buf := make([]byte, tf.PieceLength)
	for i, want := range tf.PieceHashes {
		n, err := io.ReadFull(file, buf)
		if err != nil && err != io.ErrUnexpectedEOF {
			return fmt.Errorf("read piece %d: %w", i, err)
		}
		if sha1.Sum(buf[:n]) != want {
			return fmt.Errorf("seed piece %d hash mismatch", i)
		}
	}
	return nil
}

func (n *Node) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", n.port))
	if err != nil {
		_ = n.file.Close()
		return err
	}
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		n.port = uint16(tcpAddr.Port)
	}

	if n.seedMode {
		log.Printf("[%d] seeding %s (%d/%d pieces)", n.port, n.tf.Name, len(n.tf.PieceHashes), len(n.tf.PieceHashes))
	} else {
		log.Printf("[%d] leeching %s (%d pieces)", n.port, n.tf.Name, len(n.tf.PieceHashes))
	}

	stop := context.AfterFunc(ctx, func() {
		_ = ln.Close()
		n.closeAllUploads()
	})
	defer stop()

	var wg sync.WaitGroup
	trackerDone := make(chan struct{})
	go func() {
		defer close(trackerDone)
		n.trackerLoop(ctx, &wg)
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			continue
		}
		wg.Add(1)
		go n.handleUpload(ctx, &wg, conn)
	}

	<-trackerDone
	wg.Wait()
	_ = n.file.Close()
	return nil
}
