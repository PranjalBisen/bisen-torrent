# Tracker & Compact Peers

The tracker is just an **in-memory phonebook** — it never sees or stores the file.

## How It Works

```text
Terminal A (:6881) ──GET /announce?info_hash=...&peer_id=A&port=6881──► Tracker
                   ◄──bencoded {interval: 5, peers: [compact bytes]}──

Terminal B (:6882) ──GET /announce?info_hash=...&peer_id=B&port=6882──► Tracker
                   ◄──bencoded {interval: 5, peers: [127.0.0.1:6881]}──
```

- **Swarms map:** `map[infoHash]map[peerID]{peer, lastSeen}` protected by a plain `sync.Mutex`.
- **Excludes caller:** you never get your own address back.
- **Auto-cleanup:** `event=stopped` deletes a peer right away; silent peers are pruned after `30s` (handles crashed terminals).
- **Loopback fix:** IPv6 `::1` is normalized to IPv4 `127.0.0.1`.

## Compact Peer Format (6 bytes per peer)

```text
[ b0 | b1 | b2 | b3 | p0 | p1 ]
└──── IPv4 (4B) ────┘ └─ port (2B big-endian) ─┘
```

- `127.0.0.1:6881` → 6 bytes instead of a full JSON/Bencoded dict.
- Big-endian (network byte order) via `encoding/binary`.

## Functions

- **`torrent/peers.go`** — `MarshalPeers` packs `[]Peer` into `6*N` bytes; `UnmarshalPeers` validates `len%6 == 0` and copies each 4-byte IP + big-endian port back out.
- **`torrent/tracker_client.go`** — `AnnouncePeer` URL-encodes binary `info_hash`/`peer_id`, sends `GET /announce` with a `5s` HTTP timeout, decodes the Bencoded reply, and unpacks `[]Peer`.
- **`tracker/tracker.go`** — `ServeHTTP` validates query params, updates the swarm map under `mu`, prunes stale peers, and replies with compact peers.

## Run Tests

```bash
go test -race -v ./torrent ./tracker
```
