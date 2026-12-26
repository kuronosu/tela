package svg

import (
	"errors"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/cssimage"
)

// Layers of images (CSS Backgrounds 3, CSS Masking 1): the background of the
// root and the masks of any element, which are gradients, images and, in a
// mask, mask elements. As Chromium 159 does with an image, but for what
// clipmask.go says of the masks.
//
// The background is painted in the box the document is drawn into, in its
// pixels, under all of the root (Doc.place), and so is a mask of the root with
// anything but one mask element. The lengths of the other masks are user
// units, and their boxes those of the element (maskBox).
//
// A declaration is checked when it is read and kept as text, one per layer:
// its lengths depend on fonts and boxes that are known when it is used.

// layerProp is one of the properties of a layer.
type layerProp uint8

const (
	lImage layerProp = iota
	lPos
	lSize
	lRepeat
	lOrigin
	lClip
	lMode      // only of a mask, as the next
	lComposite // with the layers below
	numLayerProps
)

var layerPropNames = map[string]layerProp{"image": lImage, "position": lPos, "size": lSize, "repeat": lRepeat,
	"origin": lOrigin, "clip": lClip, "mode": lMode, "composite": lComposite}

// cssLayers are the values of each property, a layer each, the top one first.
// The images say how many layers there are; the other lists repeat. A list is
// lower case except in a url(), and nil for the initial value. They are not
// changed once declared.
type cssLayers [numLayerProps][]string

func (l *cssLayers) at(p layerProp, i int) string {
	if len(l[p]) == 0 {
		return ""
	}
	return l[p][i%len(l[p])]
}

// with returns l with property p set to v.
func (l *cssLayers) with(p layerProp, v []string) *cssLayers {
	var n cssLayers
	if l != nil {
		n = *l
	}
	n[p] = v
	return &n
}

// shown reports whether a layer has an image other than none.
func (l *cssLayers) shown() bool {
	return l != nil && slices.ContainsFunc(l[lImage], func(s string) bool { return s != "none" })
}

// maskID returns the id of the element that layer i refers to in this document.
func (l *cssLayers) maskID(i int) (string, bool) {
	href, ok := cssURL(l[lImage][i])
	if !ok || !strings.HasPrefix(href, "#") {
		return "", false
	}
	return href[1:], true
}

