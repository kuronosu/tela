// Package sysdectest tests the decoders of video of a system, the same way
// on all of them, with the clips of internal/video/sysdec/testdata. Only tests import
// it.
package sysdectest

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
)

// Clip is a file of testdata, with what ffmpeg's decoder makes of it: MD5 is that of
// all its planes, which every decoder gives the same.
type Clip struct {
	File                  string
	Codec                 media.Codec
	Width, Height, Frames int
	Depth                 int
	Matrix                media.Matrix
	FullRange             bool
	MD5                   string
}

// Clips are the files. Those of sizes change theirs at the packet Change.
var Clips = []Clip{
	{"h264-baseline.mp4", media.H264, 130, 74, 24, 8, media.MatrixBT601, true, "d1c41b4bcc9be470b60dc90a6ef904a8"},
	{"h264-high.mp4", media.H264, 130, 74, 24, 8, 0, false, "f276b38f73ba60a9f4dbc9a5c62fc292"},
	{"h264-unsaid.mp4", media.H264, 130, 74, 24, 8, 0, false, "f276b38f73ba60a9f4dbc9a5c62fc292"}, // without how many frames wait
	{"h264-corner.mp4", media.H264, 124, 70, 24, 8, 0, false, "6f027196520f9dae45e4bb369d6723cf"},
	{"h264-interlaced.mp4", media.H264, 130, 76, 16, 8, 0, false, "6c23948fc64d7eda628a71576ba68a68"},
	{"h265-main.mp4", media.HEVC, 130, 74, 24, 8, media.MatrixBT709, false, "ee80cc04c2958f0fa2711b2b68ced7a9"},
	{"h265-corner.mp4", media.HEVC, 124, 70, 24, 8, media.MatrixBT709, false, "2c6add5115cdc572ac89d097b5c9b499"},
	{"h265-main10.mp4", media.HEVC, 130, 74, 24, 10, 0, false, "2b081e4789d2a252851604297434950b"},
	{"h264-turned.mp4", media.H264, 130, 74, 8, 8, media.MatrixBT601, true, "a35a6673ab91df20fba815194e303d11"}, // by who shows it, not by the decoder
	{"h264-sizes.mp4", media.H264, 130, 74, 16, 8, media.MatrixBT601, true, "0837270e6ca3477834510e33dd4f43c5"},
	{"vp8.webm", media.VP8, 131, 75, 24, 8, media.MatrixBT601, false, "1184391157f35d42460cb36a550c85fd"}, // 2 of its 26 packets are not shown
	{"vp8-sizes.webm", media.VP8, 131, 75, 16, 8, media.MatrixBT601, false, "6d2cc2e6e72f20759b8858b1f6fbc091"},
	{"vp9.webm", media.VP9, 131, 75, 24, 8, media.MatrixBT709, true, "d29b84a15503e0e370ab12be8a7d1b0e"}, // with superframes
	{"vp9-10bit.mp4", media.VP9, 131, 75, 24, 10, 0, false, "6ba6d8b1814accc0850e75536430669c"},
	{"vp9-sizes.webm", media.VP9, 131, 75, 16, 8, 0, false, "707fee5f7dca2fd18bbd760deb0e1bce"},
	{"av1.mp4", media.AV1, 131, 75, 24, 8, media.MatrixBT709, false, "20d12da4373da82c39d0f1720aaf2f2a"}, // its sequence header is only in the box
	{"av1-10bit.webm", media.AV1, 131, 75, 24, 10, 0, false, "52f4d8cf5472eda09aa3005443c9c1b0"},         // with frames that are shown later
	{"av1-sizes.webm", media.AV1, 131, 75, 16, 8, 0, false, "3774183093104f2920d7af491c8270a1"},
}

// Damages is how many ways of damage each clip gets. A test of decoders that take long to
// start sets fewer.
var Damages uint64 = 40

// Change is the packet where a clip of sizes goes on in 98x66, that of H.264 without
// colors.
const Change = 8

func (c Clip) sizes() bool { return strings.Contains(c.File, "-sizes.") }

// moves is whether the packets, and not the track, have the parameters after Change,
// so that no seek goes past it.
func (c Clip) moves() bool { return c.sizes() && c.Codec == media.H264 }

// Read returns the video of a file and its packets.
func Read(t testing.TB, path string) (media.Track, []media.Packet) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := container.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, track := range d.Tracks() {
		if track.Kind != media.KindVideo {
			continue
		}
		media.Select(d, track.ID)
		var ps []media.Packet
		for {
			p, err := d.ReadPacket()
			if err != nil {
				return track, ps
			}
			ps = append(ps, p)
		}
	}
	t.Fatalf("%s has no video", path)
	return media.Track{}, nil
}

