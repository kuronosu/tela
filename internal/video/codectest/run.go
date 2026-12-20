package codectest

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

// Result is what decoding a file gave.
type Result struct {
	// MD5 is the md5 of all the planes of all the frames, in order.
	MD5 string
	// Frames is the number of frames; First is the first one, without planes.
	Frames int
	First  media.Frame
}

// Clip decodes the file at path (IVF, WebM or Matroska) with the decoder that
// the registry holds for codec, as media.DecoderFor does for a player.
func Clip(t testing.TB, codec media.Codec, path string) Result {
	t.Helper()
	pkts, priv, err := Vector(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := media.DecoderFor(media.Track{Codec: codec, Kind: media.KindVideo, CodecPrivate: priv})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	h := md5.New()
	var r Result
	Decode(t, d, pkts, func(f media.Frame) {
		if r.Frames == 0 {
			r.First = f
			r.First.Planes, r.First.Release = [3][]byte{}, nil
		}
		r.Frames++
		Write(h, f)
	})
	r.MD5 = hex.EncodeToString(h.Sum(nil))
	return r
}

// Vector checks a file of the vectors of libvpx or libaom against its .md5
// file, a hash per frame.
func CheckVector(t *testing.T, codec media.Codec, dir, name string) {
	t.Helper()
	want, err := ExpectedHashes(filepath.Join(dir, name+".md5"))
	if err != nil {
		t.Fatal(err)
	}
	pkts, priv, err := Vector(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	d, err := media.DecoderFor(media.Track{Codec: codec, Kind: media.KindVideo, CodecPrivate: priv})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	n, bad := 0, 0
	Decode(t, d, pkts, func(f media.Frame) {
		if got := vectorHash(f); n < len(want) && got != want[n] {
			if bad++; bad <= 3 {
				t.Errorf("frame %d (%dx%d): md5 %s, want %s", n, f.Width, f.Height, got, want[n])
			}
		}
		n++
	})
	if n != len(want) {
		t.Errorf("%d frames, want %d", n, len(want))
	}
	if bad > 3 {
		t.Errorf("%d frames in all differ", bad)
	}
}

// ResetAndClose checks what every decoder does about a seek and the end of
// its life: after Reset the stream, started again at its first packet, gives
// the same frames as a new decoder, and a closed decoder says so and does not
// panic when closed again.
func ResetAndClose(t *testing.T, codec media.Codec, path string) {
	t.Helper()
	pkts, priv, err := Vector(path)
	if err != nil {
		t.Fatal(err)
	}
	track := media.Track{Codec: codec, Kind: media.KindVideo, CodecPrivate: priv}
	hashes := func(d media.Decoder, pkts []media.Packet) (out []string) {
		Decode(t, d, pkts, func(f media.Frame) { out = append(out, Hash(f)) })
		return out
	}
	d, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	want := hashes(d, pkts)
	// A seek in the middle of the stream: some packets, the ones in flight
	// dropped, then everything from the start.
	half := len(pkts) / 2
	for i, p := range pkts[:half] {
		frames, err := d.Decode(p)
		if err != nil {
			t.Fatalf("packet %d: %v", i, err)
		}
		for _, f := range frames {
			f.Done()
		}
	}
	d.Reset()
	got := hashes(d, pkts)
	if len(got) != len(want) {
		t.Fatalf("after Reset: %d frames, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("after Reset: frame %d differs", i)
		}
	}
	if err := d.Close(); err != nil {
		t.Error(err)
	}
	if _, err := d.Decode(pkts[0]); err == nil {
		t.Error("Decode after Close: no error")
	}
	d.Reset()
	if err := d.Close(); err != nil {
		t.Error(err)
	}
}

// BadData checks that a decoder answers damaged packets without panicking,
// with an error that wraps media.ErrFormat (an empty packet must have one; AV1
// skips the OBUs of a type it does not know, so it may take garbage), and
// decodes the stream after a Reset.
func BadData(t *testing.T, codec media.Codec, path string) {
	t.Helper()
	pkts, priv, err := Vector(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := media.DecoderFor(media.Track{Codec: codec, Kind: media.KindVideo, CodecPrivate: priv})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for name, data := range map[string][]byte{
		"empty":   {},
		"garbage": []byte("this is not a video frame at all, it is text"),
		"cut":     pkts[0].Data[:len(pkts[0].Data)/3],
	} {
		frames, err := d.Decode(media.Packet{Data: data, Key: true})
		for _, f := range frames {
			f.Done()
		}
		if err == nil && name == "empty" {
			t.Errorf("%s: no error", name)
		}
		if err != nil && !errors.Is(err, media.ErrFormat) && !errors.Is(err, media.ErrUnsupported) {
			t.Errorf("%s: %v does not wrap media.ErrFormat", name, err)
		}
	}
	d.Reset()
	var n int
	Decode(t, d, pkts, func(media.Frame) { n++ })
	if n != len(pkts) {
		t.Errorf("after the errors: %d frames, want %d", n, len(pkts))
	}
}

// vectorHash is the hash of a frame as libaom takes it: of a monochrome
// frame, the luma and two grey chroma planes of a 4:2:0 frame.
func vectorHash(f media.Frame) string {
	if f.Chroma != media.ChromaMono {
		return Hash(f)
	}
	h := md5.New()
	Write(h, f)
	grey := []byte{0x80}
	if f.BitDepth > 8 {
		mid := 1 << (f.BitDepth - 1)
		grey = []byte{byte(mid), byte(mid >> 8)}
	}
	for range 2 * ((f.Width + 1) / 2) * ((f.Height + 1) / 2) {
		h.Write(grey)
	}
	return hex.EncodeToString(h.Sum(nil))
}
