package mp3

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// fixture is a stream of testdata, or made from one.
type fixture struct {
	name     string
	rate     int
	channels int
	// frames is how many the source had, when the stream says it, or else
	// how many its MPEG frames hold.
	frames int64
	data   func(t testing.TB) []byte
}

func file(name string) func(testing.TB) []byte {
	return func(t testing.TB) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
}

var fixtures = []fixture{
	{"vbr-44100-stereo", 44100, 2, 52920, file("vbr-44100-stereo.mp3")},
	{"cbr-44100-crc", 44100, 2, 30870, file("cbr-44100-crc.mp3")},
	{"noinfo-44100", 44100, 2, 1152 * 28, file("noinfo-44100.mp3")},
	{"noinfo-44100-mono", 44100, 1, 1152 * 17, file("noinfo-44100-mono.mp3")},
	{"free-44100", 44100, 2, 30870, file("free-44100.mp3")},
	{"cbr-48000-mono", 48000, 1, 33600, file("cbr-48000-mono.mp3")},
	{"cbr-32000-stereo", 32000, 2, 22400, file("cbr-32000-stereo.mp3")},
	{"cbr-24000-joint", 24000, 2, 16800, file("cbr-24000-joint.mp3")},
	{"vbr-22050-mono", 22050, 1, 15435, file("vbr-22050-mono.mp3")},
	{"vbr-48000-lavc", 48000, 2, 24000, file("vbr-48000-lavc.mp3")},
	{"vbr-16000-stereo", 16000, 2, 11200, file("vbr-16000-stereo.mp3")},
	{"cbr-12000-stereo", 12000, 2, 8400, file("cbr-12000-stereo.mp3")},
	{"cbr-11025-mono", 11025, 1, 7718, file("cbr-11025-mono.mp3")},
	{"cbr-8000-mono", 8000, 1, 5600, file("cbr-8000-mono.mp3")},
	{"layer2-44100-stereo", 44100, 2, 1152 * 16, file("layer2-44100-stereo.mp2")},
	{"layer2-32000-mono", 32000, 1, 1152 * 12, file("layer2-32000-mono.mp2")},
	{"layer2-24000-stereo", 24000, 2, 1152 * 9, file("layer2-24000-stereo.mp2")},
	{"layer1-48000-joint", 48000, 2, 384 * 40, func(testing.TB) []byte { return layer1Stream(40) }},
	{"intensity-44100", 44100, 2, 1152 * 28, func(t testing.TB) []byte {
		return withIntensity(t, file("noinfo-44100.mp3")(t), 0, 28)
	}},
	{"intensity-24000", 24000, 2, 16800, func(t testing.TB) []byte {
		// Frame 13 has illegal positions, which FFmpeg and mpg123 take for
		// legal ones.
		return withIntensity(t, file("cbr-24000-joint.mp3")(t), 1, 13)
	}},
}

func fixtureData(t testing.TB, name string) []byte {
	for _, f := range fixtures {
		if f.name == name {
			return f.data(t)
		}
	}
	t.Fatal("no fixture ", name)
	return nil
}

