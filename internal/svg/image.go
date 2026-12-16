package svg

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"math"
	"net/url"
	"path"
	"strings"

	"golang.org/x/image/webp"

	"github.com/kuronosu/tela/internal/gfx"
)

// Images (the image element, SVG 2 section 5.7, as usvg converts it).
//
// An image's href is a data: URL (base64 or percent-encoded; PNG, JPEG,
// GIF's first frame, WebP, or an SVG document, gzipped or not) or a
// reference that ParseOptions.Resolve turns into bytes; without a resolver
// such references draw nothing: Parse never reads files or the network by
// itself. Raster images are decoded once per document and href, at Parse,
// and drawn with DrawImage (bilinear, or nearest for image-rendering
// optimizeSpeed, crisp-edges and pixelated). An SVG image is parsed into a
// Doc of its own and drawn as vector, as an <img> shows it: its own
// currentColor (black) and no root overrides, clipped to its size unless
// its root's overflow is visible; it resolves only data: URLs (usvg: nested
// documents ignore external references).
//
// The size: width and height, or for a missing one the image's own size
// scaled to the other (SVG 2's auto). The image's size is placed into
// x, y, width, height by preserveAspectRatio; slice clips to that
// rectangle, which is then also the element's bounding box.
//
// Hostile input is bounded: decoded pixels per document, nested documents
// included (maxImagePixels, checked from the image's header before it is
// decoded), the nesting of SVG images (maxImageDepth) and the size of a
// gunzipped document (maxSVGZ). An image beyond them draws nothing.

// ParseOptions configure ParseWith.
type ParseOptions struct {
	// Resolve returns the content of a resource that the document refers
	// to by a URL that is not a data: URL (an image's href), as written in
	// the document. A nil Resolve leaves such references unresolved: they
	// draw nothing. FSResolver resolves paths in a file system.
	Resolve func(href string) ([]byte, error)
}

// ParseWith is Parse with options.
func ParseWith(data []byte, opts ParseOptions) (*Doc, error) {
	return parse(data, &loader{resolve: opts.Resolve, budget: new(int64)})
}

// FSResolver returns a resolver for ParseOptions that reads the paths an
// SVG document refers to from fsys: relative to the directory of name (the
// document's own path in fsys), or with a leading "/" relative to the root
// of fsys. The query and fragment are dropped and the path percent-decoded;
// URLs with a scheme (http:, file:) and paths that leave fsys ("..") are
// errors.
func FSResolver(fsys fs.FS, name string) func(href string) ([]byte, error) {
	dir := path.Dir(name)
	return func(href string) ([]byte, error) {
		p, err := resourcePath(href, dir)
		if err != nil {
			return nil, err
		}
		return fs.ReadFile(fsys, p)
	}
}

// resourcePath returns the fs.FS path of href in directory dir.
func resourcePath(href, dir string) (string, error) {
	h := strings.TrimSpace(href)
	if i := strings.IndexAny(h, "?#"); i >= 0 {
		h = h[:i]
	}
	if hasScheme(h) {
		return "", fmt.Errorf("svg: %q is not a path in the file system", href)
	}
	u, err := url.PathUnescape(h)
	if err != nil {
		return "", fmt.Errorf("svg: %q: %v", href, err)
	}
	var p string
	if strings.HasPrefix(u, "/") {
		p = path.Clean(strings.TrimLeft(u, "/"))
	} else {
		p = path.Join(dir, u)
	}
	if p == "." || !fs.ValidPath(p) {
		return "", fmt.Errorf("svg: %q is not a path inside the file system", href)
	}
	return p, nil
}

// hasScheme reports whether s starts with a URL scheme ("http:").
func hasScheme(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		case c == ':':
			return i > 1 // "C:" is a drive, not a scheme
		default:
			return false
		}
	}
	return false
}

// Limits on images.
const (
	maxImagePixels = 64 << 20 // decoded pixels per document, nested documents included
	maxImageDepth  = 4        // SVG images inside SVG images
	maxSVGZ        = 32 << 20 // bytes of a gunzipped SVG image
)

