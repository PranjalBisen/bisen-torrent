package bencode

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
)

func Encode(v any) ([]byte, error) {
	var buff bytes.Buffer
	if err := encodeValue(&buff, v); err != nil {
		return nil, err
	}
	return buff.Bytes(), nil
}

func encodeValue(b *bytes.Buffer, v any) error {
	switch val := v.(type) {
	case int:
		fmt.Fprintf(b, "i%de", val)
	case int64:
		fmt.Fprintf(b, "i%de", val)
	case string:
		fmt.Fprintf(b, "%d:", len(val))
		b.WriteString(val)
	case []byte:
		fmt.Fprintf(b, "%d:", len(val))
		b.Write(val)
	case []any:
		b.WriteByte('l')
		for _, el := range val {
			if err := encodeValue(b, el); err != nil {
				return err
			}
		}
		b.WriteByte('e')
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		b.WriteByte('d')
		for _, k := range keys {
			if err := encodeValue(b, k); err != nil {
				return err
			}
			if err := encodeValue(b, val[k]); err != nil {
				return err
			}
		}
		b.WriteByte('e')
	default:
		return fmt.Errorf("unsupported type: %T", v)
	}
	return nil
}

type decoder struct {
	data []byte
	pos  int
}

func Decode(data []byte) (any, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty data")
	}
	d := &decoder{data: data}
	val, err := d.decodeValue()
	if err != nil {
		return nil, err
	}
	if d.pos != len(d.data) {
		return nil, fmt.Errorf("trailing data at pos %d", d.pos)
	}
	return val, nil
}

func (d *decoder) decodeValue() (any, error) {
	if d.pos >= len(d.data) {
		return nil, fmt.Errorf("unexpected EOF at pos %d", d.pos)
	}
	c := d.data[d.pos]
	switch {
	case c == 'i':
		return d.decodeInt()
	case c == 'l':
		return d.decodeList()
	case c == 'd':
		return d.decodeDict()
	case c >= '0' && c <= '9':
		return d.decodeString()
	default:
		return nil, fmt.Errorf("invalid token %q at pos %d", c, d.pos)
	}
}

func (d *decoder) decodeInt() (int64, error) {
	d.pos++
	end := bytes.IndexByte(d.data[d.pos:], 'e')
	if end == -1 {
		return 0, fmt.Errorf("unterminated int")
	}
	raw := string(d.data[d.pos : d.pos+end])
	d.pos += end + 1

	num, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || strconv.FormatInt(num, 10) != raw {
		return 0, fmt.Errorf("invalid int: %q", raw)
	}
	return num, nil
}

func (d *decoder) decodeString() (string, error) {
	colon := bytes.IndexByte(d.data[d.pos:], ':')
	if colon == -1 {
		return "", fmt.Errorf("missing ':' at pos %d", d.pos)
	}
	lenStr := string(d.data[d.pos : d.pos+colon])
	n, err := strconv.Atoi(lenStr)
	if err != nil || n < 0 || strconv.Itoa(n) != lenStr {
		return "", fmt.Errorf("invalid string length: %q", lenStr)
	}

	start := d.pos + colon + 1
	if n > len(d.data)-start {
		return "", fmt.Errorf("truncated string at pos %d", d.pos)
	}
	s := string(d.data[start : start+n])
	d.pos = start + n
	return s, nil
}

func (d *decoder) decodeList() ([]any, error) {
	d.pos++
	list := make([]any, 0)
	for {
		if d.pos >= len(d.data) {
			return nil, fmt.Errorf("unterminated list")
		}
		if d.data[d.pos] == 'e' {
			d.pos++
			return list, nil
		}
		el, err := d.decodeValue()
		if err != nil {
			return nil, err
		}
		list = append(list, el)
	}
}

func (d *decoder) decodeDict() (map[string]any, error) {
	d.pos++
	dict := make(map[string]any)
	for {
		if d.pos >= len(d.data) {
			return nil, fmt.Errorf("unterminated dict")
		}
		if d.data[d.pos] == 'e' {
			d.pos++
			return dict, nil
		}
		if d.data[d.pos] < '0' || d.data[d.pos] > '9' {
			return nil, fmt.Errorf("dict key must be string at pos %d", d.pos)
		}
		k, err := d.decodeString()
		if err != nil {
			return nil, err
		}
		val, err := d.decodeValue()
		if err != nil {
			return nil, err
		}
		dict[k] = val
	}
}