// frameOffsets are those of the frames of b, which has nothing else.
func frameOffsets(t testing.TB, b []byte) []int {
	t.Helper()
	s, err := newStream(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	_, free, ok := s.findFirst(0)
	if !ok {
		t.Fatal("not frames")
	}
	var at []int
	for i := 0; i < len(b); i += header(b[i:]).size(free) {
		at = append(at, i)
	}
	return at
}

// withIntensity turns the stereo of b into intensity stereo, with and without
// mid/side, in some frames. No encoder at hand makes it. The scale factors of
// the right channel become positions, so it is noise, but well formed.
func withIntensity(t testing.TB, b []byte, from, to int) []byte {
	b = bytes.Clone(b)
	for i, at := range frameOffsets(t, b) {
		if i >= from && i < to {
			b[at+3] = b[at+3]&0x0F | 0x50 | byte(i/8&1)<<5
		}
	}
	return b
}

// layer1Stream makes frames of Layer I of 384 kbit/s at 48 kHz in joint
// stereo, with pseudo-random allocations, scale factors and samples.
func layer1Stream(frames int) []byte {
	rng := rand.New(rand.NewPCG(1, 2))
	var out []byte
	for f := range frames {
		h := header{0xff, 0xff, 0xC4, byte(0x40 | f%4<<4)}
		shared := f%4*4 + 4 // the first band of one channel
		size := h.size(0)
		var bits []byte // one each
		put := func(v, n int) {
			for n--; n >= 0; n-- {
				bits = append(bits, byte(v>>n&1))
			}
		}
		for _, b := range h {
			put(int(b), 8)
		}
		// Code k is k+1 bits a sample; 0 is none and 15 is not allowed.
		var alloc [32][2]int
		left := size*8 - 32 - 4*(32+shared)
		for b := range 32 {
			for c := range 2 {
				if b >= shared && c == 1 {
					alloc[b][1] = alloc[b][0]
					continue
				}
				k := rng.IntN(15)
				if b > 20 {
					k = rng.IntN(4)
				}
				if need := 12*(k+1) + 12; k > 0 && need <= left {
					alloc[b][c] = k
					left -= need
				}
				put(alloc[b][c], 4)
			}
		}
		for b := range 32 {
			for c := range 2 {
				if alloc[b][c] > 0 {
					put(10+rng.IntN(50), 6)
				}
			}
		}
		for range 12 {
			for b := range 32 {
				for c := range 2 {
					if k := alloc[b][c]; k > 0 && (b < shared || c == 0) {
						put(rng.IntN(1<<(k+1)-1), k+1)
					}
				}
			}
		}
		frame := make([]byte, size)
		for i, v := range bits {
			frame[i/8] |= v << (7 - i%8)
		}
		out = append(out, frame...)
	}
	return out
}

// forward hides every method of a reader but Read.
type forward struct{ io.Reader }

func open(t testing.TB, r io.Reader) *Decoder {
	t.Helper()
	d, err := NewDecoder(r)
	if err != nil {
		t.Fatal(err)
	}
	return d.(*Decoder)
}

// readAll reads d to its end in pieces of a number of frames.
func readAll(t testing.TB, d pcm.Decoder, frames int) []float32 {
	t.Helper()
	out, err := readSome(d, frames)
	if err != io.EOF {
		t.Fatal(err)
	}
	return out
}

func readSome(d pcm.Decoder, frames int) ([]float32, error) {
	var out []float32
	ch := d.Format().Channels
	buf := make([]float32, frames*ch)
	for {
		n, err := d.Read(buf)
		if n == 0 && err == nil {
			return out, errors.New("Read returned 0, nil")
		}
		if n > 0 && err != nil {
			return out, errors.New("Read returned samples and an error")
		}
		if err != nil {
			return out, err
		}
		out = append(out, buf[:n*ch]...)
	}
}

func equal(t testing.TB, what string, got, want []float32) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d samples, want %d", what, len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: sample %d is %g, want %g", what, i, got[i], want[i])
		}
	}
}

// refStride is which samples of FFmpeg's decoding the .ref files have: one in
// 61, of all channels, along the whole stream.
const refStride = 61

// TestFixtures compares the samples with those of FFmpeg (mpg123's in free
// format) and the lengths with those of what was encoded. See
// testdata/README.md.
func TestFixtures(t *testing.T) {
	var worst, sum float64
	var count int
	for _, f := range fixtures {
		d := open(t, bytes.NewReader(f.data(t)))
		if want := (pcm.Format{Rate: f.rate, Channels: f.channels}); d.Format() != want {
			t.Errorf("%s: %v, want %v", f.name, d.Format(), want)
		}
		if n := d.Length(); n != f.frames {
			t.Errorf("%s: Length is %d, want %d", f.name, n, f.frames)
		}
		got := readAll(t, d, 4096)
		if n := int64(len(got) / f.channels); n != f.frames {
			t.Errorf("%s: %d frames, want %d", f.name, n, f.frames)
		}

		ref := file(f.name + ".ref")(t)
		if want := (len(got) + refStride - 1) / refStride; len(ref) != 4*want {
			t.Errorf("%s: the reference has %d samples, want %d", f.name, len(ref)/4, want)
			continue
		}
		var top, rms, level float64
		for i := 0; 4*i < len(ref); i++ {
			want := float64(math.Float32frombits(binary.LittleEndian.Uint32(ref[4*i:])))
			e := math.Abs(float64(got[i*refStride]) - want)
			top = max(top, e)
			rms += e * e
			level += want * want
		}
		n := len(ref) / 4
		worst, sum, count = max(worst, top), sum+rms, count+n
		rms, level = math.Sqrt(rms/float64(n)), math.Sqrt(level/float64(n))
		t.Logf("%-20s max %.2g, rms %.2g, of a level of %.2g", f.name, top, rms, level)
		if top > 4e-6 || rms > 1e-6 || level < 0.01 {
			t.Errorf("%s: max %g, rms %g of a level of %g", f.name, top, rms, level)
		}
	}
	t.Logf("all: max %.2g, rms %.2g", worst, math.Sqrt(sum/float64(count)))
}

