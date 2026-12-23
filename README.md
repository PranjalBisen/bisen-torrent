# Bisen-Torrent

A clean, readable BitTorrent implementation written in **100% Go standard library** (zero external dependencies) — built to learn how BitTorrent actually works from bytes on disk to a multi-terminal P2P swarm.

## Project Architecture

```text
Bisen-Torrent/
├── main.go                 # CLI: create | tracker | run (clean Ctrl+C shutdown)
├── bencode/                # Canonical Bencode encoder & recursive-descent decoder
├── torrent/                # .torrent creator/parser + HTTP tracker announce client
├── peers/                  # BEP 23 compact IPv4 peer packing (6 bytes per peer)
├── tracker/                # In-memory HTTP /announce server (30s peer expiry)
├── protocol/               # Bitfield, 68B BEP 3 handshake, length-prefixed wire messages
└── p2p/                    # Swarm engine (upload listener, poll loop, peer workers)
```

Each package has its own focused `README.md` and unit tests.

---

## End-to-End Lifecycle (How It Actually Works)

```mermaid
sequenceDiagram
    participant C as create CLI
    participant S as Seeder (:6881)
    participant T as Tracker (:8080)
    participant L1 as Leecher 1 (:6882)
    participant L2 as Leecher 2 (:6883)

    C->>C: Read file in 256 KiB pieces, SHA-1 hash each, write .torrent
    S->>T: GET /announce?info_hash=...&peer_id=S&port=6881
    T-->>S: {interval: 5, peers: []}
    L1->>T: GET /announce?info_hash=...&peer_id=L1&port=6882
    T-->>L1: {interval: 5, peers: [127.0.0.1:6881]}
    L2->>T: GET /announce?info_hash=...&peer_id=L2&port=6883
    T-->>L2: {interval: 5, peers: [127.0.0.1:6881, 127.0.0.1:6882]}

    L1->>S: TCP connect + 68B Handshake
    S-->>L1: 68B Handshake + Bitfield (all 1s)
    L1->>S: Request(piece, begin, 16 KiB) x5 pipelined
    S-->>L1: Piece(piece, begin, block bytes)
    L1->>L1: SHA-1 verify -> WriteAt -> flip myBF bit
    L1-->>L2: Have(piece) (broadcast to peers downloading from L1)
    L2->>L1: Request(piece, begin, 16 KiB)
```

### Step by Step

1. **Create `.torrent` (`create`)**
   Reads the source file (leaving it untouched on disk) in `256 KiB` pieces using `io.ReadFull`, computes a 20-byte SHA-1 hash per piece, concatenates them into `"pieces"`, and Bencodes `announce` + `info`.
   - `InfoHash = SHA-1(bencode(info))` — **not stored inside the `.torrent`**; every peer computes the exact same 20-byte swarm ID independently (and ignores `announce`, so different trackers can share one swarm).

2. **Start Tracker (`tracker`)**
   An in-memory phonebook mapping `infoHash -> peerID -> {IP:port, lastSeen}`. It **never** sees the file or which pieces any peer owns.
   - Replies with compact peers (**6 bytes each**: 4B IPv4 + 2B big-endian port, per BEP 23), excluding the caller.
   - Deletes a peer immediately on `event=stopped`, and automatically prunes peers silent for `>30s`.

3. **Run Nodes (`run`)**
   - **Seeder (`--seed`)**: verifies file size and SHA-1 of every piece, sets all bits in `myBF` to `1` and all states to `Done`.
   - **Leecher**: creates an empty file truncated to `Length`, empty `myBF`, all states `Missing`.
   - Both run **3 concurrent loops**:

