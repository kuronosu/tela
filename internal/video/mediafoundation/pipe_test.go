package mediafoundation

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/mfapi"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/planes"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

func hr(r mfapi.HRESULT) error { return r.Check("a call") }

// fake is a transform that gives each packet back: a picture whose bytes are the last
// one of the packet, or its bytes as sound.
type fake struct {
	f      format
	busy   bool           // it takes a packet only after it was asked for an output
	delay  int            // how many outputs it keeps until the drain
	change map[int]format // the format of the packets from one on
	empty  int            // how many times it says that there is an output and gives none
	zero   bool           // the first output after a choose has no time
	broken map[string]error

	pitch, top int // of the memory of the outputs, if they say it

	given    int
	has      []*fakeOutput
	next     *format // a change that was told, until choose
	draining bool
	asked    bool // for an output, since the last packet
	live     int  // outputs that were not freed
	restarts int
	closed   int
}

type fakeOutput struct {
	of   *fake
	f    format
	time int64
	mem  []byte
}

func (o *fakeOutput) at() (int64, error) { return o.time, o.of.broken["at"] }
func (o *fakeOutput) lock() ([]byte, int, int, error) {
	return o.mem, o.of.pitch, o.of.top, o.of.broken["lock"]
}
func (o *fakeOutput) free() { o.of.live-- }

func (f *fake) give(data []byte, at int64) error {
	if err := f.broken["give"]; err != nil {
		return err
	}
	if f.busy && !f.asked {
		return hr(mfapi.ENotAccepting)
	}
	f.asked = false
	g := f.f
	if n, ok := f.change[f.given]; ok {
		g = n
	} else if len(f.has) > 0 {
		g = f.has[len(f.has)-1].f
	} else if f.next != nil {
		g = *f.next
	}
	f.given++
	mem := slices.Clone(data)
	if g.depth > 0 {
		stride := f.pitch
		if stride == 0 {
			stride = g.stride
		}
		mem = make([]byte, f.top+stride*g.height*3/2)
		for i := range mem {
			mem[i] = data[len(data)-1]
		}
	}
	f.has = append(f.has, &fakeOutput{f, g, at, mem})
	return nil
}

func (f *fake) take() (output, error) {
	if err := f.broken["take"]; err != nil {
		return nil, err
	}
	f.asked = true
	if len(f.has) == 0 || !f.draining && len(f.has) <= f.delay {
		return nil, hr(mfapi.ENeedMoreInput)
	}
	if f.empty > 0 {
		f.empty--
		return nil, nil
	}
	if o := f.has[0]; o.f != f.f {
		f.next = &o.f
		return nil, hr(mfapi.EStreamChange)
	}
	o := f.has[0]
	f.has = f.has[1:]
	f.live++
	return o, nil
}

func (f *fake) choose() error {
	if err := f.broken["choose"]; err != nil {
		return err
	}
	if f.next != nil {
		f.f, f.next = *f.next, nil
	}
	if f.zero {
		f.has[0].time = 0
	}
	return nil
}

func (f *fake) format() format { return f.f }
func (f *fake) drain() error   { f.draining = true; return f.broken["drain"] }
func (f *fake) restart() error {
	f.has, f.next, f.draining = nil, nil, false
	f.restarts++
	return f.broken["restart"]
}
func (f *fake) close() { f.closed++ }

// done fails if the fake was left with something of its own out, or open.
func (f *fake) done(t *testing.T) {
	t.Helper()
	if f.live != 0 || f.closed != 1 {
		t.Errorf("%d outputs were not freed, closed %d times", f.live, f.closed)
	}
}

func nv12(width, height int) format {
	return format{depth: 8, width: width, height: height, stride: width}
}

// params is of a picture of 30x14 in a memory of 32x16.
var params = nal.Params{Width: 30, Height: 14, BitDepth: 8, Chroma: 1, LengthSize: 4}

func stream(codec media.Codec) sysdec.Stream { return sysdec.Stream{Params: params, Codec: codec} }