// loader loads the images of a document: its resolver, its nesting in SVG
// images, the pixels left to decode (shared with the documents it nests)
// and what it loaded, by href (nil: a failure).
type loader struct {
	resolve func(string) ([]byte, error)
	depth   int
	work    *int   // the work of the conversions, theirs included (budget.go)
	budget  *int64 // decoded pixels so far
	cache   map[string]*imageData
}

// imageData is a loaded image: a raster image or an SVG document, and its
// size in user units (its pixels; the document's Size).
type imageData struct {
	raster *gfx.Image
	doc    *Doc
	w, h   float32
}

// load returns the image href refers to, nil when it cannot be loaded.
func (ld *loader) load(href string) *imageData {
	if ld == nil {
		return nil
	}
	if d, ok := ld.cache[href]; ok {
		return d
	}
	d := ld.loadNew(href)
	if ld.cache == nil {
		ld.cache = map[string]*imageData{}
	}
	ld.cache[href] = d
	return d
}

func (ld *loader) loadNew(href string) *imageData {
	h := strings.TrimSpace(href)
	if len(h) >= 5 && strings.EqualFold(h[:5], "data:") {
		mime, data, ok := parseDataURL(h)
		if !ok {
			return nil
		}
		switch mime {
		case "image/jpg", "image/jpeg", "image/png", "image/gif", "image/webp":
			return ld.raster(data)
		case "image/svg+xml":
			return ld.svg(data)
		case "text/plain":
			if rasterFormat(data) != "" {
				return ld.raster(data)
			}
			return ld.svg(data)
		}
		return nil
	}
	if ld.resolve == nil || h == "" || h[0] == '#' {
		return nil
	}
	data, err := ld.resolve(h)
	if err != nil || len(data) == 0 {
		return nil
	}
	if rasterFormat(data) != "" {
		return ld.raster(data)
	}
	return ld.svg(data)
}

// raster decodes a PNG, JPEG, GIF (its first frame) or WebP image, after
// checking its size against the budget.
func (ld *loader) raster(data []byte) *imageData {
	img, err := decodeRaster(data, ld.budget)
	if err != nil {
		return nil
	}
	g := gfx.NewImage(img)
	if g.Width() == 0 || g.Height() == 0 {
		return nil
	}
	return &imageData{raster: g, w: float32(g.Width()), h: float32(g.Height())}
}

// svg parses a nested document, gunzipped first when it is gzipped.
func (ld *loader) svg(data []byte) *imageData {
	if ld.depth+1 > maxImageDepth {
		return nil
	}
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		data, err = io.ReadAll(io.LimitReader(zr, maxSVGZ+1))
		if err != nil || len(data) > maxSVGZ {
			return nil
		}
	}
	// Nested documents resolve data: URLs only, like usvg's.
	if ld.work != nil {
		if *ld.work += len(data); *ld.work > maxWork {
			return nil
		}
	}
	doc, err := parse(data, &loader{depth: ld.depth + 1, budget: ld.budget, work: ld.work})
	if err != nil || doc.noRender {
		return nil
	}
	sz := doc.Size()
	return &imageData{doc: doc, w: sz.W, h: sz.H}
}

