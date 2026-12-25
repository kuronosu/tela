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

	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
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
		return vp9String(t, head.Parse(t))
	case media.AV1:
		p := head.Parse(t)
		return fmt.Sprintf("av01.%d.%02d%c.%02d", p.Profile, p.Level, "MH"[p.Tier], p.BitDepth)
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

func vp9String(t media.Track, p nal.Params) string {
	return fmt.Sprintf("vp09.%02d.%d.%02d", p.Profile, head.Level(t, 10), p.BitDepth)
}
