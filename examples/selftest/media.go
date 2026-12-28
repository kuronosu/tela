package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/video"
)

// The clips are 2 s of 320x180 at 30 frames a second, with a key frame every
// 10, made with ffmpeg 9.1 from four quarters of flat color that change places
// after the first second:
//
//	ffmpeg -f lavfi -i "color=black:s=320x180:r=30:d=2,format=rgb24,
//	    drawbox=0:0:160:90:0xc82828:fill:enable='lt(t,1)', (and so on, 8 boxes)"
//	  -vf scale=out_color_matrix=bt709:out_range=tv,format=yuv420p -g 10
//	  -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv
//
// with libx264 (and a silent AAC track, -f lavfi -i anullsrc), libx265 (8 bits,
// and yuv420p10le), libvpx (with smpte170m in place of bt709, which is VP8's),
// libvpx-vp9 and libsvtav1. quarters.webp is a still of 64x64 by
// libwebp -lossless 1. The other pictures are made here.
//
//go:embed testdata/media
var mediaFiles embed.FS

// The colors of the four quarters of a picture: top left, top right, bottom
// left and bottom right. The first second of a clip has colorsA, the second
// colorsB.
var (
	colorsA = [4]color.RGBA{rgb(0xc82828), rgb(0x28aa3c), rgb(0x283cd2), rgb(0xc8c8c8)}
	colorsB = [4]color.RGBA{colorsA[1], colorsA[2], colorsA[3], colorsA[0]}
)

// quarters waits until the centers of the four quarters of an element have
// these colors, which a decoder or a JPEG may miss by a little.
func (t *T) quarters(spec string, want [4]color.RGBA) {
	b := t.box(spec)
	var got [4]color.RGBA
	for end := time.Now().Add(t.atMost(3 * time.Second)); ; time.Sleep(10 * time.Millisecond) {
		ok := true
		for i := range got {
			got[i] = t.pixel(b.X+b.W*(0.25+0.5*float32(i%2)), b.Y+b.H*(0.25+0.5*float32(i/2)))
			ok = ok && near(got[i], want[i], 10)
		}
		if ok {
			return
		}
		if time.Now().After(end) {
			t.errorf("the quarters of %s are %s %s %s %s, want %s %s %s %s", spec,
				hex(got[0]), hex(got[1]), hex(got[2]), hex(got[3]), hex(want[0]), hex(want[1]), hex(want[2]), hex(want[3]))
			return
		}
	}
}

// count counts the pixels that ok takes, of the part of an element below from,
// a part of its height.
func (t *T) count(spec string, from float32, ok func(color.RGBA) bool) (n int) {
	b := t.box(spec)
	t.ui(func(h *core.Host) {
		img := h.FramePixels(h.Window())
		if img == nil {
			return
		}
		s := float32(h.Window().Metrics().Scale)
		for y := int((b.Y + b.H*from) * s); y < int((b.Y+b.H)*s); y++ {
			for x := int(b.X * s); x < int((b.X+b.W)*s); x++ {
				if ok(img.RGBAAt(x, y)) {
					n++
				}
			}
		}
	})
	return n
}

// picture is an image whose colors at gives.
func picture(w, h int, at func(x, y int) color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, at(x, y))
		}
	}
	return img
}

func quartered(c [4]color.RGBA) *image.RGBA {
	return picture(64, 64, func(x, y int) color.RGBA { return c[x/32+2*(y/32)] })
}

