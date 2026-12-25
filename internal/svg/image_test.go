package svg

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

func pngBytes(t testing.TB, w, h int, c color.Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseDataURL(t *testing.T) {
	for _, tc := range []struct {
		in, mime, data string
		ok             bool
	}{
		{"data:image/png;base64,aGVs bG8=", "image/png", "hello", true},
		{"data:;base64,aGVsbG8", "text/plain", "hello", true},
		{"data:image/svg+xml,%3Csvg%2F%3E", "image/svg+xml", "<svg/>", true},
		{"data:image/svg+xml;charset=utf-8,<svg/>", "image/svg+xml", "<svg/>", true},
		{"data:image/png;base64,a", "", "", false},
		{"data:image/png;base64,a$==", "", "", false},
		{"data:image/png", "", "", false},
		{"data:text/plain,100%", "text/plain", "100%", true},
	} {
		mime, data, ok := parseDataURL(tc.in)
		if ok != tc.ok || ok && (mime != tc.mime || string(data) != tc.data) {
			t.Errorf("parseDataURL(%q) = %q, %q, %v; want %q, %q, %v", tc.in, mime, data, ok, tc.mime, tc.data, tc.ok)
		}
	}
}

func TestResourcePath(t *testing.T) {
	for _, tc := range []struct{ href, dir, want string }{
		{"a.png", "icons", "icons/a.png"},
		{"../a.png", "icons", "a.png"},
		{"/img/a.png", "icons", "img/a.png"},
		{"%69mage.png#frag", ".", "image.png"},
		{"a.png?x=1", "d", "d/a.png"},
		{"../../a.png", "icons", ""},
		{"https://example.com/a.png", ".", ""},
		{"file:///etc/passwd", ".", ""},
	} {
		got, err := resourcePath(tc.href, tc.dir)
		if (err != nil) != (tc.want == "") || got != tc.want {
			t.Errorf("resourcePath(%q, %q) = %q, %v; want %q", tc.href, tc.dir, got, err, tc.want)
		}
	}
}

// renderDoc draws doc at its size into a new image.
func renderDoc(doc *Doc) *image.RGBA {
	sz := doc.Size()
	b := gfx.NewBuilder()
	doc.Draw(b, gfx.RectXYWH(0, 0, sz.W, sz.H), Options{CurrentColor: gfx.Black})
	img := image.NewRGBA(image.Rect(0, 0, int(sz.W), int(sz.H)))
	raster.Render(img, b.Finish(), raster.Options{})
	return img
}

func TestImageSources(t *testing.T) {
	red := pngBytes(t, 4, 4, color.NRGBA{255, 0, 0, 255})
	b64 := base64.StdEncoding.EncodeToString(red)
	nested := `<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"><rect width="4" height="4" fill="#00f"/></svg>`
	fsys := fstest.MapFS{"art/red.png": {Data: red}, "art/doc.svg": {Data: []byte(nested)}}
	for _, tc := range []struct {
		name, href string
		resolve    bool
		want       color.RGBA // the center pixel
	}{
		{"data-png", "data:image/png;base64," + b64, false, color.RGBA{255, 0, 0, 255}},
		{"data-svg", "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(nested)), false, color.RGBA{0, 0, 255, 255}},
		{"external-without-resolver", "red.png", false, color.RGBA{}},
		{"external", "red.png", true, color.RGBA{255, 0, 0, 255}},
		{"external-svg", "doc.svg", true, color.RGBA{0, 0, 255, 255}},
		{"missing", "nope.png", true, color.RGBA{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="20" height="20">` +
				`<image x="2" y="2" width="16" height="16" xlink:href="` + tc.href + `"/></svg>`
			var opts ParseOptions
			if tc.resolve {
				opts.Resolve = FSResolver(fsys, "art/page.svg")
			}
			doc, err := ParseWith([]byte(src), opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := renderDoc(doc).RGBAAt(10, 10); got != tc.want {
				t.Errorf("center pixel %v, want %v", got, tc.want)
			}
		})
	}
}

// A photo in a document is turned as its Exif data says, as Chromium does
// (ADR-423).
func TestImageOrientation(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 16, 8)) // red at the left, and blue
	for i := range 16 * 8 {
		c := color.RGBA{B: 255, A: 255}
		if i%16 < 8 {
			c = color.RGBA{R: 255, A: 255}
		}
		m.SetRGBA(i%16, i/16, c)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	photo := "\xff\xd8\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00" + b.String()[2:]
	doc, err := ParseWith([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><image href="data:image/jpeg;base64,`+
		base64.StdEncoding.EncodeToString([]byte(photo))+`"/></svg>`), ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	fb := renderDoc(doc)
	if top, bottom, right := fb.RGBAAt(4, 4), fb.RGBAAt(4, 12), fb.RGBAAt(12, 4); top.R < 200 || bottom.B < 200 || right.A != 0 {
		t.Errorf("red on top is %v, blue below %v, and nothing at the right %v", top, bottom, right)
	}
}

func TestImageLimits(t *testing.T) {
	// A PNG header that claims 100000 x 100000 pixels is refused before it
	// is decoded.
	var hdr bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 1, 1))
	png.Encode(&hdr, img)
	data := hdr.Bytes()
	// IHDR's width and height are bytes 16..24, its CRC 29..33.
	copy(data[16:24], []byte{0, 1, 0x86, 0xa0, 0, 1, 0x86, 0xa0})
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	if c, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || c.Width != 100000 {
		t.Fatalf("bad test header: %v %v", c, err)
	}
	budget := int64(0)
	if _, err := decodeRaster(data, &budget); err != errImageBudget {
		t.Errorf("a 10 Gpx image: %v, want errImageBudget", err)
	}
	// SVG images nested beyond maxImageDepth draw nothing.
	inner := `<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"><rect width="4" height="4"/></svg>`
	for i := 0; i < maxImageDepth+1; i++ {
		inner = `<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"><image width="4" height="4" href="data:image/svg+xml;base64,` +
			base64.StdEncoding.EncodeToString([]byte(inner)) + `"/></svg>`
	}
	doc, err := Parse([]byte(inner))
	if err != nil {
		t.Fatal(err)
	}
	if got := renderDoc(doc).RGBAAt(2, 2); got.A != 0 {
		t.Errorf("an image nested %d deep was drawn", maxImageDepth+2)
	}
	if !strings.Contains(inner, "data:") {
		t.Fatal("bad test")
	}
}

// TestPatternTilesShared: the shapes that a pattern fills share its tile,
// however many and wherever they are, unless the tile depends on their
// size.
func TestPatternTilesShared(t *testing.T) {
	rects := func(attrs string) string {
		var b strings.Builder
		for i := range 200 {
			fmt.Fprintf(&b, `<g transform="translate(%d 0)"><rect x="%d" width="5" height="5" %s/></g>`, i%7, i%90, attrs)
		}
		return b.String()
	}
	body := `<path d="M0 0L100 100" stroke="currentColor"/>`
	for _, c := range []struct {
		name, doc string
		opts      Options
		tiles     int
	}{
		{"user space", `<pattern id="p" patternUnits="userSpaceOnUse" width="100" height="100">` + body + `</pattern>` + rects(`fill="url(#p)"`), Options{}, 1},
		{"recolored", `<pattern id="p" patternUnits="userSpaceOnUse" width="100" height="100">` + body + `</pattern>` + rects(`fill="url(#p)"`), Options{CurrentColor: gfx.Color{R: 1, A: 1}}, 1},
		{"bounding box", `<pattern id="p" width=".5" height=".5">` + body + `</pattern>` + rects(`fill="url(#p)"`), Options{}, 1},
		{"opacity", `<pattern id="p" patternUnits="userSpaceOnUse" width="9" height="9">` + body + `</pattern>` + rects(`fill="url(#p)" fill-opacity=".5"`) + rects(`fill="url(#p)"`), Options{}, 2},
		{"uses", `<pattern id="p" patternUnits="userSpaceOnUse" width="9" height="9">` + body + `</pattern><defs><g id="g">` + rects(`fill="url(#p)"`) + `</g></defs><use href="#g"/><use href="#g" x="3"/>`, Options{}, 1},
	} {
		d, err := Parse([]byte(svgDoc(c.doc)))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		l := d.Record(c.opts)
		tiles := map[*gfx.Tile]bool{}
		offsets := map[gfx.Affine]bool{}
		for i := range l.Len() {
			if f, ok := l.At(i).(gfx.FillPath); ok {
				p := f.Paint.(gfx.ListPattern)
				tiles[p.Tile], offsets[p.Transform] = true, true
			}
		}
		if len(tiles) != c.tiles {
			t.Errorf("%s: %d tiles, want %d", c.name, len(tiles), c.tiles)
		}
		if c.name == "bounding box" && len(offsets) != 90 {
			t.Errorf("%s: %d offsets, want 90", c.name, len(offsets))
		}
	}
}
