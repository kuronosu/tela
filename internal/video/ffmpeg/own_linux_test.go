package ffmpeg

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
	_ "github.com/kuronosu/tela/video/codecs"
)

// cut makes the ffmpeg of the PATH one that ends after so many bytes of its pictures.
func cut(t *testing.T, bytes int) {
	t.Helper()
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \"$*\" in *-decoders) exec %q \"$@\";; esac\n%[1]q \"$@\" | head -c %d\n", path, bytes)
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

// In an app with Tela's own decoders, they take over when there is no ffmpeg, and when it
// fails and fails again: every frame comes, once and as it is, to a player that goes back
// to the key frame when it is told to. One that cannot go back misses those up to the next
// key frame, and shows no other.
func TestOwnTakesOver(t *testing.T) {
	need(t, media.VP8, media.VP9, media.AV1)
	media.SetPlatform(Video())
	defer media.SetPlatform(nil)
	const picture = 131*75 + 2*66*38
	for _, file := range []string{"vp8.webm", "vp9.webm", "av1.mp4"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/"+file)
		d, err := Video().New(track)
		if err != nil {
			t.Fatal(err)
		}
		want := map[time.Duration]string{}
		codectest.Decode(t, d, ps, func(f media.Frame) { want[f.PTS] = codectest.Hash(f) })
		d.Close()
		for _, c := range []struct {
			name string
			set  func(t *testing.T)
			lost bool // it had given a picture
		}{
			{"none", func(t *testing.T) { t.Setenv("PATH", t.TempDir()) }, false},
			{"old", func(t *testing.T) { pretend(t, "old") }, false},
			{"refuses", func(t *testing.T) { pretend(t, "refuses") }, false},
			{"ends at once", func(t *testing.T) { cut(t, picture/2) }, false},
			{"ends midway", func(t *testing.T) { cut(t, 5*picture) }, true},
			{"does not end", func(*testing.T) {}, false},
		} {
			for _, seeks := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/%v", file, c.name, seeks), func(t *testing.T) {
					c.set(t)
					d, err := media.DecoderFor(track)
					if err != nil {
						t.Fatal(err)
					}
					defer d.Close()
					got, last := map[time.Duration]string{}, time.Duration(-1)
					key, lost := 0, 0
					for i := 0; i <= len(ps); i++ {
						var frames []media.Frame
						if i < len(ps) {
							if ps[i].Key {
								key = i
							}
							frames, err = d.Decode(ps[i])
						} else {
							frames, err = d.Flush()
						}
						for _, f := range frames {
							if f.PTS > last { // else it is one that a seek decodes again
								got[f.PTS], last = codectest.Hash(f), f.PTS
							} else if !seeks {
								t.Errorf("the frame of %v comes after that of %v", f.PTS, last)
							} else if codectest.Hash(f) != want[f.PTS] {
								t.Errorf("the frame of %v is another", f.PTS)
							}
							f.Done()
						}
						if errors.Is(err, media.ErrLost) {
							if lost++; lost > 10 {
								t.Fatal(err)
							}
							if seeks {
								// As the engine: to the key frame before the last picture.
								for key > 0 && ps[key].PTS > last {
									for key--; !ps[key].Key; key-- {
									}
								}
								d.Reset()
								i = key - 1
							}
						} else if err != nil {
							t.Fatal(err)
						}
					}
					// Without a seek there may be no key frame left after it.
					if (seeks || lost == 0) && !maps.Equal(got, want) {
						t.Errorf("%d frames of %d, or another", len(got), len(want))
					}
					for at, h := range got {
						if h != want[at] {
							t.Errorf("the frame of %v is another", at)
						}
					}
					if c.lost && lost == 0 {
						t.Error("it did not end")
					}
				})
			}
		}
	}
}

// own is the frames of Tela's own decoder.
func own(t *testing.T, track media.Track, ps []media.Packet) (out []media.Frame) {
	t.Helper()
	d, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, p := range ps {
		frames, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, frames...)
	}
	frames, err := d.Flush()
	if err != nil {
		t.Fatal(err)
	}
	return append(out, frames...)
}

