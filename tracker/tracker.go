package tracker

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"bisen-torrent/bencode"
	"bisen-torrent/torrent"
)

const (
	announceInterval = 5
	peerTTL          = 30 * time.Second
)

type peerRecord struct {
	peer     torrent.Peer
	lastSeen time.Time
}

type Tracker struct {
	mu     sync.Mutex
	swarms map[[20]byte]map[[20]byte]peerRecord
}

func New() *Tracker {
	return &Tracker{
		swarms: make(map[[20]byte]map[[20]byte]peerRecord),
	}
}

func (t *Tracker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/announce" || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}

	q := r.URL.Query()
	infoHash, ok := toID(q.Get("info_hash"))
	if !ok {
		http.Error(w, "invalid info_hash", http.StatusBadRequest)
		return
	}
	peerID, ok := toID(q.Get("peer_id"))
	if !ok {
		http.Error(w, "invalid peer_id", http.StatusBadRequest)
		return
	}
	portNum, err := strconv.Atoi(q.Get("port"))
	if err != nil || portNum < 1 || portNum > 65535 {
		http.Error(w, "invalid port", http.StatusBadRequest)
		return
	}
	ip, err := parseIPv4(r.RemoteAddr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	event := q.Get("event")
	now := time.Now()

	t.mu.Lock()
	swarm := t.swarms[infoHash]
	if swarm == nil {
		swarm = make(map[[20]byte]peerRecord)
		t.swarms[infoHash] = swarm
	}

	for id, rec := range swarm {
		if now.Sub(rec.lastSeen) > peerTTL {
			delete(swarm, id)
		}
	}

	if event == "stopped" {
		delete(swarm, peerID)
	} else {
		swarm[peerID] = peerRecord{
			peer:     torrent.Peer{IP: ip, Port: uint16(portNum)},
			lastSeen: now,
		}
	}

	others := make([]torrent.Peer, 0, len(swarm))
	for id, rec := range swarm {
		if id != peerID {
			others = append(others, rec.peer)
		}
	}
	if len(swarm) == 0 {
		delete(t.swarms, infoHash)
	}
	t.mu.Unlock()

	compact, err := torrent.MarshalPeers(others)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	body, err := bencode.Encode(map[string]any{
		"interval": int64(announceInterval),
		"peers":    compact,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	w.Write(body)
}

func toID(s string) ([20]byte, bool) {
	var id [20]byte
	if len(s) != 20 {
		return id, false
	}
	copy(id[:], s)
	return id, true
}

func parseIPv4(remoteAddr string) (net.IP, error) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return nil, fmt.Errorf("invalid remote addr")
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, fmt.Errorf("invalid IP")
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4, nil
	}
	if ip.IsLoopback() {
		return net.IPv4(127, 0, 0, 1), nil
	}
	return nil, fmt.Errorf("only IPv4 supported")
}