// decode gives n packets and drains, and returns the times and the first bytes.
func decode(t *testing.T, v *video, n int) (at []int64, first []byte, all []sysdec.Picture) {
	t.Helper()
	take := func(ps []sysdec.Picture, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			at, first, all = append(at, p.At), append(first, p.Planes[0][0]), append(all, p)
		}
	}
	for i := range n {
		take(v.Decode(int64(100+i), []byte{0, 0, 1, byte(i + 1)}))
	}
	take(v.Flush())
	return at, first, all
}

// Every packet gives its picture, whatever the transform asks for on the way.
func TestProtocol(t *testing.T) {
	big := format{depth: 8, width: 64, height: 32, stride: 80, visible: area{2, 4, 40, 20}}
	for name, f := range map[string]*fake{
		"simple":       {},
		"delayed":      {delay: 5},
		"busy":         {delay: 3, busy: true},
		"nothing":      {empty: 5},
		"first change": {f: nv12(30, 14), change: map[int]format{0: nv12(32, 16)}},
		"change":       {delay: 4, change: map[int]format{6: big}},
		"busy change":  {delay: 2, busy: true, change: map[int]format{3: big, 7: nv12(32, 16)}},
	} {
		t.Run(name, func(t *testing.T) {
			if f.f == (format{}) {
				f.f = nv12(32, 16)
			}
			v := &video{t: f, stream: stream(media.HEVC)}
			for range 2 { // it goes on after the end
				f.given = 0
				at, first, all := decode(t, v, 10)
				if len(at) != 10 {
					t.Fatalf("the times %v", at)
				}
				for i := range at {
					if at[i] != int64(100+i) || first[i] != byte(i+1) {
						t.Errorf("the picture %d is that of %d, with %d", i, at[i], first[i])
					}
					w, h := 30, 14
					if g, ok := f.change[6]; ok && i >= 6 || name == "busy change" && i >= 3 && i < 7 {
						g = big
						w, h = g.visible.width, g.visible.height
					}
					if all[i].Width != w || all[i].Height != h {
						t.Errorf("the picture %d is of %dx%d, want %dx%d", i, all[i].Width, all[i].Height, w, h)
					}
				}
				for _, p := range all {
					p.Done()
				}
				f.f = nv12(32, 16)
			}
			v.Close()
			f.done(t)
			if f.restarts != 2 {
				t.Errorf("%d restarts, want one for each end", f.restarts)
			}
		})
	}
}

// The decoder of VP8 loses the time of the first picture of a size. It and that of VP9 give
// each picture at once, so that one that does not come is a failure, unless it is hidden.
func TestAtOnce(t *testing.T) {
	const start = 1 << 40
	for _, c := range []struct {
		codec         media.Codec
		shown, hidden byte // the first byte of a frame
		keeps         bool
	}{{media.VP8, 0x10, 0, false}, {media.VP9, 0x82, 0x80, false}, {media.AV1, 0x32, 0x32, true}} {
		f := &fake{f: nv12(30, 14), change: map[int]format{0: nv12(32, 16)}, zero: c.codec == media.VP8}
		v := &video{t: f, stream: stream(c.codec)}
		for i := range int64(3) {
			ps, err := v.Decode(start+i, []byte{c.shown, 0, 1})
			if err != nil || len(ps) != 1 || ps[0].At != start+i {
				t.Errorf("%v: the packet %d: %+v, %v", c.codec, i, ps, err)
			}
		}
		f.delay = 9
		if ps, err := v.Decode(start+3, []byte{c.hidden, 0, 1}); err != nil || len(ps) != 0 {
			t.Errorf("%v: a hidden frame: %+v, %v", c.codec, ps, err)
		}
		if _, err := v.Decode(start+4, []byte{c.shown, 0, 1}); (err == nil) != c.keeps {
			t.Errorf("%v: no picture: %v", c.codec, err)
		}
		v.Close()
		f.done(t)
	}
}

