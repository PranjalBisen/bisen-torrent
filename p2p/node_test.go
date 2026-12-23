package p2p

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"bisen-torrent/torrent"
	"bisen-torrent/tracker"
)

func fileSHA256(t *testing.T, path string) [32]byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile %s: %v", path, err)
	}
	return sha256.Sum256(data)
}

func waitDone(t *testing.T, n *Node, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if n.IsDone() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	done, total := n.Progress()
	t.Fatalf("timed out waiting for node completion (%d/%d)", done, total)
}

func TestSwarmDownload(t *testing.T) {
	srv := httptest.NewServer(tracker.New())
	defer srv.Close()

	dir := t.TempDir()
	srcPath := filepath.Join(dir, "sample.bin")
	data := make([]byte, 10*256*1024+12345) // 10 full + 1 partial = 11 pieces
	if _, err := rand.Read(data); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	if err := os.WriteFile(srcPath, data, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	wantHash := sha256.Sum256(data)

	torrentPath := filepath.Join(dir, "sample.torrent")
	if err := torrent.Create(srcPath, srv.URL+"/announce", torrentPath, 256*1024); err != nil {
		t.Fatalf("Create: %v", err)
	}
	tf, err := torrent.Open(torrentPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	seeder, err := NewNode(tf, 0, srcPath, true, 0)
	if err != nil {
		t.Fatalf("NewNode seeder: %v", err)
	}
	out1 := filepath.Join(dir, "p1.bin")
	out2 := filepath.Join(dir, "p2.bin")
	l1, err := NewNode(tf, 0, out1, false, 0)
	if err != nil {
		t.Fatalf("NewNode l1: %v", err)
	}
	l2, err := NewNode(tf, 0, out2, false, 0)
	if err != nil {
		t.Fatalf("NewNode l2: %v", err)
	}

	doneCh := make(chan struct{}, 3)
	for _, node := range []*Node{seeder, l1, l2} {
		go func(nd *Node) {
			_ = nd.Run(ctx)
			doneCh <- struct{}{}
		}(node)
	}

	waitDone(t, l1, 15*time.Second)
	waitDone(t, l2, 15*time.Second)

	cancel()
	for i := 0; i < 3; i++ {
		<-doneCh
	}

	if got := fileSHA256(t, out1); got != wantHash {
		t.Fatalf("p1 SHA-256 mismatch")
	}
	if got := fileSHA256(t, out2); got != wantHash {
		t.Fatalf("p2 SHA-256 mismatch")
	}
	t.Logf("Swarm download verified: SHA-256=%x", wantHash)
}

func TestSeederKillRecovery(t *testing.T) {
	srv := httptest.NewServer(tracker.New())
	defer srv.Close()

	dir := t.TempDir()
	srcPath := filepath.Join(dir, "movie.bin")
	data := make([]byte, 6*256*1024) // 6 pieces
	if _, err := rand.Read(data); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	if err := os.WriteFile(srcPath, data, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	wantHash := sha256.Sum256(data)

	torrentPath := filepath.Join(dir, "movie.torrent")
	if err := torrent.Create(srcPath, srv.URL+"/announce", torrentPath, 256*1024); err != nil {
		t.Fatalf("Create: %v", err)
	}
	tf, err := torrent.Open(torrentPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	s1Ctx, s1Cancel := context.WithCancel(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s1, err := NewNode(tf, 0, srcPath, true, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("NewNode s1: %v", err)
	}
	s2, err := NewNode(tf, 0, srcPath, true, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("NewNode s2: %v", err)
	}
	out := filepath.Join(dir, "leecher.bin")
	leecher, err := NewNode(tf, 0, out, false, 0)
	if err != nil {
		t.Fatalf("NewNode leecher: %v", err)
	}

	s1Done := make(chan struct{})
	go func() { _ = s1.Run(s1Ctx); close(s1Done) }()
	s2Done := make(chan struct{})
	go func() { _ = s2.Run(ctx); close(s2Done) }()
	lDone := make(chan struct{})
	go func() { _ = leecher.Run(ctx); close(lDone) }()

	// Kill s1 as soon as the leecher has grabbed at least 1 piece
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		done, _ := leecher.Progress()
		if done >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	s1Cancel()
	<-s1Done
	t.Logf("Killed seeder s1 mid-transfer")

	waitDone(t, leecher, 15*time.Second)

	cancel()
	<-s2Done
	<-lDone

	if got := fileSHA256(t, out); got != wantHash {
		t.Fatalf("recovered download SHA-256 mismatch")
	}
	t.Logf("Recovered cleanly from s2: SHA-256=%x", wantHash)
}
