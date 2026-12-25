package head

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
)

func TestKey(t *testing.T) {
	// VP9: frame_marker 10, profile 0, show_existing 0, frame_type 0 = key.
	if !IsKey(media.VP9, []byte{0x82, 0x49, 0x83}) {
		t.Error("a VP9 key frame")
	}
	if IsKey(media.VP9, []byte{0x86}) { // frame_type 1
		t.Error("a VP9 inter frame")
	}
	if IsKey(media.VP9, []byte{0x88}) { // show_existing_frame
		t.Error("a VP9 shown frame")
	}
	if !IsKey(media.VP9, []byte{0xb1, 0x00}) { // profile 3, reserved bit, key
		t.Error("a VP9 profile 3 key frame")
	}
	// AV1: a temporal delimiter, then a frame header: show_existing 0,
	// frame_type 00, show_frame 1.
	td := []byte{0x12, 0x00}
	key := append(td, 0x32, 0x01, 0x10)
	inter := append(td, 0x32, 0x01, 0x30)
	if !IsKey(media.AV1, key) || IsKey(media.AV1, inter) {
		t.Error("AV1 frame types")
	}
	// A still picture: reduced_still_picture_header.
	still := append(td, 0x0a, 0x01, 0x18, 0x32, 0x01, 0xff)
	if !IsKey(media.AV1, still) {
		t.Error("an AV1 still picture")
	}
	for _, c := range []media.Codec{media.VP8, media.VP9, media.AV1, media.Opus} {
		if IsKey(c, nil) {
			t.Errorf("%v: nothing is a key frame", c)
		}
	}
}

const clips = "../../../video/"

// first is the first packet of a clip of video/…/testdata.
func first(t *testing.T, path string) []byte {
	t.Helper()
	pkts, _, err := codectest.Vector(clips + path)
	if err != nil {
		t.Fatal(err)
	}
	return pkts[0].Data
}

