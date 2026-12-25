package videotoolbox

import (
	"crypto/md5"
	"encoding/hex"
	"io"
	"math"
	"os"
	"sync"
	"testing"

	"github.com/kuronosu/tela/internal/audio/flac"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/audiotoolbox"
	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
)

// The frameworks have the functions and the constants. It decodes nothing.
func TestLoad(t *testing.T) {
	if err := load(); err != nil {
		t.Fatal(err)
	}
}

// TestLiveDecoders decodes a clip of H.264 and one of AAC with the decoders of this Mac,
// and compares them with what ffmpeg's make of them. It shows and plays nothing.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -v -run LiveDecoders ./internal/video/videotoolbox
func TestLiveDecoders(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to decode with VideoToolbox and AudioToolbox")
	}
	t.Run("H.264", liveH264)
	t.Run("AAC", liveAAC)
}

// liveH264 decodes with several decoders at once, each one twice, with packets on their
// way in between.
func liveH264(t *testing.T) {
	// ffmpeg -i h264.mp4 -fps_mode passthrough -f rawvideo -pix_fmt yuv420p - | md5sum
	const want = "9e05fd56f88a2c73aa36a2c04e8976e2"
	track, ps := clip(t)
	times := shown(ps)
	var all sync.WaitGroup
	for range 3 {
		d, err := Video().New(track)
		if err != nil {
			t.Fatal(err)
		}
		all.Go(func() {
			defer d.Close()
			for range 2 {
				h, n := md5.New(), 0
				take := func(frames []media.Frame, err error) {
					if err != nil {
						t.Error(err)
					}
					for _, f := range frames {
						if n >= len(times) || f.PTS != times[n] || f.Width != 64 || f.Height != 48 || f.BitDepth != 8 {
							t.Errorf("frame %d: %v, %dx%d in %d bits", n, f.PTS, f.Width, f.Height, f.BitDepth)
						}
						codectest.Write(h, f)
						f.Done()
						n++
					}
				}
				for _, p := range ps {
					take(d.Decode(p))
				}
				take(d.Flush())
				if got := hex.EncodeToString(h.Sum(nil)); got != want || n != len(ps) {
					t.Errorf("%d frames with md5 %s, want %d with %s", n, got, len(ps), want)
				}
				d.Reset()
				for _, p := range ps[:3] {
					frames, err := d.Decode(p)
					if err != nil {
						t.Error(err)
					}
					for _, f := range frames {
						f.Done()
					}
				}
				d.Reset()
			}
		})
	}
	all.Wait()
}

// liveAAC reads the samples from the start and after a seek.
func liveAAC(t *testing.T) {
	aac.SetSystem(audiotoolbox.Sound)
	defer aac.SetSystem(nil)
	read := func(name string) *os.File {
		f, err := os.Open("../aac/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	rest := func(r interface{ Read([]float32) (int, error) }) (all []float32) {
		buf := make([]float32, 2*777)
		for {
			n, err := r.Read(buf)
			all = append(all, buf[:2*n]...)
			if err == io.EOF {
				return all
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	ref, err := flac.NewDecoder(read("chirp.flac"))
	if err != nil {
		t.Fatal(err)
	}
	want := rest(ref)
	f, err := aac.OpenFile(read("chirp.m4a"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, from := range []int{0, 13000, 0, 1000} {
		if err := f.SeekFrame(int64(from)); err != nil {
			t.Fatal(err)
		}
		got := rest(f)
		if len(got) != len(want)-2*from {
			t.Fatalf("from %d: %d samples, want %d", from, len(got), len(want)-2*from)
		}
		worst := 0.0
		for i, v := range got {
			worst = max(worst, math.Abs(float64(v-want[2*from+i])))
		}
		if worst > 1e-3 {
			t.Errorf("from %d: %v off", from, worst)
		}
	}
}
