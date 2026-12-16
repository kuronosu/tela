package opus

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/audio/ogg"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// The tests of whole files are in package ogg, codecs_test.go.

// spy keeps the first packets of a stream.
type spy struct {
	stream
	head    []byte
	packets [][]byte
}

func (s *spy) Header(i int, packet []byte) (bool, error) {
	if i == 0 {
		s.head = bytes.Clone(packet)
	}
	return s.stream.Header(i, packet)
}

func (s *spy) Decode(dst []float32, packet []byte) {
	s.packets = append(s.packets, bytes.Clone(packet))
	s.stream.Decode(dst, packet)
}

// packets returns the header and the first packets of a file of testdata.
func packets(t testing.TB, name string, n int) (head []byte, packets [][]byte) {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var s spy
	d, err := ogg.NewDecoder(bytes.NewReader(data), &s)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, maxFrames*d.Format().Channels)
	for len(s.packets) < n {
		if _, err := d.Read(buf); err != nil {
			t.Fatal(err)
		}
	}
	return s.head, s.packets[:n]
}

func TestDuration(t *testing.T) {
	for _, c := range []struct {
		packet []byte
		ms     float64
	}{
		{nil, 0},
		{[]byte{0 << 3}, 10},
		{[]byte{11<<3 | 1}, 120},
		{[]byte{11<<3 | 3, 3}, 0}, // 180 ms
		{[]byte{11<<3 | 3}, 0},
		{[]byte{11<<3 | 3, 0}, 0},
		{[]byte{13 << 3}, 20},
		{[]byte{14 << 3}, 10},
		{[]byte{16 << 3}, 2.5},
		{[]byte{16<<3 | 3, 48}, 120},
		{[]byte{16<<3 | 3, 49}, 0},
		{[]byte{31<<3 | 2}, 40},
	} {
		if got := duration(c.packet); got != int(c.ms*48) {
			t.Errorf("%x: %d frames, want %g ms", c.packet, got, c.ms)
		}
	}
}

func TestUndelimit(t *testing.T) {
	frame := func(n int, v byte) []byte { return bytes.Repeat([]byte{v}, n) }
	cat := func(b ...[]byte) []byte { return slices.Concat(b...) }
	rest := []byte("rest")
	for name, c := range map[string]struct{ delimited, want []byte }{
		"one frame":        {cat([]byte{0, 3}, frame(3, 1)), cat([]byte{0}, frame(3, 1))},
		"a long frame":     {cat([]byte{0, 252, 62}, frame(500, 1)), cat([]byte{0}, frame(500, 1))},
		"no bytes":         {[]byte{0, 0}, []byte{0}},
		"two equal":        {cat([]byte{1, 2}, frame(4, 1)), cat([]byte{1}, frame(4, 1))},
		"two":              {cat([]byte{2, 2, 1}, frame(3, 1)), cat([]byte{2, 2}, frame(3, 1))},
		"three equal":      {cat([]byte{3, 3, 2}, frame(6, 1)), cat([]byte{3, 3}, frame(6, 1))},
		"equal and padded": {cat([]byte{3, 0x42, 1, 2}, frame(4, 1), frame(1, 0)), cat([]byte{3, 0x42, 1}, frame(4, 1), frame(1, 0))},
		"a lot of padding": {cat([]byte{3, 0x41, 255, 2, 1}, frame(1, 1), frame(256, 0)), cat([]byte{3, 0x41, 255, 2}, frame(1, 1), frame(256, 0))},
		"three":            {cat([]byte{3, 0x83, 1, 2, 3}, frame(6, 1)), cat([]byte{3, 0x83, 1, 2}, frame(6, 1))},
		"three and padded": {cat([]byte{3, 0xc3, 1, 1, 2, 3}, frame(6, 1), frame(1, 0)), cat([]byte{3, 0xc3, 1, 1, 2}, frame(6, 1), frame(1, 0))},
	} {
		got, after := undelimit(cat(c.delimited, rest))
		if !bytes.Equal(got, c.want) || !bytes.Equal(after, rest) {
			t.Errorf("%s: %x and %q, want %x", name, got, after, c.want)
		}
		for n := range c.delimited {
			if got, _ := undelimit(bytes.Clone(c.delimited[:n])); got != nil {
				t.Errorf("%s: %x from the first %d bytes", name, got, n)
			}
		}
	}
}

