// Package videotoolbox decodes video with the decoders of an iPhone or a Mac,
// through VideoToolbox (ADR-387): H.264 and H.265, which Tela has none for, and
// VP9 and AV1 where the chip decodes them, before Tela's own. Importing it on
// such a system makes it the media.Platform; elsewhere it is only what its
// tests need, all but the calls of the system.
package videotoolbox

import (
	"fmt"

	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
)

// config is what a session is made with, and what its frames are like when
// they do not say it.
type config struct {
	codec         uint32 // a CMVideoCodecType
	atom          string // the box, by its name in the format description
	box           []byte
	width, height int
	depth         int
	fullRange     bool
	matrix        media.Matrix
	reorder       int  // how many frames wait for others to be shown in order
	lengthSize    int  // of H.265, to look into its packets
	hardware      bool // only a decoder of the chip will do
}

func fourCC(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

// describe reads the parameters of a track. key is its first key frame, nil
// when it is not known yet.
func describe(t media.Track, key []byte) (config, error) {
	c := config{width: t.Width, height: t.Height, depth: 8, box: t.CodecPrivate}
	chroma := 1
	switch t.Codec {
	case media.H264, media.HEVC:
		if len(c.box) == 0 {
			return c, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the parameters of its %v track", t.Codec)}
		}
		p, err := nal.Parse(t)
		if err != nil {
			return c, err
		}
		c.codec, c.atom = fourCC("avc1"), "avcC"
		if t.Codec == media.HEVC {
			c.codec, c.atom, c.lengthSize = fourCC("hvc1"), "hvcC", p.LengthSize
		}
		c.width, c.height, c.depth, chroma = p.Width, p.Height, p.BitDepth, p.Chroma
		c.fullRange, c.matrix, c.reorder = p.FullRange, p.Matrix, p.Reorder
	case media.VP9:
		c.codec, c.atom, c.hardware = fourCC("vp09"), "vpcC", true
		if b := c.box; len(b) < 12 || b[0] != 1 || b[1]|b[2]|b[3] != 0 {
			// Not the box of MP4: WebM says nothing, or little.
			c.box = vpcC(t, key)
		}
		c.depth, chroma, c.fullRange = int(c.box[6]>>4), int(c.box[6]>>1&7), c.box[6]&1 == 1
		c.matrix = nal.MatrixOf(int(c.box[9]))
		if chroma == 0 { // 4:2:0 too, with its samples in another place
			chroma = 1
		}
	case media.AV1:
		c.codec, c.atom, c.hardware = fourCC("av01"), "av1C", true
		if len(c.box) < 4 || c.box[0] != 0x81 {
			return c, media.ErrPlatform{Why: "the file does not say the parameters of its AV1 track"}
		}
		switch b := c.box[2]; {
		case b&0x60 == 0x60:
			c.depth = 12
		case b&0x40 != 0:
			c.depth = 10
		}
		if c.box[2]&0x1c != 0x0c { // monochrome, or more chroma than 4:2:0
			chroma = 0
		}
	default:
		return c, media.ErrPlatform{Why: fmt.Sprintf("this device has no decoder for %v", t.Codec)}
	}
	if chroma != 1 || c.depth != 8 && c.depth != 10 {
		return c, media.ErrPlatform{Why: fmt.Sprintf("this device has no decoder for %v but in 4:2:0 of 8 or 10 bits", t.Codec)}
	}
	if c.width <= 0 || c.height <= 0 {
		return c, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the size of its %v track", t.Codec)}
	}
	return c, nil
}

// vpcC makes the box of a VP9 track (VP Codec ISO Media File Format Binding)
// from the start of the uncompressed header of a key frame.
func vpcC(t media.Track, key []byte) []byte {
	profile, depth, chroma, full, matrix := 0, 8, 1, 0, 2
	pos := 0
	read := func(n int) (v int) {
		for range n {
			bit := 0
			if pos/8 < len(key) {
				bit = int(key[pos/8]>>(7-pos%8)) & 1
			}
			v = v<<1 | bit
			pos++
		}
		return v
	}
	if read(2) == 2 {
		profile = read(1) | read(1)<<1
		if profile == 3 {
			read(1)
		}
		if read(2) == 0 { // not shown again, a key frame
			read(2)
			if read(24) == 0x498342 {
				if profile >= 2 {
					depth = 10 + 2*read(1)
				}
				switch read(3) { // color_space
				case 1, 3:
					matrix = 6
				case 2:
					matrix = 1
				case 4:
					matrix = 7
				case 5:
					matrix = 9
				case 7:
					matrix, chroma = 0, 3
				}
				if chroma == 1 {
					full = read(1)
					if profile&1 == 1 {
						chroma = 3 - read(1) // 4:4:4, or 4:2:2; 4:4:0 is neither
					}
				}
			}
		}
	}
	return []byte{1, 0, 0, 0, byte(profile), vp9Level(t), byte(depth<<4 | chroma<<1 | full), 2, 2, byte(matrix), 0, 0}
}

// vp9Level is ten times the level of a VP9 track: the lowest one whose limits
// (VP9 levels, webmproject.org/vp9/levels) hold it.
func vp9Level(t media.Track) byte {
	rate := t.FrameRate
	if rate <= 0 {
		rate = 30
	}
	size := t.Width * t.Height
	for _, l := range [...]struct {
		level, size int
		samples     float64
	}{{10, 36864, 829440}, {11, 73728, 2764800}, {20, 122880, 4608000}, {21, 245760, 9216000},
		{30, 552960, 20736000}, {31, 983040, 36864000}, {40, 2228224, 83558400}, {41, 2228224, 160432128},
		{50, 8912896, 311951360}, {51, 8912896, 588251136}, {52, 8912896, 1176502272}, {60, 35651584, 1176502272}} {
		if size <= l.size && float64(size)*rate <= l.samples {
			return byte(l.level)
		}
	}
	return 62
}
