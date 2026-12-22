package golden

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// noisyImage is w x h pixels of a few colors in a pattern with repeats, which
// deflate matches across rows like it does in a screenshot.
func noisyImage(w, h int, opaque bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	seed := uint32(12345)
	for y := range h {
		for x := range w {
			seed = seed*1664525 + 1013904223
			v := uint8(seed >> 29) // 8 levels
			a := uint8(255)
			if !opaque {
				a = 255 - 30*uint8(1+(x/5+y/7)%4)
			}
			img.SetNRGBA(x, y, color.NRGBA{v * 30, uint8(x*3) + v, uint8(y*5) + v, a})
		}
	}
	return img
}

func TestEncodePNGRoundTrip(t *testing.T) {
	for _, size := range [][2]int{{1, 1}, {1, 9}, {9, 1}, {13, 9}, {64, 64}, {300, 40}} {
		for _, opaque := range []bool{true, false} {
			img := noisyImage(size[0], size[1], opaque)
			var buf bytes.Buffer
			if err := encodePNG(&buf, img); err != nil {
				t.Fatalf("%v opaque=%v: %v", size, opaque, err)
			}
			got, err := png.Decode(bytes.NewReader(buf.Bytes()))
			if err != nil {
				t.Fatalf("%v opaque=%v: image/png cannot read the file: %v", size, opaque, err)
			}
			if !bytes.Equal(toNRGBA(got).Pix, img.Pix) {
				t.Errorf("%v opaque=%v: the pixels changed in the round trip", size, opaque)
			}
			// The color type is the one image/png picks: RGB (decoded as
			// *image.RGBA) when opaque, RGBA (*image.NRGBA) otherwise.
			if _, isRGBA := got.(*image.RGBA); isRGBA != opaque {
				t.Errorf("%v opaque=%v: decoded as %T", size, opaque, got)
			}
		}
	}
}

func TestEncodePNGAllFilters(t *testing.T) {
	// Rows that favor each filter: flat, a horizontal ramp (sub), a vertical
	// ramp (up), a diagonal (average, Paeth). Every row filter must decode.
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			var v uint8
			switch {
			case y < 10:
				v = 90
			case y < 20:
				v = uint8(x * 6)
			case y < 30:
				v = uint8(y * 7)
			default:
				v = uint8((x + y) * 3)
			}
			img.SetNRGBA(x, y, color.NRGBA{v, v / 2, 255 - v, 255})
		}
	}
	var buf bytes.Buffer
	if err := encodePNG(&buf, img); err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(toNRGBA(got).Pix, img.Pix) {
		t.Error("the pixels changed in the round trip")
	}
}

func TestEncodePNGDeterministic(t *testing.T) {
	img := noisyImage(50, 30, false)
	var a, b bytes.Buffer
	if err := encodePNG(&a, img); err != nil {
		t.Fatal(err)
	}
	if err := encodePNG(&b, img); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("the same image encodes to different bytes")
	}
}

// TestEncodePNGLocalChange is why the encoder exists (ADR-346): a change of
// one pixel leaves most of the file as it was, so that git stores the new
// version as a short delta. The rows after the window of deflate (32 KiB, about
// 54 rows of 601 bytes here) the change can reach encode to the same bytes.
func TestEncodePNGLocalChange(t *testing.T) {
	const w, h = 200, 300
	img := noisyImage(w, h, true)
	changed := noisyImage(w, h, true)
	changed.SetNRGBA(77, 30, color.NRGBA{250, 1, 2, 255})

	var a, b bytes.Buffer
	if err := encodePNG(&a, img); err != nil {
		t.Fatal(err)
	}
	if err := encodePNG(&b, changed); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("a changed pixel left the file as it was")
	}
	// The deflate streams, without what a change always alters: the chunk
	// length and CRC around them, and the Adler-32 that ends the stream.
	da, db := deflateData(t, a.Bytes()), deflateData(t, b.Bytes())
	suffix := 0
	for suffix < len(da) && suffix < len(db) && da[len(da)-1-suffix] == db[len(db)-1-suffix] {
		suffix++
	}
	prefix := 0
	for prefix < len(da) && prefix < len(db) && da[prefix] == db[prefix] {
		prefix++
	}
	// Rows 0-29 before the change, rows 70-299 after the window, of 300.
	if suffix < len(da)/2 {
		t.Errorf("the two versions end with %d equal bytes of %d: the rows after the change should encode alike", suffix, len(da))
	}
	if prefix < len(da)/20 {
		t.Errorf("the two versions begin with %d equal bytes of %d: the rows before the change should encode alike", prefix, len(da))
	}
}

// deflateData returns the deflate stream of the one IDAT chunk of a PNG
// written by encodePNG, without the zlib header and the Adler-32.
func deflateData(t *testing.T, file []byte) []byte {
	t.Helper()
	rest := file[8:]
	for len(rest) >= 12 {
		n := int(rest[0])<<24 | int(rest[1])<<16 | int(rest[2])<<8 | int(rest[3])
		if string(rest[4:8]) == "IDAT" {
			return rest[8+2 : 8+n-4]
		}
		rest = rest[12+n:]
	}
	t.Fatal("no IDAT chunk")
	return nil
}

func TestEncodePNGRejectsEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := encodePNG(&buf, image.NewNRGBA(image.Rect(0, 0, 0, 5))); err == nil {
		t.Error("an image without width was written")
	}
}

// TestUpdateKeepsAnUnchangedGolden: regenerating a golden whose pixels did
// not change leaves the file as it is, so that an update does not rewrite the
// goldens that image/png (or an older encoder) wrote.
func TestUpdateKeepsAnUnchangedGolden(t *testing.T) {
	dir := t.TempDir()
	img := noisyImage(20, 10, false)
	var old bytes.Buffer
	if err := png.Encode(&old, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "case.png")
	if err := os.WriteFile(path, old.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv(UpdateEnv, "1")
	if f := run(t, "case", img, Dir(dir)); len(f.errors) != 0 {
		t.Fatal(f.errors)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, old.Bytes()) {
		t.Error("an update rewrote a golden whose pixels are the same")
	}

	img.SetNRGBA(3, 3, color.NRGBA{1, 2, 3, 255})
	if f := run(t, "case", img, Dir(dir)); len(f.errors) != 0 {
		t.Fatal(f.errors)
	}
	got, _ = os.ReadFile(path)
	if bytes.Equal(got, old.Bytes()) {
		t.Error("an update did not write a golden whose pixels changed")
	}
	t.Setenv(UpdateEnv, "")
	if f := run(t, "case", img, Dir(dir)); len(f.errors) != 0 {
		t.Errorf("the written golden does not match: %v", f.errors)
	}
}
