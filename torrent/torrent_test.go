package torrent

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"bisen-torrent/bencode"
)

func writeTempFile(t *testing.T, name string, size int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestCreateAndOpenRoundTrip(t *testing.T) {
	const (
		pieceLen = 256 * 1024
		fileSize = 1363148 // 1.3 MiB -> 6 pieces (not a multiple of 256 KiB)
		tracker  = "http://127.0.0.1:8080/announce"
	)

	src := writeTempFile(t, "sample.bin", fileSize)
	out1 := filepath.Join(t.TempDir(), "a.torrent")
	out2 := filepath.Join(t.TempDir(), "b.torrent")

	if err := Create(src, tracker, out1, pieceLen); err != nil {
		t.Fatalf("Create out1: %v", err)
	}
	if err := Create(src, tracker, out2, pieceLen); err != nil {
		t.Fatalf("Create out2: %v", err)
	}

	tf1, err := Open(out1)
	if err != nil {
		t.Fatalf("Open out1: %v", err)
	}
	tf2, err := Open(out2)
	if err != nil {
		t.Fatalf("Open out2: %v", err)
	}

	t.Logf("Name=%s Length=%d PieceLength=%d Pieces=%d InfoHash=%x",
		tf1.Name, tf1.Length, tf1.PieceLength, len(tf1.PieceHashes), tf1.InfoHash)

	if tf1.Name != "sample.bin" {
		t.Fatalf("Name = %q, want %q", tf1.Name, "sample.bin")
	}
	if tf1.Announce != tracker {
		t.Fatalf("Announce = %q, want %q", tf1.Announce, tracker)
	}
	if tf1.Length != fileSize {
		t.Fatalf("Length = %d, want %d", tf1.Length, fileSize)
	}
	if tf1.PieceLength != pieceLen {
		t.Fatalf("PieceLength = %d, want %d", tf1.PieceLength, pieceLen)
	}
	if len(tf1.PieceHashes) != 6 {
		t.Fatalf("len(PieceHashes) = %d, want 6", len(tf1.PieceHashes))
	}
	if tf1.InfoHash != tf2.InfoHash {
		t.Fatalf("InfoHash mismatch: %x vs %x", tf1.InfoHash, tf2.InfoHash)
	}
}

func TestExactMultiplePieces(t *testing.T) {
	const pieceLen = 256 * 1024
	src := writeTempFile(t, "exact.bin", 2*pieceLen)
	out := filepath.Join(t.TempDir(), "exact.torrent")

	if err := Create(src, "http://127.0.0.1:8080/announce", out, pieceLen); err != nil {
		t.Fatalf("Create: %v", err)
	}
	tf, err := Open(out)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Logf("Exact multiple: Pieces=%d", len(tf.PieceHashes))
	if len(tf.PieceHashes) != 2 {
		t.Fatalf("len(PieceHashes) = %d, want 2", len(tf.PieceHashes))
	}
}

func TestCreateRejectsInvalid(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.bin")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	valid := writeTempFile(t, "ok.bin", 128)
	out := filepath.Join(dir, "bad.torrent")

	if err := Create(empty, "http://127.0.0.1:8080/announce", out, 64); err == nil {
		t.Errorf("expected error for empty file")
	}
	if err := Create(dir, "http://127.0.0.1:8080/announce", out, 64); err == nil {
		t.Errorf("expected error for directory")
	}
	if err := Create(valid, "http://127.0.0.1:8080/announce", out, 0); err == nil {
		t.Errorf("expected error for pieceLen 0")
	}
	if err := Create(valid, "", out, 64); err == nil {
		t.Errorf("expected error for empty tracker URL")
	}
}

func TestOpenRejectsMismatch(t *testing.T) {
	bad, err := bencode.Encode(map[string]any{
		"announce": "http://127.0.0.1:8080/announce",
		"info": map[string]any{
			"name":         "bad.bin",
			"length":       int64(100),
			"piece length": int64(50),
			"pieces":       make([]byte, 20), // needs 40 bytes (2 pieces)
		},
	})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	path := filepath.Join(t.TempDir(), "bad.torrent")
	if err := os.WriteFile(path, bad, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := Open(path); err == nil {
		t.Fatalf("expected error for piece count mismatch")
	}
}
