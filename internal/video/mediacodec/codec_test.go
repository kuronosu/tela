package mediacodec

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// fake is a device whose codecs keep some packets, give them out in the order
// of their times, and have few buffers.
type fake struct {
	open_, made, flushes int
	names                []string // that were asked for
	noOpen               error
	dies                 bool        // the codec for a type fails at its packets
	fail                 map[int]int // what the nth packet fails with
	silent               bool
	packets              int
	first                []byte // the packet after a start or a flush
	held                 int    // the output buffers that are not released
}

func (f *fake) open(name, mime string, _ []field) (device, error) {
	if f.noOpen != nil {
		return nil, f.noOpen
	}
	f.names = append(f.names, name)
	f.open_++
	f.made++
	if name == "" {
		name = "c2.vendor.decoder"
	}
	return &fakeDevice{f: f, id: name, fresh: true}, nil
}

type fakeDevice struct {
	f     *fake
	id    string
	fresh bool
	told  bool // of the format
	ended bool
	at    []int64
}

func (d *fakeDevice) name() string { return d.id }

func (d *fakeDevice) input(time.Duration) (int, []byte, error) {
	if d.f.silent || len(d.at) > 5 || d.ended {
		return -1, nil, nil
	}
	return 0, make([]byte, 1<<20), nil
}

func (d *fakeDevice) queue(_, n int, at int64, flags uint32) error {
	if flags&flagEnd != 0 {
		d.ended = true
		return nil
	}
	d.f.packets++
	if d.f.dies && d.id == "c2.vendor.decoder" {
		return &status{"queue", -10000}
	}
	if code := d.f.fail[d.f.packets]; code != 0 {
		return &status{"queue", code}
	}
	if d.fresh {
		d.f.first = make([]byte, n)
		d.fresh = false
	}
	d.at = append(d.at, at)
	slices.Sort(d.at)
	return nil
}

func (d *fakeDevice) output(time.Duration) (output, error) {
	if !d.told && len(d.at) > 0 {
		d.told = true
		return output{i: -1, format: true}, nil
	}
	if len(d.at) > 3 || d.ended && len(d.at) > 0 {
		at := d.at[0]
		d.at = d.at[1:]
		d.f.held++
		return output{i: 1, at: at, b: make([]byte, 80*64*3/2)}, nil
	}
	if d.ended {
		d.f.held++
		return output{i: 2, flags: flagEnd}, nil
	}
	return output{i: -1}, nil
}

func (d *fakeDevice) release(int) error { d.f.held--; return nil }

func (d *fakeDevice) layout() layout {
	return layout{width: 80, height: 64, color: semiPlanar, stride: 80, slice: 64, crop: true, right: 63, bottom: 47}
}

func (d *fakeDevice) sound() (int, int, int) { return 44100, 2, 0 }

func (d *fakeDevice) flush() error {
	d.f.flushes++
	d.at, d.ended, d.fresh = nil, false, true
	return nil
}

func (d *fakeDevice) close() { d.f.open_-- }

// clip is an H.264 track with B-frames, and its packets.
func clip(t *testing.T) (media.Track, []media.Packet) {
	t.Helper()
	return clipOf(t, "testdata/h264.mp4")
}

