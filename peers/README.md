# Compact Peers

Packs and unpacks IPv4 peer addresses using BitTorrent's compact **6-byte format** (BEP 23).

## Byte Layout (6 bytes per peer)

```text
[ b0 | b1 | b2 | b3 | p0 | p1 ]
└──── IPv4 (4B) ────┘ └─ port (2B big-endian) ─┘
```

Example: `127.0.0.1:6881` → `[127, 0, 0, 1, 26, 225]` (`7f0000011ae1`).

## Why Both `Marshal` and `Unmarshal`?

- A download-only client only needs `Unmarshal` (to read compact bytes from real-world trackers).
- Because this project also runs its own local `tracker/`, it needs `Marshal` too so the tracker can pack active peers before replying.

## Functions

- **`Peer{IP, Port}`** — holds one remote peer's IPv4 address and TCP port.
- **`(p Peer) String() string`** — returns `"IP:Port"` (ready for `net.Dial`, logs, and map keys).
- **`Marshal(list []Peer) ([]byte, error)`** — packs each IPv4 peer into 6 bytes (4B IP + 2B big-endian port).
- **`Unmarshal(bin []byte) ([]Peer, error)`** — checks `len(bin)%6 == 0`, copies each 4-byte IP into a fresh `net.IP`, and decodes the big-endian port.

## Run Tests

```bash
go test -race -v ./peers
```
