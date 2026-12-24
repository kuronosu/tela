package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/player/icons"
	. "github.com/kuronosu/tela/h"
)

// Cover is the cover art: a gradient with a few shapes (only two in the
// small covers of the queue). Class sets its size.
type Cover struct {
	Track *Track
	Small bool
	Class string
}

func (c Cover) Build() tela.Node {
	if len(c.Track.Cover) > 0 { // the picture of the file
		return Img(SrcBytes(c.Track.Cover), AriaHidden(true), Class("aspect-square shrink-0 object-cover", c.Class))
	}
	box := Class("relative aspect-square shrink-0 overflow-hidden bg-linear-to-br", c.Track.Look.From, c.Track.Look.To, c.Class)
	if c.Small {
		return Div(box,
			Div(Class("absolute -top-3 -right-3 size-8 rounded-full bg-white/25")),
			Div(Class("absolute -bottom-4 -left-2 size-9 rounded-full bg-white/10")),
			If(c.Track.Video, Div(Class("absolute inset-0 flex items-center justify-center"),
				Icon(icons.Film, AriaHidden(true), Class("size-5 text-white/90")))),
		)
	}
	return Div(box,
		Div(Class("absolute -top-12 -right-10 size-48 rounded-full bg-white/20")),
		Div(Class("absolute right-10 bottom-10 size-24 rounded-full bg-black/20")),
		Div(Class("absolute -bottom-16 -left-8 size-56 rounded-full bg-white/10")),
		Div(Class("absolute bottom-6 left-6 size-12 rounded-full border-4 border-white/70")),
	)
}

// look is a pair of colors for the gradient of a cover: Tailwind classes for
// the cover in the window, and the same colors for the picture that the system
// shows.
type look struct {
	From, To   string
	FromC, ToC color.RGBA
}

// The colors of the covers: Tailwind's violet-500 and fuchsia-600, and so on.
var looks = []look{
	{"from-violet-500", "to-fuchsia-600", rgb(0x8b5cf6), rgb(0xc026d3)},
	{"from-sky-400", "to-indigo-600", rgb(0x38bdf8), rgb(0x4f46e5)},
	{"from-teal-400", "to-emerald-700", rgb(0x2dd4bf), rgb(0x047857)},
	{"from-amber-400", "to-rose-600", rgb(0xfbbf24), rgb(0xe11d48)},
	{"from-rose-400", "to-purple-700", rgb(0xfb7185), rgb(0x7e22ce)},
	{"from-cyan-400", "to-slate-700", rgb(0x22d3ee), rgb(0x334155)},
}

func rgb(c uint32) color.RGBA { return color.RGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255} }

// Artwork is the picture that the system's media controls show: the file's
// cover, else the gradient of the cover art, drawn as a PNG.
func (t *Track) Artwork() []byte {
	if len(t.Cover) > 0 {
		return t.Cover // audio.MediaSession leaves out a type it cannot show
	}
	t.artOnce.Do(func() {
		const n = 256
		img := image.NewRGBA(image.Rect(0, 0, n, n))
		for y := range n {
			for x := range n {
				f := float64(x+y) / (2 * n)
				img.SetRGBA(x, y, mix(t.Look.FromC, t.Look.ToC, f))
			}
		}
		var b bytes.Buffer
		if png.Encode(&b, img) == nil {
			t.art = b.Bytes()
		}
	})
	return t.art
}

func mix(a, b color.RGBA, f float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*f + .5) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255}
}