// The frames of AV1 between key frames may be of another size, which their packets say in a
// place that is hard to find. They come in that of the stream, also where the key frame is
// smaller.
//
//	ffmpeg -f lavfi -i testsrc2=size=256x144:rate=10 -frames:v 6 -fflags +bitexact -flags +bitexact -pix_fmt yuv420p \
//	  -c:v libsvtav1 -preset 8 -crf 55 -svtav1-params resize-mode=1:resize-denom=16:resize-kf-denom=8:pred-struct=1:lp=1 av1-resized.webm
//
// and av1-grown.webm with the two sizes the other way round.
func TestResized(t *testing.T) {
	need(t, media.AV1)
	for _, c := range []struct {
		file        string
		first, next int // how many times smaller the first frame and the others are
	}{{"av1-resized.webm", 1, 2}, {"av1-grown.webm", 2, 1}} {
		t.Run(c.file, func(t *testing.T) {
			track, ps := sysdectest.Read(t, "testdata/"+c.file)
			as := own(t, track, ps)
			if len(as) != len(ps) {
				t.Fatalf("%d frames", len(as))
			}
			d, err := Video().New(track)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			n := 0
			codectest.Decode(t, d, ps, func(f media.Frame) {
				s, k, off := as[n], c.next, 0
				if n == 0 {
					k = c.first
				}
				if n++; f.Width != 256 || f.Height != 144 || s.Width*k != 256 || s.Height*k != 144 {
					t.Fatalf("the frame %d is of %dx%d, and in the file of %dx%d", n, f.Width, f.Height, s.Width, s.Height)
				}
				for y := range s.Height {
					for x := range s.Width {
						a, b := int(f.Planes[0][y*k*f.Stride[0]+x*k]), int(s.Planes[0][y*s.Stride[0]+x])
						off += max(a-b, b-a)
					}
				}
				if mean := float64(off) / float64(s.Width*s.Height); mean > 8 || k == 1 && off > 0 {
					t.Errorf("the frame %d is off by %.1f", n, mean)
				}
			})
			if n != len(ps) {
				t.Errorf("%d frames, want %d", n, len(ps))
			}
		})
	}
}

// Those of VP9 come as they are, and a stream of it may start at a frame that is not a
// key frame but refers to no other. Of a packet that shows several, the last one counts.
//
// vp9-resized.ivf is testsrc2 in 96x54, 64x36, 128x72, 112x64 and 96x54, by libvpx with
// vpx_codec_enc_config_set between the frames. vp9-intra.ivf is 8 frames of testsrc2 whose
// key frame was made an intra-only one, in a superframe with one that shows it, after the
// next two frames, which lack it.
func TestVP9Frames(t *testing.T) {
	need(t, media.VP9)
	for _, c := range []struct {
		file                 string
		layers               bool
		lacks, frames, sizes int
	}{{"vp9-resized.ivf", false, 0, 18, 5}, {"vp9-resized.ivf", true, 0, 17, 5}, {"vp9-intra.ivf", false, 2, 8, 1}} {
		t.Run(fmt.Sprint(c.file, c.layers), func(t *testing.T) {
			track, ps := sysdectest.Read(t, "testdata/"+c.file)
			if c.layers { // the last frame of a size and the first of the next one
				ps[6].Data = head.Join(ps[5].Data, ps[6].Data)
				ps = slices.Delete(ps, 5, 6)
			}
			var want, got []string
			var sizes []string
			for _, f := range own(t, track, ps[c.lacks:]) {
				want = append(want, fmt.Sprint(f.PTS, codectest.Hash(f)))
				sizes = append(sizes, fmt.Sprint(f.Width, f.Height))
			}
			if len(want) != c.frames || len(slices.Compact(sizes)) != c.sizes {
				t.Fatalf("%d frames, of %v", len(want), sizes)
			}
			d, err := Video().New(track)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			for range 2 { // and after a seek to the start
				got = nil
				codectest.Decode(t, d, ps, func(f media.Frame) { got = append(got, fmt.Sprint(f.PTS, codectest.Hash(f))) })
				if !slices.Equal(got, want) {
					t.Errorf("the frames are\n%v, want\n%v", got, want)
				}
				if _, err := d.Decode(ps[len(ps)/2]); err != nil {
					t.Error(err)
				}
				d.Reset()
			}
		})
	}
}

// A track that goes on in another codec, or in H.264 of other parameter sets, gives the
// pictures of each part, in order.
func TestChange(t *testing.T) {
	need(t, media.H264, media.HEVC)
	media.SetPlatform(Video())
	defer media.SetPlatform(nil)
	var want []string
	var first media.Track
	var all []media.Packet
	for i, file := range []string{"h264-high.mp4", "h264-baseline.mp4", "h265-main.mp4"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/"+file)
		d, err := media.DecoderFor(track)
		if err != nil {
			t.Fatal(err)
		}
		codectest.Decode(t, d, ps, func(f media.Frame) { want = append(want, codectest.Hash(f)) })
		d.Close()
		if i == 0 {
			first, all = track, ps
			continue
		}
		for _, p := range ps {
			at := time.Duration(i) * 10 * time.Second
			p.PTS, p.DTS, p.Place, p.Config = p.PTS+at, p.DTS+at, p.Place+at, &track
			all = append(all, p)
		}
	}
	d, err := media.DecoderFor(first)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var got []string
	codectest.Decode(t, d, all, func(f media.Frame) { got = append(got, codectest.Hash(f)) })
	if len(want) != 72 || !slices.Equal(got, want) {
		t.Errorf("%d pictures, want %d, or they are others", len(got), len(want))
	}
}