// TestGapless checks that the samples are in the place they had in the source:
// its right channel is a sine of 440 Hz for the first 0.15 s.
func TestGapless(t *testing.T) {
	got := readAll(t, open(t, bytes.NewReader(fixtureData(t, "vbr-44100-stereo"))), 1000)
	miss := func(lag int) float64 {
		var sum float64
		const from, to = 10, 6000
		for i := from; i < to; i++ {
			e := float64(got[2*i+1]) - 0.35*math.Sin(2*math.Pi*440*float64(i+lag)/44100)
			sum += e * e
		}
		return math.Sqrt(sum / (to - from))
	}
	at := miss(0)
	if at > 0.01 || at > miss(1)/1.5 || at > miss(-1)/1.5 {
		t.Errorf("the distance to the source is %g, and %g and %g one sample before and after", at, miss(-1), miss(1))
	}
}

// TestSources reads from sources that do not seek, or that give little at a
// time, into buffers of any size.
func TestSources(t *testing.T) {
	for _, f := range fixtures {
		data := f.data(t)
		want := readAll(t, open(t, bytes.NewReader(data)), 4096)
		for name, r := range map[string]io.Reader{
			"forward":  forward{bytes.NewReader(data)},
			"one byte": iotest.OneByteReader(bytes.NewReader(data)),
			"data+EOF": iotest.DataErrReader(bytes.NewReader(data)),
		} {
			d := open(t, r)
			n := d.Length()
			known := d.info.frames > 0
			if known && n != f.frames || !known && n != -1 {
				t.Errorf("%s, %s: Length is %d", f.name, name, n)
			}
			if err := d.SeekFrame(0); err != pcm.ErrNotSeekable {
				t.Errorf("%s, %s: SeekFrame returned %v", f.name, name, err)
			}
			equal(t, f.name+", "+name, readAll(t, d, 333), want)
			if d.Length() != n {
				t.Errorf("%s, %s: Length changed to %d", f.name, name, d.Length())
			}
		}
		equal(t, f.name+", one by one", readAll(t, open(t, bytes.NewReader(data)), 1), want)
	}
}

// TestReadAhead checks that a live stream is not read further than it takes.
func TestReadAhead(t *testing.T) {
	data := fixtureData(t, "noinfo-44100")
	at := frameOffsets(t, data)
	src := bytes.NewReader(data)
	d := open(t, forward{iotest.OneByteReader(src)})
	if used, most := len(data)-src.Len(), at[syncMatches]+headerSize; used > most {
		t.Errorf("opening read %d bytes, want %d at most", used, most)
	}
	buf := make([]float32, 2*1152)
	for i := range 20 {
		if _, err := d.Read(buf); err != nil {
			t.Fatal(err)
		}
		if used := len(data) - src.Len(); used > max(at[syncMatches]+headerSize, at[i+1]) {
			t.Errorf("frame %d read %d bytes of %d", i, used, at[i+1])
		}
	}
}

func TestSeek(t *testing.T) {
	streams := append([]fixture{
		{name: "joined", data: func(t testing.TB) []byte {
			return bytes.Join([][]byte{
				fixtureData(t, "cbr-44100-crc"), fixtureData(t, "noinfo-44100"), fixtureData(t, "vbr-44100-stereo"),
			}, nil)
		}},
	}, fixtures...)
	for _, f := range streams {
		data := f.data(t)
		want := readAll(t, open(t, bytes.NewReader(data)), 4096)
		d := open(t, bytes.NewReader(data))
		ch := int64(d.Format().Channels)
		total := int64(len(want)) / ch
		rng := rand.New(rand.NewPCG(3, 4))
		for i := range 60 {
			at := rng.Int64N(total)
			switch i {
			case 0:
				at = 0
			case 1:
				at = total - 1
			case 2:
				at = total / 2
				d = open(t, bytes.NewReader(data))
			}
			if err := d.SeekFrame(at); err != nil {
				t.Fatal(err)
			}
			if i%7 == 3 {
				if n := d.Length(); n != total { // which moves the source
					t.Fatalf("%s: Length is %d, want %d", f.name, n, total)
				}
			}
			n := min(3000, total-at) * ch
			got := make([]float32, 0, n)
			for int64(len(got)) < n {
				k, err := d.Read(got[len(got):n])
				if err != nil {
					t.Fatalf("%s: Read at %d: %v", f.name, at, err)
				}
				got = got[:len(got)+k*int(ch)]
			}
			equal(t, f.name, got, want[at*ch:][:n])
		}
		for _, at := range []int64{total, total + 1, total * 100, math.MaxInt64} {
			if err := d.SeekFrame(at); err != nil {
				t.Fatal(err)
			}
			if n, err := d.Read(make([]float32, 64)); n != 0 || err != io.EOF {
				t.Errorf("%s: Read after SeekFrame(%d) of %d: %d, %v", f.name, at, total, n, err)
			}
		}
		if err := d.SeekFrame(-5); err != nil {
			t.Fatal(err)
		}
		equal(t, f.name+", from the start again", readAll(t, d, 4096), want)
	}
}

