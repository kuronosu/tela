package mediafoundation

import (
	"bytes"
	"errors"
	"testing"

	"github.com/kuronosu/tela/internal/mfapi"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/aac/aactest"
	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/sysdec"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

func TestVideo(t *testing.T) {
	sysdectest.Run(t, Video(), "../sysdec/testdata", func(c sysdectest.Clip, err error) string {
		switch {
		case err != nil && errors.Is(err, media.ErrUnsupported):
			return err.Error()
		case c.File == "h264-corner.mp4":
			return "TestCorner"
		}
		return ""
	})
}

// The decoder of H.264 does not give all of a picture with a crop at the left or the top
// (video.into): it is the part of the same size at the corner.
func TestCorner(t *testing.T) {
	var pictures [2][]media.Frame
	for i, clip := range []string{"h264-corner.mp4", "h264-high.mp4"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/"+clip)
		d, err := Video().New(track)
		if errors.Is(err, media.ErrUnsupported) {
			t.Skip(err)
		} else if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		for _, p := range ps {
			frames, err := d.Decode(p)
			if err != nil {
				t.Fatal(err)
			}
			pictures[i] = append(pictures[i], frames...)
		}
	}
	if len(pictures[0]) == 0 {
		t.Fatal("no pictures")
	}
	for n := range min(len(pictures[0]), len(pictures[1])) {
		f, whole := pictures[0][n], pictures[1][n]
		if f.Width != 124 || f.Height != 70 {
			t.Fatalf("the picture %d is of %dx%d", n, f.Width, f.Height)
		}
		for i, plane := range f.Planes {
			w, h := 124, 70
			if i > 0 {
				w, h = w/2, h/2
			}
			for y := range h {
				if !bytes.Equal(plane[y*f.Stride[i]:][:w], whole.Planes[i][y*whole.Stride[i]:][:w]) {
					t.Fatalf("the plane %d of the picture %d differs at the row %d", i, n, y)
				}
			}
		}
	}
}

func TestSound(t *testing.T) {
	aac.SetSystem(Sound)
	defer aac.SetSystem(nil)
	aactest.Run(t, "../aac/testdata")
}

// Every reference is given back: once closed, the transform and the sample that it
// fills have those of the test alone.
func TestReferences(t *testing.T) {
	hold := func(tr transform, err error) (*machine, []mfapi.Object) {
		t.Helper()
		if errors.Is(err, mfapi.ErrMissing) || errors.Is(err, mfapi.ECodecNotFound) {
			t.Skip(err)
		} else if err != nil {
			t.Fatal(err)
		}
		m := tr.(*machine)
		m.t.AddRef()
		return m, []mfapi.Object{m.t.Object}
	}
	count := func(name string, all []mfapi.Object) {
		t.Helper()
		for i, o := range all {
			if n := o.Call(2); n != 0 { // Release
				t.Errorf("%s: %d references are left of the object %d", name, n, i)
			}
		}
	}
	for _, clip := range []string{"h264-high.mp4", "h265-main10.mp4", "h264-sizes.mp4", "vp8.webm", "vp9-10bit.mp4", "av1.mp4"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/"+clip)
		units := track.Codec == media.H264 || track.Codec == media.HEVC
		params := head.Parse(track)
		if units {
			var err error
			if params, err = nal.Parse(track); err != nil {
				t.Fatal(err)
			}
		}
		s := sysdec.Stream{Params: params, Codec: track.Codec}
		m, held := hold(openVideo(s))
		v := &video{t: m, stream: s}
		var data []byte
		for _, set := range params.Sets {
			data = append(append(data, 0, 0, 0, 1), set...)
		}
		for i, p := range ps {
			if units {
				data, _ = nal.AnnexB(data, p.Data, params.LengthSize)
			} else {
				data = append(data, p.Data...)
			}
			pictures, err := v.Decode(int64(i), data)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range pictures {
				p.Done()
			}
			data = data[:0]
			if o := m.own.Object; o != 0 && o != held[len(held)-1] {
				o.AddRef()
				held = append(held, o)
			}
			if i == len(ps)-3 { // some are on their way
				break
			}
		}
		v.Close()
		if len(held) < 2 && track.Codec != media.AV1 { // whose decoder makes its own
			t.Errorf("%s: the sample was not seen", clip)
		}
		count(clip, held)
	}
	m, held := hold(openSound(aac.Params{Config: []byte{0x11, 0x90}, Object: 2, Rate: 48000, Channels: 2}))
	m.close()
	count("AAC", held)
}
