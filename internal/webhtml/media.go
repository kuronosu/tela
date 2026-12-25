package webhtml

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"sync"

	_ "image/gif"
	_ "image/jpeg"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/webfont"
)

// Asset is a file that a page refers to.
type Asset struct {
	Name string // "tela-3f2a….png": its content names it, so it never changes
	Type string
	Data []byte
}

// inlineImage is the size up to which an image is written in the page: less
// than what a request costs.
const inlineImage = 2 << 10

// picture is an image as a page shows it.
type picture struct {
	url  string
	w, h int // its natural size, 0 when it has none
	file *Asset
}

func newAsset(data []byte, mime, ext string) *Asset {
	return &Asset{Name: webfont.FileName(data, ext), Type: mime, Data: data}
}

// imageType returns the type of an image file and its extension, for the
// formats that Tela and the browsers read; "" for others.
func imageType(data []byte) (mime, ext string) {
	has := func(s string) bool { return bytes.HasPrefix(data, []byte(s)) }
	switch {
	case has("\x89PNG\r\n"):
		return "image/png", ".png"
	case has("\xff\xd8\xff"):
		return "image/jpeg", ".jpg"
	case has("GIF8"):
		return "image/gif", ".gif"
	case has("RIFF") && len(data) > 12 && string(data[8:12]) == "WEBP":
		return "image/webp", ".webp"
	}
	if head := bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), " \t\r\n"); len(head) > 0 && head[0] == '<' {
		return "image/svg+xml", ".svg" // in an img it runs no script
	}
	return "", ""
}

// encoded returns the picture of an image file.
func encoded(data []byte) (*picture, error) {
	mime, ext := imageType(data)
	if mime == "" {
		return nil, errors.New("not a PNG, JPEG, GIF, WebP or SVG image")
	}
	p := &picture{}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		p.w, p.h = orient.OfImage(data).Size(cfg.Width, cfg.Height)
	}
	if len(data) <= inlineImage {
		p.url = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
		return p, nil
	}
	p.file = newAsset(data, mime, ext)
	return p, nil
}

// FindAsset returns the file name of a page among the registered assets: a
// server that has not made the page itself yet (another of several, or one
// that started again) is asked for it too.
func FindAsset(name string) *Asset {
	base, ext, _ := strings.Cut(strings.TrimPrefix(name, "tela."), ".")
	var found *Asset
	for _, fsys := range core.Assets() {
		_ = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || found != nil || !d.Type().IsRegular() {
				return nil
			}
			key := assetFile{path, 0}
			if i, err := d.Info(); err == nil {
				key.size = i.Size()
			}
			sum, ok := assetSums.Load(key)
			if ok && sum != base {
				return nil
			}
			data, err := fs.ReadFile(fsys, path)
			if err != nil {
				return nil
			}
			mime, e := imageType(data)
			if mime == "" {
				assetSums.Store(key, "")
				return nil
			}
			a := newAsset(data, mime, e)
			assetSums.Store(key, strings.TrimSuffix(strings.TrimPrefix(a.Name, "tela."), e))
			if a.Name == name && e == "."+ext {
				found = a
			}
			return nil
		})
	}
	return found
}

// assetSums are the hashes of the registered assets, by assetFile.
var assetSums sync.Map

type assetFile struct {
	path string
	size int64
}

// use returns the URL of p in the page, and adds its file to it.
func (e *emitter) use(p *picture) string {
	if p.file == nil {
		return p.url
	}
	e.page.asset(p.file)
	return e.r.assetURL(p.file.Name)
}

// imageKey names what a picture was made of.
type imageKey struct {
	path string // of the registered assets
	data *byte  // of a slice of an image file
	size int
	pix  [32]byte // the hash of an image's pixels
}

// keep returns the picture of k, made once.
func (s *state) keep(k imageKey, make func() (*picture, error)) (*picture, error) {
	if p, ok := s.pictures.Load(k); ok {
		return p.(*picture), nil
	}
	p, err := make()
	if err == nil {
		s.pictures.Store(k, p)
		s.held.Add(1)
		if s.bytes.Add(int64(k.size)); p.file != nil { // the key keeps its bytes
			s.bytes.Add(int64(len(p.file.Data)))
		}
	}
	return p, err
}

// source returns the picture of an Img.
func (s *state) source(m *core.MarkupImage) (*picture, error) {
	switch {
	case m.Image != nil:
		return s.raster(m.Image)
	case m.FS != nil: // which may change, and may be no key
	case m.Path != "":
		return s.keep(imageKey{path: m.Path}, func() (*picture, error) { return load(m) })
	case len(m.Bytes) > 0:
		return s.keep(imageKey{data: &m.Bytes[0], size: len(m.Bytes)}, func() (*picture, error) { return load(m) })
	}
	return load(m)
}