// TestJoined plays files one after another, which a radio may do: each keeps
// its own ends.
func TestJoined(t *testing.T) {
	a, b, c := fixtureData(t, "cbr-44100-crc"), fixtureData(t, "vbr-44100-stereo"), fixtureData(t, "noinfo-44100")
	var want []float32
	for _, x := range [][]byte{a, b, c} {
		want = append(want, readAll(t, open(t, bytes.NewReader(x)), 4096)...)
	}
	data := bytes.Join([][]byte{a, b, c}, nil) // b starts with an ID3v2 tag
	d := open(t, bytes.NewReader(data))
	if n := d.Length(); n != int64(len(want)/2) {
		t.Errorf("Length is %d, want %d", n, len(want)/2)
	}
	got := readAll(t, d, 4096)
	// c has no tag: for the decoder it is more of b, whose end fades into it.
	n := len(want) - 2*27*1152
	equal(t, "joined", got[:n-2*1152], want[:n-2*1152])
	equal(t, "joined, the last", got[n:], want[n:])
	d = open(t, forward{bytes.NewReader(data)})
	equal(t, "joined, forward", readAll(t, d, 4096), got)
	if n := d.Length(); n != -1 {
		t.Errorf("Length is %d after more than the first file says", n)
	}
}

func TestChannelsChange(t *testing.T) {
	stereo, mono := fixtureData(t, "noinfo-44100"), fixtureData(t, "noinfo-44100-mono")
	s := readAll(t, open(t, bytes.NewReader(stereo)), 4096)
	m := readAll(t, open(t, bytes.NewReader(mono)), 4096)
	const settle = 1152 // the frame where one fades into the other

	d := open(t, bytes.NewReader(append(bytes.Clone(stereo), mono...)))
	got := readAll(t, d, 4096)
	if d.Format().Channels != 2 || len(got) != len(s)+2*len(m) {
		t.Fatalf("%v, %d samples", d.Format(), len(got))
	}
	equal(t, "stereo", got[:len(s)], s)
	for i := settle; i < len(m); i++ {
		if l, r := got[len(s)+2*i], got[len(s)+2*i+1]; l != m[i] || r != m[i] {
			t.Fatalf("frame %d is %g, %g, want %g", i, l, r, m[i])
		}
	}

	data := append(bytes.Clone(mono), stereo...)
	d = open(t, bytes.NewReader(data))
	got = readAll(t, d, 4096)
	if d.Format().Channels != 1 || len(got) != len(m)+len(s)/2 {
		t.Fatalf("%v, %d samples", d.Format(), len(got))
	}
	equal(t, "mono", got[:len(m)], m)
	for i := settle; i < len(s)/2; i++ {
		if v, want := got[len(m)+i], (s[2*i]+s[2*i+1])/2; v != want {
			t.Fatalf("frame %d is %g, want %g", i, v, want)
		}
	}
	for at := len(m) - 3000; at < len(m)+5000; at += 777 {
		if err := d.SeekFrame(int64(at)); err != nil {
			t.Fatal(err)
		}
		equal(t, "across the change", readAll(t, d, 4096), got[at:])
	}
}

func TestRateChange(t *testing.T) {
	a := fixtureData(t, "noinfo-44100")
	want := readAll(t, open(t, bytes.NewReader(a)), 4096)
	for _, other := range []string{"cbr-48000-mono", "layer2-44100-stereo"} {
		d := open(t, bytes.NewReader(append(bytes.Clone(a), fixtureData(t, other)...)))
		if n := d.Length(); n != int64(len(want)/2) {
			t.Errorf("%s: Length is %d", other, n)
		}
		got, err := readSome(d, 4096)
		if !errors.Is(err, pcm.ErrUnsupported) {
			t.Errorf("%s: %v", other, err)
		}
		equal(t, other, got, want)
		if _, err := d.Read(make([]float32, 8)); !errors.Is(err, pcm.ErrUnsupported) {
			t.Errorf("%s: then %v", other, err)
		}
		if err := d.SeekFrame(100); err != nil {
			t.Error(err)
		}
		got, _ = readSome(d, 4096)
		equal(t, other, got, want[200:])
	}
}

