package tracker

import (
	"net/http/httptest"
	"testing"

	"bisen-torrent/torrent"
)

func TestAnnounceAndStop(t *testing.T) {
	srv := httptest.NewServer(New())
	defer srv.Close()

	// Include raw/special bytes (0x00, '%', '&', '+', 0xff) to test URL percent-encoding.
	infoHash := [20]byte{0x00, '%', '&', '+', 0xff, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	peerA := [20]byte{'-', 'B', 'T', '-', 'A', 0x00, '%', '&', '+', 0xff, 1, 2, 3, 4, 5, 6, 7, 8, 9, 0}
	peerB := [20]byte{'-', 'B', 'T', '-', 'B', 0x00, '%', '&', '+', 0xff, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0}

	tf := torrent.TorrentFile{
		Announce: srv.URL + "/announce",
		InfoHash: infoHash,
	}

	peers, interval, err := tf.AnnouncePeer(peerA, 6881, "")
	if err != nil {
		t.Fatalf("peerA announce: %v", err)
	}
	t.Logf("A first sees: %v (interval=%ds)", peers, interval)
	if len(peers) != 0 || interval != announceInterval {
		t.Fatalf("A expected empty list & interval %d, got %v / %d", announceInterval, peers, interval)
	}

	peers, _, err = tf.AnnouncePeer(peerB, 6882, "")
	if err != nil {
		t.Fatalf("peerB announce: %v", err)
	}
	t.Logf("B sees: %v", peers)
	if len(peers) != 1 || peers[0].Port != 6881 {
		t.Fatalf("B expected [127.0.0.1:6881], got %v", peers)
	}

	peers, _, err = tf.AnnouncePeer(peerA, 6881, "")
	if err != nil {
		t.Fatalf("peerA re-announce: %v", err)
	}
	t.Logf("A sees: %v", peers)
	if len(peers) != 1 || peers[0].Port != 6882 {
		t.Fatalf("A expected [127.0.0.1:6882], got %v", peers)
	}

	if _, _, err := tf.AnnouncePeer(peerA, 6881, "stopped"); err != nil {
		t.Fatalf("peerA stop: %v", err)
	}

	peers, _, err = tf.AnnouncePeer(peerB, 6882, "")
	if err != nil {
		t.Fatalf("peerB after A stop: %v", err)
	}
	t.Logf("B after A stopped sees: %v", peers)
	if len(peers) != 0 {
		t.Fatalf("B expected empty list after A stopped, got %v", peers)
	}
}
