package nal

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

// The boxes are of files that ffmpeg 9.1 made with x264, x265 and NVENC, and
// what is expected of them is what ffprobe says.
var boxes = []struct {
	name  string
	codec media.Codec
	box   string
	want  Params
}{
	{"BT.709", media.H264, "0164000cffe1001c6764000cacd941419f9f016a040402800000030080000019078a14cb01000668ebe3cb22c0fdf8f800",
		Params{Width: 320, Height: 180, BitDepth: 8, Reorder: 2, Matrix: media.MatrixBT709}},
	{"baseline, full range, cropped", media.H264, "0142c00dffe1001d6742c00dd901519e226c05b8101032000003000200000300641e28549001000568cb83cb20",
		Params{Width: 322, Height: 182, BitDepth: 8, FullRange: true, Matrix: media.MatrixBT601}},
	{"10 bits, scaling matrices", media.H264, "016e001effe1001b676e001ea6cd140a02ff97011000000300100000030320f162d16001000768e938f2cc00b0fdfafa00",
		Params{Width: 640, Height: 360, BitDepth: 10, Reorder: 1}},
	{"interlaced", media.H264, "0164001effe100186764001eacd940b424d8088000000300800000190f8a14cb01000668fba3cb22c0fdf8f800",
		Params{Width: 720, Height: 576, BitDepth: 8, Reorder: 2, Interlaced: true}},
	{"with buffering parameters", media.H264, "0164000dffe100246764000dacd941419f9f01100000030010000003032602001e840007a12930c01e28532c01000668ebe3cb22c0fdf8f800",
		Params{Width: 320, Height: 180, BitDepth: 8, Reorder: 2}},
	{"NVENC", media.H264, "01640015ffe1002467640015ac2ca505066c04400000fa000030d43800000c35000007a120bbca23e384b2c001000468eb8f2cfdf8f800",
		Params{Width: 320, Height: 192, BitDepth: 8, Reorder: 2}},
	{"BT.709", media.HEVC, "0101600000009000000000003cf000fcfdf8f800000f03a00001001840010c01ffff01600000030090000003000003003c959809a10001002e42010101600000030090000003000003003ca00a080b9f796566924caf016a04040208000003000800000300c840a2000100074401c172b46240",
		Params{Width: 320, Height: 180, BitDepth: 8, Reorder: 2, Matrix: media.MatrixBT709}},
	{"10 bits, BT.2020, layers, scaling lists", media.HEVC, "0102200000009000000000003cf000fcfdfafa00001b03a00001001e40010c04ffff02200000030090000003000003003c00009594aca5650240a10001003442010402200000030090000003000003003c0000a00a480b9c94d965652b2959649395e02d408082410000030001000003001908a2000100074401c172b46240",
		Params{Width: 322, Height: 182, BitDepth: 10, Reorder: 2, Matrix: media.MatrixBT2020}},
	{"full range", media.HEVC, "0101600000009000000000003ff000fcfdf8f800000f03a00001001840010c01ffff01600000030090000003000003003f928090a10001002d42010101600000030090000003000003003fa0050201716592a4932bc05b810103020000030002000003003210a2000100074401c172b46240",
		Params{Width: 640, Height: 368, BitDepth: 8, FullRange: true, Matrix: media.MatrixBT601}},
	{"with buffering parameters", media.HEVC, "01016000000090000000000078f000fcfdf8f800000f03a00001001840010c01ffff016000000300900000030000030078959809a100010037420101016000000300900000030000030078a003c08010e596566924caf0168080000003008000000cb00a4b2f000044aa200008954440a2000100074401c172b46240",
		Params{Width: 1920, Height: 1080, BitDepth: 8, Reorder: 2}},
}

func TestParse(t *testing.T) {
	for _, c := range boxes {
		box, err := hex.DecodeString(c.box)
		if err != nil {
			t.Fatal(err)
		}
		track := media.Track{Codec: c.codec, CodecPrivate: box}
		got, err := Parse(track)
		sets := 2
		if c.codec == media.HEVC {
			sets = 3
		}
		if err != nil || len(got.Sets) != sets || got.LengthSize != 4 || got.Chroma != 1 {
			t.Errorf("%v, %s: %d sets, %+v, %v", c.codec, c.name, len(got.Sets), got, err)
		}
		got.Sets, got.LengthSize, got.Chroma, got.cut = nil, 0, 0, [2]int{}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%v, %s: %+v, want %+v", c.codec, c.name, got, c.want)
		}
		for n := range box { // cut, it is an error or the same, and never a panic
			track.CodecPrivate = box[:n]
			_, _ = Parse(track)
		}
		for i := range box {
			track.CodecPrivate = bytes.Clone(box)
			track.CodecPrivate[i] ^= 0x55
			_, _ = Parse(track)
		}
	}
	if _, err := Parse(media.Track{Codec: media.H264}); err == nil {
		t.Error("a track without parameters is no error")
	}
}