func load(m *core.MarkupImage) (*picture, error) {
	data, err := bytesOf(m)
	if err != nil {
		return nil, err
	}
	return encoded(data)
}

// bytesOf reads the file of m.
func bytesOf(m *core.MarkupImage) ([]byte, error) {
	switch {
	case m.FS != nil:
		return fs.ReadFile(m.FS, m.Path)
	case m.Path != "":
		f, err := core.OpenAsset(m.Path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(f)
	}
	return m.Bytes, nil
}

// raster returns the picture of the pixels of img.
func (s *state) raster(img image.Image) (*picture, error) {
	b := img.Bounds()
	var pix []byte
	h := sha256.New()
	switch p := img.(type) {
	case *image.RGBA:
		pix = p.Pix
		fmt.Fprint(h, "rgba", p.Stride)
	case *image.NRGBA:
		pix = p.Pix
		fmt.Fprint(h, "nrgba", p.Stride)
	default:
		return encode(img)
	}
	fmt.Fprint(h, b)
	h.Write(pix)
	return s.keep(imageKey{pix: [32]byte(h.Sum(nil))}, func() (*picture, error) { return encode(img) })
}

func encode(img image.Image) (*picture, error) {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return encoded(b.Bytes())
}

// assetMark is before the name of an asset in the CSS of a rule, which
// pages of several folders share.
const assetMark = "tela-asset:"

// layerImage returns the CSS image of a background layer with a file.
func (s *state) layerImage(l *style.BackgroundLayer) string {
	if l.URL == "" && l.Image == nil {
		return ""
	}
	p, err := s.source(&core.MarkupImage{Path: l.URL, Image: l.Image})
	switch {
	case err != nil:
		return ""
	case p.file == nil:
		return "url(" + cssString(p.url) + ")"
	}
	s.files.Store(p.file.Name, p.file)
	return `url("` + assetMark + p.file.Name + `")`
}

// tinted returns img painted with c through its alpha.
func tinted(img image.Image, c gfx.Color) image.Image {
	c = c.Clamp()
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	v := func(f float32) byte { return byte(f*255 + 0.5) }
	for y := range b.Dy() {
		for x := range b.Dx() {
			_, _, _, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			copy(out.Pix[out.PixOffset(x, y):], []byte{v(c.R), v(c.G), v(c.B), v(float32(a) / 0xffff * c.A)})
		}
	}
	return out
}

// media writes an Img, an Icon, a Canvas or a Texture.
func (e *emitter) media(n *core.MarkupNode, classes []string, inline string, cx context) {
	if n.Kind == style.KindSVG {
		e.icon(n, classes, inline, cx)
		return
	}
	alt, hasAlt := "", false
	for _, a := range n.Attrs {
		if a.Name == "alt" {
			alt, hasAlt = a.Value, true
		}
	}
	var pic, dark *picture
	var err error
	dense := "" // the density of a canvas's picture
	switch {
	case n.Kind == style.KindTexture:
		classes = append(classes, "tela-canvas")
		e.needs(n, "the frames of a texture")
	case n.Kind == style.KindCanvas:
		classes = append(classes, "tela-canvas")
		if n.Canvas != nil {
			if pic, err = e.st.raster(n.Canvas); err == nil && e.canvases < len(e.dark) {
				if d := e.dark[e.canvases].Canvas; d != nil && !bytes.Equal(d.Pix, n.Canvas.Pix) {
					dark, err = e.st.raster(d)
				}
			}
			if pic != nil {
				pic = &picture{url: pic.url, file: pic.file, w: pic.w / canvasScale, h: pic.h / canvasScale}
				dense = " " + strconv.Itoa(canvasScale) + "x"
			}
		}
		e.canvases++
	case n.Image != nil:
		if pic, err = e.st.source(n.Image); err != nil {
			e.warn(n, "the image is left out: %v", err)
			pic, err = nil, nil
		} else if n.Tint != nil {
			if pic, err = e.st.tint(n.Image, *n.Tint); err != nil {
				e.warn(n, "the image is shown without its tint: %v", err)
				pic, err = e.st.source(n.Image)
			}
		}
	}
	if err != nil {
		e.warn(n, "the picture is left out: %v", err)
	}
	if pic == nil {
		if n.Kind != style.KindCanvas && n.Kind != style.KindTexture {
			// Its box, with what is said of it.
			e.html.WriteString("<span")
			role := n.Role
			if role == "" && alt != "" {
				role = "img"
				e.attr("aria-label", alt)
			}
			e.common(n, append(classes, "tela-block"), inline, role, cx.scheme)
			e.html.WriteString("></span>")
			return
		}
		pic = &picture{url: emptyCanvas, w: 300, h: 150}
	}
	if dark != nil {
		e.html.WriteString(`<picture class="tela-in"><source media="(prefers-color-scheme:dark)"`)
		e.attr("srcset", e.use(dark)+dense)
		e.html.WriteByte('>')
	}
	e.html.WriteString("<img")
	e.attr("src", e.use(pic))
	if dense != "" {
		e.attr("srcset", e.use(pic)+dense)
	}
	if hasAlt || n.Kind == style.KindCanvas || n.Kind == style.KindTexture {
		e.attr("alt", alt)
	}
	if pic.w > 0 && pic.h > 0 {
		// The browser keeps the place of an image that has not arrived.
		e.attr("width", strconv.Itoa(pic.w))
		e.attr("height", strconv.Itoa(pic.h))
	}
	e.html.WriteString(` decoding="async"`)
	e.common(n, classes, inline, n.Role, cx.scheme)
	e.html.WriteByte('>')
	if dark != nil {
		e.html.WriteString("</picture>")
	}
}

// canvasScale is the scale of the picture of a canvas.
const canvasScale = 2

// emptyCanvas is the picture of a canvas without one: it has its size.
const emptyCanvas = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='300' height='150'/%3E"

// tint returns the picture of m tinted with c.
func (s *state) tint(m *core.MarkupImage, c gfx.Color) (*picture, error) {
	img := m.Image
	if img == nil {
		data, err := bytesOf(m)
		if err != nil {
			return nil, err
		}
		if img, _, err = image.Decode(bytes.NewReader(data)); err != nil {
			return nil, err
		}
		if turn := orient.OfImage(data); turn != (orient.Turn{}) {
			g := gfx.NewTurnedImage(img, turn)
			img = &image.RGBA{Pix: g.Pix(), Stride: g.Stride(), Rect: image.Rect(0, 0, g.Width(), g.Height())}
		}
	}
	return s.raster(tinted(img, c))
}

// ---------------------------------------------------------------------
// Icons.

// iconDoc is an SVG document as it is written in a page.
type iconDoc struct {
	attrs string // of the svg element, without its size
	body  string
	lost  []string // the elements left out
	err   error
}

// iconUse is an icon of a page: written in place while it is used once, and
// as a symbol from its second use on.
type iconUse struct {
	doc *iconDoc
	id  string
	n   int
}

// icon reads an SVG document, keeping what draws and nothing else: no
// scripts, handlers, links or files of others.
func (s *state) icon(text string) *iconDoc {
	if d, ok := s.icons.Load(text); ok {
		return d.(*iconDoc)
	}
	d := &iconDoc{}
	d.err = d.read(text)
	s.icons.Store(text, d)
	s.held.Add(1)
	return d
}

var svgElements = map[string]bool{
	"svg": true, "g": true, "defs": true, "symbol": true, "use": true, "title": true, "desc": true,
	"path": true, "rect": true, "circle": true, "ellipse": true, "line": true, "polyline": true, "polygon": true,
	"text": true, "tspan": true, "clipPath": true, "mask": true, "pattern": true, "linearGradient": true,
	"radialGradient": true, "stop": true, "marker": true, "filter": true, "feBlend": true, "feColorMatrix": true,
	"feComponentTransfer": true, "feComposite": true, "feConvolveMatrix": true, "feDiffuseLighting": true,
	"feDisplacementMap": true, "feDistantLight": true, "feDropShadow": true, "feFlood": true, "feFuncA": true,
	"feFuncB": true, "feFuncG": true, "feFuncR": true, "feGaussianBlur": true, "feMerge": true, "feMergeNode": true,
	"feMorphology": true, "feOffset": true, "fePointLight": true, "feSpecularLighting": true, "feSpotLight": true,
	"feTile": true, "feTurbulence": true,
}

// svgValue returns an attribute value without what loads or runs something,
// its ids with prefix.
func svgValue(name, v, prefix string) (string, bool) {
	low := strings.ToLower(name)
	switch {
	case strings.HasPrefix(low, "on"), low == "class", low == "style" && strings.ContainsAny(v, "\\@<\"'"):
		return "", false // a class would be one of the page
	case low == "id":
		return prefix + v, true
	case low == "href":
		if id, ok := strings.CutPrefix(strings.TrimSpace(v), "#"); ok {
			return "#" + prefix + id, true
		}
		return "", false
	}
	var b strings.Builder
	for {
		i := strings.Index(strings.ToLower(v), "url(")
		if i < 0 {
			b.WriteString(v)
			return b.String(), true
		}
		j := strings.IndexByte(v[i:], ')')
		if j < 0 {
			return "", false
		}
		id, ok := strings.CutPrefix(strings.Trim(v[i+4:i+j], ` "'`), "#")
		if !ok {
			return "", false
		}
		b.WriteString(v[:i] + "url(#" + prefix + id + ")")
		v = v[i+j+1:]
	}
}

func (d *iconDoc) read(text string) error {
	dec := xml.NewDecoder(strings.NewReader(text))
	dec.Strict = true
	dec.Entity = map[string]string{}
	// The ids of an icon are its own: those of two icons are often the same.
	prefix := ""
	if strings.Contains(text, "id=") {
		prefix = newAsset([]byte(text), "", "").Name[5:11] + "-"
	}
	var out strings.Builder
	depth, skip := 0, 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if skip > 0 || !svgElements[t.Name.Local] || depth == 1 && t.Name.Local != "svg" {
				if depth == 1 {
					return errors.New("the document is not an svg")
				}
				if n := t.Name.Local; skip == 0 && !slices.Contains(d.lost, n) {
					d.lost = append(d.lost, n)
				}
				skip++
				continue
			}
			var b strings.Builder
			for _, a := range t.Attr {
				name := a.Name.Local
				switch {
				case a.Name.Space == "xmlns" || name == "xmlns", a.Name.Space != "" && name != "href" && a.Name.Space != "http://www.w3.org/2000/svg":
					continue
				case depth == 1 && (name == "width" || name == "height" || name == "class" || name == "id" || name == "version"):
					continue
				}
				if !isAttrName(name) {
					continue
				}
				if v, ok := svgValue(name, a.Value, prefix); ok {
					b.WriteString(" " + name + `="` + attrEscaper.Replace(v) + `"`)
				}
			}
			if depth == 1 {
				d.attrs = b.String()
				if !strings.Contains(d.attrs, " viewBox=") {
					d.attrs += viewBox(t.Attr)
				}
				continue
			}
			out.WriteString("<" + t.Name.Local + b.String() + ">")
		case xml.EndElement:
			depth--
			if skip > 0 {
				skip--
				continue
			}
			if depth > 0 {
				out.WriteString("</" + t.Name.Local + ">")
			}
		case xml.CharData:
			if s := string(t); skip == 0 && depth > 1 && strings.TrimSpace(s) != "" {
				out.WriteString(textEscaper.Replace(s))
			}
		}
	}
	d.body = out.String()
	if d.attrs == "" && d.body == "" {
		return errors.New("the document is empty")
	}
	return nil
}