// An error of any call comes out, with nothing left out of the transform.
func TestFailures(t *testing.T) {
	bad := errors.New("broken")
	for _, call := range []string{"give", "take", "at", "lock", "choose", "drain", "restart"} {
		f := &fake{f: nv12(32, 16), broken: map[string]error{call: bad}, change: map[int]format{1: nv12(64, 32)}}
		v := &video{t: f, stream: stream(media.H264)}
		var err error
		for i := range 3 {
			if _, err = v.Decode(int64(i), []byte{1}); err != nil {
				break
			}
		}
		if err == nil {
			_, err = v.Flush()
		}
		if !errors.Is(err, bad) {
			t.Errorf("%s: %v", call, err)
		}
		v.Close()
		f.done(t)
	}
	// One that does nothing for ever is broken.
	f := &fake{f: nv12(32, 16), empty: math.MaxInt}
	if _, err := (&video{t: f}).Decode(0, []byte{1}); err != errStuck {
		t.Errorf("no output for ever: %v", err)
	}
	f = &fake{f: nv12(32, 16), broken: map[string]error{"give": hr(mfapi.ENotAccepting)}}
	if _, err := (&video{t: f}).Decode(0, []byte{1}); err != errStuck {
		t.Errorf("no input for ever: %v", err)
	}
}

func TestPicture(t *testing.T) {
	crop := area{0, 0, 30, 14}
	for _, c := range []struct {
		name            string
		f               format
		mem, pitch, top int
		want            string // the error
		y, u            int    // where the first samples are
		size            [2]int
	}{
		{"packed", nv12(32, 16), 32 * 24, 0, 0, "", 0, 32 * 16, [2]int{30, 14}},
		{"no stride", format{depth: 8, width: 32, height: 16}, 32 * 24, 0, 0, "", 0, 32 * 16, [2]int{30, 14}},
		{"no stride of 10 bits", format{depth: 10, width: 32, height: 16}, 64 * 24, 0, 0, "", 0, 64 * 16, [2]int{30, 14}},
		{"its pitch", nv12(32, 16), 48*24 + 5, 48, 5, "", 5, 5 + 48*16, [2]int{30, 14}},
		{"visible", format{8, 32, 16, 32, area{4, 2, 20, 10}, 0, 0}, 32 * 24, 0, 0, "", 2*32 + 4, 17*32 + 4, [2]int{20, 10}},
		{"visible of 10 bits", format{10, 32, 16, 64, area{4, 2, 20, 10}, 0, 0}, 64 * 24, 0, 0, "", 2*64 + 8, 17*64 + 8, [2]int{20, 10}},
		{"visible outside", format{8, 32, 16, 32, area{4, 2, 30, 10}, 0, 0}, 32 * 24, 0, 0, "visible", 0, 0, [2]int{}},
		{"short", nv12(32, 16), 32*24 - 40, 0, 0, "memory", 0, 0, [2]int{}},
		{"no chroma", nv12(32, 16), 32 * 15, 0, 0, "memory", 0, 0, [2]int{}},
		{"from the bottom", nv12(32, 16), 32 * 24, -32, 32 * 15, "memory", 0, 0, [2]int{}},
	} {
		mem := make([]byte, c.mem)
		if c.want == "" {
			mem[c.y], mem[c.u], mem[c.u+c.f.depth/10+1] = 200, 201, 202
			if c.f.depth > 8 {
				mem[c.y], mem[c.y+1] = 0, 200
				mem[c.u], mem[c.u+1] = 0, 201
				mem[c.u+2], mem[c.u+3] = 0, 202
			}
		}
		raw, shown, err := c.f.picture(mem, c.pitch, c.top, crop)
		var m media.Frame
		m.Width, m.Height = shown.width, shown.height
		if err == nil && !raw.Copy(&m, new(planes.Pool)) {
			err = errSmall
		}
		if c.want != "" {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		got := [3]int{int(m.Planes[0][0]), int(m.Planes[1][0]), int(m.Planes[2][0])}
		if c.f.depth > 8 {
			for i, p := range m.Planes {
				got[i] = int(binary.LittleEndian.Uint16(p) >> 2)
			}
		}
		if got != [3]int{200, 201, 202} || [2]int{m.Width, m.Height} != c.size {
			t.Errorf("%s: %v of %dx%d", c.name, got, m.Width, m.Height)
		}
	}
}

// The visible part that the format does not say is that of the file, for pictures of
// its size.
func TestCrop(t *testing.T) {
	v := &video{stream: stream(media.H264)}
	for f, want := range map[format]area{
		nv12(32, 16):   {0, 0, 30, 14},
		nv12(30, 14):   {0, 0, 30, 14}, // it was cropped
		nv12(128, 16):  {0, 0, 128, 16},
		nv12(1920, 14): {0, 0, 1920, 14},
	} {
		if got := v.crop(f); got != want {
			t.Errorf("%dx%d: %v, want %v", f.width, f.height, got, want)
		}
	}
}

func TestSoundProtocol(t *testing.T) {
	f := &fake{f: format{rate: 24000, channels: 1}, delay: 2, busy: true, empty: 1,
		change: map[int]format{0: {rate: 48000, channels: 2}}}
	open := newSound(func(p aac.Params) (transform, error) { return f, nil })
	c, err := open(aac.Params{})
	if err != nil {
		t.Fatal(err)
	}
	var got []float32
	for i := range 6 {
		b := binary.LittleEndian.AppendUint32(nil, math.Float32bits(float32(i)))
		out, err := c.Decode(append(b, 9)) // a byte that is no sample
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, out...)
	}
	if rate, channels := c.Format(); rate != 48000 || channels != 2 {
		t.Errorf("%d channels at %d Hz", channels, rate)
	}
	out, err := c.Flush()
	if got = append(got, out...); err != nil || !slices.Equal(got, []float32{0, 1, 2, 3, 4, 5}) {
		t.Errorf("%v, %v", got, err)
	}
	c.Reset()
	c.Close()
	f.done(t)
	if f.restarts != 2 {
		t.Errorf("%d restarts", f.restarts)
	}
}