```mermaid
flowchart LR
    subgraph Node["Node (:6882)"]
        direction TB
        State["pieceState[] (Missing / InProgress / Done)"]
        BF["myBF (verified pieces on disk)"]
        Upload["Upload Listener<br/>answers MsgRequest -> MsgPiece"]
        Poll["Tracker Poll Loop<br/>every 5s (+ stopped on Ctrl+C)"]
        W1["downloadWorker(:6881)<br/>1 TCP socket + reader + peerBF"]
        W2["downloadWorker(:6883)<br/>1 TCP socket + reader + peerBF"]

        Poll -->|"1 goroutine per new peer"| W1
        Poll -->|"1 goroutine per new peer"| W2
        W1 <-->|"claim / done / release"| State
        W2 <-->|"claim / done / release"| State
        W1 -->|"flip after SHA-1 OK"| BF
        W2 -->|"flip after SHA-1 OK"| BF
        BF -->|"Clone() + HasPiece()"| Upload
    end
```

---

## Key Concepts

### 1. Piece vs Block
- **Piece** (`256 KiB`, configured in `.torrent`): the unit of **SHA-1 integrity**.
- **Block** (`16 KiB`, configured in `p2p/`): the unit of **TCP transmission**.
- *Rule of thumb:* **SHA-1 verifies pieces; TCP transmits blocks.**

### 2. One Goroutine Per Peer (Not Per Chunk!)
For a 100-piece file with 4 peers, each node spawns **4 `downloadWorker` goroutines** — not 100:
- Each worker keeps **1 persistent TCP connection** open, handshakes once, reads the peer's `Bitfield` once, and runs a tiny `reader` goroutine for incoming `Have` / `Piece` messages.
- Inside each piece, the worker stays fast by **pipelining up to `MaxBacklog = 5` block requests in flight** over that same socket.

### 3. Why Two Workers Never Download the Same Piece (Whiteboard Lock Pattern)
Locks are held for **microseconds** to flip memory — **never** across network I/O or sleeps, and **never** nested:

```text
Whiteboard: [0: Missing] [1: Missing] [2: Missing] [3: Missing]

Worker A (Peer 1)                  Worker B (Peer 2)
──────────────────                 ──────────────────
Lock(stateMu)                      (waits ~1 µs)
  0 is Missing & Peer 1 has it
  set 0 = InProgress
Unlock(stateMu)                    Lock(stateMu)
  [downloads piece 0 over TCP]       0 is InProgress -> skip!
  [NO lock held!]                    1 is Missing & Peer 2 has it
  [parallel with Worker B!]          set 1 = InProgress
                                   Unlock(stateMu)
                                     [downloads piece 1 over TCP]
```

- When a sender disconnects or times out (`10s`), the reader goroutine closes `pieceCh` immediately so the downloader fails over right away.
- The worker throws away the incomplete in-memory piece buffer and calls `releasePiece(i)` (`InProgress -> Missing`, never overwriting `Done`).
- Another worker connected to a surviving peer picks piece `i` back up from byte `0` within `200ms`.

### 4. Wire Formats (BEP 3 & BEP 23)

**68-Byte Handshake** (sent once per TCP connection):
```text
[ 1B: 19 ][ 19B: "BitTorrent protocol" ][ 8B: reserved zeros ][ 20B: info_hash ][ 20B: peer_id ]
```

**Length-Prefixed Wire Messages** (framing over raw TCP byte stream):
```text
[ 4B big-endian length ][ 1B id ][ payload... ]   (length = 1 + len(payload); 0 = keep-alive)
```

| ID | Message | Payload | Purpose |
|---|---|---|---|
| `4` | `Have` | `index` (4B) | Broadcast when a piece passes SHA-1 |
| `5` | `Bitfield` | packed bits (MSB-first) | Full piece availability after handshake |
| `6` | `Request` | `index, begin, length` (12B) | Ask for one `16 KiB` block |
| `7` | `Piece` | `index, begin, block` | Deliver the requested block bytes |

**Compact Peer Entry** (BEP 23, 6 bytes per IPv4 peer):
```text
[ b0 | b1 | b2 | b3 | p0 | p1 ]
└──── IPv4 (4B) ────┘ └─ port (2B big-endian) ─┘
```