func clipOf(t *testing.T, name string) (media.Track, []media.Packet) {
	t.Helper()
	f, err := os.Open("../../../video/" + name)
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

func decodeAll(d media.Decoder, ps []media.Packet) (at []time.Duration, err error) {
	add := func(frames []media.Frame) {
		for _, f := range frames {
			if f.Width != 64 || f.Height != 48 {
				at = append(at, -1)
			}
			at = append(at, f.PTS)
			f.Done()
		}
	}
	for _, p := range ps {
		frames, err := d.Decode(p)
		add(frames)
		if err != nil {
			return at, err
		}
	}
	frames, err := d.Flush()
	add(frames)
	return at, err
}

func shown(ps []media.Packet) (out []time.Duration) {
	for _, p := range ps {
		out = append(out, p.PTS)
	}
	slices.Sort(out)
	return out
}

func TestDecoder(t *testing.T) {
	track, ps := clip(t)
	f := &fake{}
	d, err := driver(f).Platform().New(track)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if got, err := decodeAll(d, ps); err != nil || !slices.Equal(got, shown(ps)) {
			t.Fatalf("the times %v, %v, want %v", got, err, shown(ps))
		}
		if len(f.first) <= len(ps[0].Data) {
			t.Error("the first packet goes without the parameters")
		}
		d.Reset()
		for _, p := range ps[:5] { // with frames in flight
			if _, err := d.Decode(p); err != nil {
				t.Fatal(err)
			}
		}
		d.Reset()
		if frames, err := d.Decode(ps[1]); len(frames) != 0 || err != nil {
			t.Errorf("after Reset, a packet that is not a key frame: %d frames, %v", len(frames), err)
		}
	}
	d.Close()
	if _, err := d.Decode(ps[0]); err == nil {
		t.Error("Decode after Close")
	}
	if f.open_ != 0 || f.held != 0 || f.made != 1 {
		t.Errorf("%d codecs and %d buffers are left, of %d codecs", f.open_, f.held, f.made)
	}
}

func TestLost(t *testing.T) {
	track, ps := clip(t)
	f := &fake{fail: map[int]int{7: reclaimed}}
	d, err := driver(f).Platform().New(track)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeAll(d, ps); !errors.Is(err, media.ErrLost) {
		t.Fatal(err)
	}
	f.noOpen = &status{"open", insufficient}
	for range 100 {
		d.Reset()
		if _, err := d.Decode(ps[0]); !errors.Is(err, media.ErrLost) {
			t.Fatalf("while there is no codec: %v", err)
		}
	}
	f.noOpen = nil
	d.Reset()
	if got, err := decodeAll(d, ps); err != nil || !slices.Equal(got, shown(ps)) || slices.Contains(f.names, fallbacks[media.H264]) {
		t.Errorf("after it: %v, %v, with %q", got, err, f.names)
	}
	d.Close()
	if f.open_ != 0 {
		t.Errorf("%d codecs are left", f.open_)
	}
}

// A codec that takes the stream and fails at its packets gives way to that of
// software.
func TestFallback(t *testing.T) {
	track, ps := clip(t)
	f := &fake{dies: true}
	d, err := driver(f).Platform().New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for n := 1; ; n++ {
		got, err := decodeAll(d, ps)
		if err == nil {
			if !slices.Equal(got, shown(ps)) || n != 3 {
				t.Errorf("the try %d: %v", n, got)
			}
			return
		}
		if !errors.Is(err, media.ErrLost) || n > 5 {
			t.Fatalf("the try %d: %v", n, err)
		}
		d.Reset()
	}
}

// One that fails with every decoder says that the device does not decode it, and
// not that the file is damaged.
func TestUndecodable(t *testing.T) {
	track, ps := clip(t)
	f := &fake{fail: map[int]int{}}
	for i := range 100 {
		f.fail[i] = -10000
	}
	d, err := driver(f).Platform().New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for n := 1; n <= 10; n++ {
		_, err = d.Decode(ps[0])
		if !errors.Is(err, media.ErrLost) {
			break
		}
		d.Reset()
	}
	if !errors.Is(err, media.ErrUnsupported) || errors.Is(err, media.ErrFormat) || !slices.Contains(f.names, fallbacks[media.H264]) {
		t.Errorf("%v, with %q", err, f.names)
	}
}

func TestStuck(t *testing.T) {
	defer func(d time.Duration) { limit = d }(limit)
	limit = 20 * time.Millisecond
	track, ps := clip(t)
	d, err := driver(&fake{silent: true}).Platform().New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Decode(ps[0]); !errors.Is(err, media.ErrLost) {
		t.Errorf("a codec that does not answer: %v", err)
	}
}

