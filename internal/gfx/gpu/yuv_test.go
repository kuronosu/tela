package gpu

import (
	"encoding/binary"
	"image"
	"math"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// TestYUVTexture checks the layout of the planes in their texture.
func TestYUVTexture(t *testing.T) {
	for _, c := range []struct {
		w, h   int
		chroma gfx.YUVChroma
		want   [4]int // w, h, crX, crY
	}{
		{1920, 1080, gfx.YUV420, [4]int{1920, 1620, 960, 1080}},
		{121, 67, gfx.YUV420, [4]int{122, 101, 61, 67}}, // odd: the chroma rows are 2*61 wide
		{121, 67, gfx.YUV422, [4]int{122, 134, 61, 67}},
		{119, 69, gfx.YUV440, [4]int{119, 139, 0, 104}},
		{120, 68, gfx.YUV444, [4]int{120, 204, 0, 136}},
		{120, 68, gfx.YUV400, [4]int{120, 68, 0, 0}},
		{1, 1, gfx.YUV420, [4]int{2, 2, 1, 1}},
	} {
		p := &gfx.YUV{Width: c.w, Height: c.h, Chroma: c.chroma}
		w, h, x, y := YUVTexture(p)
		if got := [4]int{w, h, x, y}; got != c.want {
			t.Errorf("%dx%d %v: %v, want %v", c.w, c.h, c.chroma, got, c.want)
		}
	}
}

// TestYUVStaged checks that the planes are staged packed, from padded
// strides, at offsets that are multiples of 4.
func TestYUVStaged(t *testing.T) {
	p := gfxtest.YUVBars(13, 7, gfx.YUV420, 10, gfx.BT709, false) // strides padded by 5 bytes
	buf := make([]byte, yuvStaged(p))
	off := stageYUV(buf, p)
	if want := [3]int{0, 184, 184 + 56}; off != want || len(buf) != 184+56+56 {
		t.Fatalf("offsets %v in %d bytes, want %v in %d", off, len(buf), want, 184+56+56)
	}
	for i := range 3 {
		w, h := p.PlaneSize(i)
		for y := range h {
			for x := range w {
				got := binary.LittleEndian.Uint16(buf[off[i]+2*(y*w+x):])
				want := binary.LittleEndian.Uint16(p.Planes[i][y*p.Stride[i]+2*x:])
				if got != want {
					t.Fatalf("plane %d (%d, %d): %#x, want %#x", i, x, y, got, want)
				}
			}
		}
	}
}

// TestEncodeYUV checks what a frame of a picture's planes holds: the upload
// of the planes, not of pixels, with the instance's SlotYUV; one texture per
// stream; and the pixels of the picture when its texture would be larger
// than the device's.
func TestEncodeYUV(t *testing.T) {
	size := image.Pt(400, 100)
	e := &Encoder{}
	frame := func() *gfx.Image {
		return gfx.NewYUVImage(gfxtest.YUVBars(30, 20, gfx.YUV422, 10, gfx.BT2020, true), 7)
	}
	still := gfx.NewImagePremul(10, 10, make([]byte, 400))
	var prev *gfx.Image
	for i := range 3 {
		img := frame()
		f := e.Encode(drawImages(still, img), size, Options{})
		e.EndFrame()
		ups := f.Images
		if i == 0 {
			ups = ups[1:] // still
		}
		if len(ups) != 1 || ups[0].ID != img.ID()|yuvID || ups[0].YUV == nil || ups[0].Pix != nil ||
			ups[0].Width != 30 || ups[0].Height != 40 {
			t.Fatalf("frame %d uploads %+v", i, ups)
		}
		if prev != nil && !slices.Equal(f.Releases, []uint64{prev.ID() | yuvID}) {
			t.Fatalf("frame %d releases %v, want the frame before", i, f.Releases)
		}
		if got := e.Memory().Images; got != 400+2*30*40 {
			t.Fatalf("frame %d: %d bytes of images, want the still's and one texture of planes", i, got)
		}
		if got := imagesOf(f); got[len(got)-1] != img.ID()|yuvID {
			t.Errorf("frame %d: the batch reads %v", i, got)
		}
		in := lastInstance(f)
		k := img.External().(gfx.YUVExternal).YUV().Coefficients()
		if in[SlotHead][0]&FlagYUV == 0 || f32(in[SlotYUV][0]) != 30 || f32(in[SlotYUV][3]) != 20 ||
			f32(in[SlotYUV+1][0]) != 15 || f32(in[SlotYUV+1][1]) != 20 || f32(in[SlotYUV+1][2]) != 1 ||
			f32(in[SlotYUV+1][3]) != 1023 || f32(in[SlotYUV+2][0]) != float32(k.Y) || f32(in[SlotYUV+3][0]) != float32(k.BU) {
			t.Errorf("frame %d: the instance has flags %#x and SlotYUV %v", i, in[SlotHead][0], in[SlotYUV:SlotYUV+yuvSlots])
		}
		prev = img
	}
	// Drawn again, a frame uploads nothing.
	if f := e.Encode(drawImages(still, prev), size, Options{}); len(f.Images) != 0 || len(f.Releases) != 0 {
		t.Errorf("a frame drawn again: %d uploads, releases %v", len(f.Images), f.Releases)
	}
	// A frame of pixels of the same stream replaces the planes.
	pix := gfx.NewStreamImage(30, 20, make([]byte, 4*30*20), true, 7)
	if f := e.Encode(drawImages(still, pix), size, Options{}); !slices.Equal(f.Releases, []uint64{prev.ID() | yuvID}) {
		t.Errorf("a frame of pixels releases %v, want the planes of the frame before", f.Releases)
	}
	// Too large for the device's textures, its pixels are uploaded.
	e = &Encoder{Limits: Limits{MaxTextureSize: 32}}
	img := frame()
	f := e.Encode(drawImages(img), size, Options{})
	if len(f.Images) != 1 || f.Images[0].ID != img.ID() || f.Images[0].YUV != nil || len(f.Images[0].Pix) != 4*30*20 {
		t.Fatalf("a picture larger than the textures: uploads %+v", f.Images)
	}
	if in := lastInstance(f); in[SlotHead][0]&FlagYUV != 0 {
		t.Error("the pixels of a picture are read as its planes")
	}
}

// lastInstance returns the last instance of f.
func lastInstance(f *Frame) instance {
	var in instance
	b := f.Instances[len(f.Instances)-InstanceSize:]
	for s := range in {
		for c := range 4 {
			in[s][c] = binary.LittleEndian.Uint32(b[16*s+4*c:])
		}
	}
	return in
}

func f32(b uint32) float32 { return math.Float32frombits(b) }
