# Torrent Metadata (`.torrent`)

A `.torrent` file never stores the file's data — it stores the **recipe** needed to find peers and verify every piece.

## Fields in `TorrentFile`

- **`Announce`** — tracker URL where peers find each other.
- **`Name`** — base filename (`filepath.Base(filePath)`, never your local absolute path).
- **`Length`** — total file size in bytes.
- **`PieceLength`** — bytes per piece (default `262144` = 256 KiB).
- **`PieceHashes`** — concatenated 20-byte SHA-1 hashes, one per piece, so downloaders can prove each piece is intact.
- **`InfoHash`** — SHA-1 of the bencoded `info` dictionary. **Not stored inside the file** — computed on `Open`. It acts as the swarm's unique ID (every peer downloading the same `InfoHash` shares the same swarm).

## Piece vs Block

- **Piece** (set in `.torrent`, e.g. `256 KiB`): the unit of **SHA-1 integrity**.
- **Block** (set in the wire protocol, e.g. `16 KiB`): the unit of **TCP transmission**.

## Functions

- **`Create(filePath, trackerURL, outPath string, pieceLen int) error`** — reads the source file chunk by chunk (leaving the original file untouched on disk), computes a 20-byte SHA-1 hash per piece, and writes the Bencoded `.torrent` file using `filepath.Base(filePath)` as `name`.
- **`Open(path string) (TorrentFile, error)`** — reads and decodes a `.torrent` file, validates every field (filename safety, `len(pieces)%20 == 0`, exact piece count), computes `InfoHash` from the re-encoded `info` dict, and splits `pieces` into `[][20]byte`.
- **`(t *TorrentFile) AnnouncePeer(peerID [20]byte, port uint16, event string) ([]peers.Peer, int, error)`** *(in `tracker_client.go`)* — URL-encodes binary `info_hash` and `peer_id`, sends `GET /announce` with a `5s` timeout, decodes the Bencoded reply (checking `"failure reason"` if present), and unpacks compact peers with `peers.Unmarshal`.

## Flow

```text
Create:  file on disk  ──chunk with io.ReadFull & SHA-1──►  bencode  ──►  file.torrent
Open:    file.torrent  ──decode & validate───────────────►  TorrentFile (+ InfoHash)
```

- `io.ReadFull` handles both cases cleanly:
  - `io.ErrUnexpectedEOF` → final partial piece (`buf[:n]`)
  - `io.EOF` → file size was an exact multiple of `PieceLength`
- Because `bencode.Encode` sorts map keys, re-encoding `info` in `Open` always yields the exact same `InfoHash`.

## Run Tests

```bash
go test -race -v ./torrent
```
