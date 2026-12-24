package webcodecs

import (
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

func TestCodecString(t *testing.T) {
	hd := func(c media.Codec, rate float64, private ...byte) media.Track {
		return media.Track{Codec: c, Width: 1920, Height: 1080, FrameRate: rate, CodecPrivate: private}
	}
	for _, c := range []struct {
		track media.Track
		want  string
	}{
		{hd(media.VP8, 30), "vp8"},
		{hd(media.VP9, 30), "vp09.00.40.08"},
		{hd(media.VP9, 60), "vp09.00.41.08"},
		{media.Track{Codec: media.VP9, Width: 64, Height: 48}, "vp09.00.10.08"},
		{media.Track{Codec: media.VP9}, "vp09.00.40.08"},
		{hd(media.VP9, 30, 1, 0, 0, 0, 2, 40, 0xa2, 1, 1, 1, 0, 0), "vp09.02.40.10"},
		{hd(media.VP9, 30, 1, 1, 2, 2, 1, 40, 3, 1, 12), "vp09.02.40.12"},
		{hd(media.AV1, 30), "av01.0.08M.08"},
		{media.Track{Codec: media.AV1, Width: 3840, Height: 2160, FrameRate: 60}, "av01.0.13M.08"},
		{media.Track{Codec: media.AV1, Width: 64, Height: 48}, "av01.0.00M.08"},
		{hd(media.AV1, 30, 0x81, 0x09, 0xcc, 0), "av01.0.09H.10"},
		{hd(media.AV1, 30, 0x81, 0x48, 0x60, 0), "av01.2.08M.12"},
		{hd(media.H264, 30, 1, 0x64, 0, 0x28, 0xff, 0xe1, 0), "avc1.640028"},
		{hd(media.H264, 30), ""},
		// The two examples of ISO/IEC 14496-15, annex E.
		{hd(media.HEVC, 30, 1, 1, 0x60, 0, 0, 0, 0xb0, 0, 0, 0, 0, 0, 93, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0), "hvc1.1.6.L93.B0"},
		{hd(media.HEVC, 30, 1, 0x64, 0x08, 0, 0, 0, 0, 0, 0, 0, 0, 0, 120, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0), "hvc1.A4.10.H120"},
		{hd(media.CodecUnknown, 30), ""},
	} {
		if got := codecString(c.track); got != c.want {
			t.Errorf("%v %x: %q, want %q", c.track.Codec, c.track.CodecPrivate, got, c.want)
		}
	}
}

func TestVP9Key(t *testing.T) {
	for _, c := range []struct {
		b              []byte
		profile, depth int
		ok             bool
	}{
		{[]byte{0x82, 0x49, 0x83, 0x42, 0x00}, 0, 8, true},
		{[]byte{0x92, 0x49, 0x83, 0x42, 0x00}, 2, 10, true},
		{[]byte{0x92, 0x49, 0x83, 0x42, 0x80}, 2, 12, true},
		{[]byte{0x86, 0x49, 0x83, 0x42, 0x00}, 0, 0, false},
		{[]byte{0x82}, 0, 0, false},
	} {
		profile, depth, ok := vp9Key(c.b)
		if profile != c.profile || depth != c.depth || ok != c.ok {
			t.Errorf("%x: %d %d %v", c.b, profile, depth, ok)
		}
	}
}