// A stream that does not say how many frames wait has the most that its level
// allows, or none when its order is that of the file.
func TestReorderUnsaid(t *testing.T) {
	// H.264 High at level 3.1 in 1280x720, without vui_parameters.
	for _, c := range []struct {
		name string
		sps  string
		want int
	}{
		{"another", "6764001fac2ca5014016e8", 5},
		{"the order of the file", "6764001facb200a00b74", 0},
	} {
		sps, err := hex.DecodeString(c.sps)
		if err != nil {
			t.Fatal(err)
		}
		p := Params{BitDepth: 8, Chroma: 1}
		if !p.h264(sps) || p.Width != 1280 || p.Height != 720 || p.Reorder != c.want {
			t.Errorf("%s: %+v, want %d frames that wait", c.name, p, c.want)
		}
	}
}

// A packet with other parameters changes them, and one without them, or with
// damaged ones, does not.
func TestUpdate(t *testing.T) {
	for _, c := range []struct{ track, packet int }{{1, 3}, {6, 7}} {
		var ps [2]Params
		for i, n := range []int{c.track, c.packet} {
			box, err := hex.DecodeString(boxes[n].box)
			if err != nil {
				t.Fatal(err)
			}
			if ps[i], err = Parse(media.Track{Codec: boxes[n].codec, CodecPrivate: box}); err != nil {
				t.Fatal(err)
			}
		}
		codec := boxes[c.track].codec
		var packet []byte
		for _, s := range append(ps[1].Sets, []byte{0x65, 1, 2}) {
			packet = append(binary.BigEndian.AppendUint32(packet, uint32(len(s))), s...)
		}
		want := ps[1]
		want.Sets = ps[0].Sets
		if got := ps[0].Update(codec, packet); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%v: %+v, want %+v", codec, got, want)
		}
		for _, b := range [][]byte{nil, {0, 0, 0, 3, 0x65, 1, 2}, {0, 0, 0, 0}, {0, 0, 0, 2, 0x67, 0x64}, {0, 0, 0, 2, 0x42, 1}, packet[:9]} {
			if got := ps[0].Update(codec, b); fmt.Sprint(got) != fmt.Sprint(ps[0]) {
				t.Errorf("%v: the packet %x gives %+v", codec, b, got)
			}
		}
	}
}

// What an avc3 track says, whose parameters are in its packets.
func TestParseWithoutSets(t *testing.T) {
	p, err := Parse(media.Track{Codec: media.H264, Width: 64, Height: 48, CodecPrivate: []byte{1, 0x64, 0, 12, 0xff, 0xe0, 0}})
	if err != nil || p.Width != 64 || p.Height != 48 || p.LengthSize != 4 || p.BitDepth != 8 || p.Chroma != 1 || p.Sets != nil {
		t.Errorf("%+v, %v", p, err)
	}
}

// Damaged parameters are an error or make sense, also where an int has 32 bits
// (GOARCH=386).
func TestParseDamaged(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, c := range boxes {
		box, err := hex.DecodeString(c.box)
		if err != nil {
			t.Fatal(err)
		}
		for range 20000 {
			b := bytes.Clone(box)
			for range 1 + r.IntN(4) {
				b[r.IntN(len(b))] = byte(r.IntN(256)) >> r.IntN(8) // long codes begin with zeros
			}
			p, err := Parse(media.Track{Codec: c.codec, CodecPrivate: b, Width: 16, Height: 16})
			if err == nil && (p.Width <= 0 || p.Height <= 0 || p.Left < 0 || p.Top < 0 || p.Left+p.Width > maxSize || p.Top+p.Height > 2*maxSize ||
				p.Reorder < 0 || p.Reorder > 16 || p.BitDepth < 8) {
				t.Fatalf("%x: %+v", b, p)
			}
		}
	}
}

func TestAnnexB(t *testing.T) {
	got, ok := AnnexB([]byte{9}, []byte{0, 2, 1, 2, 0, 1, 3}, 2)
	if want := []byte{9, 0, 0, 0, 1, 1, 2, 0, 0, 0, 1, 3}; !ok || !bytes.Equal(got, want) {
		t.Errorf("%x, %v, want %x", got, ok, want)
	}
	for _, b := range [][]byte{{0}, {0, 2, 1}} {
		if _, ok := AnnexB(nil, b, 2); ok {
			t.Errorf("%x is taken for a packet", b)
		}
	}
	if _, ok := AnnexB(nil, []byte{0xff, 0xff, 0xff, 0xfe, 1, 2}, 4); ok {
		t.Error("a unit of 4 GB is taken for one")
	}
}

func TestSkipped(t *testing.T) {
	sei := []byte{0, 2, 39 << 1, 1}
	for kind, want := range map[byte]bool{1: false, 8: true, 9: true, 19: false, 21: false} {
		if got := Skipped(append(bytes.Clone(sei), 0, 2, kind<<1, 1), 2); got != want {
			t.Errorf("a picture of type %d: %v", kind, got)
		}
	}
	if Skipped([]byte{255, 255, 80}, 2) || Skipped(nil, 4) {
		t.Error("a damaged packet is taken for a picture")
	}
}

func TestClosed(t *testing.T) {
	for packet, want := range map[string]bool{
		"00000002061200000002658800000002659a": true,
		"0000000267640000000241e0":             false,
		"":                                     false,
		"00000009658800":                       false, // cut
	} {
		b, err := hex.DecodeString(packet)
		if err != nil {
			t.Fatal(err)
		}
		if Closed(b, 4) != want {
			t.Errorf("%s: %v", packet, !want)
		}
	}
}