// maskIDs returns the ids of all of them.
func (l *cssLayers) maskIDs() []string {
	if l == nil {
		return nil
	}
	var ids []string
	for i := range l[lImage] {
		if id, ok := l.maskID(i); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// Limits of a declaration: its layers, and its bytes but those of a url().
const (
	maxCSSLayers    = 64
	maxCSSLayerText = 1 << 15
)

var (
	backgroundBoxes = map[string]bool{"border-box": true, "padding-box": true, "content-box": true}
	maskBoxes       = map[string]bool{"border-box": true, "padding-box": true, "content-box": true,
		"fill-box": true, "stroke-box": true, "view-box": true}
	maskModes      = map[string]bool{"alpha": true, "luminance": true, "match-source": true}
	maskComposites = map[string]gfx.BlendMode{"add": gfx.SrcOver, "subtract": gfx.SrcOut, "intersect": gfx.SrcIn, "exclude": gfx.Xor}
	// webkitComposites are the values of -webkit-mask-composite.
	webkitComposites = map[string]string{"source-over": "add", "source-out": "subtract", "source-in": "intersect", "xor": "exclude"}
	repeats          = map[string]cssimage.Repeat{"repeat": cssimage.RepeatBoth, "no-repeat": cssimage.RepeatNone,
		"space": cssimage.RepeatSpace, "round": cssimage.RepeatRound}
)

// isLayerValue reports whether the tokens t are a value of p for one layer.
func isLayerValue(p layerProp, t []string, mask bool) bool {
	boxes := backgroundBoxes
	if mask {
		boxes = maskBoxes
	}
	switch p {
	case lPos:
		_, _, ok := layerPosition(t, [2]float32{}, fonts{})
		return ok && (len(t) != 3 || !mask)
	case lSize:
		_, ok := layerSize(t, [2]float32{}, fonts{})
		return ok
	case lRepeat:
		if len(t) == 1 && (t[0] == "repeat-x" || t[0] == "repeat-y") {
			return true
		}
		for _, w := range t {
			if _, ok := repeats[w]; !ok {
				return false
			}
		}
		return len(t) == 1 || len(t) == 2
	}
	if len(t) != 1 {
		return false
	}
	switch p {
	case lImage:
		return isLayerImage(t[0])
	case lOrigin:
		return boxes[t[0]]
	case lClip:
		return boxes[t[0]] || t[0] == "no-clip" && mask || t[0] == "text" && !mask
	case lMode:
		return maskModes[t[0]]
	}
	_, ok := maskComposites[t[0]]
	return ok
}

// isLayerImage reports whether s is none, a url() or a gradient.
func isLayerImage(s string) bool {
	if _, ok := cssURL(s); ok || s == "none" {
		return true
	}
	_, _, err := parseLayerGradient(s, layerEnv{})
	return err == nil
}

// layerTokens splits s, a list of layers or the value of one, and takes the
// tokens to lower case.
func layerTokens(s, sep string) []string {
	ts := splitTop(s, sep)
	for i, t := range ts {
		if t = strings.TrimSpace(t); !isURLFunc(t) {
			t = strings.ToLower(t)
		}
		ts[i] = t
	}
	return ts
}

// layerList splits the list of layers s, if it is within the limits.
func layerList(s string) ([]string, bool) {
	layers := splitTop(s, ",")
	if len(layers) > maxCSSLayers {
		return nil, false
	}
	n := 0
	for _, l := range layers {
		if n += len(l); n <= maxCSSLayerText {
			continue
		}
		n -= len(l)
		for _, t := range splitTop(l, cssSpace) {
			if !isURLFunc(t) {
				n += len(t)
			}
		}
	}
	return layers, n <= maxCSSLayerText
}

// parseLayerList parses the value of the property p of a list of layers.
func parseLayerList(p layerProp, s string, mask bool) ([]string, bool) {
	layers, ok := layerList(s)
	if !ok {
		return nil, false
	}
	for i, l := range layers {
		t := layerTokens(l, cssSpace)
		if !isLayerValue(p, t, mask) {
			return nil, false
		}
		layers[i] = strings.Join(t, " ")
	}
	return layers, true
}

// parseLayers parses the background or the mask shorthand. col is the color of
// a background, transparent without one.
func parseLayers(s string, mask bool) (_ *cssLayers, col colorVal, ok bool) {
	col.c = gfx.Transparent
	layers, ok := layerList(s)
	if !ok {
		return nil, col, false
	}
	var out cssLayers
	for p := range out {
		out[p] = make([]string, len(layers))
	}
	for i, layer := range layers {
		colored := false
		set := func(p layerProp, t ...string) bool {
			if out[p][i] != "" || !isLayerValue(p, t, mask) {
				return false
			}
			out[p][i] = strings.Join(t, " ")
			return true
		}
		// A size goes after a position and a slash.
		parts := splitTop(layer, "/")
		if len(parts) > 2 {
			return nil, col, false
		}
		t := layerTokens(parts[0], cssSpace)
		if len(parts) == 2 {
			size := layerTokens(parts[1], cssSpace)
			n := 2
			for ; n > 0 && (len(size) < n || !set(lSize, size[:n]...)); n-- {
			}
			if n == 0 || len(t) == 0 || !isPositionToken(t[len(t)-1]) {
				return nil, col, false
			}
			t = append(t, size[n:]...)
		}
		if len(t) == 0 {
			return nil, col, false
		}
		for len(t) > 0 {
			n := 1
			switch w := t[0]; {
			case isPositionToken(w):
				for n < len(t) && isPositionToken(t[n]) {
					n++
				}
				ok = set(lPos, t[:n]...)
			case w == "none" || strings.HasSuffix(w, ")") && (isURLFunc(w) || strings.Contains(w, "gradient(")):
				ok = set(lImage, w)
			case maskModes[w] && mask:
				ok = set(lMode, w)
			case maskComposites[w] != 0 && mask, w == "add" && mask:
				ok = set(lComposite, w)
			case strings.HasSuffix(w, "-box"):
				if ok = set(lOrigin, w); !ok {
					ok = set(lClip, w)
				}
			case w == "no-clip" && mask, w == "text" && !mask:
				ok = set(lClip, w)
			case !mask && (w == "scroll" || w == "fixed" || w == "local"):
			case w == "space" || w == "round" || strings.Contains(w, "repeat"):
				if len(t) > 1 && set(lRepeat, t[:2]...) {
					n = 2
				} else {
					ok = set(lRepeat, w)
				}
			default:
				var c colorVal
				if c, ok = parseColor(w); mask || colored || i < len(layers)-1 {
					ok = false
				}
				col, colored = c, true
			}
			if !ok {
				return nil, col, false
			}
			t = t[n:]
		}
		if out[lClip][i] == "" {
			out[lClip][i] = out[lOrigin][i] // one box is both
		}
		if out[lImage][i] == "" {
			out[lImage][i] = "none"
		}
	}
	return &out, col, true
}

// isPositionToken reports whether t may be a part of a position.
func isPositionToken(t string) bool {
	switch t {
	case "left", "right", "top", "bottom", "center":
		return true
	}
	_, ok := cssLength(t)
	return ok
}

// cssLength parses a length or a percentage of a CSS property that takes no
// number but 0.
func cssLength(s string) (length, bool) {
	l, ok := parseLength(s)
	return l, ok && !(l.u == uNone && l.v != 0) && !isCalcNumber(s)
}

func isURLFunc(s string) bool { return len(s) > 4 && strings.EqualFold(s[:4], "url(") }

// cssURL returns the URL of a url() token.
func cssURL(s string) (string, bool) {
	if !isURLFunc(s) || s[len(s)-1] != ')' {
		return "", false
	}
	s = strings.Trim(s[4:len(s)-1], cssSpace)
	if n := len(s); n >= 2 && (s[0] == '"' || s[0] == '\'') && s[n-1] == s[0] {
		s = s[1 : n-1]
	} else if strings.ContainsAny(s, `"'(`+cssSpace) {
		return "", false
	}
	if !strings.Contains(s, `\`) {
		return s, true
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++ // (Not the hexadecimal escapes.)
		}
		b = append(b, s[i])
	}
	return string(b), true
}

// layerEnv is what the values of a layer depend on.
type layerEnv struct {
	box     [2]float32 // what the percentages of each axis are of
	fonts   fonts
	color   gfx.Color // currentColor
	current *bool     // set if it is used; may be nil
}

func (v layerEnv) parser() *cssimage.Parser {
	return &cssimage.Parser{
		CSS: true,
		Color: func(s string) (gfx.Color, error) {
			c, ok := parseColor(s)
			if !ok {
				return gfx.Color{}, errors.New("not a color")
			}
			if c.current {
				if v.current != nil {
					*v.current = true
				}
				return v.color, nil
			}
			return c.c, nil
		},
		Length: func(s string, along cssimage.Line) (cssimage.LP, error) {
			l, ok := cssLength(s)
			if !ok {
				return cssimage.LP{}, errors.New("not a length")
			}
			if l.u == uPercent {
				return cssimage.PctLP(l.v), nil
			}
			if l.u != uCalc {
				return cssimage.PxLP(l.resolve(axisX, viewport{}, v.fonts)), nil
			}
			a := l.calcOf()
			switch {
			case !termsHavePct(a.terms):
				pct := float32(a.pct)
				a.pct = 0
				return cssimage.LP{Px: float32(a.in(0, v.fonts)), Pct: pct}, nil
			case along == cssimage.LineStop:
				return cssimage.LP{}, cssimage.Unsupported("a comparison of lengths and percentages in a color stop")
			}
			return cssimage.PxLP(float32(a.in(float64(v.box[along])/100, v.fonts))), nil
		},
		Angle: func(s string) (float32, bool) {
			a, end, ok := scanArg(s, 0)
			return a.v, ok && end == len(s) && (a.kind == calcAngle || s == "0")
		},
	}
}

// parseLayerGradient parses a gradient function; repeat is for the repeating
// ones.
func parseLayerGradient(s string, v layerEnv) (a cssimage.Args, repeat bool, err error) {
	name, inner, ok := strings.Cut(s, "(")
	name, repeat = strings.CutPrefix(name, "repeating-")
	kind, known := map[string]cssimage.GradientKind{"linear-gradient": cssimage.GradientLinear,
		"radial-gradient": cssimage.GradientRadial, "conic-gradient": cssimage.GradientConic}[name]
	if !ok || !known || !strings.HasSuffix(inner, ")") {
		return a, false, errors.New("not a gradient")
	}
	a, err = v.parser().Gradient(kind, splitTop(inner[:len(inner)-1], ","))
	return a, repeat, err
}

// layerPosition returns the position t, whose percentages are of free, the
// space that the image leaves.
func layerPosition(t []string, free [2]float32, f fonts) (x, y cssimage.LP, ok bool) {
	if len(t) == 0 {
		return x, y, true
	}
	if len(t) == 3 {
		if t = fourValues(t); t == nil {
			return x, y, false
		}
	}
	x, y, err := layerEnv{box: free, fonts: f}.parser().Position(t)
	return x, y, err == nil
}

// fourValues returns a position of three values, two sides of which one has an
// offset, with an offset for both.
func fourValues(t []string) []string {
	var side, off [2]string
	n := 0
	for _, w := range t {
		if _, isLen := cssLength(w); !isLen {
			if n == 2 {
				return nil
			}
			side[n] = w
			n++
		} else if n == 0 || off[n-1] != "" || side[n-1] == "center" {
			return nil
		} else {
			off[n-1] = w
		}
	}
	for k := range side {
		if side[k] == "center" {
			off[k] = "50%"
			if side[k] = "left"; side[1-k] == "left" || side[1-k] == "right" {
				side[k] = "top"
			}
		} else if off[k] == "" {
			off[k] = "0px"
		}
	}
	return []string{side[0], off[0], side[1], off[1]}
}

// tileSize is a background-size: cover, contain or a size for each axis, less
// than 0 for auto.
type tileSize struct {
	cover, contain bool
	v              [2]float32
}

// layerSize returns the size t, whose percentages are of area.
func layerSize(t []string, area [2]float32, f fonts) (s tileSize, ok bool) {
	s.v = [2]float32{-1, -1}
	if len(t) == 1 {
		if s.cover, s.contain = t[0] == "cover", t[0] == "contain"; s.cover || s.contain {
			return s, true
		}
	}
	p := layerEnv{box: area, fonts: f}.parser()
	for i, w := range t {
		if w == "auto" && i < 2 {
			continue
		}
		if i == 2 {
			return s, false
		}
		if l, ok := cssLength(w); !ok || l.negative() {
			return s, false
		}
		lp, err := p.Length(w, cssimage.Line(i))
		if err != nil {
			return s, false
		}
		s.v[i] = max(lp.Resolve(area[i]), 0)
	}
	return s, true
}

// of returns the size of the tiles of the image d, nil for a gradient, in an
// area (CSS Images 3, section 5.3), and the axes that were auto.
func (s tileSize) of(d *imageData, area [2]float32) (v [2]float32, auto [2]bool) {
	var own [2]float32 // the image's size, 0 if it has none
	var ratio float32
	switch {
	case d == nil:
	case d.doc != nil:
		own[0], own[1], ratio = d.doc.Intrinsic()
	default:
		own, ratio = [2]float32{d.w, d.h}, d.w/d.h
	}
	fit := func(cover bool) [2]float32 {
		w := float32(area[1] * ratio)
		if ratio <= 0 {
			return area
		}
		if (w > area[0]) == cover {
			return [2]float32{w, area[1]}
		}
		return [2]float32{area[0], area[0] / ratio}
	}
	if s.cover || s.contain {
		return fit(s.cover), auto
	}
	v = s.v
	auto = [2]bool{v[0] < 0, v[1] < 0}
	if auto[0] && auto[1] {
		if own[0] <= 0 && own[1] <= 0 {
			return fit(false), auto
		}
		v = own
	}
	for i := range v {
		if v[i] > 0 || v[i] == 0 && !auto[i] {
			continue
		}
		switch o := v[1-i]; {
		case ratio > 0 && i == 0:
			v[i] = float32(o * ratio)
		case ratio > 0:
			v[i] = o / ratio
		case own[i] > 0:
			v[i] = own[i]
		default:
			v[i] = area[i]
		}
	}
	return v, auto
}

// layerSet are the layers of an element with what they depend on of its style.
type layerSet struct {
	l        *cssLayers
	imgs     []*imageData // of each layer; nil for a gradient and a missing one
	fonts    fonts
	color    gfx.Color
	deps     uint8 // fromRootColor: color is the root's
	bg       colorVal
	sampling gfx.Sampling
}

// newLayerSet resolves the layers of an element with the style st and loads
// their images.
func (c *conv) newLayerSet(l *cssLayers, st *style) *layerSet {
	s := &layerSet{l: l, fonts: st.fonts(), color: st.color, sampling: gfx.SampleLinear}
	if l == nil {
		return s
	}
	s.imgs = make([]*imageData, len(l[lImage]))
	for i, t := range l[lImage] {
		if href, ok := cssURL(t); ok {
			c.addWork(len(href))
			if d := c.ld.load(href); d != nil && d.w > 0 && d.h > 0 {
				s.imgs[i] = d
			}
			continue
		}
		var current bool
		parseLayerGradient(t, layerEnv{fonts: s.fonts, current: &current})
		if current {
			s.deps |= st.fromRoot & fromRootColor
		}
	}
	return s
}

func (s *layerSet) rootDeps() uint8 {
	if s == nil {
		return 0
	}
	return s.deps
}

// has reports whether layer i has an image to paint.
func (s *layerSet) has(i int) bool {
	return s.imgs[i] != nil || s.l[lImage][i] != "none" && !isURLFunc(s.l[lImage][i])
}

// layerTiling is how the image of a layer tiles its area.
type layerTiling struct {
	img [2]float32 // the size of a tile
	ax  [2]cssimage.Axis
}

// tiling returns the tiles of layer i, positioned in origin and seen in clip.
func (s *layerSet) tiling(i int, origin, clip gfx.Rect) (t layerTiling, ok bool) {
	area := [2]float32{origin.Width(), origin.Height()}
	size, _ := layerSize(layerTokens(s.l.at(lSize, i), cssSpace), area, s.fonts)
	v, auto := size.of(s.imgs[i], area)
	if !(v[0] > 0 && v[1] > 0 && area[0] > 0 && area[1] > 0) {
		return t, false
	}
	var mode [2]cssimage.Repeat
	switch r := layerTokens(s.l.at(lRepeat, i), cssSpace); {
	case len(r) == 0:
	case r[0] == "repeat-x":
		mode[1] = cssimage.RepeatNone
	case r[0] == "repeat-y":
		mode[0] = cssimage.RepeatNone
	default:
		mode = [2]cssimage.Repeat{repeats[r[0]], repeats[r[len(r)-1]]}
	}
	for k := range v {
		if mode[k] == cssimage.RepeatRound {
			was := v[k]
			v[k] = cssimage.RoundTile(was, area[k])
			if auto[1-k] && mode[1-k] != cssimage.RepeatRound {
				v[1-k] = float32(v[1-k] * (v[k] / was)) // (its ratio)
			}
		}
	}
	x, y, _ := layerPosition(layerTokens(s.l.at(lPos, i), cssSpace), [2]float32{area[0] - v[0], area[1] - v[1]}, s.fonts)
	t.img = v
	t.ax = [2]cssimage.Axis{
		cssimage.Tiling(mode[0], v[0], origin.X0, area[0], x, clip.X0, clip.X1),
		cssimage.Tiling(mode[1], v[1], origin.Y0, area[1], y, clip.Y0, clip.Y1),
	}
	return t, true
}

// layerWork is the work of a layer (budget.go) without its text and stops:
// most of it is recording it.
const layerWork = 8 * elemWork

// charge charges painting layer i.
func (s *layerSet) charge(c *conv, i int, origin, clip gfx.Rect) {
	if !c.addWork(layerWork + 4*byteWork*len(s.l[lImage][i])) {
		return
	}
	t, ok := s.tiling(i, origin, clip)
	if !ok {
		return
	}
	c.charge(cost{paint: 4 * c.cover(clip.Width(), clip.Height())}, 1)
	if t.ax[0].To-t.ax[0].From > 1 || t.ax[1].To-t.ax[1].From > 1 {
		c.charge(cost{paint: c.pages(t.ax[0].Period, t.ax[1].Period, maxTilePages)}, 1) // the tile's own pixels
	}
	d := s.imgs[i]
	if d == nil {
		// A repeated gradient of a few bytes may have thousands of stops.
		n := stopsOf(s.gradient(i, gfx.Rect{X1: t.img[0], Y1: t.img[1]}, s.color))
		c.addWork(64 * n)
		c.charge(cost{paint: 0.003 * float64(n)}, 1)
	} else if d.doc != nil {
		c.chargeImage(&imageNode{data: d, t: gfx.Scale(t.img[0]/d.w, t.img[1]/d.h)})
	}
}

// stopsOf returns how many stops the gradient p has.
func stopsOf(p gfx.Paint) int {
	switch p := p.(type) {
	case gfx.LinearGradient:
		return len(p.Stops)
	case gfx.RadialGradient:
		return len(p.Stops)
	case gfx.ConicGradient:
		return len(p.Stops)
	}
	return 0
}

// gradient returns the paint of layer i, a gradient, in r.
func (s *layerSet) gradient(i int, r gfx.Rect, current gfx.Color) gfx.Paint {
	v := layerEnv{box: [2]float32{r.Width(), r.Height()}, fonts: s.fonts, color: current}
	a, repeat, err := parseLayerGradient(s.l[lImage][i], v)
	if err != nil {
		return gfx.Transparent // (a declaration keeps none)
	}
	return a.Paint(r, repeat)
}

// layer paints layer i, positioned in origin and cut to clip.
func (dr *drawer) layer(s *layerSet, i int, origin, clip gfx.Rect) {
	t, ok := s.tiling(i, origin, clip)
	if !ok || clip.Empty() {
		return
	}
	at := gfx.Pt(t.ax[0].Start, t.ax[1].Start)
	var single [2]bool
	for k, a := range t.ax {
		if a.To <= a.From {
			return
		}
		if single[k] = a.To == a.From+1; single[k] {
			// Only this one shows.
			p := a.Start + float32(float32(a.From)*a.Period)
			if k == 0 {
				at.X = p
				clip.X0, clip.X1 = max(clip.X0, p), min(clip.X1, p+a.Size)
			} else {
				at.Y = p
				clip.Y0, clip.Y1 = max(clip.Y0, p), min(clip.Y1, p+a.Size)
			}
		}
	}
	if clip.Empty() {
		return
	}
	b := dr.b
	if single[0] && single[1] {
		tile := gfx.RectXYWH(at.X, at.Y, t.img[0], t.img[1])
		if !clip.ContainsRect(tile) {
			b.PushClipRect(clip)
			defer b.PopClip()
		}
		dr.layerImage(s, i, tile)
		return
	}
	if d := s.imgs[i]; d != nil && d.raster != nil && t.ax[0].Period == t.img[0] && t.ax[1].Period == t.img[1] {
		b.FillRect(clip, gfx.ImagePattern{Image: d.raster, Sampling: s.sampling, Transform: gfx.Affine{t.img[0] / d.w, 0, 0, t.img[1] / d.h, at.X, at.Y}})
		return
	}
	outer := dr.b
	dr.b = gfx.NewBuilder()
	dr.layerImage(s, i, gfx.Rect{X1: t.img[0], Y1: t.img[1]})
	list := dr.b.Finish()
	dr.b = outer
	if list.Len() > 0 {
		b.FillRect(clip, gfx.ListPattern{Tile: gfx.NewTile(list, t.ax[0].Period, t.ax[1].Period), Transform: gfx.Translate(at.X, at.Y)})
	}
}

// layerImage paints the image of layer i in r.
func (dr *drawer) layerImage(s *layerSet, i int, r gfx.Rect) {
	if d := s.imgs[i]; d != nil {
		if d.raster != nil {
			dr.b.DrawImage(d.raster, d.raster.Bounds(), r, s.sampling)
		} else {
			d.doc.Draw(dr.b, r, Options{CurrentColor: gfx.Black, Fonts: dr.opts.Fonts, FontsGen: dr.opts.FontsGen})
		}
		return
	}
	current := s.color
	if s.deps&fromRootColor != 0 {
		current = dr.rc
	}
	dr.b.FillRect(r, s.gradient(i, r, current))
}

// background resolves the background of the root, nil for none.
func (c *conv) background(root *element, st *style) *layerSet {
	d := declsOf(root)
	if !d.background.shown() && !d.hasBG {
		return nil
	}
	s := c.newLayerSet(d.background, st)
	s.bg, s.sampling = d.bg, c.imageSampling(root)
	if d.hasBG && d.bg.current {
		s.deps |= st.fromRoot & fromRootColor
	}
	c.charge(cost{paint: 1}, 1)
	for i := range s.imgs {
		if s.has(i) {
			s.charge(c, i, c.rootRect, c.rootRect)
		}
	}
	return s
}

// drawBackground paints the background s of the root in dst.
func (dr *drawer) drawBackground(s *layerSet, dst gfx.Rect) {
	col := s.bg.c
	if s.bg.current {
		if col = s.color; s.deps&fromRootColor != 0 {
			col = dr.rc
		}
	}
	if col.A > 0 {
		dr.b.FillRect(dst, col)
	}
	for i := len(s.imgs) - 1; i >= 0; i-- {
		if s.has(i) {
			dr.layer(s, i, dst, dst)
		}
	}
}
