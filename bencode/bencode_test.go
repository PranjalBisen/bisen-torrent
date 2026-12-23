package bencode

import (
	"reflect"
	"testing"
)

func TestEncode(t *testing.T) {
	s := "Pranjal Bisen 221211"
	got, err := Encode(s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "20:Pranjal Bisen 221211"
	t.Logf("Encode(%q) => %q", s, got)
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	m := map[string]any{"b": 1, "a": 2}
	gotMap, err := Encode(m)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantMap := "d1:ai2e1:bi1ee"
	t.Logf("Encode(%v) => %q", m, gotMap)
	if string(gotMap) != wantMap {
		t.Fatalf("got %q, want %q", gotMap, wantMap)
	}

	raw := []byte{0x00, 0x41, 0xff}
	gotRaw, err := Encode(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Logf("Encode([]byte) => %x", gotRaw)
	if string(gotRaw) != "3:\x00A\xff" {
		t.Fatalf("got %q, want %q", gotRaw, "3:\x00A\xff")
	}

	if _, err := Encode(3.14); err == nil {
		t.Fatalf("expected error for float64, got nil")
	}
}

func TestRoundTrip(t *testing.T) {
	cases := []any{
		int64(0),
		int64(42),
		int64(-221211),
		"Pranjal Bisen 221211",
		"",
		string([]byte{0x00, 0x01, 0xff}),
		[]any{},
		[]any{"bisen", int64(1), []any{"nested", int64(-3)}},
		map[string]any{},
		map[string]any{
			"name": "Pranjal",
			"roll": int64(221211),
			"tags": []any{"go", "torrent"},
			"meta": map[string]any{"z": int64(1), "a": "first"},
		},
	}

	for _, c := range cases {
		enc, err := Encode(c)
		if err != nil {
			t.Fatalf("Encode(%#v): %v", c, err)
		}
		dec, err := Decode(enc)
		if err != nil {
			t.Fatalf("Decode(%q): %v", enc, err)
		}
		t.Logf("OK: %q => %#v", enc, dec)
		if !reflect.DeepEqual(dec, c) {
			t.Fatalf("got %#v, want %#v", dec, c)
		}
	}
}

func TestInvalid(t *testing.T) {
	bad := []string{
		"",
		"ie",
		"i-e",
		"i-0e",
		"i03e",
		"i-03e",
		"i+1e",
		"i1ae",
		"-1:a",
		"01:a",
		"5:ab",
		"4abc",
		"i1eEXTRA",
		"l1:a",
		"d1:a",
		"di1e1:ae",
		"x",
	}

	for _, input := range bad {
		_, err := Decode([]byte(input))
		if err == nil {
			t.Errorf("expected error for %q, got nil", input)
			continue
		}
		t.Logf("Rejected %q => %v", input, err)
	}
}