# Peer Wire Protocol

Once two peers get each other's `IP:port` from the tracker, this is the exact language they speak over TCP.

## 1. Bitfield (`bitfield.go`)

A compact checklist where **1 bit = 1 piece** (1 means the peer has it, 0 means it doesn't).
100 pieces fit in just **13 bytes**. Bits are counted **left-to-right (MSB first)**:

```text
Byte 0:  [ p0 | p1 | p2 | p3 | p4 | p5 | p6 | p7 ]
```

Peers send their full bitfield once right after connecting, and later send tiny `Have` messages whenever they finish a new piece. `Clone()` lets us copy the bitfield and unlock before writing to TCP.

## 2. Handshake (`handshake.go`)

The opening **68-byte** greeting exchanged once on every new TCP connection:

```text
[1B: 19]["BitTorrent protocol"][8B: zeros][20B: info_hash][20B: peer_id]
```

- Proves both peers are talking BitTorrent.
- `info_hash` proves both want the exact same file.
- `peer_id` catches accidental self-connections.

## 3. Wire Messages (`message.go`)

TCP is a raw byte stream — messages don't arrive neatly separated. Every message starts with a **4-byte big-endian length** so `io.ReadFull` knows the exact byte count to read:

```text
[4B length][1B id][payload...]      (length = 1 + len(payload); 0 = keep-alive)
```

| ID | Message | Payload | Purpose |
|---|---|---|---|
| `4` | `Have` | `index` | "I just finished piece X" |
| `5` | `Bitfield` | bit bytes | "Here is everything I have" |
| `6` | `Request` | `index, begin, length` | "Send me this 16 KiB block" |
| `7` | `Piece` | `index, begin, block` | "Here are the bytes" |

Before allocating memory for a message, we reject anything larger than `MaxMessageSize` (`1 MiB`) so a bad peer can't crash our RAM.

## Run Tests

```bash
go test -race -v ./protocol
```
