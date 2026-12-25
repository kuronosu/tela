// Package aactest tests the decoder of AAC of a system (aac.SetSystem), the same way on
// all of them, with the clips of internal/video/aac/testdata. Only tests import it.
package aactest

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/kuronosu/tela/internal/audio/flac"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
)

// clip is a file of testdata, with the FLAC of what ffmpeg's decoder makes of it.
type clip struct {
	file, want     string
	rate, channels int
	delay          int     // what the file has before what want has
	off            float64 // the most that a sample may be off, or the mean of them if rough
	rough          bool    // decoders differ: in the half of HE-AAC that they make up
}

var clips = []clip{
	{"chirp.m4a", "chirp.flac", 44100, 2, 0, 1e-3, false},
	{"chirp.aac", "chirp.flac", 44100, 2, 1024, 1e-3, false},
	{"mono.m4a", "mono.flac", 48000, 1, 0, 1e-3, false},
	{"surround.m4a", "surround.flac", 48000, 6, 0, 1e-3, false},
	{"he.m4a", "he.flac", 44100, 2, 0, 2e-3, true},
}

func read(t testing.TB, dir, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// rest reads all the samples that are left.
func rest(t testing.TB, r interface{ Read([]float32) (int, error) }, channels int) (all []float32) {
	t.Helper()
	buf := make([]float32, channels*777)
	for {
		n, err := r.Read(buf)
		all = append(all, buf[:n*channels]...)
		if err == io.EOF {
			return all
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func reference(t testing.TB, dir, name string, channels int) []float32 {
	t.Helper()
	d, err := flac.NewDecoder(bytes.NewReader(read(t, dir, name)))
	if err != nil {
		t.Fatal(err)
	}
	return rest(t, d, channels)
}

func open(t testing.TB, b []byte) *aac.File {
	t.Helper()
	f, err := aac.OpenFile(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// worst is the largest difference of two sounds, and where it is, or, if the clip is
// rough, the root of the mean of the squares of all: a sample too early makes it 0.03.
func (c clip) worst(got, want []float32) (d float64, at int) {
	if c.rough {
		for i := range min(len(got), len(want)) {
			v := float64(got[i] - want[i])
			d += v * v
		}
		return math.Sqrt(d / float64(len(got))), 0
	}
	for i := range min(len(got), len(want)) {
		if v := math.Abs(float64(got[i] - want[i])); v > d {
			d, at = v, i
		}
	}
	return d, at
}

// Run tests the decoder that aac.SetSystem was given. without is the clips that the
// system is known not to read right.
func Run(t *testing.T, dir string, without ...string) {
	for _, c := range clips {
		if slices.Contains(without, c.file) {
			continue
		}
		t.Run(c.file, func(t *testing.T) {
			want := reference(t, dir, c.want, c.channels)
			f := open(t, read(t, dir, c.file))
			if f.Rate != c.rate || f.Channels != c.channels {
				t.Fatalf("%d channels at %d Hz, want %d at %d", f.Channels, f.Rate, c.channels, c.rate)
			}
			// From the start, and after a seek, with the state of the packets before.
			for _, from := range []int{0, 9000, 0, 1000} {
				if err := f.SeekFrame(int64(from + c.delay)); err != nil {
					t.Fatal(err)
				}
				got := rest(t, f, c.channels)
				if n := len(want) - from*c.channels; len(got) < n || c.delay == 0 && len(got) != n {
					t.Fatalf("from %d: %d samples, want %d", from, len(got), n)
				}
				if d, at := c.worst(got, want[from*c.channels:]); d > c.off {
					t.Errorf("from %d: the sample %d is %v off", from, at, d)
				}
			}
		})
	}
	t.Run("signalled", func(t *testing.T) { signalled(t, dir) })
	t.Run("damaged", func(t *testing.T) { damaged(t, dir) })
	t.Run("at once", func(t *testing.T) { atOnce(t, dir) })
}

// signalled reads the HE-AAC clip as a file does that says that it is so, in the two
// ways that there are: that of the clip only has it in its packets.
func signalled(t *testing.T, dir string) {
	c := clips[len(clips)-1]
	want := reference(t, dir, c.want, c.channels)
	d, err := container.Open(bytes.NewReader(read(t, dir, c.file)))
	if err != nil {
		t.Fatal(err)
	}
	track := d.Tracks()[0]
	var ps []media.Packet
	for {
		p, err := d.ReadPacket()
		if err != nil {
			break
		}
		ps = append(ps, p)
	}
	for _, config := range [][]byte{{0x2b, 0x92, 0x08, 0x00}, {0x13, 0x90, 0x56, 0xe5, 0xa0}} {
		track.CodecPrivate = config
		dec, err := aac.New(track)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]float32, len(want))
		n := 0
		take := func(blocks []aac.Block, err error) {
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range blocks {
				if b.Rate != c.rate || b.Channels != c.channels {
					t.Fatalf("%x: %d channels at %d Hz", config, b.Channels, b.Rate)
				}
				at := int(math.Round(b.At.Seconds()*float64(b.Rate))) * b.Channels
				if at >= 0 && at < len(got) {
					n += copy(got[at:], b.Samples)
				}
			}
		}
		for _, p := range ps {
			take(dec.Decode(p))
		}
		take(dec.Flush())
		dec.Close()
		if d, _ := c.worst(got, want); d > c.off || n < len(want) {
			t.Errorf("%x: %v off, %d samples of %d", config, d, n, len(want))
		}
	}
}

// damaged reads files with other bytes in the middle, and files that are cut: the
// sound goes on after the damage, or the file has an error.
func damaged(t *testing.T, dir string) {
	c := clips[1]
	file := read(t, dir, c.file)
	want := rest(t, open(t, file), c.channels)
	for seed := range uint64(16) {
		r := rand.New(rand.NewPCG(seed, 2))
		b := bytes.Clone(file)
		from := len(b)/4 + r.IntN(len(b)/4)
		for i := from; i < from+10+20*int(seed%4); i++ {
			b[i] = byte(r.Uint32())
		}
		f, err := aac.OpenFile(bytes.NewReader(b))
		if err != nil {
			t.Errorf("damaged %d: %v", seed, err)
			continue
		}
		got := rest(t, f, c.channels)
		f.Close()
		// Packets of the damage may be missing: the end is that of the whole file.
		const n = 2 * 4000
		if len(got) < n {
			t.Errorf("damaged %d: %d samples", seed, len(got))
		} else if d, _ := c.worst(got[len(got)-n:], want[len(want)-n:]); d > c.off {
			t.Errorf("damaged %d: the end is %v off", seed, d)
		}
	}
	for n := 0; n < len(file); n += 97 {
		f, err := aac.OpenFile(bytes.NewReader(file[:n]))
		if err != nil {
			if !errors.Is(err, media.ErrFormat) {
				t.Errorf("cut at %d: %v", n, err)
			}
			continue
		}
		rest(t, f, f.Channels)
		f.Close()
	}
}

// atOnce reads the same file with several decoders, one of which closes in the middle.
func atOnce(t *testing.T, dir string) {
	c := clips[0]
	file, want := read(t, dir, c.file), reference(t, dir, c.want, c.channels)
	var all sync.WaitGroup
	for i := range 4 {
		f := open(t, file)
		all.Go(func() {
			buf := make([]float32, 2*500)
			var got []float32
			for {
				n, err := f.Read(buf)
				got = append(got, buf[:2*n]...)
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Error(err)
					return
				}
				if i == 3 && len(got) > len(want)/2 {
					f.Close()
					return
				}
			}
			if d, at := c.worst(got, want); d > c.off || len(got) != len(want) {
				t.Errorf("%d samples, the %d is %v off", len(got), at, d)
			}
		})
	}
	all.Wait()
}
