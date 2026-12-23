package torrent

import (
	"crypto/sha1"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"bisen-torrent/bencode"
)

type TorrentFile struct {
	Announce    string
	InfoHash    [20]byte
	PieceHashes [][20]byte
	PieceLength int
	Length      int64
	Name        string
}

func Create(filePath, trackerURL, outPath string, pieceLen int) error {
	if pieceLen <= 0 || trackerURL == "" {
		return fmt.Errorf("invalid piece length or tracker URL")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() || info.Size() == 0 {
		return fmt.Errorf("source must be a non-empty file")
	}

	buf := make([]byte, pieceLen)
	var pieces []byte

	for {
		n, err := io.ReadFull(f, buf)
		if err == io.EOF {
			break
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return err
		}
		sum := sha1.Sum(buf[:n])
		pieces = append(pieces, sum[:]...)
		if err == io.ErrUnexpectedEOF {
			break
		}
	}

	root := map[string]any{
		"announce": trackerURL,
		"info": map[string]any{
			"length":       info.Size(),
			"name":         filepath.Base(filePath),
			"piece length": int64(pieceLen),
			"pieces":       pieces,
		},
	}

	encoded, err := bencode.Encode(root)
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, encoded, 0o644)
}

func Open(path string) (TorrentFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return TorrentFile{}, err
	}
	raw, err := bencode.Decode(data)
	if err != nil {
		return TorrentFile{}, err
	}

	top, ok := raw.(map[string]any)
	if !ok {
		return TorrentFile{}, fmt.Errorf("torrent must be a dict")
	}
	announce, ok := top["announce"].(string)
	if !ok || announce == "" {
		return TorrentFile{}, fmt.Errorf("missing announce")
	}
	info, ok := top["info"].(map[string]any)
	if !ok {
		return TorrentFile{}, fmt.Errorf("missing info dict")
	}

	name, ok := info["name"].(string)
	if !ok || name == "" || filepath.Base(name) != name {
		return TorrentFile{}, fmt.Errorf("invalid name")
	}
	length, ok := info["length"].(int64)
	if !ok || length <= 0 {
		return TorrentFile{}, fmt.Errorf("invalid length")
	}
	pieceLen64, ok := info["piece length"].(int64)
	if !ok || pieceLen64 <= 0 {
		return TorrentFile{}, fmt.Errorf("invalid piece length")
	}
	pieces, ok := info["pieces"].(string)
	if !ok || len(pieces)%sha1.Size != 0 {
		return TorrentFile{}, fmt.Errorf("invalid pieces")
	}

	expectedPieces := (length + pieceLen64 - 1) / pieceLen64
	gotPieces := len(pieces) / sha1.Size
	if int64(gotPieces) != expectedPieces {
		return TorrentFile{}, fmt.Errorf("piece count mismatch: got %d, want %d", gotPieces, expectedPieces)
	}

	infoBytes, err := bencode.Encode(info)
	if err != nil {
		return TorrentFile{}, err
	}

	hashes := make([][20]byte, gotPieces)
	for i := 0; i < gotPieces; i++ {
		copy(hashes[i][:], pieces[i*sha1.Size:(i+1)*sha1.Size])
	}

	return TorrentFile{
		Announce:    announce,
		InfoHash:    sha1.Sum(infoBytes),
		PieceHashes: hashes,
		PieceLength: int(pieceLen64),
		Length:      length,
		Name:        name,
	}, nil
}
