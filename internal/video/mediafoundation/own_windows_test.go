package mediafoundation

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/mfapi"
	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
	_ "github.com/kuronosu/tela/video/codecs"
)

// failing is a transform that fails after so many packets. If mute, it goes on and gives
// nothing.
type failing struct {
	transform
	after int
	mute  bool
}

func (f *failing) give(data []byte, at int64) error {
	if f.after--; f.after < 0 && !f.mute {
		return mfapi.EShutdown
	}
	return f.transform.give(data, at)
}

func (f *failing) take() (output, error) {
	o, err := f.transform.take()
	if err != nil || f.after >= 0 {
		return o, err
	}
	o.free()
	return nil, mfapi.ENeedMoreInput
}

// In an app with Tela's own decoders, they take over when Windows has none, and when its
// own fails and fails again: every frame comes to a player that goes back when it is told
// to.
func TestOwnTakesOver(t *testing.T) {
	defer media.SetPlatform(nil)
	for _, file := range []string{"vp8.webm", "vp9.webm", "av1.mp4"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/"+file)
		own, err := media.DecoderFor(track)
		if err != nil {
			t.Fatal(err)
		}
		want := map[time.Duration]string{}
		codectest.Decode(t, own, ps, func(f media.Frame) { want[f.PTS] = codectest.Hash(f) })
		own.Close()
		for name, open := range map[string]func(sysdec.Stream) (transform, error){
			"none": func(sysdec.Stream) (transform, error) { return nil, mfapi.ECodecNotFound },
			"fails at once": func(s sysdec.Stream) (transform, error) {
				t, err := openVideo(s)
				return &failing{transform: t}, err
			},
			"fails midway": func(s sysdec.Stream) (transform, error) {
				t, err := openVideo(s)
				return &failing{transform: t, after: 5}, err
			},
			"gives nothing": func(s sysdec.Stream) (transform, error) {
				t, err := openVideo(s)
				return &failing{transform: t, mute: s.Codec != media.AV1}, err
			},
		} {
			t.Run(file+"/"+name, func(t *testing.T) {
				if err := Video().Supports(track); name != "none" && errors.Is(err, media.ErrUnsupported) {
					t.Skip(err)
				}
				media.SetPlatform(newVideo(open).Platform())
				defer media.SetPlatform(nil)
				d, err := media.DecoderFor(track)
				if err != nil {
					t.Fatal(err)
				}
				defer d.Close()
				got, lost := map[time.Duration]string{}, 0
				for i := 0; i <= len(ps); i++ {
					var frames []media.Frame
					if i < len(ps) {
						frames, err = d.Decode(ps[i])
					} else {
						frames, err = d.Flush()
					}
					for _, f := range frames {
						got[f.PTS] = codectest.Hash(f)
						f.Done()
					}
					if errors.Is(err, media.ErrLost) && lost < 10 {
						lost++
						d.Reset()
						i = -1
					} else if err != nil {
						t.Fatal(err)
					}
				}
				if !maps.Equal(got, want) {
					t.Errorf("%d frames of %d, or another", len(got), len(want))
				}
				if (lost > 0) != (name != "none") {
					t.Errorf("it was lost %d times", lost)
				}
			})
		}
	}
}
