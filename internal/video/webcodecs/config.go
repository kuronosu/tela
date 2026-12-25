// Package webcodecs decodes video with the decoders of the browser, through
// WebCodecs' VideoDecoder (ADR-367): VP8, VP9 and AV1, before Tela's own in a
// program that has them (ADR-422), and H.264 and H.265, which Tela has none for. Package video imports it in a
// browser, where it is the media.Platform; elsewhere it is only what its tests
// need, the codec strings and the layouts of the pixels.
package webcodecs

import (
	"encoding/hex"
	"fmt"
	"math/bits"
	"strings"

	"github.com/kuronosu/tela/internal/video/media"
)

// codecString is the codec of a track as a browser names it, from its
// CodecPrivate: an MP4 configuration box or the CodecPrivate of Matroska.
// Without one, that of the codec's first profile in 8 bits, at the level of
// the picture's size. It is "" when the browser cannot be asked, for another
// codec, or an H.264 or H.265 track without its parameters.
func codecString(t media.Track) string {
	c := t.CodecPrivate
	switch t.Codec {
	case media.VP8:
		return "vp8"
	case media.VP9:
		profile, depth := 0, 8
		if len(c) >= 8 && c[0] == 1 && c[1]|c[2]|c[3] == 0 { // vpcC, version 1
			profile, depth = int(c[4]), int(c[6]>>4)
		} else { // Matroska: features of an ID, a length and a value
			for ; len(c) >= 3 && c[1] == 1; c = c[3:] {
				switch c[0] {
				case 1:
					profile = int(c[2])
				case 3:
					depth = int(c[2])
				}
			}
		}
		return vp9String(t, profile, depth)
	case media.AV1:
		profile, level, tier, depth := 0, av1Level(t), 'M', 8
		if len(c) >= 4 && c[0] == 0x81 {
			profile, level = int(c[1]>>5), int(c[1]&31)
			if c[2]&0x80 != 0 {
				tier = 'H'
			}
			switch {
			case c[2]&0x40 != 0 && c[2]&0x20 != 0:
				depth = 12
			case c[2]&0x40 != 0:
				depth = 10
			}
		}
		return fmt.Sprintf("av01.%d.%02d%c.%02d", profile, level, tier, depth)
	case media.H264:
		if len(c) >= 7 && c[0] == 1 {
			return "avc1." + hex.EncodeToString(c[1:4])
		}
	case media.HEVC:
		if len(c) < 23 {
			return ""
		}
		// ISO/IEC 14496-15, annex E: the profile, its compatibility flags with
		// their bits in reverse, the tier and the level, and the constraint
		// bytes up to the last that is not zero.
		var s strings.Builder
		s.WriteString("hvc1.")
		if space := c[1] >> 6; space > 0 {
			s.WriteByte('A' + space - 1)
		}
		compat := uint32(c[2])<<24 | uint32(c[3])<<16 | uint32(c[4])<<8 | uint32(c[5])
		tier := 'L'
		if c[1]&0x20 != 0 {
			tier = 'H'
		}
		fmt.Fprintf(&s, "%d.%X.%c%d", c[1]&31, bits.Reverse32(compat), tier, c[12])
		n := 12
		for n > 6 && c[n-1] == 0 {
			n--
		}
		for _, b := range c[6:n] {
			fmt.Fprintf(&s, ".%X", b)
		}
		return s.String()
	}
	return ""
}

func vp9String(t media.Track, profile, depth int) string {
	return fmt.Sprintf("vp09.%02d.%d.%02d", profile, level(t, 10), depth)
}

// av1Level is the level as AV1 numbers it: four for each major one, from 2.0.
func av1Level(t media.Track) int {
	l := level(t, 20)
	return (l/10-2)*4 + l%10
}

// level is ten times the level that VP9 and AV1 give a picture of the size of
// the track, from low on: the limits of the two are about the same. It is
// that of 1080p for a track without a size.
func level(t media.Track, low int) int {
	n := t.Width * t.Height
	if n <= 0 {
		return 40
	}
	l := 62
	for _, v := range []struct{ size, level int }{
		{36864, 10}, {73728, 11}, {122880, 20}, {245760, 21}, {552960, 30},
		{983040, 31}, {2228224, 40}, {8912896, 50}, {35651584, 60},
	} {
		if n <= v.size {
			l = v.level
			break
		}
	}
	if l >= 40 && l%10 == 0 && t.FrameRate > 31 {
		l++
	}
	return max(l, low)
}

// vp9Key reads the profile and the bit depth of a VP9 key frame, from the
// start of its uncompressed header.
func vp9Key(b []byte) (profile, depth int, ok bool) {
	pos := 0
	read := func(n int) (v int) {
		for range n {
			bit := 0
			if pos/8 < len(b) {
				bit = int(b[pos/8]>>(7-pos%8)) & 1
			}
			v = v<<1 | bit
			pos++
		}
		return v
	}
	if len(b) < 5 || read(2) != 2 {
		return 0, 0, false
	}
	profile = read(1) | read(1)<<1
	if profile == 3 {
		read(1)
	}
	if read(2) != 0 { // a frame shown again, or not a key frame
		return 0, 0, false
	}
	read(2)
	if read(24) != 0x498342 {
		return 0, 0, false
	}
	depth = 8
	if profile >= 2 {
		depth = 10 + 2*read(1)
	}
	return profile, depth, true
}
