# bisen-torrent

A working BitTorrent client and local HTTP tracker written in pure Go (stdlib only, no external dependencies). See [flow.md](flow.md) for a step-by-step walkthrough tied to the screenshots.

```text
main.go         CLI: create | tracker | run
bencode/        Bencode encoder & recursive-descent decoder
torrent/        .torrent creator/parser + tracker announce client
peers/          BEP 23 compact IPv4 peer packing (6 bytes per peer)
tracker/        In-memory HTTP /announce server (30s peer TTL)
protocol/       Bitfield, 68-byte BEP 3 handshake, length-prefixed wire messages
p2p/            Swarm engine
  node.go         Node setup, seed SHA-1 check, Run coordinator
  pieces.go       pieceState + myBF locks (claim, done, release)
  upload.go       Incoming peer handler & Have broadcasts
  download.go     Tracker poll loop, peer workers, 16 KiB block pipelining
```

## How It Works

```mermaid
sequenceDiagram
    participant S as seeder (:6881)
    participant T as tracker (:8080)
    participant L1 as leecher (:6882)
    participant L2 as leecher (:6883)

    S->>T: GET /announce?info_hash=...&peer_id=S&port=6881
    T-->>S: {interval: 5, peers: []}
    L1->>T: GET /announce?info_hash=...&peer_id=L1&port=6882
    T-->>L1: {interval: 5, peers: [127.0.0.1:6881]}
    L2->>T: GET /announce?info_hash=...&peer_id=L2&port=6883
    T-->>L2: {interval: 5, peers: [127.0.0.1:6881, 127.0.0.1:6882]}

    L1->>S: 68B handshake
    S-->>L1: 68B handshake + bitfield
    L1->>S: request(piece, begin, 16 KiB) x5
    S-->>L1: piece(piece, begin, block)
    L1->>L1: SHA-1 check -> WriteAt -> set bit in myBF
    L1-->>L2: have(piece)
    L2->>L1: request(piece, begin, 16 KiB)
```

- **Piece vs block:** Pieces (`256 KiB`, stored in `.torrent`) are checked with SHA-1. Blocks (`16 KiB`, configured in `p2p/`) are what actually go over TCP.
- **InfoHash:** SHA-1 of the bencoded `info` dict only (not `announce`). It is computed on `Open`, never stored in the `.torrent`, and acts as the swarm ID.
- **Tracker:** Only tracks `infoHash -> peerID -> {IP:port, lastSeen}` in RAM. It never sees the file or which pieces a peer has. Returns compact 6-byte IPv4 peers excluding the caller, deletes on `event=stopped`, and drops peers silent for more than `30s`.
- **One goroutine per peer:** Not one per chunk. Each `downloadWorker` holds one open TCP connection, handshakes once, reads `peerBF` once, and runs a reader goroutine for incoming `Have` and `Piece` messages. Throughput comes from keeping up to `5` block requests in flight (`maxBacklog = 5`) on that connection.
- **Avoiding duplicate downloads:** `stateMu` is held only long enough to flip `pieceState[i]` from `Missing` to `InProgress`. The actual TCP download runs with no lock held, so all connected peers download different pieces in parallel.
- **Sender dies mid-transfer:** The reader goroutine closes `pieceCh` on EOF, the worker drops its incomplete piece buffer, and `releasePiece` flips `InProgress` back to `Missing` (never overwriting `Done`). Another worker with a copy picks that piece up from offset `0`. If the killed peer had the only copy of a piece, leechers wait until it comes back online.
- **Wire formats (BEP 3 / BEP 23):**
  - Handshake (`1 + 19 + 8 + 20 + 20 = 68B`): `[1B: 19][19B: "BitTorrent protocol"][8B: 0][20B: info_hash][20B: peer_id]`
  - Message: `[4B big-endian len][1B id][payload]` (`len = 1 + len(payload)`, `0` = keep-alive). Uses IDs `4` (`Have`), `5` (`Bitfield`), `6` (`Request`), `7` (`Piece`). Anything over `1 MiB` is rejected before allocating.
  - Compact peer (`6B`): `[4B IPv4][2B big-endian port]`.

## Run It

Generate a 25 MiB file (100 pieces of 256 KiB; use `bs=1m` on macOS) or use any real `.mp3` / `.pdf` / `.mp4`:

```bash
dd if=/dev/urandom of=/tmp/sample.bin bs=1m count=25
go run . create --file /tmp/sample.bin --out /tmp/sample.torrent --tracker http://127.0.0.1:8080/announce

# tracker
go run . tracker --addr 127.0.0.1:8080

# seeder (--delay slows blocks down so you can watch pieces move or kill it mid-run)
go run . run --torrent /tmp/sample.torrent --port 6881 --out /tmp/sample.bin --seed --delay 15ms

# leechers (separate terminals)
go run . run --torrent /tmp/sample.torrent --port 6882 --out /tmp/p2.bin --delay 15ms
go run . run --torrent /tmp/sample.torrent --port 6883 --out /tmp/p3.bin --delay 15ms
go run . run --torrent /tmp/sample.torrent --port 6884 --out /tmp/p4.bin --delay 15ms
go run . run --torrent /tmp/sample.torrent --port 6885 --out /tmp/p5.bin --delay 15ms

# verify all copies match
shasum -a 256 /tmp/sample.bin /tmp/p2.bin /tmp/p3.bin /tmp/p4.bin /tmp/p5.bin
```

Run tests:

```bash
go test -race -v ./...
```

## Screenshots

### 6-process swarm (25 MiB, 100 pieces, `--delay 3ms`)
All 4 leechers swapped pieces directly with each other (`p2`: 60/100 from peers, `p3`: 63/100, `p4`: 68/100, `p5`: 71/100) and finished `100/100`.

![swarm](swarm.png)

### Killing and restarting the seeder mid-transfer
`16881` was stopped with `Ctrl+C` while `16882` was downloading piece `#83`. On EOF, `#83` was released, leechers kept pulling pieces from each other, and after restarting `16881`, `#83` finished and all copies matched.

![seeder-kill](seeder-kill.png)

### Creating the torrent, starting the tracker, and verifying SHA-256

![create-and-verify](create-and-verify.png)

### Test logs — tracker, wire protocol, and swarm recovery

![tests-network](tests-network.png)

### Test logs — bencode encoding/decoding, `.torrent`, and compact peers

![tests-encoding](tests-encoding.png)

## Intentionally Left Out

- Choke / Unchoke / Interested / Not Interested / Cancel (IDs `0..3`, `8`)
- Multi-file torrents, DHT, PEX, magnet links, rarest-first picking (uses random start)
- Resuming a half-finished piece from disk (restarts that piece from byte `0`)
- `compact=1` query check (tracker always sends compact IPv4 peers)
- Empty bitfields are still sent after handshake to keep the flow simple