func encoded(encode func(io.Writer) error) []byte {
	var b bytes.Buffer
	if err := encode(&b); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// turnedJPEG is a JPEG of 64x32, red at its left and blue at its right, whose
// Exif data says to turn it 90° clockwise: upright it is 32x64, red at the top.
func turnedJPEG() []byte {
	stored := picture(64, 32, func(x, _ int) color.RGBA { return colorsA[2*(x/32)] })
	data := encoded(func(w io.Writer) error { return jpeg.Encode(w, stored, &jpeg.Options{Quality: 95}) })
	// An APP1 segment with one tag, Orientation (0x0112), of value 6.
	const exif = "\xff\xe1\x00\x22Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01" +
		"\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"
	return slices.Concat(data[:2], []byte(exif), data[2:])
}

// showsImage shows the bytes of an image and looks at its colors.
func showsImage(data func() []byte, want [4]color.RGBA) func(*T) {
	return func(t *T) {
		t.show(Div(Class("p-4 bg-white"), Img(SrcBytes(data()), TestID("img"), Class("w-[128px] h-[128px]"), Alt("Quarters"))))
		t.quarters("#img", want)
	}
}

const drawing = `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100" viewBox="0 0 200 100">
<defs><linearGradient id="g"><stop offset="0" stop-color="#ff0000"/><stop offset="1" stop-color="#0000ff"/></linearGradient></defs>
<rect width="200" height="50" fill="url(#g)"/>
<text x="6" y="88" font-size="40" fill="#000000">Tela SVG</text>
</svg>`

var imageChecks = []check{
	{name: "a PNG from bytes", run: showsImage(func() []byte {
		return encoded(func(w io.Writer) error { return png.Encode(w, quartered(colorsA)) })
	}, colorsA)},
	{name: "a GIF from bytes", run: showsImage(func() []byte {
		img := image.NewPaletted(image.Rect(0, 0, 64, 64), color.Palette{colorsA[0], colorsA[1], colorsA[2], colorsA[3]})
		for i := range img.Pix {
			img.Pix[i] = uint8(i%64/32 + 2*(i/64/32))
		}
		return encoded(func(w io.Writer) error { return gif.Encode(w, img, nil) })
	}, colorsA)},
	{name: "a WebP from bytes", run: showsImage(func() []byte {
		data, err := fs.ReadFile(mediaFiles, "testdata/media/quarters.webp")
		if err != nil {
			panic(err)
		}
		return data
	}, [4]color.RGBA{colorsA[0], colorsA[1], colorsA[2], rgb(0xe6c828)})},
	{name: "a JPEG is turned by its Exif", run: func(t *T) {
		t.show(Div(Class("p-4 bg-white"), Img(SrcBytes(turnedJPEG()), TestID("img"), Class("w-[64px]"), Alt("Photo"))))
		about(t, "the height", t.box("#img").H, 128)
		t.quarters("#img", [4]color.RGBA{colorsA[0], colorsA[0], colorsA[2], colorsA[2]})
	}},
	{name: "an SVG with a gradient and text", run: func(t *T) {
		t.show(Div(Class("p-4 bg-white"), Img(SrcBytes([]byte(drawing)), TestID("svg"), Class("w-[200px] h-[100px]"), Alt("Drawing"))))
		t.paintedNear("#svg", 0.01, 0.25, rgb(0xff0000), 8)
		t.paintedNear("#svg", 0.5, 0.25, rgb(0x800080), 8)
		t.paintedNear("#svg", 0.99, 0.25, rgb(0x0000ff), 8)
		letters := t.count("#svg", 0.5, func(c color.RGBA) bool { return near(c, rgb(0x000000), 64) })
		all := t.count("#svg", 0.5, func(color.RGBA) bool { return true })
		if letters < all/20 || letters > all/2 {
			t.errorf("%d of %d pixels under the gradient are black, want those of the letters", letters, all)
		}
	}},
	{name: "a Lucide icon", run: func(t *T) {
		t.show(Div(Class("p-4 bg-white"), Div(TestID("icon"), Class("w-24 h-24"), Icon(icons.CircleCheck, Class("size-24 text-[#ff0000]")))))
		red := t.count("#icon", 0, func(c color.RGBA) bool { return near(c, rgb(0xff0000), 8) })
		if red < 1000 {
			t.errorf("%d pixels of the icon have the color of the text, want its strokes", red)
		}
		t.painted("#icon", 0.05, 0.05, rgb(0xffffff))
	}},
	{name: "object-cover and object-contain", run: func(t *T) {
		bands := colorsA
		img := picture(200, 100, func(x, _ int) color.RGBA { return bands[x/50] })
		t.show(Div(Class("flex gap-4 p-4 bg-white"),
			Img(Src(img), TestID("cover"), Class("w-[100px] h-[100px] object-cover"), Alt("Cover")),
			Img(Src(img), TestID("contain"), Class("w-[100px] h-[100px] object-contain"), Alt("Contain"))))
		// Cover keeps the two bands of the middle, the whole height.
		t.painted("#cover", 0.1, 0.05, bands[1])
		t.painted("#cover", 0.9, 0.95, bands[2])
		t.painted("#contain", 0.1, 0.5, bands[0])
		t.painted("#contain", 0.9, 0.5, bands[3])
		t.painted("#contain", 0.5, 0.1, rgb(0xffffff))
	}},
}

var textureChecks = []check{
	{name: "a texture shows the app's frames", run: func(t *T) {
		var tex *tela.Texture
		t.show(tela.C(func() tela.Node {
			tex = tela.UseTexture()
			return Div(Class("p-4"), Texture(tex, TestID("tex"), Class("w-[128px] h-[128px]")))
		}))
		var released atomic.Bool
		t.must("SubmitImage", tex.SubmitImage(quartered(colorsA), func() { released.Store(true) }))
		t.quarters("#tex", colorsA)
		t.must("SubmitImage", tex.SubmitImage(quartered(colorsB), nil))
		t.quarters("#tex", colorsB)
		t.wait("the first frame is given back", released.Load)
	}},
	{name: "a texture keeps the window's pace", run: func(t *T) {
		// What spins makes the window draw at its own pace, which is that of the
		// display only where the computer has the time.
		const frames = 60
		var tex *tela.Texture
		start := make(chan struct{})
		done := make(chan []tela.FrameTime, 1)
		t.show(tela.C(func() tela.Node {
			own := tela.UseTexture()
			tex = own
			tela.UseGo(func(ctx context.Context) {
				select {
				case <-start:
				case <-ctx.Done():
					return
				}
				var times []tela.FrameTime
				for i := range frames + 1 {
					at, err := own.NextFrame(ctx)
					if err != nil {
						return
					}
					times = append(times, at)
					c := colorsA
					if i == frames {
						c = colorsB
					}
					own.SubmitImage(quartered(c), nil)
				}
				done <- times
			}, tela.Once)
			return Div(Class("p-4"), Texture(own, TestID("tex"), Class("w-[128px] h-[128px]")),
				Div(Class("w-4 h-4 bg-[#ff0000] animate-spin")))
		}))
		before := t.presents()
		close(start)
		var times []tela.FrameTime
		t.waitFor("the frames of NextFrame", 8*time.Second, func() bool {
			select {
			case times = <-done:
				return true
			default:
				return false
			}
		})
		drawn := t.presents() - before
		fps := frames / times[frames].Time.Sub(times[0].Time).Seconds()
		display := ""
		if refresh := times[frames].Refresh; refresh > 0 {
			hz := 1 / refresh.Seconds()
			display = fmt.Sprintf(" on a display of %.0f", hz)
			if fps > hz*1.2 {
				t.errorf("NextFrame runs faster than the display")
			}
		}
		t.notef("%.0f frames a second%s, in %d frames of the window", fps, display, drawn)
		if drawn > 3*frames {
			t.errorf("NextFrame gives less than one in three frames of the window")
		}
		t.quarters("#tex", colorsB)
		t.wait("every frame is shown", func() bool { return tex.Stats().Shown == frames+1 })
		equal(t, "frames dropped", tex.Stats().Dropped, 0)
	}},
}

// loading reports whether a video still looks for its first frame.
func (t *T) loading() (yes bool) {
	t.ui(func(h *core.Host) {
		for _, p := range h.Tree().Pending(h.Now()) {
			yes = yes || p.Kind == core.PendingAsync && strings.Contains(p.What, "the video ")
		}
	})
	return yes
}

// noDecoder skips the check of a video that this system cannot decode, and
// ends it for any other error.
func (t *T) noDecoder(err error) {
	switch {
	case err == nil:
	case errors.Is(err, video.ErrUnsupported):
		t.skipf("no decoder: %v", err)
	default:
		t.fatalf("%v", err)
	}
}

// plays opens a clip in a player, and plays, pauses, seeks and ends it, looking
// at what is on screen.
func plays(file string) func(*T) {
	return func(t *T) {
		var p *video.Player
		t.show(tela.C(func() tela.Node {
			p = video.UsePlayer(video.FS(mediaFiles, "testdata/media/"+file), video.Muted(true))
			return Div(Class("p-4"), p.View(TestID("video"), Class("w-[320px] bg-black")))
		}))
		stats := func() tela.TextureStats { return p.Texture().Stats() }
		defer func() {
			if t.out == failed {
				st := stats()
				t.notef("%d frames submitted, %d shown, %.2f s long, loading: %t", st.Submitted, st.Shown, p.Duration.Latest(), t.loading())
			}
		}()
		t.waitFor("a first frame or an error", 8*time.Second, func() bool {
			// The load of a video with no frame to show ends too: the duration
			// says that it began.
			return p.Err.Latest() != nil || stats().Shown > 0 || p.Duration.Latest() > 0 && !t.loading() && stats().Submitted == 0
		})
		t.noDecoder(p.Err.Latest())
		if stats().Submitted == 0 {
			t.fatalf("no frame was decoded, and Err is nil")
		}
		t.frame()
		equal(t, "the size", [2]int{p.VideoWidth.Latest(), p.VideoHeight.Latest()}, [2]int{320, 180})
		// The sound tells the duration, and may load after the first frame.
		t.wait("the duration is known", func() bool { return p.Duration.Latest() > 0 })
		if d := p.Duration.Latest(); d < 1.9 || d > 2.1 {
			t.errorf("it lasts %.2f s, want 2", d)
		}
		t.quarters("#video", colorsA)

		shown := stats().Shown
		p.Play()
		// Half a second has 15 frames, and five of them are enough.
		half := min(t.atMost(500*time.Millisecond), 1400*time.Millisecond)
		t.wait("the time advances", func() bool {
			return p.Time() >= half || p.Time() >= 500*time.Millisecond && stats().Shown-shown >= 5
		})
		if n := stats().Shown - shown; n < 5 {
			t.errorf("%d frames are shown in %v of 30 a second", n, p.Time())
		}
		p.Pause()
		t.holds(p.Time)
		equal(t, "paused", p.Paused.Latest(), true)

		p.Seek(1.5)
		t.quarters("#video", colorsB)
		if d := p.Time() - 1500*time.Millisecond; d.Abs() > 100*time.Millisecond {
			t.errorf("after a seek to 1.5 s it is at %v", p.Time())
		}
		p.Seek(0.2)
		t.quarters("#video", colorsA)

		p.Seek(1.6)
		p.Play()
		t.wait("it ends", p.Ended.Latest)
		equal(t, "paused at the end", p.Paused.Latest(), true)
		t.quarters("#video", colorsB)
		t.noDecoder(p.Err.Latest())
	}
}

var videoChecks = []check{
	{name: "H.264 plays", run: plays("h264.mp4")},
	{name: "HEVC plays", run: plays("hevc.mp4")},
	{name: "HEVC 10 bit plays", run: plays("hevc10.mp4")},
	{name: "VP8 plays", run: plays("vp8.webm")},
	{name: "VP9 plays", run: plays("vp9.webm")},
	{name: "AV1 plays", run: plays("av1.mp4")},
}

// mediaChecks are of images, textures and video.
var mediaChecks = slices.Concat(imageChecks, textureChecks, videoChecks)