// viewBox is the viewBox that the size of a document without one gives.
func viewBox(as []xml.Attr) string {
	size := map[string]float64{}
	for _, a := range as {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(a.Value, "px"), 64); err == nil {
			size[a.Name.Local] = v
		}
	}
	if size["width"] <= 0 || size["height"] <= 0 {
		return ""
	}
	return ` viewBox="0 0 ` + num(float32(size["width"])) + " " + num(float32(size["height"])) + `"`
}

func isAttrName(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return s != ""
}

// countIcons counts the uses of each icon of the page, before it is
// written.
func (e *emitter) countIcons(n *core.MarkupNode) {
	if n.Icon != "" {
		u := e.icons[n.Icon]
		if u == nil {
			u = &iconUse{doc: e.st.icon(n.Icon)}
			e.icons[n.Icon] = u
		}
		u.n++
	}
	for _, c := range n.Children {
		e.countIcons(c)
	}
}

// symbolSize is the size of an icon's content from which using it again
// is shorter than writing it.
const symbolSize = 60

func (e *emitter) icon(n *core.MarkupNode, classes []string, inline string, cx context) {
	e.html.WriteString("<svg")
	u := e.icons[n.Icon]
	if u != nil && u.doc.err != nil {
		e.warn(n, "the icon is left out: %v", u.doc.err)
		u = nil
	}
	if u != nil {
		if len(u.doc.lost) > 0 {
			e.warn(n, "the icon is shown without its %s elements", strings.Join(u.doc.lost, ", "))
		}
		e.html.WriteString(u.doc.attrs)
	}
	role := n.Role
	if role == "" {
		role = "img"
		for _, a := range n.Attrs {
			if a.Name == "aria-hidden" && a.Value == "true" {
				role = ""
			}
		}
	}
	e.common(n, classes, inline, role, cx.scheme)
	e.html.WriteByte('>')
	if u != nil {
		if u.n > 1 && len(u.doc.body) > symbolSize {
			if u.id == "" {
				u.id = "tela-i" + strconv.Itoa(len(e.defs))
				e.defs = append(e.defs, u)
			}
			e.html.WriteString(`<use href="#` + u.id + `"></use>`)
		} else {
			e.html.WriteString(u.doc.body)
		}
	}
	e.html.WriteString("</svg>")
}