// Run tests the decoders of p. skip, given a clip and what p says of it (nil if it has
// the decoder), returns why the clip is not tested, "" for one that is.
func Run(t *testing.T, p media.Platform, dir string, skip func(Clip, error) string) {
	for _, c := range Clips {
		t.Run(c.File, func(t *testing.T) {
			track, ps := Read(t, filepath.Join(dir, c.File))
			err := p.Supports(track)
			if why := skip(c, err); why != "" {
				t.Skip(why)
			}
			if err != nil {
				t.Fatal(err)
			}
			s := &suite{t, p, c, track, ps}
			t.Run("frames", s.frames)
			t.Run("seek", s.seek)
			if c.moves() {
				t.Run("back over a change", s.back)
			}
			t.Run("lost packets", s.lost)
			t.Run("damaged", s.damaged)
			t.Run("two at once", s.two)
		})
	}
}

type suite struct {
	*testing.T
	p     media.Platform
	clip  Clip
	track media.Track
	ps    []media.Packet
}

func (s *suite) open(t *testing.T) media.Decoder {
	t.Helper()
	d, err := s.p.New(s.track)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// frames compares every plane with ffmpeg's, twice with the same decoder.
func (s *suite) frames(t *testing.T) {
	d := s.open(t)
	c := s.clip
	for range 2 {
		h, n := md5.New(), 0
		codectest.Decode(t, d, s.ps, func(f media.Frame) {
			w, height, matrix, full := c.Width, c.Height, c.Matrix, c.FullRange
			if c.sizes() && n >= Change {
				w, height = 98, 66
				if c.Codec == media.H264 {
					matrix, full = 0, false
				}
			}
			if f.Width != w || f.Height != height || f.BitDepth != c.Depth || f.Chroma != media.Chroma420 || f.Matrix != matrix || f.FullRange != full {
				t.Errorf("frame %d is of %dx%d in %d bits, chroma %d, matrix %d, full range %v", n, f.Width, f.Height, f.BitDepth, f.Chroma, f.Matrix, f.FullRange)
			}
			codectest.Write(h, f)
			n++
		})
		if got := hex.EncodeToString(h.Sum(nil)); got != c.MD5 || n != c.Frames {
			t.Errorf("%d frames with md5 %s, want %d with %s", n, got, c.Frames, c.MD5)
		}
		d.Reset()
	}
}

// hashes decodes packets and returns the hash of the frame of each time.
func hashes(t *testing.T, d media.Decoder, ps []media.Packet) map[time.Duration]string {
	t.Helper()
	all := map[time.Duration]string{}
	codectest.Decode(t, d, ps, func(f media.Frame) { all[f.PTS] = codectest.Hash(f) })
	return all
}

// seek goes to every key frame, from a place with frames on their way: they are those
// of the whole clip, but for the ones that need what is before the key frame.
func (s *suite) seek(t *testing.T) {
	want := hashes(t, s.open(t), s.ps)
	d := s.open(t)
	for i, p := range s.ps {
		if !p.Key {
			continue
		}
		if s.clip.moves() && i > 0 {
			break
		}
		for _, q := range s.ps[:3] {
			frames, err := d.Decode(q)
			for _, f := range frames {
				f.Done()
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		d.Reset()
		got := hashes(t, d, s.ps[i:])
		d.Reset()
		for _, q := range s.ps[i:] {
			if q.PTS >= p.PTS && got[q.PTS] != want[q.PTS] {
				t.Errorf("from %v: the frame of %v is another or did not come", p.PTS, q.PTS)
			}
		}
	}
}

// back goes from where the parameters are others to the start, whose packets do not have
// theirs: they are those of the file.
func (s *suite) back(t *testing.T) {
	want := hashes(t, s.open(t), s.ps)
	ps := slices.Clone(s.ps)
	ps[0].Data = nil
	for b := s.ps[0].Data; len(b) > 4; {
		n := 4 + int(binary.BigEndian.Uint32(b))
		if kind := b[4] & 31; kind != 7 && kind != 8 {
			ps[0].Data = append(ps[0].Data, b[:n]...)
		}
		b = b[n:]
	}
	d := s.open(t)
	for _, p := range s.ps {
		frames, err := d.Decode(p)
		for _, f := range frames {
			f.Done()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	d.Reset()
	n := 0
	codectest.Decode(t, d, ps, func(f media.Frame) {
		if codectest.Hash(f) != want[f.PTS] || n < Change && (f.Matrix != s.clip.Matrix || f.FullRange != s.clip.FullRange) {
			t.Errorf("the frame of %v is another", f.PTS)
		}
		n++
	})
	if n != s.clip.Frames {
		t.Errorf("%d frames, want %d", n, s.clip.Frames)
	}
}

// lost leaves packets out, as a file that was cut does.
func (s *suite) lost(t *testing.T) {
	want := hashes(t, s.open(t), s.ps)
	s.survives(t, want, func(i int, p media.Packet) (media.Packet, bool) { return p, i != 2 && i != 3 })
}

// damaged changes bytes of the packets of the first group.
func (s *suite) damaged(t *testing.T) {
	want := hashes(t, s.open(t), s.ps)
	for seed := range Damages {
		r := rand.New(rand.NewPCG(seed, 1))
		s.survives(t, want, func(i int, p media.Packet) (media.Packet, bool) {
			if i == 0 || i >= 5 {
				return p, true
			}
			p.Data = bytes.Clone(p.Data)
			from := r.IntN(len(p.Data))
			if seed%3 == 0 {
				from = 0 // the lengths of the NAL units too
			}
			for j := from; j < min(len(p.Data), from+20); j++ {
				p.Data[j] = byte(r.Uint32())
			}
			if seed%4 == 1 {
				p.Data = p.Data[:from+1]
			}
			return p, true
		})
	}
}

// survives decodes what change leaves of the packets, and then the whole clip twice, as a
// player does: after media.ErrLost, from the start again. Whatever happened, the last
// time is right. (A decoder that works on several packets at once may tell of the damage
// when it has some of the next time.)
func (s *suite) survives(t *testing.T, want map[time.Duration]string, change func(int, media.Packet) (media.Packet, bool)) {
	t.Helper()
	const length = 10 * time.Second
	var ps []media.Packet
	for i, p := range s.ps {
		if p, ok := change(i, p); ok {
			ps = append(ps, p)
		}
	}
	for n := range time.Duration(2) {
		for _, p := range s.ps {
			p.PTS += (n + 1) * length
			ps = append(ps, p)
		}
	}
	d := s.open(t)
	got := map[time.Duration]string{}
	take := func(frames []media.Frame) {
		for _, f := range frames {
			got[f.PTS] = codectest.Hash(f)
			f.Done()
		}
	}
	for i, tries := 0, 0; i <= len(ps); i++ {
		var frames []media.Frame
		var err error
		if i < len(ps) {
			frames, err = d.Decode(ps[i])
		} else {
			frames, err = d.Flush()
		}
		take(frames)
		if errors.Is(err, media.ErrLost) {
			if tries++; tries > 10 {
				t.Fatalf("it goes back for ever: %v", err)
			}
			d.Reset()
			i = -1
		} else if err != nil && !errors.Is(err, media.ErrFormat) {
			t.Fatal(err)
		}
	}
	for _, p := range s.ps {
		if want[p.PTS] == "" {
			continue // not shown
		}
		if h, ok := got[p.PTS+2*length]; !ok {
			t.Errorf("the frame of %v, long after it, did not come", p.PTS)
		} else if h != want[p.PTS] {
			t.Errorf("the frame of %v, long after it, is another", p.PTS)
		}
	}
}

// two decodes with several decoders at once, one of which closes in the middle.
func (s *suite) two(t *testing.T) {
	want := hashes(t, s.open(t), s.ps)
	var all sync.WaitGroup
	for i := range 4 {
		d := s.open(t)
		all.Go(func() {
			if i == 3 {
				for _, p := range s.ps[:len(s.ps)/2] {
					frames, _ := d.Decode(p)
					for _, f := range frames {
						f.Done()
					}
				}
				d.Close()
				return
			}
			var frames []media.Frame
			for _, p := range s.ps {
				f, err := d.Decode(p)
				if err != nil {
					t.Error(err)
				}
				frames = append(frames, f...)
			}
			f, err := d.Flush()
			if err != nil {
				t.Error(err)
			}
			// They stay as they are after the decoder is closed.
			d.Close()
			for _, f := range append(frames, f...) {
				if codectest.Hash(f) != want[f.PTS] {
					t.Errorf("the frame of %v is another", f.PTS)
				}
				f.Done()
			}
		})
	}
	all.Wait()
}
