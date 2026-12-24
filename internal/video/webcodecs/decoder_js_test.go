package webcodecs

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
	_ "github.com/kuronosu/tela/video/codecs"
)

// These tests run in a browser, with the files that TestLiveDecoder serves.

func fetch(t *testing.T, name string) (media.Track, []media.Packet) {
	t.Helper()
	r, err := http.Get(js.Global().Get("location").Get("origin").String() + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	d, err := container.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var track media.Track
	for _, x := range d.Tracks() {
		if x.Kind == media.KindVideo {
			track = x
		}
	}
	var packets []media.Packet
	for {
		p, err := d.ReadPacket()
		if err == io.EOF {
			return track, packets
		}
		if err != nil {
			t.Fatal(err)
		}
		if p.Track == track.ID {
			packets = append(packets, p)
		}
	}
}

// shot is a frame, and its samples without what the strides add.
type shot struct {
	media.Frame
	samples []byte
}

func shots(t *testing.T, d media.Decoder, packets []media.Packet) (out []shot) {
	t.Helper()
	take := func(frames []media.Frame, err error) {
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			s := shot{Frame: f}
			w, h := f.Width, f.Height
			for i, p := range f.Planes {
				if i == 1 {
					w, h = planes.Format{Chroma: f.Chroma}.Size(w, h)
				}
				n := w
				if f.BitDepth > 8 {
					n *= 2
				}
				for y := range h {
					s.samples = append(s.samples, p[y*f.Stride[i]:][:n]...)
				}
			}
			out = append(out, s)
			f.Done()
		}
	}
	for _, p := range packets {
		take(d.Decode(p))
	}
	take(d.Flush())
	return out
}

// The browser's decoders give the frames of Tela's, sample by sample: with a
// Reset between, as a seek and a loop do.
func TestSameFrames(t *testing.T) {
	for _, name := range []string{"vp8.webm", "vp9.webm", "av1.mp4", "av1.ivf"} {
		t.Run(name, func(t *testing.T) {
			track, packets := fetch(t, name)
			media.SetPlatform(nil)
			own, err := media.DecoderFor(track)
			media.SetPlatform(browser{})
			if err != nil {
				t.Fatal(err)
			}
			want := shots(t, own, packets)
			d, err := browser{}.New(track)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			for range 2 {
				got := shots(t, d, packets)
				if len(got) != len(want) || len(got) == 0 {
					t.Fatalf("%d frames, want %d", len(got), len(want))
				}
				for i, g := range got {
					w := want[i]
					if g.Width != w.Width || g.Height != w.Height || g.Chroma != w.Chroma || g.BitDepth != w.BitDepth || g.FullRange != w.FullRange {
						t.Errorf("frame %d: %+v, want %+v", i, g.Frame, w.Frame)
					}
					if late := w.PTS - g.PTS; late < 0 || late >= time.Microsecond {
						t.Errorf("frame %d at %v, want %v", i, g.PTS, w.PTS)
					}
					if !bytes.Equal(g.samples, w.samples) {
						t.Errorf("frame %d has other samples", i)
					}
				}
				d.Reset()
			}
			if n := len(d.(*decoder).free); n == 0 || n > spare {
				t.Errorf("%d buffers kept", n)
			}
		})
	}
}

// ramp fails unless the frames are those of the ramp from the first on.
func ramp(t *testing.T, got []shot, first, n int) {
	t.Helper()
	if len(got) != n {
		t.Fatalf("%d frames, want %d", len(got), n)
	}
	for i, g := range got {
		luma := 16 + 10*(first+i)
		if at := time.Duration(first+i) * 100 * time.Millisecond; g.PTS != at || int(g.samples[0]) < luma-3 || int(g.samples[0]) > luma+3 {
			t.Errorf("frame %d at %v with luma %d, want %v with %d", first+i, g.PTS, g.samples[0], at, luma)
		}
	}
}

