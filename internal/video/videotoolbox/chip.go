package videotoolbox

import (
	"fmt"

	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// ofChip reports whether a codec is one that only the chip decodes, on an iPhone
// (ADR-398): Tela has decoders of its own for it, which a Mac uses.
func ofChip(c media.Codec) bool { return c == media.VP9 || c == media.AV1 }

// boxed returns a stream of VP9 or AV1 with the box that VideoToolbox wants, and what it
// says of the pictures. key is a key frame, nil when there is none yet.
func boxed(s sysdec.Stream, key []byte) (sysdec.Stream, error) {
	s.Chroma = 1
	switch s.Codec {
	case media.VP9:
		if b := s.Box; len(b) < 12 || b[0] != 1 || b[1]|b[2]|b[3] != 0 {
			// Not the box of MP4: WebM says nothing, or little.
			s.Box = vpcC(s, key)
		}
		s.BitDepth, s.Chroma, s.FullRange = int(s.Box[6]>>4), int(s.Box[6]>>1&7), s.Box[6]&1 == 1
		s.Matrix = nal.MatrixOf(int(s.Box[9]))
		if s.Chroma == 0 { // 4:2:0 too, with its samples in another place
			s.Chroma = 1
		}
	case media.AV1:
		if len(s.Box) < 4 || s.Box[0] != 0x81 {
			return s, media.ErrPlatform{Why: "the file does not say the parameters of its AV1 track"}
		}
		if s.Box[2]&0x1c != 0x0c { // monochrome, or more chroma than 4:2:0
			s.Chroma = 0
		}
	}
	if s.Chroma != 1 || s.BitDepth != 8 && s.BitDepth != 10 {
		return s, media.ErrPlatform{Why: fmt.Sprintf("%s has no decoder for %v but in 4:2:0 of 8 or 10 bits", media.Here(), s.Codec)}
	}
	return s, nil
}

// vpcC makes the box of a VP9 track (VP Codec ISO Media File Format Binding)
// from the start of the uncompressed header of a key frame.
func vpcC(s sysdec.Stream, key []byte) []byte {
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
	return []byte{1, 0, 0, 0, byte(profile), vp9Level(s), byte(depth<<4 | chroma<<1 | full), 2, 2, byte(matrix), 0, 0}
}

// vp9Level is ten times the level of a VP9 track: the lowest one whose limits
// (VP9 levels, webmproject.org/vp9/levels) hold it.
func vp9Level(s sysdec.Stream) byte {
	rate := s.FrameRate
	if rate <= 0 {
		rate = 30
	}
	size := s.Width * s.Height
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
