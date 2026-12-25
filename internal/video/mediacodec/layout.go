package mediacodec

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// The color formats (MediaCodecInfo.CodecCapabilities). Most codecs give NV12 or
// I420, whatever was asked for.
const (
	planar       = 19         // COLOR_FormatYUV420Planar: I420
	packedPlanar = 20         // COLOR_FormatYUV420PackedPlanar: I420
	semiPlanar   = 21         // COLOR_FormatYUV420SemiPlanar: NV12
	packedSemi   = 39         // COLOR_FormatYUV420PackedSemiPlanar: NV12
	p010         = 54         // COLOR_FormatYUVP010
	flexible     = 0x7f420888 // COLOR_FormatYUV420Flexible: any that image tells of
)

// layout is what the output format of a codec says of its pictures.
type layout struct {
	width, height int // of the buffer, 0 when it does not say
	color         int
	stride, slice int // the rows, in bytes, and how many the luma has; 0 when it does not say
	// left to bottom are the crop, the last column and row included.
	crop                     bool
	left, top, right, bottom int
	standard, colorRange     int    // as MediaFormat numbers them, 0 for unsaid
	image                    []byte // "image-data", a MediaImage2 (VideoAPI.h)
}

// raw finds the planes of a picture in the buffer b. swap is whether the chroma
// planes come one for the other.
func (l layout) raw(b []byte) (r planes.Raw, swap bool, err error) {
	if l.color == flexible {
		return l.fromImage(b)
	}
	r.Depth = 8
	size := 1
	if l.color == p010 {
		r.Depth, size = 10, 2
	}
	stride, slice := l.stride, l.slice
	if stride <= 0 {
		stride = l.width * size
	}
	if slice <= 0 {
		slice = l.height
	}
	if stride <= 0 || slice <= 0 {
		return r, false, fmt.Errorf("pictures without a size")
	}
	rest := func(at int) []byte { return b[min(at, len(b)):] }
	r.Y, r.YStride = b, stride
	at := stride * slice
	switch l.color {
	case semiPlanar, packedSemi, p010:
		r.U, r.UStride = rest(at), stride
	case planar, packedPlanar:
		half := (stride + 1) / 2
		r.U, r.UStride = rest(at), half
		r.V, r.VStride = rest(at+half*((slice+1)/2)), half
	default:
		return r, false, fmt.Errorf("pictures whose color format is %#x", l.color)
	}
	return r, false, nil
}

// fromImage reads where the planes are from the MediaImage2, which every codec
// gives with a flexible format.
func (l layout) fromImage(b []byte) (r planes.Raw, swap bool, err error) {
	bad := fmt.Errorf("pictures of a flexible format that does not say its planes")
	if len(l.image) < 6*4+3*20 {
		return r, false, bad
	}
	at := func(i int) int { return int(int32(binary.LittleEndian.Uint32(l.image[4*i:]))) }
	const yuv = 1
	depth, allocated := at(4), at(5)
	type plane struct{ offset, column, row, across, down int }
	var p [3]plane
	for i := range p {
		p[i] = plane{at(6 + 5*i), at(7 + 5*i), at(8 + 5*i), at(9 + 5*i), at(10 + 5*i)}
		if p[i].offset < 0 || p[i].offset > len(b) {
			return r, false, bad
		}
	}
	size := allocated / 8
	if at(0) != yuv || at(1) != 3 || p[0].column != size || !(depth == 8 && size == 1 || depth == 10 && size == 2) ||
		p[1].across != 2 || p[1].down != 2 || p[1].column != p[2].column || p[1].row != p[2].row {
		return r, false, fmt.Errorf("pictures of %d planes in %d bits that are not 4:2:0", at(1), depth)
	}
	r = planes.Raw{Depth: depth, Y: b[p[0].offset:], YStride: p[0].row, U: b[p[1].offset:], UStride: p[1].row}
	switch {
	case p[1].column == size:
		r.V, r.VStride = b[p[2].offset:], p[2].row
	case p[1].column == 2*size && p[2].offset == p[1].offset+size:
	case p[1].column == 2*size && p[1].offset == p[2].offset+size: // NV21
		r.U, swap = b[p[2].offset:], true
	default:
		return r, false, bad
	}
	return r, swap, nil
}

// picture copies the picture in the buffer b to m, whose size, depth, matrix
// and range are those of the stream.
func (l layout) picture(m *media.Frame, b []byte, pool *planes.Pool) error {
	r, swap, err := l.raw(b)
	if err != nil {
		return err
	}
	w, h := l.width, l.height
	if l.crop {
		w, h = l.right-l.left+1, l.bottom-l.top+1
		r = r.Crop(l.left, l.top)
	}
	// The size of the stream is that of its cropped picture. A codec that says
	// another one, larger, tells of its buffer.
	if m.Width <= 0 || w > 0 && w < m.Width {
		m.Width = w
	}
	if m.Height <= 0 || h > 0 && h < m.Height {
		m.Height = h
	}
	switch l.standard {
	case 1: // COLOR_STANDARD_BT709
		m.Matrix = media.MatrixBT709
	case 2, 4: // BT601_PAL, BT601_NTSC
		m.Matrix = media.MatrixBT601
	case 6: // BT2020
		m.Matrix = media.MatrixBT2020
	}
	switch l.colorRange {
	case 1: // COLOR_RANGE_FULL
		m.FullRange = true
	case 2: // LIMITED
		m.FullRange = false
	}
	if !r.Copy(m, pool) {
		return fmt.Errorf("a picture of %dx%d that does not fit its buffer of %d bytes, %+v", m.Width, m.Height, len(b), l)
	}
	if swap {
		m.Planes[1], m.Planes[2] = m.Planes[2], m.Planes[1]
	}
	return nil
}

// software reports whether a codec is one of the CPU, by its name, as ExoPlayer
// did before MediaCodecInfo.isHardwareAccelerated, which the NDK does not have
// (its AMediaCodecStore came with API 36).
func software(name string) bool {
	n := strings.ToLower(name)
	if strings.HasPrefix(n, "arc.") { // Chrome OS
		return false
	}
	for _, p := range []string{"omx.google.", "omx.ffmpeg.", "c2.android.", "c2.google."} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return strings.HasPrefix(n, "omx.sec.") && strings.Contains(n, ".sw.") ||
		n == "omx.qcom.video.decoder.hevcswvdec" ||
		!strings.HasPrefix(n, "omx.") && !strings.HasPrefix(n, "c2.")
}