// noise is garbage without frames.
func noise(n int) []byte {
	rng := rand.New(rand.NewPCG(5, 6))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(rng.Uint32())
	}
	return b
}

func TestGarbage(t *testing.T) {
	data := fixtureData(t, "noinfo-44100")
	at := frameOffsets(t, data)
	want := readAll(t, open(t, bytes.NewReader(data)), 4096)
	ape := func(size int, flags uint32) []byte {
		b := append([]byte("APETAGEX"), make([]byte, 24)...)
		binary.LittleEndian.PutUint32(b[8:], 2000)
		binary.LittleEndian.PutUint32(b[12:], uint32(size))
		binary.LittleEndian.PutUint32(b[20:], flags)
		return b
	}
	items := bytes.Repeat(data[at[3]:at[8]], 5) // which would pass for audio
	apeTag := bytes.Join([][]byte{
		ape(len(items)+32, 1<<31|1<<29), items, ape(len(items)+32, 1<<31),
	}, nil)
	v1 := append([]byte("TAGA title"), make([]byte, 118)...)
	for name, b := range map[string][]byte{
		"before":            append(noise(5000), data...),
		"zeros before":      append(make([]byte, 5000), data...),
		"after":             append(bytes.Clone(data), noise(5000)...),
		"between":           bytes.Join([][]byte{data[:at[9]], noise(3000), data[at[9]:]}, nil),
		"between, few":      bytes.Join([][]byte{data[:at[27]], noise(300), data[at[27]:]}, nil),
		"an ID3v1 tag":      append(bytes.Clone(data), v1...),
		"an APEv2 tag":      append(bytes.Clone(data), apeTag...),
		"both":              bytes.Join([][]byte{data, apeTag, v1}, nil),
		"an APEv2 tag, too": append(bytes.Clone(apeTag), data...),
	} {
		d := open(t, bytes.NewReader(b))
		if n := d.Length(); n != int64(len(want)/2) {
			t.Errorf("%s: Length is %d, want %d", name, n, len(want)/2)
		}
		equal(t, name, readAll(t, d, 4096), want)
		if err := d.SeekFrame(20000); err != nil {
			t.Error(err)
		}
		equal(t, name+", seek", readAll(t, d, 4096), want[40000:])
		equal(t, name+", forward", readAll(t, open(t, forward{bytes.NewReader(b)}), 4096), want)
		if name == "both" && d.Tags().Title != "A title" {
			t.Errorf("%s: %+v", name, d.Tags())
		}
	}
}

// TestDamaged checks that a damaged frame is silent and the rest is as it was.
func TestDamaged(t *testing.T) {
	data := fixtureData(t, "noinfo-44100")
	at := frameOffsets(t, data)
	want := readAll(t, open(t, bytes.NewReader(data)), 4096)
	const bad = 12
	b := bytes.Clone(data)
	for i := at[bad] + 4; i < at[bad+1]; i++ {
		b[i] = 0xff
	}
	d := open(t, bytes.NewReader(b))
	got := readAll(t, d, 4096)
	if len(got) != len(want) {
		t.Fatalf("%d samples, want %d", len(got), len(want))
	}
	frame := 1152 * 2
	equal(t, "before", got[:bad*frame], want[:bad*frame])
	for _, v := range got[bad*frame+2*1100 : (bad+1)*frame] {
		if v != 0 {
			t.Fatalf("%g in the damaged frame", v)
		}
	}
	// Frames after it may need its main data, 511 bytes at most.
	equal(t, "after", got[(bad+5)*frame:], want[(bad+5)*frame:])

	// The first frames of a cut file are silent, in their time.
	got = readAll(t, open(t, bytes.NewReader(data[at[6]:])), 4096)
	if len(got) != len(want)-6*frame {
		t.Fatalf("cut: %d samples", len(got))
	}
	equal(t, "cut", got[5*frame:], want[11*frame:])

	// The last one, cut, is not there.
	got = readAll(t, open(t, bytes.NewReader(data[:len(data)-1])), 4096)
	equal(t, "cut at the end", got, want[:len(want)-frame])

	// What a tag says of a file that was cut is not believed.
	whole := fixtureData(t, "cbr-44100-crc")
	want = readAll(t, open(t, bytes.NewReader(whole)), 4096)
	d = open(t, bytes.NewReader(whole[:len(whole)/2]))
	n := d.Length()
	got = readAll(t, d, 4096)
	if n != int64(len(got)/2) || n > 16000 {
		t.Errorf("Length of half a file is %d, with %d frames", n, len(got)/2)
	}
	equal(t, "half", got, want[:len(got)])

	// The tag of one with frames missing in the middle is believed up to there.
	b = bytes.Clone(whole)
	at = frameOffsets(t, whole)
	clear(b[at[10]:at[14]])
	d = open(t, bytes.NewReader(b))
	if n := d.Length(); n != int64(len(want)/2) {
		t.Errorf("Length before the damage is %d, want %d", n, len(want)/2)
	}
	for _, seek := range []bool{false, true} {
		if d = open(t, bytes.NewReader(b)); seek {
			if err := d.SeekFrame(20 * 1152); err != nil {
				t.Fatal(err)
			}
			n = d.Length()
			if err := d.SeekFrame(0); err != nil {
				t.Fatal(err)
			}
		}
		got = readAll(t, d, 4096)
		if seek && n != int64(len(got)/2) || d.Length() != int64(len(got)/2) || len(got) >= len(want) {
			t.Errorf("Length after the damage is %d, with %d frames", d.Length(), len(got)/2)
		}
	}
}

