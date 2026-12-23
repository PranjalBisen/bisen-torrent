# End-to-End Flow

A concrete walkthrough of what happens when you run a tracker (`:18080`), a seeder (`:16881`), and 4 leechers (`:16882`–`:16885`) on a `25 MiB` file (`100` pieces of `256 KiB`).

---

## 1. Create the `.torrent` and start the tracker

Look at `create-and-verify.png`:
- `go run . create` reads `sample.bin` in `256 KiB` chunks (without touching the original file), computes a 20-byte SHA-1 hash per piece, and writes `sample.torrent` (`info_hash=d1971759adba60a54799ce4ac3ed35af593f72f9`).
- `InfoHash` is **not** written inside `.torrent`. It is the SHA-1 of the bencoded `info` dictionary, recomputed whenever a node runs `Open`. Because `announce` is excluded, two torrents for the same file on different trackers share the same swarm ID.
- `go run . tracker` starts the only process that serves `GET /announce`. It stores `infoHash -> peerID -> {IP, Port, LastSeen}` in RAM — never the file, and never which pieces any peer owns.

![create-and-verify](create-and-verify.png)

---

## 2. Announcing and discovering peers

- `16881` (seeder) calls `GET /announce?info_hash=...&peer_id=...&port=16881`. The tracker saves it and replies `[]` (no other peers yet).
- `16882` calls `/announce` with `port=16882`. The tracker saves it and replies with compact 6-byte peers (`[4B IPv4][2B big-endian port]`): `[127.0.0.1:16881]`.
- `16883`, `16884`, `16885` do the same and get everyone else currently online (never themselves).
- Every `5s`, each node announces again to refresh its `30s` TTL and discover newly joined peers. Peers already in `connected` are skipped so each peer is only dialed once.

The tracker does **not** push updates to clients. Nodes learn about new peers on their next poll.

---

## 3. Opening a connection (the 68-byte handshake)

When `16882`'s `trackerLoop` sees `16881` is new:
1. It marks `connected["127.0.0.1:16881"] = true` and spawns **1 `downloadWorker` goroutine** for `16881`.
2. That worker dials TCP to `16881`.
3. `16881`'s listener accepts the socket and spawns **1 `handleUpload` goroutine** for `16882`.
4. Both exchange the fixed **68-byte handshake** (BEP 3):
   ```text
   1B   pstrlen    = 19
   19B  pstr       = "BitTorrent protocol"
   8B   reserved   = 0x00 * 8
   20B  info_hash  = SHA-1(bencode(info))
   20B  peer_id    = sender's random 20-byte ID (-BT0001-...)
   ---
   68B total
   ```
   - `info_hash` checks both sides want the exact same file.
   - `peer_id` rejects accidental self-connections.
5. `16881` immediately sends its `Bitfield` (all 100 bits = `1`). `16882` stores it as that worker's `peerBF`.
6. `16882` starts a `reader` goroutine on that socket so incoming `Have` and `Piece` messages are handled continuously (`Have` sets a bit in `peerBF`; `Piece` goes into `pieceCh`; EOF closes `pieceCh`).

---

## 4. Taking one piece (`#33`, `256 KiB`)

1. **Claim (~1 µs lock):** `16882`'s worker locks `stateMu`, scans `pieceState` starting from a random index, finds `#33` is `Missing` and `peerBF.HasPiece(33)` is `true`, flips `#33` to `InProgress`, and unlocks immediately. The network transfer runs with no lock held, so other workers download different pieces in parallel.
2. **Split into blocks and pipeline:** `256 KiB` = **16 blocks** of `16 KiB`. The worker allocates a `256 KiB` buffer in RAM and sends **5 `Request` messages immediately** (`maxBacklog = 5` in flight at once).
3. **Serve from disk:** On `16881`, `handleUpload` validates bounds and `myBF.HasPiece(33)`, calls `file.ReadAt` at `33 * 256 KiB + begin`, waits `--delay` if set, and writes back a `Piece` message.
4. **Refill the pipeline:** Each time a block arrives from `pieceCh`, `16882` copies it into `buf[begin:]` and sends the next `Request` until all 16 blocks arrive.
5. **Verify before writing:** `16882` computes `SHA-1(buf)` and checks it against `PieceHashes[33]`.
   - Mismatch: discard `buf`, flip `#33` back to `Missing`, drop the peer.
   - Match: call `file.WriteAt(buf, 33*256KiB)`.
6. **Commit and announce to peers:** Flip bit `33` to `1` in `myBF`, mark `pieceState[33] = Done`, and broadcast `Have(33)` to every peer currently connected to `16882`'s upload listener.

---

## 5. How leechers end up feeding each other

Look at **`swarm.png`**:
- Top-left (`16882`): after reconnecting, it pulls `#53` from `16883`, `#76` from `16884`, `#20` from `16885`.
- Top-right (`16883`): its very first piece (`#33`, `1/100`) came from **`16882`**, not the original seeder `16881`!
- Bottom-left (`16884`): its first piece (`#32`, `1/100`) came from `16882`, and `#10` (`2/100`) came from `16883`.
- Bottom-right (`16885`): its first 3 pieces came from `16883`, `16884`, and `16882`.

Why this happens automatically: when `16883` first connected to `16882`, `16882` sent an empty bitfield, so `16883`'s worker slept `200ms` between checks. The moment `16882` finished `#33` and broadcast `Have(33)`, `16883` flipped bit `33` in its copy of `16882`'s `peerBF` and pulled `#33` straight from `16882`.

In that run: `p2` got `60/100`, `p3` got `63/100`, `p4` got `68/100`, and `p5` got `71/100` from other leechers.

![swarm](swarm.png)

---

## 6. Seeder killed mid-transfer and restarted

Look at **`seeder-kill.png`**:
- Left pane (`16881`): running cleanly, killed with `^C` at `15:54:38`, restarted at `15:54:39`.
- Right pane (`16882`):
  1. `15:54:38` — had downloaded 7 pieces (`#84`, `#46`, `#82`, `#48`, ...), was halfway through **`#83`** when `16881` died.
  2. `15:54:38` — `lost 127.0.0.1:16881, released piece #83 (EOF)`. The reader closed `pieceCh`, `downloadPiece` returned `io.EOF`, `buf` was thrown away, and `releasePiece(83)` flipped `#83` from `InProgress` back to `Missing`.
  3. `15:54:42` — next `5s` poll connected to `16884`, `16885`, restarted `16881`, and `16883`.
  4. `15:54:42` — immediately pulled `#53`, `#76`, `#20`, `#44`, `#37`, ... from `16883`/`16884`/`16885` in parallel, and recovered **`#83`** at `19/100`.
- All 5 copies finished with the exact same SHA-256 (`3f6ca06c...96d430c1`, shown in `create-and-verify.png`).

![seeder-kill](seeder-kill.png)
