# HTTP Tracker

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
- Uses `peers.Marshal` to pack other peers into 6 bytes each (see [`../peers/README.md`](../peers/README.md)).

## Run Tests

```bash
go test -race -v ./tracker
```
