package torrent

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"bisen-torrent/bencode"
	"bisen-torrent/peers"
)

var trackerHTTP = &http.Client{Timeout: 5 * time.Second}

func (t *TorrentFile) AnnouncePeer(peerID [20]byte, port uint16, event string) ([]peers.Peer, int, error) {
	u, err := url.Parse(t.Announce)
	if err != nil {
		return nil, 0, err
	}

	q := u.Query()
	q.Set("info_hash", string(t.InfoHash[:]))
	q.Set("peer_id", string(peerID[:]))
	q.Set("port", strconv.Itoa(int(port)))
	if event != "" {
		q.Set("event", event)
	}
	u.RawQuery = q.Encode()

	resp, err := trackerHTTP.Get(u.String())
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("tracker returned %s: %s", resp.Status, body)
	}

	raw, err := bencode.Decode(body)
	if err != nil {
		return nil, 0, err
	}
	dict, ok := raw.(map[string]any)
	if !ok {
		return nil, 0, fmt.Errorf("tracker response must be dict")
	}
	if reason, ok := dict["failure reason"].(string); ok {
		return nil, 0, fmt.Errorf("tracker error: %s", reason)
	}

	interval, ok := dict["interval"].(int64)
	if !ok || interval <= 0 {
		return nil, 0, fmt.Errorf("invalid interval")
	}
	peersRaw, ok := dict["peers"].(string)
	if !ok {
		return nil, 0, fmt.Errorf("invalid peers")
	}

	peerList, err := peers.Unmarshal([]byte(peersRaw))
	if err != nil {
		return nil, 0, err
	}
	return peerList, int(interval), nil
}