### 5. What Happens If You Kill a Sending Terminal Mid-Transfer?
- **Killed peer had a copy that another peer already holds:** Receivers detect EOF immediately, release the in-flight piece back to `Missing`, and finish seamlessly from surviving peers.
- **Killed the *only* peer with piece `#X`:** Leechers finish trading every piece that already left the seeder, then wait politely (no crash) until the seeder comes back online.
- **`Ctrl+C` vs `kill -9` / closing tab:** `Ctrl+C` sends `event=stopped` (removed instantly); `kill -9` is cleaned up automatically after the tracker's `30s` TTL.

---

## Intentional Simplifications vs Full BEP 3 / BEP 23

This is a learning build focused on the core mechanics. Compared to production clients, it intentionally skips:
- Choke / Unchoke / Interested / Not Interested / Cancel messages (IDs `0..3`, `8`)
- Multi-file torrents, DHT, PEX, magnet links, and rarest-first picking (uses random-start selection)
- Resuming partial pieces from disk (restarts the single interrupted piece from offset `0`)
- `compact=1` query negotiation (this tracker always returns compact IPv4 peers)
- Empty bitfields are still sent right after handshake to keep both sides' state machines simple

---

## Run All Tests

```bash
go test -race -v ./...
```

---

## 6-Terminal Local Swarm Demo

Use any real 10–30 MB file (e.g. an `.mp3`, `.mp4`, or `.pdf`), or generate a 25 MiB test file (`100` exact `256 KiB` pieces; lowercase `bs=1m` on macOS):

```bash
# 0. Create a 25 MiB file & generate its .torrent (or swap in your own .mp3!)
dd if=/dev/urandom of=/tmp/sample.bin bs=1m count=25
go run . create --file /tmp/sample.bin --out /tmp/sample.torrent --tracker http://127.0.0.1:8080/announce

# Terminal 1 — Tracker
go run . tracker --addr 127.0.0.1:8080

# Terminal 2 — Seeder (--delay 15ms slows blocks so you can watch pieces travel)
go run . run --torrent /tmp/sample.torrent --port 6881 --out /tmp/sample.bin --seed --delay 15ms

# Terminals 3–6 — Four Leechers (launch within a few seconds of each other)
go run . run --torrent /tmp/sample.torrent --port 6882 --out /tmp/p2.bin --delay 15ms
go run . run --torrent /tmp/sample.torrent --port 6883 --out /tmp/p3.bin --delay 15ms
go run . run --torrent /tmp/sample.torrent --port 6884 --out /tmp/p4.bin --delay 15ms
go run . run --torrent /tmp/sample.torrent --port 6885 --out /tmp/p5.bin --delay 15ms
```

Watch the logs — you'll see pieces arriving from peer ports like `:6883` and `:6884` (not just the original seeder `:6881`), proving true peer-to-peer swarming!

Verify every downloaded copy matches byte-for-byte:
```bash
shasum -a 256 /tmp/sample.bin /tmp/p2.bin /tmp/p3.bin /tmp/p4.bin /tmp/p5.bin
```

**Try the seeder-kill experiment:**
Press `Ctrl+C` in Terminal 2 while the leechers are downloading:
- Leechers keep swapping every piece that already left `:6881` and wait cleanly for any missing ones.
- Restart Terminal 2 → everyone reconnects and finishes `100/100`!

---

## Defaults & Tuning Constants

| Setting | Value |
|---|---|
| Default piece length | `262144` (256 KiB) |
| Block size | `16384` (16 KiB) |
| `maxBacklog` | `5` in-flight block requests per peer |
| `MaxMessageSize` | `1 << 20` (1 MiB) |
| Tracker interval / peer TTL | `5s` / `30s` |
| Worker idle sleep | `200ms` |
| Block timeout | `10s` |
| HTTP client timeout | `5s` |