func TestUnsupported(t *testing.T) {
	track, _ := clip(t)
	for _, c := range []struct {
		f     *fake
		track media.Track
		want  string
	}{
		{&fake{noOpen: errNone}, track, "video: this computer has no decoder for H.264 of 64x48 in 8 bits (there is none)"},
		{&fake{}, media.Track{Codec: media.HEVC}, "video: the file does not say the parameters of its H.265 track"},
		{&fake{noOpen: errNone}, media.Track{Codec: media.AV1, Width: 8, Height: 8}, "video: this computer has no decoder for AV1 of 8x8 in 8 bits (there is none)"},
	} {
		if err := driver(c.f).Platform().Supports(c.track); fmt.Sprint(err) != c.want || !errors.Is(err, media.ErrUnsupported) || c.f.open_ != 0 {
			t.Errorf("%v\nwant %s", err, c.want)
		}
	}
	for _, c := range []media.Codec{media.VP8, media.VP9, media.AV1} {
		if err := driver(&fake{}).Platform().Supports(media.Track{Codec: c, Width: 8, Height: 8}); err != nil {
			t.Error(err)
		}
	}
}

// VP9 goes to the codec as it is in the file, and to that of software after it.
func TestVP9(t *testing.T) {
	track, ps := clipOf(t, "vp9/testdata/vp9-160x90.ivf")
	f := &fake{}
	d, err := driver(f).Platform().New(track)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, err := decodeAll(d, ps); err != nil || !slices.Equal(got, shown(ps)) {
			t.Errorf("the times %v, %v, want %v", got, err, shown(ps))
		}
		if len(f.first) != len(ps[0].Data) {
			t.Errorf("the first packet has %d bytes, and %d in the file", len(f.first), len(ps[0].Data))
		}
		d.Reset()
	}
	d.Close()
	f = &fake{dies: true}
	if d, err = driver(f).Platform().New(track); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 10; n++ {
		if _, err = d.Decode(ps[0]); !errors.Is(err, media.ErrLost) {
			break
		}
		d.Reset()
	}
	if err != nil || f.made != 3 || f.names[2] != fallbacks[media.VP9] {
		t.Errorf("%v, after the codecs %q", err, f.names)
	}
	d.Close()
}

// A picture of VP9 between key frames may be larger than them, and what is a little larger
// is a buffer.
func TestSizes(t *testing.T) {
	for _, c := range []struct {
		codec              media.Codec
		w, h, wantW, wantH int
	}{
		{media.VP9, 0, 0, 64, 48},
		{media.VP9, 32, 24, 32, 24},
		{media.VP9, 80, 64, 64, 48},
		{media.H264, 32, 24, 32, 24},
	} {
		f := &fake{}
		v := &video{d: &fakeDevice{f: f}, times: map[int64]int64{0: 1}}
		v.stream.Codec, v.stream.Width, v.stream.Height = c.codec, c.w, c.h
		var out []sysdec.Picture
		if err := v.take(&out, output{b: make([]byte, 80*64*3/2)}); err != nil || len(out) != 1 || out[0].Width != c.wantW || out[0].Height != c.wantH {
			t.Errorf("%v of %dx%d: %+v, %v", c.codec, c.w, c.h, out, err)
		}
	}
}

// A codec may round the times to the millisecond.
func TestRounded(t *testing.T) {
	v := &video{times: map[int64]int64{1000: 1, 34333: 2, 67666: 3, 101000: 4}}
	for _, c := range []struct {
		us, at int64
		ok     bool
	}{{34000, 2, true}, {34000, 0, false}, {67666, 3, true}, {100000, 4, true}, {200000, 0, false}} {
		if at, ok := v.packet(c.us); at != c.at || ok != c.ok {
			t.Errorf("%d: %d, %v", c.us, at, ok)
		}
	}
}