// rasterFormat names the raster format of data by its signature, or "".
func rasterFormat(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		return "jpeg"
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return "gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}

var errImageBudget = errors.New("svg: the document's images are too large")

// decodeRaster decodes a raster image whose header is within the budget of
// decoded pixels, which it charges.
func decodeRaster(data []byte, budget *int64) (image.Image, error) {
	var conf func(io.Reader) (image.Config, error)
	var dec func(io.Reader) (image.Image, error)
	switch rasterFormat(data) {
	case "png":
		conf, dec = png.DecodeConfig, png.Decode
	case "jpeg":
		conf, dec = jpeg.DecodeConfig, jpeg.Decode
	case "gif":
		conf, dec = gif.DecodeConfig, gif.Decode
	case "webp":
		conf, dec = webp.DecodeConfig, webp.Decode
	default:
		return nil, errors.New("svg: unknown image format")
	}
	c, err := conf(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	n := int64(c.Width) * int64(c.Height)
	if c.Width <= 0 || c.Height <= 0 || n > maxImagePixels-*budget {
		return nil, errImageBudget
	}
	*budget += n
	img, err := dec(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); int64(b.Dx())*int64(b.Dy()) > n {
		return nil, errImageBudget // a frame larger than the header said
	}
	return img, nil
}

// parseDataURL decodes a data: URL (RFC 2397, with the fetch standard's
// rules: the body percent-decoded, base64 forgiving of white space; a
// missing media type is text/plain).
func parseDataURL(s string) (mime string, data []byte, ok bool) {
	comma := strings.IndexByte(s, ',')
	if comma < 0 {
		return "", nil, false
	}
	header := strings.TrimSpace(s[5:comma])
	body := percentDecode(s[comma+1:])
	isB64 := false
	if i := strings.LastIndexByte(header, ';'); i >= 0 {
		if strings.EqualFold(strings.TrimSpace(header[i+1:]), "base64") {
			isB64 = true
			header = header[:i]
		}
	}
	mime, _, _ = strings.Cut(header, ";")
	mime = strings.ToLower(strings.TrimSpace(mime))
	if !strings.Contains(mime, "/") {
		mime = "text/plain"
	}
	if !isB64 {
		return mime, body, true
	}
	data, ok = forgivingBase64(body)
	return mime, data, ok
}

// percentDecode decodes %XX sequences; a % that does not start one stays.
func percentDecode(s string) []byte {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if h, ok1 := unhex(s[i+1]); ok1 {
				if l, ok2 := unhex(s[i+2]); ok2 {
					out = append(out, h<<4|l)
					i += 2
					continue
				}
			}
		}
		out = append(out, s[i])
	}
	return out
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// forgivingBase64 decodes base64 as the fetch standard does: ASCII white
// space removed, padding optional.
func forgivingBase64(b []byte) ([]byte, bool) {
	clean := b[:0:0]
	for _, c := range b {
		switch c {
		case ' ', '\t', '\n', '\f', '\r':
		default:
			clean = append(clean, c)
		}
	}
	if len(clean)%4 == 0 {
		clean = bytes.TrimSuffix(clean, []byte("="))
		clean = bytes.TrimSuffix(clean, []byte("="))
	}
	if len(clean)%4 == 1 {
		return nil, false
	}
	out := make([]byte, base64.RawStdEncoding.DecodedLen(len(clean)))
	n, err := base64.RawStdEncoding.Decode(out, clean)
	if err != nil {
		return nil, false
	}
	return out[:n], true
}

// imageNode is an image element of the render tree.
type imageNode struct {
	data *imageData
	// t maps the image's own space (its pixels, the document's size) into
	// the element's user space.
	t gfx.Affine
	// clip is the viewport of a sliced image, in user space (hasClip).
	clip     gfx.Rect
	hasClip  bool
	bbox     gfx.Rect // the element's bounding box
	sampling gfx.Sampling
	hidden   bool
	layers   int // the layers nested in an SVG image
}

// imageNode converts an image element.
func (c *conv) imageNode(e *element, st *style, vp viewport) (node, bool) {
	href, ok := e.href()
	if !ok {
		return node{}, false
	}
	d := c.ld.load(href)
	if d == nil || !(d.w > 0 && d.h > 0) {
		return node{}, false
	}
	x := c.lengthAttr(e, "x", axisX, vp, st, 0)
	y := c.lengthAttr(e, "y", axisY, vp, st, 0)
	w, hasW := c.optLength(e, "width", axisX, vp, st)
	h, hasH := c.optLength(e, "height", axisY, vp, st)
	switch {
	case hasW && !hasH:
		h = float32(float64(d.h) * float64(w/d.w))
	case !hasW && hasH:
		w = float32(float64(d.w) * float64(h/d.h))
	case !hasW && !hasH:
		w, h = d.w, d.h
	}
	if !(w > 0 && h > 0) {
		return node{}, false
	}
	a := defaultAspect
	if v, ok := e.attr("preserveAspectRatio"); ok {
		if pa, ok := parseAspect(v); ok {
			a = pa
		}
	}
	in, ok := fitImage(d, gfx.RectXYWH(x, y, w, h), a)
	if !ok {
		return node{}, false
	}
	in.hidden = st.hidden
	in.sampling = c.imageSampling(e)
	if !c.chargeImage(in) {
		return node{}, false
	}
	return node{kind: kindImage, img: in}, true
}

// chargeImage charges a use of the image in: the area of a raster image, or
// all that the document of an SVG image draws, at the size it has here.
func (c *conv) chargeImage(in *imageNode) bool {
	d := in.data
	if d.doc == nil {
		return c.charge(cost{paint: 4 * c.cover(in.bbox.Width(), in.bbox.Height())}, 1, 1)
	}
	c.hasText = c.hasText || d.doc.src != nil // it needs the fonts too
	k, layers := d.doc.costWith(c.fonts, c.fontsGen, c.work)
	in.layers = int(layers)
	var a float64
	c.under(in.t, func() { a = c.pages(d.w, d.h, 1e9) })
	// Areas grow with the square of the size, lengths with the size.
	return c.charge(k, 1, max(a, math.Sqrt(a)))
}

// imageSampling returns the sampling of image-rendering on e.
func (c *conv) imageSampling(e *element) gfx.Sampling {
	if v, _, ok := c.ancestry(e).find(tImageRendering); ok {
		switch v {
		case "optimizeSpeed", "crisp-edges", "pixelated":
			return gfx.SampleNearest
		}
	}
	return gfx.SampleLinear
}

// fitImage places the image d in the viewport vp following a (usvg's
// fit_view_box and aligned_pos): a sliced image is clipped to vp. Ported
// from usvg 0.51.0 (parser/image.rs, tree/geom.rs; Copyright 2018 the Resvg
// Authors, Apache-2.0 OR MIT).
func fitImage(d *imageData, vp gfx.Rect, a aspect) (*imageNode, bool) {
	x, y, w, h := vp.X0, vp.Y0, vp.Width(), vp.Height()
	fw, fh := w, h
	if !a.none {
		rw := float32(float64(h) * float64(d.w) / float64(d.h))
		withH := rw >= w
		if a.slice {
			withH = rw <= w
		}
		if !withH {
			fw, fh = rw, h
		} else {
			fw, fh = w, float32(float64(w)*float64(d.h)/float64(d.w))
		}
	}
	ax, ay := x, y
	if !a.none {
		ax += float32(float64(w-fw) * float64(a.ax) / 2)
		ay += float32(float64(h-fh) * float64(a.ay) / 2)
	}
	in := &imageNode{
		data: d,
		t:    gfx.Affine{fw / d.w, 0, 0, fh / d.h, ax, ay},
		bbox: gfx.RectXYWH(ax, ay, fw, fh),
	}
	if a.slice {
		in.clip, in.hasClip = vp, true
		in.bbox = in.clip
	}
	return in, in.t.IsFinite() && in.bbox.IsFinite()
}

// optLength resolves an optional length attribute: ok is false when it is
// missing or invalid (auto).
func (c *conv) optLength(e *element, name string, ax axis, vp viewport, st *style) (float32, bool) {
	v, ok := e.attr(name)
	if !ok {
		return 0, false
	}
	l, ok := parseLength(v)
	if !ok {
		return 0, false
	}
	return l.resolve(ax, vp, st.fonts()), true
}

// image draws an image node.
func (dr *drawer) image(in *imageNode) {
	b := dr.b
	if in.hasClip {
		b.PushClipRect(in.clip)
	}
	b.PushTransform(in.t)
	d := in.data
	if d.raster != nil {
		r := d.raster.Bounds()
		b.DrawImage(d.raster, r, r, in.sampling)
	} else {
		// As an <img> shows it: its own currentColor, no overrides.
		d.doc.Draw(b, gfx.Rect{X1: d.w, Y1: d.h}, Options{CurrentColor: gfx.Black, Fonts: dr.opts.Fonts, FontsGen: dr.opts.FontsGen})
	}
	b.PopTransform()
	if in.hasClip {
		b.PopClip()
	}
}
