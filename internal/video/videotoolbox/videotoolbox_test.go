package videotoolbox

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// clip is an H.264 track with B-frames, and its packets.
func clip(t *testing.T) (media.Track, []media.Packet) {
	t.Helper()
	f, err := os.Open("../../../video/testdata/h264.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := container.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	var ps []media.Packet
	track := d.Tracks()[0]
	for {
		p, err := d.ReadPacket()
		if err != nil {
			return track, ps
		}
		if p.Track == track.ID {
			ps = append(ps, p)
		}
	}
}

func newDecoder(t *testing.T, f *fake, track media.Track) media.Decoder {
	t.Helper()
	d, err := driver(f).Platform().New(track)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// times returns those of the frames, and gives them back.
func times(frames []media.Frame) (out []time.Duration) {
	for i := range frames {
		out = append(out, frames[i].PTS)
		frames[i].Done()
	}
	return out
}

func shown(ps []media.Packet) (out []time.Duration) {
	for _, p := range ps {
		out = append(out, p.PTS)
	}
	slices.Sort(out)
	return out
}

func decodeAll(t *testing.T, d media.Decoder, ps []media.Packet) []media.Frame {
	t.Helper()
	var frames []media.Frame
	for _, p := range ps {
		f, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, f...)
	}
	f, err := d.Flush()
	if err != nil {
		t.Fatal(err)
	}
	return append(frames, f...)
}

// The frames come in the order they are shown, in whichever order the threads end, and
// after a Reset with packets on their way.
func TestOrder(t *testing.T) {
	track, ps := clip(t)
	f := &fake{}
	if err := driver(f).Platform().Supports(track); err != nil {
		t.Fatal(err)
	}
	d := newDecoder(t, f, track)
	for i := range 3 {
		frames := decodeAll(t, d, ps)
		if frames[0].Width != 64 || frames[0].Height != 48 || frames[0].BitDepth != 8 {
			t.Fatalf("%dx%d in %d bits", frames[0].Width, frames[0].Height, frames[0].BitDepth)
		}
		if got := times(frames); !slices.Equal(got, shown(ps)) {
			t.Fatalf("the times %v, want %v", got, shown(ps))
		}
		d.Reset()
		for _, p := range ps[:i+2] {
			frames, err := d.Decode(p)
			if err != nil {
				t.Fatal(err)
			}
			times(frames)
		}
		d.Reset()
	}
	frames, _ := d.Decode(ps[0])
	times(frames)
	if err := d.Close(); err != nil {
		t.Error(err)
	}
	f.isFree(t)
	if f.opened != 2 {
		t.Errorf("%d sessions, want that of Supports and one more", f.opened)
	}
	if len(decoders.all) != 0 {
		t.Errorf("%d decoders are left", len(decoders.all))
	}
}

// macOS takes the session, at any packet: the decoder says that it lost the place, and
// goes on at the key frame, whenever there are sessions again.
func TestLost(t *testing.T) {
	track, ps := clip(t)
	for n := 1; n <= 4; n++ {
		f := &fake{fail: map[int]int32{n: invalidSession}}
		d := newDecoder(t, f, track)
		var err error
		for _, p := range ps {
			var frames []media.Frame
			frames, err = d.Decode(p)
			times(frames)
			if err != nil {
				break
			}
		}
		if err == nil {
			_, err = d.Flush()
		}
		if !errors.Is(err, media.ErrLost) {
			t.Fatalf("at packet %d: %v", n, err)
		}
		f.noOpen = notAvailable
		for range 100 {
			d.Reset()
			if _, err := d.Decode(ps[0]); !errors.Is(err, media.ErrLost) {
				t.Fatalf("without sessions: %v", err)
			}
		}
		f.noOpen = 0
		d.Reset()
		if got := times(decodeAll(t, d, ps)); !slices.Equal(got, shown(ps)) {
			t.Errorf("after it: %v", got)
		}
		d.Close()
		f.isFree(t)
	}
}

// A damaged packet is an error the second time, and one that needs a frame that is not
// there is none.
func TestDamaged(t *testing.T) {
	track, ps := clip(t)
	f := &fake{always: ps[2].Data}
	d := newDecoder(t, f, track)
	var errs []error
	for range 2 {
		for i := 0; i <= len(ps); i++ {
			var frames []media.Frame
			var err error
			if i < len(ps) {
				frames, err = d.Decode(ps[i])
			} else {
				frames, err = d.Flush()
			}
			times(frames)
			if err != nil {
				errs = append(errs, err)
				break
			}
		}
		d.Reset()
	}
	if len(errs) != 2 || !errors.Is(errs[0], media.ErrLost) || !errors.Is(errs[1], media.ErrFormat) {
		t.Errorf("the errors are %v", errs)
	}
	d.Close()
	f.isFree(t)

	f = &fake{fail: map[int]int32{3: referenceMissing, 6: referenceMissing}}
	d = newDecoder(t, f, track)
	if got := times(decodeAll(t, d, ps)); len(got) != len(ps)-2 {
		t.Errorf("%d frames without the references of two, want %d", len(got), len(ps)-2)
	}
	d.Close()
	f.isFree(t)
}

// macOS may forget a packet: its frame is not shown, and all others are.
func TestForgotten(t *testing.T) {
	track, ps := clip(t)
	for _, n := range []int{2, len(ps) / 2, len(ps) - 1, len(ps)} {
		f := &fake{forgets: map[int]bool{n: true}}
		d := newDecoder(t, f, track)
		want := slices.DeleteFunc(shown(ps), func(at time.Duration) bool { return at == ps[n-1].PTS })
		if got := times(decodeAll(t, d, ps)); !slices.Equal(got, want) {
			t.Errorf("without the packet %d: %v, want %v", n, got, want)
		}
		d.Close()
		f.isFree(t)
	}
}

func TestStuck(t *testing.T) {
	defer func(d time.Duration) { starting = d }(starting)
	starting = 20 * time.Millisecond
	track, ps := clip(t)
	f := &fake{silent: true}
	d := newDecoder(t, f, track)
	_, _ = d.Decode(ps[0])
	if _, err := d.Flush(); !errors.Is(err, media.ErrLost) {
		t.Errorf("a system that does not answer: %v", err)
	}
	d.Close()
	f.isFree(t)
}

// Boxes of files made by ffmpeg, those of package nal's tests.
const (
	avc320  = "0164000cffe1001c6764000cacd941419f9f016a040402800000030080000019078a14cb01000668ebe3cb22c0fdf8f800"
	avc322  = "0142c00dffe1001d6742c00dd901519e226c05b8101032000003000200000300641e28549001000568cb83cb20" // full range
	hevc320 = "0101600000009000000000003cf000fcfdf8f800000f03a00001001840010c01ffff01600000030090000003000003003c959809a10001002e42010101600000030090000003000003003ca00a080b9f796566924caf016a04040208000003000800000300c840a2000100074401c172b46240"
	hevc322 = "0102200000009000000000003cf000fcfdfafa00001b03a00001001e40010c04ffff02200000030090000003000003003c00009594aca5650240a10001003442010402200000030090000003000003003c0000a00a480b9c94d965652b2959649395e02d408082410000030001000003001908a2000100074401c172b46240" // 10 bits
)

func parse(t *testing.T, codec media.Codec, box string) (media.Track, nal.Params) {
	t.Helper()
	b, err := hex.DecodeString(box)
	if err != nil {
		t.Fatal(err)
	}
	track := media.Track{Codec: codec, CodecPrivate: b}
	p, err := nal.Parse(track)
	if err != nil {
		t.Fatal(err)
	}
	return track, p
}

// packetOf returns one that has the parameter sets, if any, and a unit that is a key frame.
func packetOf(at int, codec media.Codec, sets ...[]byte) media.Packet {
	key := []byte{0x65, 1, byte(at)}
	if codec == media.HEVC {
		key = []byte{19 << 1, 1, byte(at)}
	}
	p := media.Packet{PTS: time.Duration(at) * time.Second, Key: true}
	for _, s := range append(slices.Clone(sets), key) {
		p.Data = append(binary.BigEndian.AppendUint32(p.Data, uint32(len(s))), s...)
	}
	return p
}

// The parameters change in the middle: the pictures before are those of the ones before,
// and a seek starts again with those of the file.
func TestParameters(t *testing.T) {
	for _, c := range []struct {
		codec    media.Codec
		one, two string
		accept   bool // a session is not asked when the pixels change
	}{
		{media.H264, avc320, avc322, false},
		{media.H264, avc320, avc322, true},
		{media.HEVC, hevc320, hevc322, false},
	} {
		f := &fake{accept: c.accept}
		track, one := parse(t, c.codec, c.one)
		_, two := parse(t, c.codec, c.two)
		d := newDecoder(t, f, track)
		ps := []media.Packet{
			packetOf(0, c.codec), packetOf(1, c.codec, one.Sets...), packetOf(2, c.codec, one.Sets[len(one.Sets)-1]),
			packetOf(3, c.codec, two.Sets...), packetOf(4, c.codec), packetOf(5, c.codec, two.Sets...),
		}
		for i, m := range decodeAll(t, d, ps) {
			want := one
			if i >= 3 {
				want = two
			}
			if m.PTS != ps[i].PTS || m.Width != want.Width || m.Height != want.Height || m.BitDepth != want.BitDepth || m.Matrix != want.Matrix || m.FullRange != want.FullRange {
				t.Errorf("%v: the frame %d is that of %v, %dx%d in %d bits, matrix %d, full range %v", c.codec, i, m.PTS, m.Width, m.Height, m.BitDepth, m.Matrix, m.FullRange)
			}
			m.Done()
		}
		if f.opened != 2 || len(f.streams) != 2 || f.streams[0].Box == nil || f.streams[1].Box != nil || len(f.streams[1].Sets) != len(two.Sets) {
			t.Errorf("%v: %d sessions, the streams %+v", c.codec, f.opened, f.streams)
		}
		d.Reset()
		times(decodeAll(t, d, ps[:1]))
		if f.opened != 3 || len(f.streams) != 3 || f.streams[2].Box == nil {
			t.Errorf("%v: after a seek, %d sessions, the streams %+v", c.codec, f.opened, f.streams)
		}
		d.Close()
		f.isFree(t)
	}
}

// A session that takes the new parameters goes on.
func TestAccepted(t *testing.T) {
	const other = "0164000cffe1001c6764000cacd941419f9f016a040402800000030080000019078a14cc01000668ebe3cb22c0fdf8f800" // of avc320
	f := &fake{accept: true}
	track, _ := parse(t, media.H264, avc320)
	_, two := parse(t, media.H264, other)
	d := newDecoder(t, f, track)
	ps := []media.Packet{packetOf(0, media.H264), packetOf(1, media.H264, two.Sets...), packetOf(2, media.H264)}
	if got := times(decodeAll(t, d, ps)); !slices.Equal(got, shown(ps)) {
		t.Error(got)
	}
	if f.opened != 1 || len(f.streams) != 2 {
		t.Errorf("%d sessions, %d descriptions", f.opened, len(f.streams))
	}
	d.Close()
	f.isFree(t)
}

// The parameters of an avc3 track are in its packets.
func TestParametersInPackets(t *testing.T) {
	_, p := parse(t, media.H264, avc322)
	f := &fake{}
	d := newDecoder(t, f, media.Track{Codec: media.H264, Width: 64, Height: 48, CodecPrivate: []byte{1, 0x64, 0, 12, 0xff, 0xe0, 0}})
	if _, err := d.Decode(packetOf(0, media.H264)); !errors.Is(err, media.ErrLost) {
		t.Errorf("without any: %v", err)
	}
	frames := decodeAll(t, d, []media.Packet{packetOf(1, media.H264, p.Sets...), packetOf(2, media.H264)})
	if len(frames) != 2 || frames[0].Width != 322 || frames[0].Height != 182 || f.opened != 1 {
		t.Errorf("%d frames, %d sessions", len(frames), f.opened)
	}
	times(frames)
	d.Close()
	f.isFree(t)
}

// What a stream leaves out is left out once, whether macOS did or not, also in 10 bits.
func TestCrop(t *testing.T) {
	for _, coded := range []bool{false, true} {
		for _, full := range []bool{false, true} {
			for _, depth := range []int{8, 10} {
				p := nal.Params{Sets: [][]byte{{7}}, LengthSize: 4, Width: 124, Height: 70, Left: 6, Top: 4, BitDepth: depth, Chroma: 1, FullRange: full}
				f := &fake{coded: coded}
				c, err := open(f, sysdec.Stream{Params: p, Codec: media.H264, Box: []byte{1}})
				if err != nil {
					t.Fatal(err)
				}
				pictures, err := c.Decode(1, []byte{0, 0, 0, 2, 0x65, 1})
				if err != nil {
					t.Fatal(err)
				}
				more, err := c.Flush()
				if pictures = append(pictures, more...); err != nil || len(pictures) != 1 {
					t.Fatalf("%d pictures, %v", len(pictures), err)
				}
				m := pictures[0]
				at := 69*m.Stride[0] + 123
				last, first := int(m.Planes[0][min(at, len(m.Planes[0])-1)]), int(m.Planes[0][0])
				want, dark := 200, 1
				if depth == 10 {
					at := 69*m.Stride[0] + 2*123
					last, first = int(binary.LittleEndian.Uint16(m.Planes[0][at:])), int(binary.LittleEndian.Uint16(m.Planes[0]))
					want, dark = 200<<8>>6, 1<<8>>6
				}
				if m.Width != 124 || m.Height != 70 || m.BitDepth != depth || last != want || first != dark {
					t.Errorf("coded %v, %d bits: %dx%d in %d bits, the corners are %d and %d", coded, depth, m.Width, m.Height, m.BitDepth, first, last)
				}
				m.Done()
				c.Close()
				f.isFree(t)
			}
		}
	}
}

func TestUnsupported(t *testing.T) {
	track, ps := clip(t)
	f := &fake{noOpen: noDecoder}
	want := "video: this computer has no decoder for H.264 of 64x48 in 8 bits (open: there is no decoder)"
	if err := driver(f).Platform().Supports(track); fmt.Sprint(err) != want || !errors.Is(err, media.ErrUnsupported) {
		t.Errorf("%v\nwant %s", err, want)
	}
	f.isFree(t)
	f = &fake{stray: video10}
	d := newDecoder(t, f, track)
	_, err := d.Decode(ps[0])
	if err == nil {
		_, err = d.Flush()
	}
	if err == nil {
		t.Error("pictures with other pixels are taken")
	}
	d.Close()
	f.isFree(t)
}

// Damage is no parameter set, and a packet is not looked at beyond its end.
func TestSetsIn(t *testing.T) {
	_, p := parse(t, media.H264, avc320)
	_, q := parse(t, media.H264, avc322)
	s := sysdec.Stream{Params: p, Codec: media.H264}
	all := packetOf(0, media.H264, q.Sets...).Data
	if got := setsIn(s, all); len(got) != 2 {
		t.Errorf("%d sets", len(got))
	}
	if got := setsIn(s, packetOf(0, media.H264, q.Sets[0]).Data); len(got) != 2 || string(got[1]) != string(p.Sets[1]) {
		t.Errorf("a sequence parameter set alone: %x", got)
	}
	for n := range all {
		setsIn(s, all[:n])
	}
	for _, b := range [][]byte{nil, {0, 0, 0, 0}, {255, 255, 255, 255, 0x67}, packetOf(0, media.H264, p.Sets...).Data, packetOf(0, media.H264, q.Sets[1]).Data} {
		if got := setsIn(s, b); got != nil {
			t.Errorf("%x: %x", b, got)
		}
	}
}

// What comes of a packet from before a Reset, or after the end, is let go: also when the
// packet after it has the same number for sysdec.
func TestLate(t *testing.T) {
	f := &fake{silent: true}
	_, p := parse(t, media.H264, avc320)
	c, err := open(f, sysdec.Stream{Params: p, Codec: media.H264, Box: []byte{1}})
	if err != nil {
		t.Fatal(err)
	}
	d := c.(*decoder)
	late := func(n uintptr) {
		image := f.add(&object{kind: "picture", stream: d.now, pixels: video8, light: byte(n)})
		came(d.id, n, image, 0)
		f.release(image)
	}
	data := packetOf(0, media.H264).Data
	if _, err := c.Decode(5, data); err != nil {
		t.Fatal(err)
	}
	if err := c.Reset(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Decode(5, data); err != nil {
		t.Fatal(err)
	}
	late(1)
	late(2)
	late(2)
	pictures, err := c.Flush()
	if err != nil || len(pictures) != 1 || pictures[0].At != 5 || pictures[0].Planes[0][0] != 2 {
		t.Errorf("%d pictures, %v", len(pictures), err)
	}
	for _, p := range pictures {
		p.Done()
	}
	if _, err := c.Decode(6, data); err != nil {
		t.Fatal(err)
	}
	late(3) // which nobody takes
	c.Close()
	late(3)
	f.isFree(t)
}

// phone makes the test one of an iPhone.
func phone(t *testing.T) {
	onPhone = true
	t.Cleanup(func() { onPhone = false })
}

// vp9Clip is a VP9 track of WebM, which does not say its profile, and its packets.
func vp9Clip(t *testing.T) (media.Track, []media.Packet) {
	t.Helper()
	f, err := os.Open("../../../video/testdata/ramp-vp9-opus.webm")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := container.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	tracks := d.Tracks()
	track := tracks[slices.IndexFunc(tracks, func(t media.Track) bool { return t.Codec == media.VP9 })]
	var ps []media.Packet
	for {
		p, err := d.ReadPacket()
		if err != nil {
			return track, ps
		}
		if p.Track == track.ID {
			ps = append(ps, p)
		}
	}
}

// The chip of an iPhone decodes VP9, with the box that the key frame gives, and a Mac
// leaves it to Tela.
func TestVP9(t *testing.T) {
	track, ps := vp9Clip(t)
	want := "video: this computer has no decoder for VP9"
	if err := driver(&fake{}).Platform().Supports(track); fmt.Sprint(err) != want {
		t.Errorf("on a Mac: %v\nwant %s", err, want)
	}
	phone(t)
	f := &fake{}
	d := newDecoder(t, f, track)
	for range 2 {
		frames := decodeAll(t, d, ps)
		if frames[0].Width != track.Width || frames[0].Height != track.Height || frames[0].BitDepth != 8 {
			t.Errorf("%dx%d in %d bits", frames[0].Width, frames[0].Height, frames[0].BitDepth)
		}
		if got := times(frames); !slices.Equal(got, shown(ps)) {
			t.Errorf("the times %v, want %v", got, shown(ps))
		}
		d.Reset()
	}
	d.Close()
	f.isFree(t)
	if s := f.streams[len(f.streams)-1]; len(s.Box) != 12 || s.Box[4] != 0 || s.BitDepth != 8 {
		t.Errorf("the box %x, %d bits", s.Box, s.BitDepth)
	}
	f = &fake{noChip: true}
	want = "video: this computer has no hardware decoder for VP9"
	if err := driver(f).Platform().Supports(track); fmt.Sprint(err) != want || !errors.Is(err, media.ErrUnsupported) {
		t.Errorf("%v\nwant %s", err, want)
	}
	f.isFree(t)
}

// A key frame of profile 2: 10 bits, BT.2020, full range.
func TestVP9TenBits(t *testing.T) {
	phone(t)
	head := []byte{0b10_01_0_0_0_0, 0x49, 0x83, 0x42, 0b0_101_1_000}
	f := &fake{}
	d := newDecoder(t, f, media.Track{Codec: media.VP9, Width: 192, Height: 108})
	frames := decodeAll(t, d, []media.Packet{{Key: true, Data: head}})
	if len(frames) != 1 || frames[0].BitDepth != 10 || !frames[0].FullRange || frames[0].Matrix != media.MatrixBT2020 {
		t.Errorf("%+v", frames)
	}
	if box := f.streams[len(f.streams)-1].Box; box[4] != 2 || box[5] != 10 {
		t.Errorf("the box %x", box)
	}
	times(frames)
	d.Close()
	f.isFree(t)
	s := sysdec.Stream{Params: nal.Params{Width: 1920, Height: 1080}, Codec: media.VP9}
	if s, err := boxed(s, head); err != nil || s.Box[5] != 40 {
		t.Errorf("the box %x, %v", s.Box, err)
	}
}

func TestAV1(t *testing.T) {
	phone(t)
	for _, c := range []struct {
		box  []byte
		want string // "" for one that it decodes
	}{
		{[]byte{0x81, 0, 0x0c, 0}, ""},
		{[]byte{0x81, 0, 0x4c, 0}, ""},
		{nil, "video: the file does not say the parameters of its AV1 track"},
		{[]byte{0x81, 0, 0, 0}, "video: this computer has no decoder for AV1 but in 4:2:0 of 8 or 10 bits"},
		{[]byte{0x81, 0, 0x6c, 0}, "video: this computer has no decoder for AV1 but in 4:2:0 of 8 or 10 bits"},
	} {
		f := &fake{}
		err := driver(f).Platform().Supports(media.Track{Codec: media.AV1, Width: 8, Height: 8, CodecPrivate: c.box})
		if c.want == "" && err != nil || c.want != "" && fmt.Sprint(err) != c.want {
			t.Errorf("%x: %v\nwant %s", c.box, err, c.want)
		}
		f.isFree(t)
	}
}

// An iPhone takes the session of an app in the background for as long as it wants, and may
// say only that it failed. On a Mac that is a failure like others.
func TestBackground(t *testing.T) {
	track, ps := clip(t)
	for _, on := range []bool{false, true} {
		t.Run(fmt.Sprintf("phone %v", on), func(t *testing.T) {
			if on {
				phone(t)
			}
			f := &fake{}
			d := newDecoder(t, f, track)
			times(decodeAll(t, d, ps))
			d.Reset()
			f.fail = map[int]int32{f.packets + 1: sessionFailed}
			_, err := d.Decode(ps[0])
			if err == nil {
				_, err = d.Flush()
			}
			f.noOpen = sessionFailed
			lost := 0
			for ; lost < 1000 && errors.Is(err, media.ErrLost); lost++ {
				d.Reset()
				_, err = d.Decode(ps[0])
			}
			if (lost == 1000) != on {
				t.Errorf("it is asked for %d times: %v", lost, err)
			}
			d.Close()
			f.isFree(t)
		})
	}
}
