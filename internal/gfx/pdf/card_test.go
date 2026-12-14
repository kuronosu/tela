package pdf

import (
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// cardScene is a kit-like card: a blurred shadow, a rounded white card
// with a border, a gradient header, text (with its Text, so it can be
// extracted), a translucent badge, a clipped image, a blurred decoration
// (a raster fallback) and a button.
var cardScene = gfxtest.Scene{Name: "card", W: 360, H: 260, Draw: func(b *gfx.Builder) {
	b.FillRect(gfx.RectXYWH(0, 0, 360, 260), gfx.MustParseHex("#f1f5f9"))
	card := gfx.NewRRect(gfx.RectXYWH(30, 24, 300, 210), 16)
	b.DrawShadow(gfx.DrawShadow{RRect: card, Offset: gfx.Pt(0, 10), Blur: 15, Spread: -3, Color: gfx.Black.WithAlpha(0.1)})
	b.DrawShadow(gfx.DrawShadow{RRect: card, Offset: gfx.Pt(0, 4), Blur: 6, Spread: -4, Color: gfx.Black.WithAlpha(0.1)})
	b.FillRRect(card, gfx.White)
	b.StrokePath(card.Inset(0.5).Path(), gfx.StrokeStyle{Width: 1}, gfx.MustParseHex("#e2e8f0"))

	// The header: a gradient under the card's top corners.
	b.PushClipRRect(card)
	b.FillRect(gfx.RectXYWH(30, 24, 300, 64), gfx.LinearGradient{
		Start: gfx.Pt(30, 24), End: gfx.Pt(330, 88), Stops: gfxtest.Stops(gfxtest.Indigo, gfxtest.Fuchsia)})
	// A blurred glow in the header: rasterized.
	b.PushLayer(0.8, gfx.SrcOver, gfx.Blur{StdDev: 8})
	b.FillPath(gfx.CirclePath(gfx.Pt(290, 40), 26), gfx.NonZero, gfxtest.Amber)
	b.PopLayer()
	b.PopClip()

	text := func(s string, size, x, y float32, p gfx.Paint) {
		run := gfxtest.FontA.Run(s, size, x, y, p)
		run.Text = s
		for i := range run.Glyphs {
			run.Glyphs[i].Cluster = int32(i)
		}
		b.DrawGlyphRun(run)
	}
	text("SoliA", 26, 48, 70, gfx.White)
	text("AoS li Sol", 14, 48, 116, gfxtest.Slate)
	text("Sail oil soil", 12, 48, 136, gfx.MustParseHex("#64748b"))

	// A translucent badge.
	b.PushLayer(0.6, gfx.SrcOver)
	b.FillRRect(gfx.NewRRect(gfx.RectXYWH(232, 102, 80, 24), 12), gfxtest.Emerald)
	text("Ali", 13, 258, 119, gfx.White)
	b.PopLayer()

	// An image in a rounded clip.
	b.PushClipRRect(gfx.NewRRect(gfx.RectXYWH(48, 152, 64, 64), 12))
	b.DrawImage(gfxtest.TestImage, gfx.RectXYWH(0, 0, 6, 6), gfx.RectXYWH(44, 148, 72, 72), gfx.SampleNearest)
	b.PopClip()

	// A button with a radial highlight.
	btn := gfx.NewRRect(gfx.RectXYWH(196, 176, 116, 36), 10)
	b.FillRRect(btn, gfxtest.Indigo)
	b.FillRRect(btn, gfx.RadialGradient{Center: gfx.Pt(254, 176), Radius: gfx.Pt(70, 30), Stops: gfxtest.Stops(gfx.White.WithAlpha(0.35), gfx.White.WithAlpha(0))})
	text("Soil", 15, 238, 200, gfx.White)
}}
