package flac

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// memFile is an io.WriteSeeker in memory.
type memFile struct {
	b   []byte
	pos int
}

func (m *memFile) Write(p []byte) (int, error) {
	if m.pos+len(p) > len(m.b) {
		m.b = append(m.b, make([]byte, m.pos+len(p)-len(m.b))...)
	}
	copy(m.b[m.pos:], p)
	m.pos += len(p)
	return len(p), nil
}

func (m *memFile) Seek(off int64, w int) (int64, error) {
	switch w {
	case io.SeekCurrent:
		off += int64(m.pos)
	case io.SeekEnd:
		off += int64(len(m.b))
	}
	m.pos = int(off)
	return off, nil
}

// signal kinds for the round trips.
func makeSignal(kind string, frames, ch int, rng *rand.Rand) []float32 {
	s := make([]float32, frames*ch)
	for i := 0; i < frames; i++ {
		for c := 0; c < ch; c++ {
			var v float64
			switch kind {
			case "tones":
				v = 0.5*math.Sin(float64(i)*0.021*float64(c+1)) + 0.2*math.Sin(float64(i)*0.31) + 0.01*rng.NormFloat64()
			case "silence":
				v = 0
			case "dc":
				v = 0.25
			case "noise":
				v = 2*rng.Float64() - 1
			case "clipped":
				v = 1.5 * math.Sin(float64(i)*0.05*float64(c+1))
			case "steps":
				v = float64((i/37+c)%7-3) / 4
			case "sparse":
				if rng.Intn(50) == 0 {
					v = rng.Float64() - 0.5
				}
			case "wasted":
				v = math.Round(0.7*math.Sin(float64(i)*0.02)*64) / 64
			}
			s[i*ch+c] = float32(v)
		}
	}
	return s
}

// expected returns what a decoder gives back for the samples written in bits bits.
func expected(s []float32, bits int) []float32 {
	scale := float32(math.Ldexp(1, bits-1))
	hi := int32(1)<<(bits-1) - 1
	lo := -hi - 1
	out := make([]float32, len(s))
	for i, x := range s {
		out[i] = float32(pcm.Quantize(x, scale, lo, hi)) * (1 / scale)
	}
	return out
}