func TestParams(t *testing.T) {
	const wide, tall = 160, 90
	for _, c := range []struct {
		codec media.Codec
		file  string
		want  nal.Params
	}{
		{media.VP8, "vp8/testdata/vp8-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: 1}},
		{media.VP8, "vp8/testdata/vp8-odd-33x35.ivf", nal.Params{Width: 33, Height: 35, BitDepth: 8, Chroma: 1}},
		{media.VP9, "vp9/testdata/vp9-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: 1}},
		{media.VP9, "vp9/testdata/vp9-odd-33x35.ivf", nal.Params{Width: 33, Height: 35, BitDepth: 8, Chroma: 1}},
		{media.VP9, "vp9/testdata/vp9-10bit-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 10, Chroma: 1, Profile: 2}},
		{media.VP9, "vp9/testdata/vp9-422-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: 2, Profile: 1}},
		{media.VP9, "vp9/testdata/vp9-440-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: C440, Profile: 1}},
		{media.VP9, "vp9/testdata/vp9-444-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: 3, Profile: 1}},
		{media.AV1, "av1/testdata/av1-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: 1}},
		{media.AV1, "av1/testdata/av1-odd-33x35.ivf", nal.Params{Width: 33, Height: 35, BitDepth: 8, Chroma: 1}},
		{media.AV1, "av1/testdata/av1-10bit-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 10, Chroma: 1}},
		{media.AV1, "av1/testdata/av1-422-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: 2, Profile: 2}},
		{media.AV1, "av1/testdata/av1-444-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: 3, Profile: 1}},
		{media.AV1, "av1/testdata/av1-mono-160x90.ivf", nal.Params{Width: wide, Height: tall, BitDepth: 8, Chroma: 0}},
	} {
		data := first(t, c.file)
		track := media.Track{Codec: c.codec, Width: c.want.Width, Height: c.want.Height}
		seq := Sequence(data)
		p, ok := Key(c.codec, Parse(track), data, seq)
		want := c.want
		want.Level, want.Tier, want.Matrix, want.FullRange = p.Level, p.Tier, p.Matrix, p.FullRange
		if !ok || !equal(p, want) {
			t.Errorf("%s: %+v, %v, want %+v", c.file, p, ok, want)
		}
		if !IsKey(c.codec, data) || !Shown(c.codec, data) {
			t.Errorf("%s: its first frame is not a key frame that is shown", c.file)
		}
		if c.codec == media.VP8 {
			continue
		}
		// The box says the same.
		track.CodecPrivate = Box(c.codec, p, nil, seq)
		if got := Parse(track); !equal(got, p) && c.codec == media.AV1 || got.Chroma != p.Chroma || got.BitDepth != p.BitDepth || got.Profile != p.Profile || got.Level != p.Level {
			t.Errorf("%s: the box %x says %+v, want %+v", c.file, track.CodecPrivate, got, p)
		}
		for n := range len(data) { // no header is read past its end
			Key(c.codec, p, data[:n], Sequence(data[:n]))
			Shown(c.codec, data[:n])
		}
	}
}

func equal(p, q nal.Params) bool {
	return p.Width == q.Width && p.Height == q.Height && p.BitDepth == q.BitDepth && p.Chroma == q.Chroma &&
		p.Profile == q.Profile && p.Level == q.Level && p.Tier == q.Tier && p.Matrix == q.Matrix && p.FullRange == q.FullRange
}

// The av1C that is made is that of an encoder, as ffmpeg writes it.
func TestBox(t *testing.T) {
	m, err := os.ReadFile(clips + "av1/testdata/av1-160x90.mkv")
	if err != nil {
		t.Fatal(err)
	}
	f, err := codectest.ReadMatroska(m)
	if err != nil {
		t.Fatal(err)
	}
	seq := Sequence(f.Packets[0].Data)
	p, ok := Key(media.AV1, nal.Params{}, nil, seq)
	if got := Box(media.AV1, p, nil, seq); !ok || !bytes.Equal(got, f.CodecPrivate) {
		t.Errorf("%x, want %x", got, f.CodecPrivate)
	}
	// The colors of a vpcC are kept, and those of Matroska are no colors.
	old := []byte{1, 0, 0, 0, 0, 40, 0x82, 9, 16, 9, 0, 0}
	q := nal.Params{Profile: 2, Level: 41, BitDepth: 10, Chroma: 1, FullRange: true}
	if got := Box(media.VP9, q, old, nil); !bytes.Equal(got, []byte{1, 0, 0, 0, 2, 41, 0xa3, 9, 16, 9, 0, 0}) {
		t.Errorf("%x", got)
	}
	if got := Box(media.VP9, q, []byte{1, 1, 2, 2, 1, 40, 3, 1, 12, 4, 1, 1}, nil); !bytes.Equal(got[7:], []byte{2, 2, 2, 0, 0}) {
		t.Errorf("%x", got)
	}
}

// A sequence header without its size, which the box and the packets have to have.
func TestSequence(t *testing.T) {
	want := Sequence(first(t, "av1/testdata/av1-160x90.ivf"))
	payload := want[2:]
	for _, c := range []struct{ in, want []byte }{
		{append([]byte{1 << 3}, payload...), want},
		{append([]byte{1<<3 | 4, 0x20}, payload...), slices.Concat([]byte{1<<3 | 6, 0x20, byte(len(payload))}, payload)},
		{[]byte{0x12, 0, 0x32, 1, 0x10}, nil},
		{nil, nil},
	} {
		if got := Sequence(c.in); !bytes.Equal(got, c.want) {
			t.Errorf("%x: %x, want %x", c.in, got, c.want)
		}
	}
}

func TestShown(t *testing.T) {
	hidden, shown := []byte{0x84, 0}, []byte{0x86, 0} // frames of VP9 that are no key frames
	super := func(frames ...[]byte) []byte {
		index := []byte{0xc0 | byte(len(frames)-1)}
		var all []byte
		for _, f := range frames {
			all, index = append(all, f...), append(index, byte(len(f)))
		}
		return append(append(all, index...), index[0])
	}
	for _, c := range []struct {
		name  string
		codec media.Codec
		data  []byte
		want  bool
	}{
		{"VP8", media.VP8, []byte{0x11, 0, 0}, true},
		{"VP8 hidden", media.VP8, []byte{0x01, 0, 0}, false},
		{"VP9", media.VP9, shown, true},
		{"VP9 hidden", media.VP9, hidden, false},
		{"a superframe", media.VP9, super(hidden, shown), true},
		{"a superframe with one that is there", media.VP9, super(hidden, []byte{0x88}), true},
		{"a hidden superframe", media.VP9, super(hidden, hidden), false},
		{"AV1", media.AV1, []byte{0x32, 1, 0x30}, true},
		{"AV1 hidden", media.AV1, []byte{0x32, 1, 0x20}, false},
		{"AV1, one that is there", media.AV1, []byte{0x32, 1, 0x20, 0x1a, 1, 0x80}, true},
		{"not AV1", media.AV1, []byte{0xff, 0xff}, true},
	} {
		if got := Shown(c.codec, c.data); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestJoin(t *testing.T) {
	hidden, shown := []byte{0x84, 1, 2}, bytes.Repeat([]byte{0x86}, 300)
	two := Join(hidden, shown)
	if got := superframe(two); len(got) != 2 || !bytes.Equal(got[0], hidden) || !bytes.Equal(got[1], shown) {
		t.Errorf("%x", got)
	}
	if Shown(media.VP9, hidden) || !Shown(media.VP9, two) {
		t.Error("which are shown")
	}
	three := Join(hidden, two)
	if got := superframe(three); len(got) != 3 || !bytes.Equal(got[2], shown) {
		t.Errorf("with a superframe: %x", got)
	}
	if got := Join(three, three, three); got != nil {
		t.Errorf("nine frames: %d bytes", len(got))
	}
}
