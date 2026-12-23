# Bencode Codec

Bencode is BitTorrent's simple binary encoding format used for `.torrent` files and tracker responses.

## Why Bencode (not JSON)?

JSON allows extra whitespace, reordered keys, and struggles with raw binary bytes. That breaks hashing — two identical torrents could produce different SHA-1 hashes.

Bencode has **one exact byte representation** for every value:
- No whitespace
- Dictionary keys sorted alphabetically
- Raw byte strings are length-prefixed (safe for SHA-1 hashes and compact IP/port bytes)

## The 4 Types

| Type | Format | Example |
|---|---|---|
| Integer | `i<num>e` | `i42e`, `i-7e`, `i0e` |
| Byte string | `<len>:<bytes>` | `7:Pranjal`, `0:` |
| List | `l<items>e` | `l2:goi1ee` |
| Dictionary | `d<key><val>...e` | `d1:ai2e1:bi1ee` |

## How This Package Works

- **`Encode(v any) ([]byte, error)`**
  - Uses one shared `bytes.Buffer` scratchpad passed through recursive `encodeValue()` calls.
  - Sorts `map[string]any` keys with `sort.Strings` before writing so the output (and later the `InfoHash`) is always deterministic.
- **`Decode(data []byte) (any, error)`**
  - Recursive-descent parser with a tiny `decoder{data, pos}` cursor.
  - Dispatches on the next byte (`i` → int, `l` → list, `d` → dict, `0..9` → string).
  - Rejects malformed input: trailing bytes (`d.pos != len(d.data)`), truncated strings, unclosed lists/dicts, non-string dict keys, and non-canonical numbers (`i-0e`, `i03e`, `i+1e`, `01:a`).
  - Canonical check trick: parse the number, format it back to string, and require an exact match (`strconv.FormatInt(num, 10) != raw`).

## Run Tests

```bash
go test -race -v ./bencode
```