// TestInfoTags replaces the tag of LAME with others.
func TestInfoTags(t *testing.T) {
	data := fixtureData(t, "cbr-44100-crc")
	at := frameOffsets(t, data)
	n := int64(len(at)-1) * 1152
	tag := 4 + 32 // LAME leaves out the CRC
	if string(data[tag:tag+4]) != "Info" {
		t.Fatalf("the tag is %q", data[tag:tag+4])
	}
	raw := readAll(t, open(t, bytes.NewReader(data[at[1]:])), 4096)

	plain := bytes.Clone(data)
	clear(plain[tag+120 : at[1]])
	d := open(t, bytes.NewReader(plain))
	if d.Length() != n {
		t.Errorf("Xing without LAME's part: Length is %d, want %d", d.Length(), n)
	}
	equal(t, "Xing", readAll(t, d, 4096), raw)

	none := bytes.Clone(plain)
	none[tag+7] = 0 // says nothing
	d = open(t, bytes.NewReader(none))
	if d.Length() != n {
		t.Errorf("an empty Xing: Length is %d, want %d", d.Length(), n)
	}
	if n := open(t, forward{bytes.NewReader(none)}).Length(); n != -1 {
		t.Errorf("an empty Xing, forward: Length is %d", n)
	}
	equal(t, "an empty Xing", readAll(t, d, 4096), raw)

	vbri := bytes.Clone(data)
	clear(vbri[6:at[1]])
	b := vbri[36:]
	copy(b, "VBRI\x00\x01")
	binary.BigEndian.PutUint32(b[10:], uint32(len(data)))
	binary.BigEndian.PutUint32(b[14:], uint32(len(at)-1))
	d = open(t, bytes.NewReader(vbri))
	if d.Length() != n {
		t.Errorf("VBRI: Length is %d, want %d", d.Length(), n)
	}
	if got := open(t, forward{bytes.NewReader(vbri)}).Length(); got != n {
		t.Errorf("VBRI, forward: Length is %d, want %d", got, n)
	}
	equal(t, "VBRI", readAll(t, d, 4096), raw)

	// Apple's comment: 576 at the start, 1584 at the end.
	comment := "eng" + "iTunSMPB\x00 00000000 00000240 00000630 " + hex16(n-576-1584) + " 00000000 00000000"
	frame := "COMM\x00\x00\x00" + string(rune(len(comment)+1)) + "\x00\x00\x00" + comment
	id3 := "ID3\x03\x00\x00\x00\x00\x00" + string(rune(len(frame))) + frame
	smpb := append([]byte(id3), data[at[1]:]...)
	for name, r := range map[string]io.Reader{"iTunSMPB": bytes.NewReader(smpb), "iTunSMPB, forward": forward{bytes.NewReader(smpb)}} {
		d = open(t, r)
		if want := n - 576 - 1584; d.Length() != want {
			t.Errorf("%s: Length is %d, want %d", name, d.Length(), want)
		}
		equal(t, name, readAll(t, d, 4096), raw[2*(576+529):len(raw)-2*(1584-529)])
	}
}

func hex16(n int64) string {
	const digits = "0123456789ABCDEF"
	b := make([]byte, 16)
	for i := range b {
		b[i] = digits[n>>(60-4*i)&15]
	}
	return string(b)
}

func TestTags(t *testing.T) {
	tags := open(t, bytes.NewReader(fixtureData(t, "vbr-44100-stereo"))).Tags()
	if tags.Title != "Chirps" || tags.Artist != "Tela tests" || tags.Album != "Fixtures" || tags.Track != 3 {
		t.Errorf("%+v", tags)
	}
}

