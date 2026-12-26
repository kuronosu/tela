//go:build linux

package pipewire

import (
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/video/media"
)

// The names of parameters: spa/param/param.h.
const (
	paramEnumFormat = 3
	paramFormat     = 4
	paramBuffers    = 5
	paramMeta       = 6
	paramIO         = 7
)

// The properties of a format, and the values of those that are used: spa/param/format.h
// and spa/param/video.
const (
	formatMediaType    = 1
	formatMediaSubtype = 2
	formatVideo        = 0x20001
	formatModifier     = 0x20002
	formatSize         = 0x20003
	formatRate         = 0x20004
	formatColorRange   = 0x2000c
	formatColorMatrix  = 0x2000d

	mediaVideo  = 2
	subtypeRaw  = 1
	subtypeMJPG = 0x20002
)

// formats are those that Tela reads, by their number of enum spa_video_format, and 0
// for MJPEG, which has none. What fills the pixels of four bytes is not looked at.
var formats = []struct {
	code   uint32
	format convert.Format
}{
	{2, convert.I420}, {23, convert.NV12}, {4, convert.YUYV}, {5, convert.UYVY},
	{7, convert.RGBx}, {11, convert.RGBx}, {8, convert.BGRx}, {12, convert.BGRx},
	{0, convert.MJPEG},
}

func formatOf(code uint32) (convert.Format, bool) {
	for _, f := range formats {
		if f.code == code {
			return f.format, true
		}
	}
	return 0, false
}

// fraction is a number of pictures a second. Its den is 0 if the camera does not tell.
type fraction struct{ num, den uint32 }

func (f fraction) value() float64 {
	if f.den == 0 {
		return 0
	}
	return float64(f.num) / float64(f.den)
}

// mode is a way in which a camera gives pictures.
type mode struct {
	code          uint32
	format        convert.Format
	width, height uint32
	rate          fraction
}

// maxSide is the most that a side of a picture has.
const maxSide = 16384

// maxModes is how many of a camera are looked at, and maxFormat how long each of its
// formats may be: those of real cameras have some hundreds of bytes.
const (
	maxModes  = 4096
	maxFormat = 1 << 14
)

// modes adds those that a format of a camera's has and Tela reads. Of a range it takes
// the nearest to the wish.
func modes(list []mode, o object, wish convert.Mode) []mode {
	codes, ok := codesOf(o)
	if !ok {
		return list
	}
	if m, ok := o.one(formatModifier, typeLong, 2); ok && (m[0] != 0 || m[1] != 0) {
		return list // the pixels are in tiles, which only a graphics card reads
	}
	var sizes [][]uint32
	choice, all := o.values(formatSize, typeRectangle, 2)
	if (choice == choiceRange || choice == choiceStep) && len(all) >= 3 {
		step := []uint32{1, 1}
		if choice == choiceStep && len(all) > 3 {
			step = all[3]
		}
		sizes = [][]uint32{{
			nearest(uint32(wish.Width), all[1][0], all[2][0], step[0]),
			nearest(uint32(wish.Height), all[1][1], all[2][1], step[1]),
		}}
	} else {
		sizes = listed(choice, all)
	}
	sizes = slices.DeleteFunc(sizes, func(s []uint32) bool {
		return s[0] == 0 || s[1] == 0 || s[0] > maxSide || s[1] > maxSide
	})
	rates := []fraction{}
	choice, all = o.values(formatRate, typeFraction, 2)
	if (choice == choiceRange || choice == choiceStep) && len(all) >= 3 {
		rate := fraction{uint32(math.Round(1000 * wish.Rate)), 1000}
		if least := (fraction{all[1][0], all[1][1]}); least.den != 0 && rate.value() < least.value() {
			rate = least
		}
		if most := (fraction{all[2][0], all[2][1]}); most.den != 0 && rate.value() > most.value() {
			rate = most
		}
		rates = append(rates, rate)
	} else {
		for _, r := range listed(choice, all) {
			rates = append(rates, fraction{r[0], r[1]})
		}
	}
	if len(rates) == 0 {
		rates = append(rates, fraction{})
	}
	for _, code := range codes {
		format, ok := formatOf(code)
		if !ok {
			continue
		}
		for _, s := range sizes {
			for _, r := range rates {
				if len(list) == maxModes {
					return list
				}
				list = append(list, mode{code, format, s[0], s[1], r})
			}
		}
	}
	return list
}

