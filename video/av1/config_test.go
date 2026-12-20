package av1

import (
	"os"
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
)

// obus splits a temporal unit into its OBUs, all with a size field.
func obus(t *testing.T, data []byte) (out [][]byte) {
	t.Helper()
	for len(data) > 0 {
		n := 1
		if data[0]&4 != 0 {
			n++
		}
		if data[0]&2 == 0 {
			t.Fatal("an OBU with no size")
		}
		size, shift := 0, 0
		for {
			b := data[n]
			n++
			size |= int(b&0x7f) << shift
			shift += 7
			if b&0x80 == 0 {
				break
			}
		}
		out = append(out, data[:n+size])
		data = data[n+size:]
	}
	return out
}

// TestCodecPrivate takes the sequence header out of the key frames, as an MP4
// may have it, and gives it in the track's av1C: the frames are the same.
func TestCodecPrivate(t *testing.T) {
	b, err := os.ReadFile("testdata/av1-160x90.ivf")
	if err != nil {
		t.Fatal(err)
	}
	_, pkts, err := codectest.ReadIVF(b)
	if err != nil {
		t.Fatal(err)
	}
	hashes := func(track media.Track, pkts []media.Packet) (out []string) {
		d, err := New(track)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		codectest.Decode(t, d, pkts, func(f media.Frame) { out = append(out, codectest.Hash(f)) })
		return out
	}
	want := hashes(media.Track{Codec: media.AV1}, pkts)

	var seq []byte
	stripped := make([]media.Packet, len(pkts))
	for i, p := range pkts {
		stripped[i] = p
		stripped[i].Data = nil
		for _, o := range obus(t, p.Data) {
			if o[0]>>3&15 == 1 {
				seq = o
				continue
			}
			stripped[i].Data = append(stripped[i].Data, o...)
		}
		if hasSequenceHeader(stripped[i].Data) {
			t.Fatal("a sequence header is left")
		}
	}
	if seq == nil {
		t.Fatal("no sequence header in the clip")
	}
	got := hashes(media.Track{Codec: media.AV1, CodecPrivate: append([]byte{0x81, 0, 0, 0}, seq...)}, stripped)
	if len(want) != 10 || len(got) != len(want) {
		t.Fatalf("%d frames, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("frame %d differs", i)
		}
	}
}
