//go:build linux

package v4l2

import (
	"math"
	"unsafe"

	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/video/media"
)

// formats are those that Tela reads.
var formats = []struct {
	code   uint32
	format convert.Format
}{
	{fourCC("YU12"), convert.I420}, {fourCC("NV12"), convert.NV12},
	{fourCC("YUYV"), convert.YUYV}, {fourCC("UYVY"), convert.UYVY},
	{fourCC("MJPG"), convert.MJPEG}, {fourCC("JPEG"), convert.MJPEG},
}

// formatOf is the format of a code.
func formatOf(code uint32) (convert.Format, bool) {
	for _, f := range formats {
		if f.code == code {
			return f.format, true
		}
	}
	return 0, false
}

// maxEntries is where a list ends if the driver does not end it.
const maxEntries = 256

// enumerate calls f for each entry of a list of the kernel, by its index, until it
// reports that there are no more.
func enumerate(f func(i uint32) bool) {
	for i := uint32(0); i < maxEntries && f(i); i++ {
	}
}

// readable are the codes of the formats of a camera that Tela reads.
func readable(f file) (codes []uint32) {
	enumerate(func(i uint32) bool {
		d := fmtDesc{Index: i, Type: bufCapture}
		if f.ioctl(vidiocEnumFmt, unsafe.Pointer(&d)) != nil {
			return false
		}
		if _, ok := formatOf(d.PixelFormat); ok {
			codes = append(codes, d.PixelFormat)
		}
		return true
	})
	return codes
}

// mode is a way in which a camera gives pictures.
type mode struct {
	code          uint32
	format        convert.Format
	width, height int
	interval      fract // between two; its Den is 0 if the camera does not tell
}

func (m mode) rate() float64 { return float64(m.interval.Den) / float64(m.interval.Num) }

// modes lists what a camera has. Of a range it takes the nearest to the wish.
func modes(f file, w, h int, rate float64) (list []mode) {
	for _, code := range readable(f) {
		format, _ := formatOf(code)
		enumerate(func(i uint32) bool {
			s := frmSize{Index: i, PixelFormat: code}
			m := mode{code: code, format: format}
			switch {
			case f.ioctl(vidiocEnumFrameSizes, unsafe.Pointer(&s)) != nil:
				if i > 0 {
					return false
				}
				m.width, m.height = w, h // it does not tell: it is asked
			case s.Type == discrete:
				m.width, m.height = int(s.MinWidth), int(s.MaxWidth)
			default:
				m.width = nearest(w, s.MinWidth, s.MaxWidth, s.StepWidth)
				m.height = nearest(h, s.MinHeight, s.MaxHeight, s.StepHeight)
			}
			list = append(list, m.rates(f, rate)...)
			return s.Type == discrete
		})
	}
	return list
}

// nearest is the number nearest to n from lo to hi, by steps.
func nearest(n int, lo, hi, step uint32) int {
	n = max(int(lo), min(n, int(hi)))
	if step > 1 {
		n -= (n - int(lo)) % int(step)
	}
	return n
}

// rates returns m with each rate that it has.
func (m mode) rates(f file, rate float64) (list []mode) {
	enumerate(func(i uint32) bool {
		v := frmInterval{Index: i, PixelFormat: m.code, Width: uint32(m.width), Height: uint32(m.height)}
		if f.ioctl(vidiocEnumFrameIntervals, unsafe.Pointer(&v)) != nil {
			return false
		}
		if m.interval = v.Min; v.Type != discrete {
			// Min is the shortest, so the most a second.
			wish := fract{1000, uint32(math.Round(rate * 1000))}
			seconds := func(f fract) float64 { return float64(f.Num) / float64(f.Den) }
			if v.Min.Den != 0 && v.Max.Den != 0 && seconds(wish) > seconds(v.Min) {
				m.interval = wish
				if seconds(wish) > seconds(v.Max) {
					m.interval = v.Max
				}
			}
		}
		if m.interval.Num != 0 && m.interval.Den != 0 {
			list = append(list, m)
		}
		return v.Type == discrete
	})
	if len(list) == 0 {
		m.interval = fract{}
		return []mode{m}
	}
	return list
}

// best is the mode that is nearest to a wish (convert.Nearest).
func best(list []mode, w, h int, rate float64) (mode, bool) {
	all := make([]convert.Mode, len(list))
	for i, m := range list {
		all[i] = convert.Mode{Format: m.format, Width: m.width, Height: m.height}
		if m.interval.Den != 0 {
			all[i].Rate = m.rate()
		}
	}
	i := convert.Nearest(all, convert.Mode{Width: w, Height: h, Rate: rate})
	if i < 0 {
		return mode{}, false
	}
	return list[i], true
}

// colors are those of the samples, with the defaults of V4L2_MAP_YCBCR_ENC_DEFAULT
// and V4L2_MAP_QUANTIZATION_DEFAULT.
func colors(p *pixFormat) (m media.Matrix, full bool) {
	const (
		colorspaceSMPTE240M, colorspaceRec709, colorspaceJPEG = 2, 3, 7
		colorspaceBT2020, colorspaceDCIP3                     = 10, 12

		enc709, encXV709, encBT2020, encBT2020Const, encSMPTE240M = 2, 4, 6, 7, 8

		fullRange = 1
	)
	m = media.MatrixBT601
	switch p.YcbcrEnc {
	case enc709, encXV709, encSMPTE240M: // SMPTE 240M's is nearly BT.709's
		m = media.MatrixBT709
	case encBT2020, encBT2020Const:
		m = media.MatrixBT2020
	case 0:
		switch p.Colorspace {
		case colorspaceRec709, colorspaceDCIP3, colorspaceSMPTE240M:
			m = media.MatrixBT709
		case colorspaceBT2020:
			m = media.MatrixBT2020
		}
	}
	return m, p.Quantization == fullRange || p.Quantization == 0 && p.Colorspace == colorspaceJPEG
}