// codesOf returns the formats of the pictures of a format. It is false for what is not
// a picture.
func codesOf(o object) ([]uint32, bool) {
	kind, _ := o.one(formatMediaType, typeID, 1)
	sub, _ := o.one(formatMediaSubtype, typeID, 1)
	switch {
	case o.kind != objectFormat || kind[0] != mediaVideo:
	case sub[0] == subtypeMJPG:
		return []uint32{0}, true
	case sub[0] == subtypeRaw:
		var codes []uint32
		for _, v := range listed(o.values(formatVideo, typeID, 1)) {
			if v[0] != 0 {
				codes = append(codes, v[0])
			}
		}
		return codes, true
	}
	return nil, false
}

// nearest is the number nearest to n from lo to hi, by steps.
func nearest(n, lo, hi, step uint32) uint32 {
	n = max(lo, min(n, hi))
	if step > 1 {
		n -= (n - lo) % step
	}
	return n
}

// best is the mode that is nearest to a wish (convert.Nearest).
func best(list []mode, wish convert.Mode) (mode, bool) {
	all := make([]convert.Mode, len(list))
	for i, m := range list {
		all[i] = convert.Mode{Format: m.format, Width: int(m.width), Height: int(m.height), Rate: m.rate.value()}
	}
	i := convert.Nearest(all, wish)
	if i < 0 {
		return mode{}, false
	}
	return list[i], true
}

// offer writes the formats that the app takes, the first ones first: the mode that it
// chose, and any other, which it gets if another program has the camera already, or if
// the camera did not say what it has.
func offer(w *builder, chosen mode, ok bool, wish convert.Mode) (n int) {
	head := func(code uint32, end func()) {
		n++
		mark := w.open(typeObject, objectFormat, paramEnumFormat)
		w.prop(formatMediaType)
		w.id(mediaVideo)
		w.prop(formatMediaSubtype)
		if code == 0 {
			w.id(subtypeMJPG)
		} else {
			w.id(subtypeRaw)
		}
		end()
		w.close(mark)
	}
	if ok {
		head(chosen.code, func() {
			if chosen.code != 0 {
				w.prop(formatVideo)
				w.id(chosen.code)
			}
			w.prop(formatSize)
			w.pair(typeRectangle, chosen.width, chosen.height)
			if chosen.rate.den != 0 {
				w.prop(formatRate)
				w.pair(typeFraction, chosen.rate.num, chosen.rate.den)
			}
		})
	}
	any := func() {
		w.prop(formatSize)
		w.choice(choiceRange, typeRectangle, []uint32{uint32(wish.Width), uint32(wish.Height)}, []uint32{1, 1}, []uint32{maxSide, maxSide})
		w.prop(formatRate)
		w.choice(choiceRange, typeFraction, []uint32{uint32(math.Round(1000 * wish.Rate)), 1000}, []uint32{0, 1}, []uint32{1000, 1})
	}
	head(formats[0].code, func() {
		w.prop(formatVideo)
		codes := [][]uint32{{formats[0].code}}
		for _, f := range formats {
			if f.code != 0 {
				codes = append(codes, []uint32{f.code})
			}
		}
		w.choice(choiceEnum, typeID, codes...)
		any()
	})
	head(0, any)
	return n
}

// picture is what the pictures of a format are like. It is false if Tela does not read
// them.
func picture(o object) (p convert.Picture, ok bool) {
	codes, _ := codesOf(o)
	size, _ := o.one(formatSize, typeRectangle, 2)
	if len(codes) != 1 || size[0] == 0 || size[1] == 0 || size[0] > maxSide || size[1] > maxSide {
		return p, false
	}
	if p.Format, ok = formatOf(codes[0]); !ok {
		return p, false
	}
	p.Width, p.Height = int(size[0]), int(size[1])
	matrix, _ := o.one(formatColorMatrix, typeID, 1)
	p.Matrix = media.MatrixBT601
	switch matrix[0] {
	case 3, 5: // SMPTE 240M's is nearly BT.709's
		p.Matrix = media.MatrixBT709
	case 6:
		p.Matrix = media.MatrixBT2020
	}
	full, _ := o.one(formatColorRange, typeID, 1)
	p.FullRange = full[0] == 1
	return p, true
}