// What there is no decoder for says what to do.
func TestRefusals(t *testing.T) {
	missing, none := mfapi.ErrMissing, hr(mfapi.ECodecNotFound)
	for _, c := range []struct {
		codec media.Codec
		err   error
		want  string
	}{
		{media.HEVC, none, "HEVC Video Extensions"},
		{media.VP8, none, "VP9 Video Extensions"},
		{media.VP9, none, "VP9 Video Extensions"},
		{media.AV1, none, "AV1 Video Extension"},
		{media.HEVC, missing, "Media Feature Pack"},
		{media.VP9, missing, "Media Feature Pack"},
		{media.H264, none, "Media Feature Pack"},
		{media.H264, missing, "Media Feature Pack"},
		{media.AAC, missing, "Media Feature Pack"},
		{media.AAC, fmt.Errorf("%w: %w", mfapi.ErrRefused, none), "does not start"},
		{media.H264, hr(mfapi.EInvalidMediaType), ""},
	} {
		err := refusal(c.codec, c.err)
		if c.want == "" {
			if err != c.err {
				t.Errorf("%v, %v: %v", c.codec, c.err, err)
			}
			continue
		}
		if !errors.Is(err, media.ErrUnsupported) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v, %v: %v", c.codec, c.err, err)
		}
	}
	d := newVideo(func(sysdec.Stream) (transform, error) { t.Error("it was asked for"); return nil, missing })
	s := stream(media.H264)
	s.BitDepth = 10
	if _, err := d.Open(s); !errors.Is(err, media.ErrUnsupported) {
		t.Errorf("H.264 of 10 bits: %v", err)
	}
	s = stream(media.VP9)
	s.Height = 16386
	if _, err := d.Open(s); !errors.Is(err, media.ErrUnsupported) {
		t.Errorf("VP9 of 16386 rows: %v", err)
	}
}