// TestNotMP3 opens what is not MPEG audio, some of which has headers of it.
func TestNotMP3(t *testing.T) {
	repeat := func(s string) []byte { return bytes.Repeat([]byte(s), 100000/len(s)) }
	mp3 := fixtureData(t, "noinfo-44100")
	for name, b := range map[string][]byte{
		"nothing":           nil,
		"a byte":            {0xff},
		"a header":          {0xff, 0xfb, 0x90, 0x00},
		"noise":             noise(1 << 20),
		"zeros":             make([]byte, 1<<20),
		"ones":              repeat("\xff"),
		"text":              repeat("Not audio at all. "),
		"UTF-16":            append([]byte{0xff, 0xfe}, repeat("a\x00b\x00")...),
		"-257 and 0":        repeat("\xff\xfe\x00\x00"),
		"an array":          append(noise(100), repeat("\xff\xff\x10\x57 an element of 32 bytes ....")...),
		"AAC":               repeat("\xff\xf1\x50\x80\x02\x1f\xfc data of an ADTS frame"),
		"a WAV of MP3":      append([]byte("RIFF\x00\x00\x00\x00WAVE"), mp3...),
		"an Ogg of MP3":     append([]byte("OggS\x00\x00\x00\x00"), mp3...),
		"an MP4 of MP3":     append([]byte("\x00\x00\x00\x20ftypisom"), mp3...),
		"a FLAC with ID3":   append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00fLaC\x00\x00"), mp3...),
		"an ID3 and no end": []byte("ID3\x03\x00\x00\x7f\x7f\x7f\x7f"),
		"MP3 far away":      append(make([]byte, maxGarbage+5000), mp3...),
	} {
		for _, r := range []io.Reader{bytes.NewReader(b), forward{bytes.NewReader(b)}} {
			start := time.Now()
			if _, err := NewDecoder(r); !errors.Is(err, pcm.ErrFormat) {
				t.Errorf("%s: %v", name, err)
			}
			if e := time.Since(start); e > time.Second {
				t.Errorf("%s: took %v", name, e)
			}
		}
	}
}

// TestFewFrames opens files of very few frames.
func TestFewFrames(t *testing.T) {
	data := fixtureData(t, "noinfo-44100")
	at := frameOffsets(t, data)
	for n := 1; n < 4; n++ {
		d := open(t, bytes.NewReader(data[:at[n]]))
		if got := readAll(t, d, 4096); len(got) != n*2*1152 || d.Length() != int64(n)*1152 {
			t.Errorf("%d frames: %d samples, Length %d", n, len(got), d.Length())
		}
	}
	// One with a tag and no audio.
	info := fixtureData(t, "cbr-44100-crc")
	d := open(t, bytes.NewReader(info[:frameOffsets(t, info)[1]]))
	if got := readAll(t, d, 4096); len(got) != 0 || d.Length() != 0 {
		t.Errorf("no frames: %d samples, Length %d", len(got), d.Length())
	}
}

func TestSourceErrors(t *testing.T) {
	data := fixtureData(t, "noinfo-44100")
	broken := errors.New("broken")
	if _, err := NewDecoder(iotest.ErrReader(broken)); err != broken {
		t.Errorf("opening: %v", err)
	}
	d := open(t, io.MultiReader(bytes.NewReader(data[:5000]), iotest.ErrReader(broken)))
	got, err := readSome(d, 4096)
	if err != broken || len(got) == 0 {
		t.Errorf("reading: %v after %d samples", err, len(got))
	}
	if _, err := d.Read(make([]float32, 8)); err != broken {
		t.Errorf("then %v", err)
	}
	// A pipe has a Seek that fails.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	go func() {
		w.Write(data)
		w.Close()
	}()
	d = open(t, r)
	if n := d.Length(); n != -1 {
		t.Errorf("Length of a pipe is %d", n)
	}
	equal(t, "a pipe", readAll(t, d, 4096), readAll(t, open(t, bytes.NewReader(data)), 4096))
	// One that never gives anything.
	if _, err := NewDecoder(forward{stuck{}}); err != io.ErrNoProgress {
		t.Errorf("no progress: %v", err)
	}
}

type stuck struct{}

func (stuck) Read([]byte) (int, error) { return 0, nil }

// TestBase opens a source that is not at its start.
func TestBase(t *testing.T) {
	data := fixtureData(t, "noinfo-44100")
	want := readAll(t, open(t, bytes.NewReader(data)), 4096)
	r := bytes.NewReader(append(noise(1000), data...))
	r.Seek(1000, io.SeekStart)
	d := open(t, r)
	if err := d.SeekFrame(9000); err != nil {
		t.Fatal(err)
	}
	equal(t, "a source with a base", readAll(t, d, 4096), want[18000:])
}