// H.264 comes in the order it is shown, though its B-frames are stored in
// another, from its start and from its second key frame.
func TestH264(t *testing.T) {
	track, packets := fetch(t, "h264.mp4")
	if err := (browser{}).Supports(track); err != nil {
		t.Skip(err) // a Chromium without the proprietary codecs
	}
	reordered := false
	for _, p := range packets {
		reordered = reordered || p.PTS != p.DTS
	}
	if !reordered {
		t.Error("the file has no B-frames")
	}
	d, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ramp(t, shots(t, d, packets), 0, 20)
	d.Reset()
	for _, p := range packets[:5] {
		if _, err := d.Decode(p); err != nil {
			t.Fatal(err)
		}
	}
	d.Reset() // with frames on their way
	ramp(t, shots(t, d, packets[10:]), 10, 10)
}

// breaking makes the VideoDecoders of the browser throw at the nth packet,
// with a DOMException of a name, times times.
func breaking(t *testing.T, name string, n, times int) (made func() int) {
	t.Helper()
	g := js.Global()
	class := g.Get("VideoDecoder")
	t.Cleanup(func() { g.Set("VideoDecoder", class); media.SetPlatform(browser{}) })
	g.Call("eval", `(() => {
	const real = window.realDecoder ??= VideoDecoder
	window.made = []
	window.breaking = (name, n, times) => { window.VideoDecoder = class extends real {
		constructor(o) { super(o); this.o = o; this.n = 0; }
		static isConfigSupported(c) { return real.isConfigSupported(c) }
		configure(c) { super.configure(c); made.push(c.hardwareAcceleration) }
		decode(c) {
			if (++this.n == n && times-- > 0) { this.close(); this.o.error(new DOMException("broken by the test", name)); return }
			if (this.state != "closed") super.decode(c)
		}
	} }
})()`)
	g.Call("breaking", name, n, times)
	return func() int { return g.Get("made").Length() }
}

// Tela's decoder takes over from a browser's that fails.
func TestFallback(t *testing.T) {
	track, packets := fetch(t, "vp9.webm")
	breaking(t, "EncodingError", 1, 1)
	d, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ramp(t, shots(t, d, packets), 0, 20)
}

// The browser takes back the decoder of a hidden page, and one of H.264 may
// fail: another one goes on from the next key frame, once for a failure.
func TestLost(t *testing.T) {
	track, packets := fetch(t, "h264.mp4")
	if err := (browser{}).Supports(track); err != nil {
		t.Skip(err)
	}
	for _, name := range []string{"QuotaExceededError", "EncodingError"} {
		made := breaking(t, name, 8, 1)
		d, err := media.DecoderFor(track)
		if err != nil {
			t.Fatal(err)
		}
		lost := 0
		var last time.Duration
		for _, p := range packets {
			frames, err := d.Decode(p)
			if errors.Is(err, media.ErrLost) && strings.Contains(err.Error(), "broken by the test") {
				lost++
			} else if err != nil {
				t.Error(err)
			}
			for _, f := range frames {
				last = f.PTS
				f.Done()
			}
		}
		frames, err := d.Flush()
		if err != nil {
			t.Error(err)
		}
		if n := len(frames); n > 0 {
			last = frames[n-1].PTS
		}
		if lost != 1 || last != 1900*time.Millisecond || made() != 2 {
			t.Errorf("%s: lost %d times, %d decoders, the last frame at %v", name, lost, made(), last)
		}
		d.Close()
	}
}

// Without WebCodecs, as on a page that is not secure, H.264 says why, and
// Tela's decoders play the others.
func TestNoWebCodecs(t *testing.T) {
	g := js.Global()
	class := g.Get("VideoDecoder")
	defer g.Set("VideoDecoder", class)
	g.Set("VideoDecoder", js.Undefined())
	track, _ := fetch(t, "h264.mp4")
	want := "WebCodecs"
	if !g.Get("isSecureContext").Bool() {
		want = "secure page"
	}
	if err := media.Check(track); !errors.Is(err, media.ErrUnsupported) || !strings.Contains(err.Error(), want) {
		t.Errorf("H.264: %v, want %q", err, want)
	}
	track, packets := fetch(t, "vp9.webm")
	d, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ramp(t, shots(t, d, packets), 0, 20)
}
