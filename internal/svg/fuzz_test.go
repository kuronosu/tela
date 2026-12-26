package svg

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// FuzzParse checks that no input makes Parse, Draw or the rasterizer
// panic, hang or build unbounded lists. Run it with
//
//	go test -run '^$' -fuzz FuzzParse -parallel 2 ./internal/svg
func FuzzParse(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join("testdata", "chromium", "cells", "*.svg"))
	sheets, _ := filepath.Glob(filepath.Join("testdata", "chromium-sheets", "cells", "*.svg"))
	files = append(files, sheets...)
	for _, name := range files {
		if data, err := os.ReadFile(name); err == nil {
			f.Add(data)
		}
	}
	for _, c := range inlineCells {
		f.Add([]byte(c.inline))
	}
	for _, s := range []string{
		`<svg><path d="M0 0 A 1e9 1e-9 360 1 1 1e9 -1e9 Z"/></svg>`,
		`<svg viewBox="0 0 1e-30 1e-30"><circle r="1e30"/></svg>`,
		`<svg><use href="#a" id="a"/><g id="b"><use href="#b"/></g></svg>`,
		`<svg><linearGradient id="g" href="#g" gradientTransform="scale(0)"><stop/></linearGradient><rect width="1" height="1" fill="url(#g)"/></svg>`,
		`<svg><clipPath id="c" clip-path="url(#c)"><rect width="1" height="1" clip-path="url(#c)"/></clipPath><rect width="1" height="1" clip-path="url(#c)"/></svg>`,
		`<svg><mask id="m"><rect width="1" height="1" mask="url(#m)"/></mask><rect width="1" height="1" mask="url(#m)"/></svg>`,
		`<svg><rect width="10" height="10" stroke="#000" stroke-dasharray="1e-9" stroke-width="1e9"/></svg>`,
		`<svg><polyline points="0,0 1e9,1e9 -1e9,1e9" stroke="#000" stroke-linejoin="miter" stroke-miterlimit="1e9"/></svg>`,
		// Text (ADR-321).
		`<svg><text x="1 2 3" dy="1e9 -1e9" rotate="1e9 0" letter-spacing="-1e9">a<tspan baseline-shift="1e30">b</tspan>c</text></svg>`,
		`<svg><path id="p" d="M0 0 C 1e9 1e9 -1e9 1e9 0 0"/><text><textPath href="#p" startOffset="-1e9">abc</textPath></text></svg>`,
		`<svg><text id="t" textLength="1e30" lengthAdjust="spacingAndGlyphs" writing-mode="tb">x<tref href="#t"/></text></svg>`,
		`<svg><clipPath id="c"><text font-size="1e9" text-decoration="underline overline line-through">W</text></clipPath><rect width="9" height="9" clip-path="url(#c)"/></svg>`,
		"<svg><text style=\"font: italic small-caps bold condensed 1e-9px/1 serif; font-variation-settings: 'wght' 1e9\" xml:space=\"preserve\">\t\u202e\u0644\u0627 x</text></svg>",
		// Filters (ADR-322).
		`<svg><filter id="f" x="-1e30" width="1e31" filterUnits="userSpaceOnUse" primitiveUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1e30 0"/><feMorphology radius="1e9"/><feTurbulence baseFrequency="1e9" numOctaves="1e9"/><feTile/></filter><rect width="1" height="1e9" filter="url(#f) blur(1e30px)" transform="rotate(30)"/></svg>`,
		`<svg><filter id="f" href="#f"><feConvolveMatrix order="64 1" kernelMatrix="1 2" targetX="1e9"/><feDisplacementMap in="a" in2="SourceAlpha" scale="1e30"/><feComposite operator="arithmetic" k1="1e30" k4="-1e30" result="a"/></filter><g filter="url(#f)"><circle r="5"/></g></svg>`,
		`<svg><filter id="f"><feImage href="#r"/><feSpotLight/><feDiffuseLighting><feSpotLight x="1e30" limitingConeAngle="1e9"/></feDiffuseLighting></filter><filter id="h" href="#f"/><rect id="r" width="9" height="9" filter="url(#h)"/><use href="#r" filter="drop-shadow(1e9px 0 1e9px red) hue-rotate(1e30turn)"/></svg>`,
		// Images, patterns and markers (ADR-323).
		`<svg><image href="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgABhqAAAYagCAYAAACoUgvIAAAADElEQVR4nGNgoAwAAABAAAG3NHzvAAAAAElFTkSuQmCC" width="9"/><image href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg'%3E%3Cimage href='data:image/svg+xml,%253Csvg/%253E' width='1e30'/%3E%3C/svg%3E" preserveAspectRatio="xMidYMid slice" height="1e-30"/><image href="data:;base64,====" x="1e30"/><image href="../../etc/passwd"/></svg>`,
		`<svg><pattern id="p" href="#q" width="1e-9" height="1e9" patternTransform="scale(1e30)" viewBox="0 0 1e-30 1"><rect width="1" height="1" fill="url(#q)" stroke="url(#p)"/></pattern><pattern id="q" href="#p" patternUnits="userSpaceOnUse" width="1" height="1"><use href="#r"/></pattern><rect id="r" width="1e9" height="1" fill="url(#p)"/><text fill="url(#q)" stroke="url(#p)">x</text></svg>`,
		`<svg><marker id="m" markerWidth="1e30" orient="auto-start-reverse" viewBox="0 0 1e-30 1e-30"><path d="M0 0 1 1 2 0 A 1e9 1 0 1 1 3 3 Z Z" marker-mid="url(#n)" fill="context-stroke" stroke="context-fill"/></marker><marker id="n" markerUnits="userSpaceOnUse"><use href="#s" marker-start="url(#m)"/></marker><path id="s" d="M0 0 L1 1 L2 2 L3 3 L4 4 L5 5" style="marker: url(#m)" paint-order="markers stroke" stroke="url(#p)"/></svg>`,
		// CSS geometry, calc(), 3D transforms and entities of entities.
		`<svg style="scale:1e9 1e-9;rotate:1e30 1 -1 1e9turn"><g style="translate:1e9% 1e9em 1e9px;rotate:x 1e9rad;scale:1e9 0 1e9;transform:perspective(1px);transform-box:fill-box;transform-origin:1e9% 9%"><rect width="9" height="9" style="rotate:1 0;scale:;translate:1px 1px 1px 1px"/></g></svg>`,
		`<svg font-size="min(1e9px,calc(max(1em,9%)*1e9))"><rect width="clamp(1e9%,min(1e9em,max(1rem,-1%)),calc(1e9px - 1%))" height="max(min(max(min(" style="stroke-width:min(1%,1px);opacity:min(1,calc(1e9/1e-9))"/></svg>`,
		`<svg><style>rect{width:calc((1e30px + 1em)*1e30);height:calc(1px - -1%);rx:auto} a ~ b + * ~ rect{d:path("M0 0L1 1")}</style><b/><rect height="calc(calc(" style="transform:perspective(0) rotate3d(1e30,1,1e-30,1turn) translate3d(calc(1e30% - 1em),1rem,1e30px) matrix3d(1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,1e30)"/><path style="d:path('M0 0H9V9Z');mask:url(#a) alpha 1px/calc(1em) no-repeat"/></svg>`,
		// Layers of backgrounds and masks.
		`<svg style="background:repeating-radial-gradient(min(1e9px,1%) 1e-9px at right 1e9% top -1e9px,red -1e9%,50%,blue 1e9px) -1e9px 0/1e-9px 1e9px round space,repeating-conic-gradient(from 1e9turn,red,currentColor 1e-9deg);mask:linear-gradient(red) luminance exclude 0 0/9px view-box,url(#m) intersect"><mask id="m"><g style="mask:url(#m) subtract,linear-gradient(to top left,red,1e-9%,blue) 5px/3px 1e-3px"><path d="M0 0H9" stroke="red"/></g></mask></svg>`,
		`<svg viewBox="0 0 1e-9 1e9" style="background:url(&quot;data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' style='background:red 0 0/cover'/%3E&quot;) 0 0/1px auto,url(#a),url()"><rect width="9" height="9" style="-webkit-mask-image:url(#a),conic-gradient(red,blue);-webkit-mask-composite:xor;mask-size:cover,contain;mask-repeat:round;mask-clip:no-clip"/></svg>`,
		`<!DOCTYPE svg [<!ENTITY a "&b;&#60;&b;"><!ENTITY b "&c;&c;&#x26;"><!ENTITY c "&d;&d;"><!ENTITY d "<g/>"><!ENTITY e "&e;">]><svg style="background:none, red 1px/2px">&a;&c;&e;</svg>`,
	} {
		f.Add([]byte(s))
	}
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	fonts := stdFonts()
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			return
		}
		start := time.Now()
		defer func() {
			if el := time.Since(start); el > 5*time.Second {
				t.Fatalf("slow input: %v", el)
			}
		}()
		d, err := Parse(data)
		if err != nil {
			return
		}
		d.Size()
		d.Intrinsic()
		for _, opts := range []Options{
			{CurrentColor: gfx.Black},
			{CurrentColor: gfx.Black, Fonts: fonts},
			{Fonts: fonts, Root: Root{Fill: Paint{Kind: PaintCurrentColor}, Stroke: Paint{Kind: PaintColor, Color: gfx.White}, StrokeWidth: 2, HasStrokeWidth: true, Color: gfx.White, HasColor: true}},
		} {
			b := gfx.NewBuilder()
			d.Draw(b, gfx.RectXYWH(0, 0, 32, 32), opts)
			l := b.Finish()
			if l.Len() > 1<<20 {
				t.Fatalf("%d commands", l.Len())
			}
			d.Record(opts)
			raster.Render(img, l, raster.Options{Scale: 1})
		}
	})
}