func TestAllocs(t *testing.T) {
	loop := bytes.Repeat(fixtureData(t, "noinfo-44100"), 40)
	for name, r := range map[string]io.Reader{"file": bytes.NewReader(loop), "stream": forward{bytes.NewReader(loop)}} {
		d := open(t, r)
		buf := make([]float32, 700)
		n := testing.AllocsPerRun(500, func() {
			if _, err := d.Read(buf); err != nil {
				t.Fatal(err)
			}
		})
		if n != 0 {
			t.Errorf("%s: %v allocations per Read", name, n)
		}
	}
}

// TestBands checks the tables that the decoder walks without other checks.
func TestBands(t *testing.T) {
	sum := func(b []uint8) (n, count int) {
		for ; b[count] != 0; count++ {
			n += int(b[count])
		}
		return
	}
	for i := range 8 {
		if n, c := sum(bandsLong[i][:]); n != 576 || c != 22 {
			t.Errorf("long %d: %d in %d bands", i, n, c)
		}
		if n, c := sum(bandsShort[i][:]); n != 576 || c != 39 {
			t.Errorf("short %d: %d in %d bands", i, n, c)
		}
		long, lines := 6, 36
		if i >= 5 {
			long = 8
		}
		if i == 1 {
			lines = 72
		}
		n, c := sum(bandsMixed[i][:])
		head := 0
		for _, w := range bandsMixed[i][:long] {
			head += int(w)
		}
		if n != 576 || c != long+30 || head != lines {
			t.Errorf("mixed %d: %d in %d bands, %d of them long", i, n, c, head)
		}
	}
}

// FuzzDecoder checks that no data makes the decoder panic, loop or disagree
// with itself.
func FuzzDecoder(f *testing.F) {
	for _, x := range fixtures {
		f.Add(x.data(f)[:2500], uint32(3000))
	}
	f.Add(fixtureData(f, "vbr-44100-stereo"), uint32(40000))
	crc := fixtureData(f, "cbr-44100-crc")
	at := frameOffsets(f, crc)
	clear(crc[at[10]:at[14]])
	f.Add(crc, uint32(20000))
	f.Fuzz(func(t *testing.T, data []byte, at uint32) {
		d, err := NewDecoder(bytes.NewReader(data))
		if err != nil {
			if !errors.Is(err, pcm.ErrFormat) {
				t.Fatal(err)
			}
			return
		}
		if err := d.Format().Check(); err != nil {
			t.Fatal(err)
		}
		all, err := readSome(d, 1152)
		if err != io.EOF && !errors.Is(err, pcm.ErrUnsupported) {
			t.Fatal(err)
		}
		dd := d.(*Decoder)
		ch := int64(d.Format().Channels)
		total := int64(len(all)) / ch
		if err := dd.scan(math.MaxInt64); err != nil {
			t.Fatal(err)
		}
		if n := d.Length(); n != total {
			t.Fatalf("Length is %d, with %d frames", n, total)
		}
		p := int64(at) % (total + 1)
		if err := d.SeekFrame(p); err != nil {
			t.Fatal(err)
		}
		got, _ := readSome(d, 1152)
		equal(t, "after a seek", got, all[p*ch:])

		d, err = NewDecoder(forward{bytes.NewReader(data)})
		if err != nil {
			return // it took the tags at the end to know
		}
		if _, err := readSome(d, 1152); err != io.EOF && !errors.Is(err, pcm.ErrUnsupported) {
			t.Fatal(err)
		}
	})
}

func benchmark(b *testing.B, name string) {
	data := fixtureData(b, name)
	d := open(b, bytes.NewReader(data))
	buf := make([]float32, 2*1152)
	var frames int64
	b.ReportAllocs()
	for b.Loop() {
		if err := d.SeekFrame(0); err != nil {
			b.Fatal(err)
		}
		for {
			n, err := d.Read(buf)
			if err != nil {
				break
			}
			frames += int64(n)
		}
	}
	b.ReportMetric(float64(frames)/float64(d.Format().Rate)/b.Elapsed().Seconds(), "x-realtime")
}

func BenchmarkStereo(b *testing.B) { benchmark(b, "vbr-44100-stereo") }
func BenchmarkMono(b *testing.B)   { benchmark(b, "cbr-48000-mono") }
func BenchmarkLayer2(b *testing.B) { benchmark(b, "layer2-44100-stereo") }
