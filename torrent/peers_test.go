package torrent

import (
	"net"
	"testing"
)

func TestMarshalUnmarshalPeers(t *testing.T) {
	in := []Peer{
		{IP: net.IPv4(127, 0, 0, 1), Port: 6881},
		{IP: net.IPv4(192, 168, 1, 10), Port: 51413},
	}

	bin, err := MarshalPeers(in)
	if err != nil {
		t.Fatalf("MarshalPeers: %v", err)
	}
	t.Logf("Packed %d peers => %d bytes (%x)", len(in), len(bin), bin)
	if len(bin) != 12 {
		t.Fatalf("len = %d, want 12", len(bin))
	}

	out, err := UnmarshalPeers(bin)
	if err != nil {
		t.Fatalf("UnmarshalPeers: %v", err)
	}
	if len(out) != len(in) {
		t.Fatalf("got %d peers, want %d", len(out), len(in))
	}
	for i := range in {
		t.Logf("Peer[%d] = %s", i, out[i].String())
		if out[i].String() != in[i].String() {
			t.Fatalf("peer %d: got %s, want %s", i, out[i], in[i])
		}
	}

	if _, err := UnmarshalPeers([]byte{1, 2, 3, 4, 5}); err == nil {
		t.Fatalf("expected error for non-multiple of 6")
	}
}