// Every layout gives the same picture.
func TestLayouts(t *testing.T) {
	const w, h, stride, slice = 6, 4, 16, 8
	luma := func(x, y int) byte { return byte(10*y + x) }
	at := func(offset, column, row, sub int) (b []byte) {
		for _, v := range []int{offset, column, row, sub, sub} {
			b = binary.LittleEndian.AppendUint32(b, uint32(v))
		}
		return b
	}
	head := func(depth, bits int) (b []byte) {
		for _, v := range []int{1, 3, 8, 6, depth, bits} {
			b = binary.LittleEndian.AppendUint32(b, uint32(v))
		}
		return b
	}
	image := func(parts ...[]byte) []byte { return append(slices.Concat(parts...), make([]byte, 20)...) }
	const c = stride * slice
	for _, l := range []struct {
		name       string
		l          layout
		u, v, step int // of the chroma: where it is, and from one to the next
		row        int
	}{
		{"NV12", layout{color: semiPlanar}, c, c + 1, 2, stride},
		{"I420", layout{color: planar}, c, c + stride/2*slice/2, 1, stride / 2},
		{"flexible, NV12", layout{color: flexible, image: image(head(8, 8), at(0, 1, stride, 1), at(c, 2, stride, 2), at(c+1, 2, stride, 2))}, c, c + 1, 2, stride},
		{"flexible, NV21", layout{color: flexible, image: image(head(8, 8), at(0, 1, stride, 1), at(c+1, 2, stride, 2), at(c, 2, stride, 2))}, c + 1, c, 2, stride},
		{"flexible, YV12", layout{color: flexible, image: image(head(8, 8), at(0, 1, stride, 1), at(c+stride/2*slice/2, 1, stride/2, 2), at(c, 1, stride/2, 2))}, c + stride/2*slice/2, c, 1, stride / 2},
	} {
		b := make([]byte, c*3/2)
		for y := range h {
			for x := range w {
				b[(y+2)*stride+x+2] = luma(x, y)
				b[l.u+(y/2+1)*l.row+(x/2+1)*l.step] = 100 + luma(x/2, y/2)
				b[l.v+(y/2+1)*l.row+(x/2+1)*l.step] = 200 + luma(x/2, y/2)
			}
		}
		f := l.l
		f.width, f.height, f.stride, f.slice = 8, 6, stride, slice
		f.crop, f.left, f.top, f.right, f.bottom = true, 2, 2, 2+w-1, 2+h-1
		f.standard, f.colorRange = 6, 1
		m := media.Frame{}
		if err := f.picture(&m, b, &planes.Pool{}); err != nil {
			t.Errorf("%s: %v", l.name, err)
			continue
		}
		if m.Width != w || m.Height != h || m.Matrix != media.MatrixBT2020 || !m.FullRange {
			t.Errorf("%s: %dx%d, %v, %v", l.name, m.Width, m.Height, m.Matrix, m.FullRange)
		}
		for y := range h {
			for x := range w {
				got := [3]byte{m.Planes[0][y*m.Stride[0]+x], m.Planes[1][y/2*m.Stride[1]+x/2], m.Planes[2][y/2*m.Stride[2]+x/2]}
				if want := [3]byte{luma(x, y), 100 + luma(x/2, y/2), 200 + luma(x/2, y/2)}; got != want {
					t.Fatalf("%s: the pixel %d,%d is %v, want %v", l.name, x, y, got, want)
				}
			}
		}
	}
	for _, l := range []layout{{color: 0x7fa30c04, width: 8, height: 8}, {color: flexible, width: 8, height: 8}, {color: semiPlanar, width: 80, height: 80}, {color: planar}} {
		if err := l.picture(&media.Frame{}, make([]byte, 96), &planes.Pool{}); err == nil {
			t.Errorf("%+v is understood", l)
		}
	}
}

// The samples of a codec that gives them later, and what it says at the end.
func TestSound(t *testing.T) {
	f := &fake{}
	c, err := openSound(f, aac.Params{Config: []byte{0x12, 0x10}, Rate: 44100, Channels: 2})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		total := 0
		for range 9 {
			s, err := c.Decode([]byte{1})
			if err != nil {
				t.Fatal(err)
			}
			total += len(s)
		}
		s, err := c.Flush()
		if err != nil {
			t.Fatal(err)
		}
		if total += len(s); total != 9*80*64*3/4 {
			t.Errorf("%d samples", total)
		}
		if rate, channels := c.Format(); rate != 44100 || channels != 2 {
			t.Errorf("%d Hz, %d channels", rate, channels)
		}
		_, _ = c.Decode([]byte{1})
		c.Reset()
	}
	c.Close()
	if f.open_ != 0 || f.held != 0 {
		t.Errorf("%d codecs and %d buffers are left", f.open_, f.held)
	}
}
