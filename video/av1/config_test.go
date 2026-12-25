//go:build !js || telacodecs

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

// stripped reads the clip and takes the sequence header out of its key
// frames, as an MP4 may have it: the packets, and the av1C record that
// carries the header. The key frames are those of the clip, one in 5.
func stripped(t *testing.T) (orig, out []media.Packet, av1C []byte) {
	t.Helper()
	b, err := os.ReadFile("testdata/av1-160x90.ivf")
	if err != nil {
		t.Fatal(err)
	}
	_, pkts, err := codectest.ReadIVF(b)
	if err != nil {
		t.Fatal(err)
	}
	var seq []byte
	out = make([]media.Packet, len(pkts))
	for i, p := range pkts {
		out[i] = p
		out[i].Data = nil
		out[i].Key = i%5 == 0
		for _, o := range obus(t, p.Data) {
			if o[0]>>3&15 == 1 {
				seq = o
				continue
			}
			out[i].Data = append(out[i].Data, o...)
		}
		if hasSequenceHeader(out[i].Data) {
			t.Fatal("a sequence header is left")
		}
	}
	if seq == nil {
		t.Fatal("no sequence header in the clip")
	}
	return pkts, out, append([]byte{0x81, 0, 0, 0}, seq...)
}

func hashes(t *testing.T, track media.Track, pkts []media.Packet) (out []string) {
	t.Helper()
	d, err := New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	codectest.Decode(t, d, pkts, func(f media.Frame) { out = append(out, codectest.Hash(f)) })
	return out
}

// TestCodecPrivate gives the sequence header in the track's av1C only: the
// frames are the same.
func TestCodecPrivate(t *testing.T) {
	pkts, stripped, av1C := stripped(t)
	want := hashes(t, media.Track{Codec: media.AV1}, pkts)
	got := hashes(t, media.Track{Codec: media.AV1, CodecPrivate: av1C}, stripped)
	if len(want) != 10 || len(got) != len(want) {
		t.Fatalf("%d frames, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("frame %d differs", i)
		}
	}
}

// TestCodecPrivateAfterReset: a seek (Reset) loses the library's sequence
// header, so the decoder gives the av1C's again before the next key frame.
func TestCodecPrivateAfterReset(t *testing.T) {
	_, stripped, av1C := stripped(t)
	track := media.Track{Codec: media.AV1, CodecPrivate: av1C}
	want := hashes(t, track, stripped[5:])
	d, err := New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, p := range stripped[:3] {
		fs, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fs {
			f.Done()
		}
	}
	d.Reset()
	var got []string
	codectest.Decode(t, d, stripped[5:], func(f media.Frame) { got = append(got, codectest.Hash(f)) })
	if len(want) != 5 || len(got) != len(want) {
		t.Fatalf("%d frames after Reset, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("frame %d after Reset differs", i)
		}
	}
}