func encodeTo(t testing.TB, w io.Writer, f pcm.Format, bits int, s []float32, piece int) {
	t.Helper()
	e, err := NewEncoder(w, f, bits, pcm.Tags{})
	if err != nil {
		t.Fatal(err)
	}
	for len(s) > 0 {
		m := min(len(s), piece*f.Channels)
		if err := e.Write(s[:m]); err != nil {
			t.Fatal(err)
		}
		s = s[m:]
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
}

func same(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	kinds := []string{"tones", "silence", "dc", "noise", "clipped", "steps", "sparse", "wasted"}
	lengths := []int{0, 1, 5, 16, 17, 100, 4095, 4096, 4097, 9000}
	bitDepths := []int{8, 12, 16, 20, 24}
	channels := []int{1, 2, 3, 6, 8}
	if testing.Short() {
		kinds = []string{"tones", "silence", "noise", "clipped", "wasted"}
		lengths = []int{0, 1, 17, 4097}
		bitDepths = []int{8, 16, 24}
		channels = []int{1, 2, 3}
	}
	for _, bits := range bitDepths {
		for _, ch := range channels {
			for _, kind := range kinds {
				for _, n := range lengths {
					if ch > 2 && n > 4097 {
						continue
					}
					f := pcm.Format{Rate: 44100, Channels: ch}
					src := makeSignal(kind, n, ch, rng)
					want := expected(src, bits)
					var mf memFile
					encodeTo(t, &mf, f, bits, src, 1000)
					d, err := NewDecoder(bytes.NewReader(mf.b))
					if err != nil {
						t.Fatalf("%d bits %d ch %s %d: %v", bits, ch, kind, n, err)
					}
					if d.Format() != f || d.Length() != int64(n) {
						t.Fatalf("%d bits %d ch %s %d: format %+v length %d", bits, ch, kind, n, d.Format(), d.Length())
					}
					got := decodeAll(t, d, 5000)
					if !same(got, want) {
						t.Fatalf("%d bits %d ch %s %d: the samples differ", bits, ch, kind, n)
					}
					if err := Verify(bytes.NewReader(mf.b)); err != nil {
						t.Fatalf("%d bits %d ch %s %d: Verify: %v", bits, ch, kind, n, err)
					}
					// To a writer that cannot seek: the same frames, STREAMINFO says nothing of the length.
					var buf bytes.Buffer
					encodeTo(t, &buf, f, bits, src, 777)
					d, err = NewDecoder(noSeek{bytes.NewReader(buf.Bytes())})
					if err != nil {
						t.Fatal(err)
					}
					if d.Length() != -1 {
						t.Fatalf("stream: Length %d", d.Length())
					}
					if got := decodeAll(t, d, 333); !same(got, want) {
						t.Fatalf("%d bits %d ch %s %d (stream): the samples differ", bits, ch, kind, n)
					}
					if err := Verify(bytes.NewReader(buf.Bytes())); !errors.Is(err, ErrNoMD5) {
						t.Fatalf("stream: Verify: %v", err)
					}
					if !bytes.Equal(buf.Bytes()[8+34:], mf.b[8+34:]) {
						t.Fatalf("the frames of the seeker and of the stream differ")
					}
				}
			}
		}
	}
}

func TestStreamInfoOfEncoder(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	src := makeSignal("tones", 10000, 2, rng)
	var mf memFile
	encodeTo(t, &mf, pcm.Format{Rate: 48000, Channels: 2}, 16, src, 1234)
	d, err := newDecoder(bytes.NewReader(mf.b))
	if err != nil {
		t.Fatal(err)
	}
	si := d.si
	if si.total != 10000 || si.rate != 48000 || si.channels != 2 || si.bps != 16 || si.minBlock != 4096 || si.maxBlock != 4096 {
		t.Fatalf("%+v", si)
	}
	if si.md5 == [16]byte{} {
		t.Fatal("no MD5")
	}
	// the frame sizes are the real ones
	starts := frameStarts(t, mf.b)
	if len(starts) != 3 {
		t.Fatalf("%d frames", len(starts))
	}
	sizes := []int{starts[1] - starts[0], starts[2] - starts[1], len(mf.b) - starts[2]}
	mn, mx := sizes[0], sizes[0]
	for _, s := range sizes {
		mn, mx = min(mn, s), max(mx, s)
	}
	if si.minFrame != mn || si.maxFrame != mx {
		t.Fatalf("frame sizes %d..%d in STREAMINFO, %d..%d in the file", si.minFrame, si.maxFrame, mn, mx)
	}
	// a single short block: both sizes are its own
	mf = memFile{}
	encodeTo(t, &mf, pcm.Format{Rate: 48000, Channels: 1}, 24, src[:300], 100)
	d, _ = newDecoder(bytes.NewReader(mf.b))
	if d.si.minBlock != 300 || d.si.maxBlock != 300 {
		t.Fatalf("one block: %+v", d.si)
	}
	// the encoder of a stream starts with a STREAMINFO a reader of streams accepts
	var buf bytes.Buffer
	encodeTo(t, &buf, pcm.Format{Rate: 48000, Channels: 2}, 16, src, 1234)
	d, _ = newDecoder(noSeek{bytes.NewReader(buf.Bytes())})
	if d.si.total != 0 || d.si.md5 != [16]byte{} || d.si.minBlock != 4096 {
		t.Fatalf("stream: %+v", d.si)
	}
}

func TestVariableBlocks(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	sizes := []int{16, 100, 4096, 1000, 4608, 255, 256, 257, 192, 576, 65535, 30000, 20, 3000, 8192, 17, 1152}
	f := pcm.Format{Rate: 44100, Channels: 2}
	frames := 0
	for _, s := range sizes {
		frames += s
	}
	src := makeSignal("tones", frames+100, 2, rng)
	want := expected(src, 16)
	var mf memFile
	e, err := NewEncoder(&mf, f, 16, pcm.Tags{})
	if err != nil {
		t.Fatal(err)
	}
	i := 0
	e.(*encoder).sizeFn = func() int { i++; return sizes[(i-1)%len(sizes)] }
	if err := e.Write(src); err != nil {
		t.Fatal(err)
	}
	e.Close()
	if mf.b[8+34+1]&1 != 1 {
		t.Fatal("the frames are not of variable size")
	}
	d, err := NewDecoder(bytes.NewReader(mf.b))
	if err != nil {
		t.Fatal(err)
	}
	got := decodeAll(t, d, 3000)
	if !same(got, want) {
		t.Fatal("the samples differ")
	}
	if err := Verify(bytes.NewReader(mf.b)); err != nil {
		t.Fatal(err)
	}
	// seeks by bisection over the variable sizes, with and without the length in STREAMINFO
	seekCheck(t, "variable", d, want, rand.New(rand.NewSource(8)), 80)
	nd := stripped(t, mf.b, false)
	d2, _ := NewDecoder(bytes.NewReader(nd))
	seekCheck(t, "variable, no total", d2, want, rand.New(rand.NewSource(8)), 80)
	// a stream
	d3, _ := NewDecoder(noSeek{bytes.NewReader(mf.b)})
	if !same(decodeAll(t, d3, 100), want) {
		t.Fatal("the stream differs")
	}
	// damage in a stream of variable blocks keeps the rest where it is
	starts := frameStarts(t, mf.b)
	if len(starts) < 10 {
		t.Fatalf("%d frames", len(starts))
	}
	bad := append([]byte(nil), mf.b...)
	bad[starts[4]+12] ^= 0x40
	d4, _ := NewDecoder(bytes.NewReader(bad))
	got = decodeAll(t, d4, 4096)
	if len(got) != len(want) {
		t.Fatalf("damaged: %d samples, want %d", len(got), len(want))
	}
	off := (sizes[0] + sizes[1] + sizes[2] + sizes[3]) * 2
	end := off + sizes[4]*2
	if !same(got[:off], want[:off]) || !same(got[end:], want[end:]) {
		t.Fatal("damaged: the frames around the damage differ")
	}
}

func TestFrameHeaderCodes(t *testing.T) {
	// Rates and block sizes that need the explicit codes.
	rng := rand.New(rand.NewSource(3))
	for _, rate := range []int{8000, 11025, 12000, 22050, 44100, 48000, 88200, 96000, 192000, 7777, 250000, 705600, 768000} {
		f := pcm.Format{Rate: rate, Channels: 1}
		src := makeSignal("tones", 5000, 1, rng)
		var mf memFile
		encodeTo(t, &mf, f, 16, src, 5000)
		d, err := NewDecoder(bytes.NewReader(mf.b))
		if err != nil {
			t.Fatalf("%d Hz: %v", rate, err)
		}
		if d.Format() != f {
			t.Fatalf("%d Hz: %+v", rate, d.Format())
		}
		if !same(decodeAll(t, d, 1000), expected(src, 16)) {
			t.Fatalf("%d Hz: the samples differ", rate)
		}
	}
}

func TestEncoderErrors(t *testing.T) {
	if _, err := NewEncoder(io.Discard, pcm.Format{Rate: 44100, Channels: 2}, 32, pcm.Tags{}); err == nil {
		t.Fatal("32 bits accepted")
	}
	if _, err := NewEncoder(io.Discard, pcm.Format{Rate: 44100, Channels: 9}, 16, pcm.Tags{}); !errors.Is(err, pcm.ErrUnsupported) {
		t.Fatalf("9 channels: %v", err)
	}
	e, _ := NewEncoder(io.Discard, pcm.Format{Rate: 44100, Channels: 2}, 16, pcm.Tags{})
	if err := e.Write(make([]float32, 3)); err == nil {
		t.Fatal("3 samples of 2 channels accepted")
	}
	// a write error is kept
	w := &failWriter{after: 60}
	e, err := NewEncoder(w, pcm.Format{Rate: 44100, Channels: 1}, 16, pcm.Tags{})
	if err != nil {
		t.Fatal(err)
	}
	src := makeSignal("noise", 9000, 1, rand.New(rand.NewSource(1)))
	if err := e.Write(src); err == nil {
		t.Fatal("no error from the writer")
	}
	if err := e.Close(); err == nil {
		t.Fatal("Close does not return the error")
	}
}

type failWriter struct{ after, n int }

func (f *failWriter) Write(p []byte) (int, error) {
	f.n += len(p)
	if f.n > f.after {
		return 0, errors.New("disk full")
	}
	return len(p), nil
}

// The reference encoder at its level 5 (flac 1.5.0, --no-padding --no-seektable)
// wrote the frames of the fixtures, decoded, in these many bytes; ours must be
// within 3% of that. Over longer music it is smaller than the reference by
// about 2% (see the README of testdata).
var referenceFrameBytes = map[string]int{
	"s16_stereo_5.flac":   6454,
	"s24_stereo.flac":     8641,
	"s16_71.flac":         7111,
	"s24_51.flac":         7655,
	"s16_3ch.flac":        4957,
	"s16_mono_b1000.flac": 2712,
	"ff_indep.flac":       3190,
	"ff_mid_side.flac":    3190,
}

func TestCompression(t *testing.T) {
	for name, ref := range referenceFrameBytes {
		data := readFile(t, name)
		d, _ := NewDecoder(bytes.NewReader(data))
		src := decodeAll(t, d, 5000)
		bits := d.(*decoder).si.bps
		var mf memFile
		encodeTo(t, &mf, d.Format(), bits, src, 5000)
		ours := len(mf.b) - (8 + 34)
		t.Logf("%s: %d bytes of frames, the reference at level 5 %d (%+.1f%%)", name, ours, ref, 100*float64(ours-ref)/float64(ref))
		if float64(ours) > 1.03*float64(ref) {
			t.Errorf("%s: %d bytes of frames, the reference encoder %d", name, ours, ref)
		}
	}
}

func TestEncoderRounding(t *testing.T) {
	cases := []struct {
		x    float32
		bits int
		want int32
	}{
		{0, 16, 0}, {1, 16, 32767}, {-1, 16, -32768}, {2, 16, 32767}, {-2, 16, -32768},
		{0.5 / 32768, 16, 1}, {-0.5 / 32768, 16, -1}, {0.49 / 32768, 16, 0}, {1.5 / 32768, 16, 2},
		{float32(math.NaN()), 16, 0}, {float32(math.Inf(1)), 24, 8388607}, {float32(math.Inf(-1)), 24, -8388608},
		{1, 8, 127}, {-1, 8, -128},
	}
	for _, c := range cases {
		scale := float32(math.Ldexp(1, c.bits-1))
		hi := int32(1)<<(c.bits-1) - 1
		if got := pcm.Quantize(c.x, scale, -hi-1, hi); got != c.want {
			t.Errorf("pcm.Quantize(%v, %d bits) = %d, want %d", c.x, c.bits, got, c.want)
		}
	}
}

func TestBitWriterAndReader(t *testing.T) {
	rng := rand.New(rand.NewSource(4))
	type item struct {
		v uint64
		n uint
	}
	var items []item
	var w bitWriter
	for i := 0; i < 5000; i++ {
		n := uint(rng.Intn(33))
		v := rng.Uint64() & (1<<n - 1)
		items = append(items, item{v, n})
		w.write(v, n)
	}
	w.align()
	src := newSource(bytes.NewReader(append(append([]byte(nil), w.buf...), make([]byte, 8)...)))
	var r bitReader
	r.init(src, 0)
	for i, it := range items {
		if got := uint64(r.read(it.n)); got != it.v {
			t.Fatalf("item %d: read %d bits: %d, want %d", i, it.n, got, it.v)
		}
	}
	// unary and signed
	w = bitWriter{}
	for _, q := range []uint{0, 1, 5, 31, 32, 33, 64, 100, 1000} {
		w.unary(q)
	}
	for _, v := range []int64{0, -1, 1, math.MinInt32, math.MaxInt32, 1 << 32, -(1 << 32)} {
		w.writeSigned(v, 34)
	}
	w.align()
	src = newSource(bytes.NewReader(w.buf))
	r.init(src, 0)
	for _, q := range []uint{0, 1, 5, 31, 32, 33, 64, 100, 1000} {
		if got := r.unary(); got != int(q) {
			t.Fatalf("unary %d: got %d", q, got)
		}
	}
	for _, v := range []int64{0, -1, 1, math.MinInt32, math.MaxInt32, 1 << 32, -(1 << 32)} {
		if got := r.readSigned(34); got != v {
			t.Fatalf("signed %d: got %d", v, got)
		}
	}
	// reading past the end sets eof and returns zeros
	r.read(32)
	r.read(32)
	if r.read(8) != 0 || !r.eof {
		t.Fatal("eof")
	}
}

func TestCRC(t *testing.T) {
	// the CRC-16 of RFC 9639 for the bytes of "123456789" is 0xFEE8 (CRC-16/UMTS) and the CRC-8 is 0xF4 (CRC-8/SMBUS)
	if c := crc16([]byte("123456789")); c != 0xFEE8 {
		t.Fatalf("crc16 %#x", c)
	}
	if c := crc8([]byte("123456789")); c != 0xF4 {
		t.Fatalf("crc8 %#x", c)
	}
	rng := rand.New(rand.NewSource(1))
	b := make([]byte, 1001)
	rng.Read(b)
	var want uint16
	for _, x := range b {
		want = want<<8 ^ crc16Table[0][byte(want>>8)^x]
	}
	if got := crc16(b); got != want {
		t.Fatalf("sliced crc16 %#x, bytewise %#x", got, want)
	}
}

func TestUTF8Numbers(t *testing.T) {
	for _, v := range []uint64{0, 1, 127, 128, 2047, 2048, 65535, 65536, 1<<21 - 1, 1 << 21, 1<<26 - 1, 1 << 26, 1<<31 - 1, 1 << 31, 1<<36 - 1} {
		// build a variable-size header of block size 16384 (code 14) and check parseHeader reads v back
		h := []byte{0xFF, 0xF9, 0xE9, 0x18}
		h = putUTF8(h, v)
		h = append(h, crc8(h))
		si := streamInfo{rate: 44100, channels: 2, bps: 16, minBlock: 16, maxBlock: 16384}
		got, ok := parseHeader(append(h, 0, 0, 0, 0, 0, 0), &si)
		if !ok || got.num != v || got.blockSize != 16384 {
			t.Fatalf("%d: %+v %v", v, got, ok)
		}
	}
}

func BenchmarkEncode(b *testing.B) {
	rng := rand.New(rand.NewSource(1))
	src := makeSignal("tones", 44100*5, 2, rng)
	b.SetBytes(int64(len(src)) * 2)
	for i := 0; i < b.N; i++ {
		e, _ := NewEncoder(io.Discard, pcm.Format{Rate: 44100, Channels: 2}, 16, pcm.Tags{})
		e.Write(src)
		e.Close()
	}
	b.ReportMetric(5*float64(b.N)/b.Elapsed().Seconds(), "xrealtime")
}

func BenchmarkDecodeLong(b *testing.B) {
	rng := rand.New(rand.NewSource(1))
	for _, bits := range []int{16, 24} {
		src := makeSignal("tones", 44100*10, 2, rng)
		var mf memFile
		encodeTo(b, &mf, pcm.Format{Rate: 44100, Channels: 2}, bits, src, 4096)
		b.Run(map[int]string{16: "16bit", 24: "24bit"}[bits], func(b *testing.B) {
			d, _ := NewDecoder(bytes.NewReader(mf.b))
			buf := make([]float32, 4096*2)
			var frames int64
			for i := 0; i < b.N; i++ {
				n, err := d.Read(buf)
				frames += int64(n)
				if err == io.EOF {
					d.SeekFrame(0)
				}
			}
			b.ReportMetric(float64(frames)/44100/b.Elapsed().Seconds(), "xrealtime")
		})
	}
}

// TestEncoderWriters writes to a pipe, which is an *os.File whose Seek fails,
// and to a file that has something before.
func TestEncoderWriters(t *testing.T) {
	f := pcm.Format{Rate: 8000, Channels: 1}
	samples := makeSignal("noise", 500, 1, rand.New(rand.NewSource(1)))
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	encodeTo(t, pw, f, 16, samples, 100)
	pw.Close()
	b, err := io.ReadAll(pr)
	pr.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(bytes.NewReader(b)); err != ErrNoMD5 {
		t.Errorf("a pipe: %v", err)
	}

	file, err := os.Create(filepath.Join(t.TempDir(), "x"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	file.WriteString("before")
	encodeTo(t, file, f, 16, samples, 100)
	if b, err = os.ReadFile(file.Name()); err != nil {
		t.Fatal(err)
	}
	b, ok := bytes.CutPrefix(b, []byte("before"))
	if !ok {
		t.Fatalf("%q", b[:20])
	}
	if err := Verify(bytes.NewReader(b)); err != nil {
		t.Errorf("after something else: %v", err)
	}
}
