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

// Frames between key frames may be of another size, which their packets say in a place
// that is hard to find. They come in that of the key frame.
//
//	ffmpeg -f lavfi -i testsrc2=size=256x144:rate=10 -frames:v 6 -fflags +bitexact -flags +bitexact -pix_fmt yuv420p \
//	  -c:v libsvtav1 -preset 8 -crf 55 -svtav1-params resize-mode=1:resize-denom=16:resize-kf-denom=8:pred-struct=1:lp=1 av1-resized.webm
func TestResized(t *testing.T) {
	need(t, media.AV1)
	track, ps := sysdectest.Read(t, "testdata/av1-resized.webm")
	var small []media.Frame
	own, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	for _, p := range ps {
		frames, err := own.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		small = append(small, frames...)
	}
	frames, err := own.Flush()
	if small = append(small, frames...); err != nil || len(small) != len(ps) {
		t.Fatalf("%d frames, %v", len(small), err)
	}
	d, err := Video().New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	n := 0
	codectest.Decode(t, d, ps, func(f media.Frame) {
		s := small[n]
		if n++; f.Width != 256 || f.Height != 144 {
			t.Fatalf("the frame %d is of %dx%d", n, f.Width, f.Height)
		}
		k, off := f.Width/s.Width, 0
		if n > 1 && k != 2 {
			t.Fatalf("the frame %d of the file is of %dx%d", n, s.Width, s.Height)
		}
		for y := range s.Height {
			for x := range s.Width {
				a, b := int(f.Planes[0][y*k*f.Stride[0]+x*k]), int(s.Planes[0][y*s.Stride[0]+x])
				off += max(a-b, b-a)
			}
		}
		if mean := float64(off) / float64(s.Width*s.Height); mean > 8 {
			t.Errorf("the frame %d is off by %.1f", n, mean)
		}
	})
	if n != len(ps) {
		t.Errorf("%d frames, want %d", n, len(ps))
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