func TestHeader(t *testing.T) {
	head := func(channels, family byte, mapping ...byte) []byte {
		h := append([]byte("OpusHead\x01"), channels)
		h = binary.LittleEndian.AppendUint16(h, 312)
		h = append(h, 0, 0, 0, 0, 0, 0, family)
		return append(h, mapping...)
	}
	for name, c := range map[string]struct {
		head []byte
		want error
	}{
		"mono":                     {head(1, 0), nil},
		"stereo":                   {head(2, 0), nil},
		"three of family 0":        {head(3, 0), pcm.ErrFormat},
		"no channels":              {head(0, 0), pcm.ErrFormat},
		"5.1":                      {head(6, 1, 4, 2, 0, 4, 1, 2, 3, 5), nil},
		"a silent channel":         {head(2, 1, 1, 0, 0, 255), nil},
		"discrete":                 {head(3, 255, 3, 0, 0, 1, 2), nil},
		"cut mapping":              {head(6, 1, 4, 2, 0, 4, 1), pcm.ErrFormat},
		"no streams":               {head(1, 1, 0, 0, 255), pcm.ErrFormat},
		"more coupled than there":  {head(2, 1, 1, 2, 0, 1), pcm.ErrFormat},
		"a channel of no stream":   {head(2, 1, 1, 0, 0, 1), pcm.ErrFormat},
		"nine channels":            {head(9, 255, 9, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8), pcm.ErrUnsupported},
		"ambisonics":               {head(4, 2, 4, 0, 0, 1, 2, 3), pcm.ErrUnsupported},
		"another version":          {slices.Concat([]byte("OpusHead\x10"), head(2, 0)[9:]), pcm.ErrUnsupported},
		"cut":                      {head(2, 0)[:18], pcm.ErrFormat},
		"a minor version of after": {slices.Concat([]byte("OpusHead\x0f"), head(2, 0)[9:]), nil},
	} {
		var s stream
		if _, err := s.Header(0, c.head); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestGain(t *testing.T) {
	head, packets := packets(t, "music.opus", 10)
	level := func(gain int16) (sum float64) {
		h := bytes.Clone(head)
		binary.LittleEndian.PutUint16(h[16:], uint16(gain))
		var s stream
		if _, err := s.Header(0, h); err != nil {
			t.Fatal(err)
		}
		for _, p := range packets {
			n, _ := s.Duration(p, 0)
			dst := make([]float32, 2*n)
			s.Decode(dst, p)
			for _, v := range dst {
				sum += math.Abs(float64(v))
			}
		}
		return sum
	}
	if got := 20 * math.Log10(level(-6*256)/level(0)); math.Abs(got+6) > .001 {
		t.Errorf("a gain of -6 dB is of %g", got)
	}
}

// What is missing is made up from what came before, for 100 ms, and is as
// long as it was.
func TestLost(t *testing.T) {
	for _, name := range []string{"music.opus", "silk.opus", "hybrid.opus", "surround51.opus"} {
		head, packets := packets(t, name, 10)
		var s stream
		if _, err := s.Header(0, head); err != nil {
			t.Fatal(err)
		}
		power := func(dst []float32) (sum float64) {
			for _, v := range dst {
				sum += float64(v) * float64(v)
			}
			return sum / float64(len(dst))
		}
		var before float64
		for _, p := range packets {
			n, _ := s.Duration(p, 0)
			dst := make([]float32, n*s.channels)
			s.Decode(dst, p)
			before = power(dst)
		}
		dst := make([]float32, 960*s.channels)
		s.Lost(dst)
		if got := power(dst); got < before/100 || got > 4*before {
			t.Errorf("%s: a power of %g after %g", name, got, before)
		}
		for range 6 {
			s.Lost(dst)
		}
		if got := power(dst); got != 0 {
			t.Errorf("%s: a power of %g after 140 ms", name, got)
		}
		// A packet that is nothing is concealed too, and one after it is
		// decoded.
		p := packets[9]
		n, _ := s.Duration(p, 0)
		dst = make([]float32, n*s.channels)
		s.Decode(dst, p[:1])
		s.Decode(dst, p)
		if power(dst) == 0 {
			t.Errorf("%s: silence", name)
		}
	}
}

// FuzzPackets decodes audio as packets with the length before each, and
// losses where it is 0. Pion does not panic for any found so far; if it does
// for one, try goes on, but this fails.
func FuzzPackets(f *testing.F) {
	for _, name := range []string{"music.opus", "silk.opus", "hybrid.opus", "mixed.opus", "surround51.opus", "discrete3.opus"} {
		head, packets := packets(f, name, 8)
		var audio []byte
		for i, p := range packets {
			audio = append(binary.LittleEndian.AppendUint16(audio, uint16(len(p))), p...)
			if i == 5 {
				audio = append(audio, 0, 0)
			}
		}
		f.Add(head, audio)
	}
	f.Fuzz(func(t *testing.T, head, audio []byte) {
		var s stream
		if _, err := s.Header(0, head); err != nil {
			return
		}
		dst := make([]float32, maxFrames*s.channels)
		for total := 0; len(audio) >= 2 && total < 4*rate; total += rate / 50 {
			n := min(int(binary.LittleEndian.Uint16(audio)), len(audio)-2)
			p := audio[2 : 2+n]
			audio = audio[2+n:]
			if n == 0 {
				s.Lost(dst[:total%maxFrames*s.channels])
				continue
			}
			frames, _ := s.Duration(p, 0)
			if frames > maxFrames {
				t.Fatalf("a packet of %d frames", frames)
			}
			out := dst[:frames*s.channels]
			s.Decode(out, p)
			for i, v := range out {
				if v-v != 0 {
					t.Fatalf("sample %d is %v", i, v)
				}
			}
			total += frames
		}
		for _, p := range s.parts {
			if p.dec != nil && p.dec.panics > 0 {
				t.Fatalf("pion panicked %d times", p.dec.panics)
			}
		}
	})
}
