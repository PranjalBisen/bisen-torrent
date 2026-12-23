# P2P Node Engine

This package ties `bencode`, `torrent`, `peers`, `tracker`, and `protocol` into a working swarm node — split into 4 small files, one job each.

## The 4 Files (What & Why)

### 1. `node.go` — Setup & Coordinator
- **What:** Holds the `Node` struct, sets up the file in `NewNode` (`verifySeed` checks size + SHA-1 in `--seed` mode; leecher mode creates an empty file truncated to `Length`), and starts the node in `Run`.
- **Why:** Keeps lifecycle in one place. `Run` opens the TCP listen port, launches `trackerLoop` in the background, accepts incoming peer connections, and uses `context.AfterFunc` so `Ctrl+C` closes the listener and active upload sockets immediately. It waits for every goroutine (`wg.Wait()`) before closing the file, so nothing ever reads/writes a closed file.

### 2. `pieces.go` — The Whiteboard (Locks & Progress)
- **What:** Owns `pieceState` (`Missing` / `InProgress` / `Done`), `myBF` (verified pieces on disk), byte-offset math (`pieceBounds`), and the 3 whiteboard functions: `claimPiece`, `markPieceDone`, `releasePiece`.
- **Why:** Keeps **every** lock around piece state in one 87-line file. Locks are held for ~1 microsecond to flip a byte or bit — **never** during network I/O — so all peer workers download different pieces in parallel without ever grabbing the same piece twice. `releasePiece` only flips `InProgress -> Missing` so a finished piece can never be accidentally erased.

### 3. `upload.go` — Sending Side
- **What:** Handles peers that dial *us*: checks the 68B handshake, sends a `Clone()` of `myBF`, saves the connection in `uploadConns`, answers `MsgRequest` with `MsgPiece` (after bounds checks and optional `--delay`), and exposes `broadcastHave` to notify all upload peers when we finish a new piece.
- **Why:** Two goroutines can write to the same uploader socket (`handleUpload` sending `MsgPiece` and `broadcastHave` sending `MsgHave`), so each socket gets its own `writeMu` (`uploadConn`). `snapshotUploads` copies the slice and unlocks `uploadMu` before writing, preventing deadlocks and letting one slow peer never block the rest.

### 4. `download.go` — Receiving Side
- **What:** Runs `trackerLoop` (announces every `5s`, sends `event=stopped` on `Ctrl+C`, spawns **1 `downloadWorker` per new peer**), `downloadWorker` (1 handshake, 1 `Bitfield`, 1 reader goroutine for live `Have`/`Piece` updates, main loop claiming pieces), and `downloadPiece` (`16 KiB` blocks with `MaxBacklog = 5`).
- **Why:** One long-lived socket per peer avoids thousands of handshakes, while `MaxBacklog = 5` keeps the pipe full. Closing `pieceCh` when the reader hits EOF wakes `downloadPiece` immediately for instant failover, and SHA-1 verification runs *before* `file.WriteAt` and `setMyPiece` so corrupt data is never saved or uploaded.

## Run Tests

```bash
go test -race -v ./p2p
```
