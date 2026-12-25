package wav

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// noSeek hides the Seek method of a reader.
type noSeek struct{ io.Reader }

// oneByte returns at most n bytes per Read, as a slow network does.
type oneByte struct {
	r io.Reader
	n int
}

func (o oneByte) Read(p []byte) (int, error) {
	if len(p) > o.n {
		p = p[:o.n]
	}
	return o.r.Read(p)
}

type fixture struct {
	name     string
	hash     string
	rate, ch int
	frames   int
}

func fixtures(t testing.TB) []fixture {
	f, err := os.Open(filepath.Join("testdata", "ffmpeg.sha256"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []fixture
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		if len(p) != 5 {
			continue
		}
		rate, _ := strconv.Atoi(p[2])
		ch, _ := strconv.Atoi(p[3])
		fr, _ := strconv.Atoi(p[4])
		out = append(out, fixture{p[0], p[1], rate, ch, fr})
	}
	if len(out) == 0 {
		t.Fatal("no fixtures")
	}
	return out
}

func readFile(t testing.TB, name string) []byte {
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// decodeAll reads the whole of d with reads of bufFrames frames.
func decodeAll(t testing.TB, d pcm.Decoder, bufFrames int) []float32 {
	t.Helper()
	ch := d.Format().Channels
	buf := make([]float32, bufFrames*ch)
	var out []float32
	for {
		n, err := d.Read(buf)
		out = append(out, buf[:n*ch]...)
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Fatal("Read returned 0 frames and no error")
		}
	}
}

func hashOf(s []float32) string {
	h := sha256.New()
	var b [4]byte
	for _, x := range s {
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(x))
		h.Write(b[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestFixtures(t *testing.T) {
	for _, fx := range fixtures(t) {
		data := readFile(t, fx.name)
		sources := map[string]func() io.Reader{
			"seeker":   func() io.Reader { return bytes.NewReader(data) },
			"stream":   func() io.Reader { return noSeek{bytes.NewReader(data)} },
			"slow":     func() io.Reader { return noSeek{oneByte{bytes.NewReader(data), 3}} },
			"slowseek": func() io.Reader { return slowSeek{bytes.NewReader(data), 5} },
		}
		for sn, mk := range sources {
			for _, bf := range []int{1, 7, 100, 4096} {
				d, err := NewDecoder(mk())
				if err != nil {
					t.Fatalf("%s %s: %v", fx.name, sn, err)
				}
				f := d.Format()
				if f.Rate != fx.rate || f.Channels != fx.ch {
					t.Fatalf("%s: format %+v, want %d Hz %d ch", fx.name, f, fx.rate, fx.ch)
				}
				got := decodeAll(t, d, bf)
				if len(got) != fx.frames*fx.ch {
					t.Fatalf("%s %s %d: %d frames, want %d", fx.name, sn, bf, len(got)/fx.ch, fx.frames)
				}
				if h := hashOf(got); h != fx.hash {
					t.Fatalf("%s %s %d: hash %s, want %s", fx.name, sn, bf, h, fx.hash)
				}
				if sn == "seeker" && d.Length() != int64(fx.frames) {
					t.Fatalf("%s: Length %d, want %d", fx.name, d.Length(), fx.frames)
				}
			}
		}
	}
}

// slowSeek is a seeker that returns at most n bytes per Read.
type slowSeek struct {
	*bytes.Reader
	n int
}

func (s slowSeek) Read(p []byte) (int, error) {
	if len(p) > s.n {
		p = p[:s.n]
	}
	return s.Reader.Read(p)
}

func TestTags(t *testing.T) {
	d, err := NewDecoder(bytes.NewReader(readFile(t, "s16_tags.wav")))
	if err != nil {
		t.Fatal(err)
	}
	tg := d.Tags()
	if tg.Title != "Tela etude" || tg.Artist != "The Tones" || tg.Album != "Synthetic" || tg.Track != 3 {
		t.Fatalf("tags %+v", tg)
	}
}

func TestSeek(t *testing.T) {
	for _, name := range []string{"s16_stereo.wav", "s24_mono_odd.wav", "alaw_mono.wav", "s24_71.wav", "f64_mono.wav"} {
		data := readFile(t, name)
		d, err := NewDecoder(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		ch := d.Format().Channels
		all := decodeAll(t, d, 4096)
		total := d.Length()
		rng := rand.New(rand.NewSource(1))
		buf := make([]float32, 50*ch)
		for i := 0; i < 200; i++ {
			fr := rng.Int63n(total + 3)
			if i == 0 {
				fr = 0
			}
			if err := d.SeekFrame(fr); err != nil {
				t.Fatal(err)
			}
			n, err := d.Read(buf[:(1+rng.Intn(50))*ch])
			if fr >= total {
				if n != 0 || err != io.EOF {
					t.Fatalf("%s: seek to %d (past the end): n=%d err=%v", name, fr, n, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			want := all[fr*int64(ch) : fr*int64(ch)+int64(n*ch)]
			for j := range want {
				if buf[j] != want[j] {
					t.Fatalf("%s: seek to %d: sample %d differs", name, fr, j)
				}
			}
		}
		if err := d.SeekFrame(-1); err == nil {
			t.Fatal("negative seek: no error")
		}
	}
	d, _ := NewDecoder(noSeek{bytes.NewReader(readFile(t, "s16_stereo.wav"))})
	if err := d.SeekFrame(3); !errors.Is(err, pcm.ErrNotSeekable) {
		t.Fatalf("seek of a stream: %v", err)
	}
	if d.Length() != 1000 {
		t.Fatalf("length of a stream with a size: %d", d.Length())
	}
}

// chunk builds a RIFF chunk with its padding.
func chunk(id string, body []byte) []byte {
	b := append([]byte(id), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	b = append(b, body...)
	if len(body)&1 != 0 {
		b = append(b, 0)
	}
	return b
}

func fmtBody(tag, ch, rate, bits int) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uint16(tag))
	b = binary.LittleEndian.AppendUint16(b, uint16(ch))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate*ch*bits/8))
	b = binary.LittleEndian.AppendUint16(b, uint16(ch*bits/8))
	return binary.LittleEndian.AppendUint16(b, uint16(bits))
}

func riff(id string, chunks ...[]byte) []byte {
	body := []byte("WAVE")
	for _, c := range chunks {
		body = append(body, c...)
	}
	out := append([]byte(id), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	return append(out, body...)
}

func ramp16(n int) []byte {
	var b []byte
	for i := 0; i < n; i++ {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(i*100-3000)))
	}
	return b
}

func decodeBytes(t *testing.T, b []byte, seek bool) ([]float32, error) {
	var r io.Reader = bytes.NewReader(b)
	if !seek {
		r = noSeek{r}
	}
	d, err := NewDecoder(r)
	if err != nil {
		return nil, err
	}
	return decodeAll(t, d, 64), nil
}

func TestChunkOrderAndSizes(t *testing.T) {
	pcm16 := ramp16(100)
	want, _ := decodeBytes(t, riff("RIFF", chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("data", pcm16)), true)
	if len(want) != 100 {
		t.Fatalf("%d samples", len(want))
	}
	same := func(name string, b []byte, seek bool) {
		t.Helper()
		got, err := decodeBytes(t, b, seek)
		if err != nil {
			t.Fatalf("%s (seek %v): %v", name, seek, err)
		}
		if len(got) != len(want) {
			t.Fatalf("%s (seek %v): %d samples, want %d", name, seek, len(got), len(want))
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: sample %d", name, i)
			}
		}
	}
	for _, seek := range []bool{true, false} {
		// unknown chunks before and after, odd ones padded
		same("unknown chunks", riff("RIFF", chunk("junk", []byte{1, 2, 3}), chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("odd ", []byte{9}), chunk("data", pcm16), chunk("zzzz", []byte{1})), seek)
		// data sizes of 0, 0xFFFFFFFF, past the end: the data runs to the end of the file
		for _, sz := range []uint32{0, 0xFFFFFFFF, 100000} {
			b := riff("RIFF", chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("data", pcm16))
			i := bytes.Index(b, []byte("data"))
			binary.LittleEndian.PutUint32(b[i+4:], sz)
			same("data size "+strconv.Itoa(int(sz)), b, seek)
		}
		// RIFF size wrong
		b := riff("RIFF", chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("data", pcm16))
		binary.LittleEndian.PutUint32(b[4:], 0)
		same("riff size 0", b, seek)
		// RF64 with the size in ds64
		ds := binary.LittleEndian.AppendUint64(nil, uint64(len(pcm16)+100))
		ds = binary.LittleEndian.AppendUint64(ds, uint64(len(pcm16)))
		ds = binary.LittleEndian.AppendUint64(ds, 100)
		ds = binary.LittleEndian.AppendUint32(ds, 0)
		b = riff("RF64", chunk("ds64", ds), chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("data", pcm16), chunk("LIST", []byte("INFOxxxx")))
		binary.LittleEndian.PutUint32(b[4:], 0xFFFFFFFF)
		i := bytes.Index(b, []byte("data"))
		binary.LittleEndian.PutUint32(b[i+4:], 0xFFFFFFFF)
		same("rf64", b, seek)
		b[0], b[1], b[2], b[3] = 'B', 'W', '6', '4'
		same("bw64", b, seek)
	}
	// data before fmt: a seeker reads it, a stream cannot
	b := riff("RIFF", chunk("data", pcm16), chunk("fmt ", fmtBody(1, 1, 8000, 16)))
	same("data first", b, true)
	if _, err := decodeBytes(t, b, false); !errors.Is(err, pcm.ErrUnsupported) {
		t.Fatalf("data first on a stream: %v", err)
	}
	// truncated data: the last partial frame is dropped
	b = riff("RIFF", chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("data", pcm16))
	for _, seek := range []bool{true, false} {
		got, err := decodeBytes(t, b[:len(b)-101], seek)
		if err != nil || len(got) != 49 {
			t.Fatalf("truncated (seek %v): %d samples, %v", seek, len(got), err)
		}
	}
}

func TestExtensibleMask(t *testing.T) {
	body := fmtBody(0xFFFE, 6, 48000, 16)
	body = binary.LittleEndian.AppendUint16(body[:0:0], 0xFFFE)
	body = append(body, fmtBody(0xFFFE, 6, 48000, 16)[2:]...)
	body = binary.LittleEndian.AppendUint16(body, 22)
	body = binary.LittleEndian.AppendUint16(body, 16)
	body = binary.LittleEndian.AppendUint32(body, 0x3F)
	body = binary.LittleEndian.AppendUint16(body, 1)
	body = append(body, subFormatSuffix[:]...)
	b := riff("RIFF", chunk("fmt ", body), chunk("data", ramp16(60)))
	want, err := decodeBytes(t, b, true)
	if err != nil || len(want) != 60 {
		t.Fatalf("%d samples, %v", len(want), err)
	}
	// Recorders write masks of other numbers of speakers, and everything plays
	// them: the mask says where the channels go, not how many there are.
	for _, mask := range []uint32{0, 0x1F, 0x63F, 0xFFFFFFFF} {
		other := bytes.Replace(b, binary.LittleEndian.AppendUint32(nil, 0x3F), binary.LittleEndian.AppendUint32(nil, mask), 1)
		if got, err := decodeBytes(t, other, true); err != nil || !slices.Equal(got, want) {
			t.Errorf("mask %#x: %d samples, %v", mask, len(got), err)
		}
	}
}

// TestInfoText reads tags that are not UTF-8 or have zeros inside, which a
// message of D-Bus, where the media session sends them, may not have.
func TestInfoText(t *testing.T) {
	info := func(id, s string) []byte { return chunk(id, []byte(s)) }
	list := slices.Concat([]byte("INFO"), info("INAM", "Canci\xf3n\x00"), info("IART", "Señal \x00rest\x00"), info("ITRK", "3/12\x00"))
	d, err := NewDecoder(bytes.NewReader(riff("RIFF", chunk("LIST", list), chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("data", ramp16(4)))))
	if err != nil {
		t.Fatal(err)
	}
	if tags := d.Tags(); tags.Title != "Canción" || tags.Artist != "Señal" || tags.Track != 3 {
		t.Errorf("%+v", tags)
	}
}

// TestWrongDS64 opens files whose ds64 says that the data is longer than any
// file, whose sum with its position overflowed, or nothing, as in the one of a
// recording that was interrupted. Both play to the end.
func TestWrongDS64(t *testing.T) {
	for _, size := range []uint64{math.MaxUint64, math.MaxInt64, 0} {
		ds := make([]byte, 28)
		binary.LittleEndian.PutUint64(ds[8:], size)
		b := riff("RF64", chunk("ds64", ds), chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("data", ramp16(100)))
		binary.LittleEndian.PutUint32(b[bytes.Index(b, []byte("data"))+4:], 0xFFFFFFFF)
		for _, seek := range []bool{true, false} {
			if got, err := decodeBytes(t, b, seek); err != nil || len(got) != 100 {
				t.Errorf("%d, seek %v: %d samples, %v", size, seek, len(got), err)
			}
		}
	}
}

func TestG711(t *testing.T) {
	g711Once.Do(makeG711)
	// Known values of the standard: mu-law 0xFF is 0, 0x00 is -32124, 0x80 is 32124; A-law 0xD5 is 8, 0x55 is -8.
	if mulaw[0xFF] != 0 || mulaw[0x00] != -32124 || mulaw[0x80] != 32124 {
		t.Fatalf("mu-law %d %d %d", mulaw[0xFF], mulaw[0], mulaw[0x80])
	}
	if alaw[0xD5] != 8 || alaw[0x55] != -8 || alaw[0xAA] != 32256 || alaw[0x2A] != -32256 {
		t.Fatalf("A-law %d %d %d %d", alaw[0xD5], alaw[0x55], alaw[0xAA], alaw[0x2A])
	}
}

func TestErrors(t *testing.T) {
	good := riff("RIFF", chunk("fmt ", fmtBody(1, 1, 8000, 16)), chunk("data", ramp16(10)))
	for name, b := range map[string][]byte{
		"empty":      nil,
		"short":      []byte("RIFF"),
		"not wave":   []byte("RIFF\x04\x00\x00\x00AVI "),
		"not riff":   bytes.Repeat([]byte{7}, 100),
		"no fmt":     riff("RIFF", chunk("data", ramp16(4))),
		"no data":    riff("RIFF", chunk("fmt ", fmtBody(1, 1, 8000, 16))),
		"zero chans": riff("RIFF", chunk("fmt ", fmtBody(1, 0, 8000, 16)), chunk("data", ramp16(4))),
		"adpcm":      riff("RIFF", chunk("fmt ", fmtBody(2, 1, 8000, 4)), chunk("data", ramp16(4))),
		"cut fmt":    good[:30],
	} {
		for _, seek := range []bool{true, false} {
			_, err := decodeBytes(t, b, seek)
			if err == nil {
				t.Fatalf("%s: no error", name)
			}
			if !errors.Is(err, pcm.ErrFormat) && !errors.Is(err, pcm.ErrUnsupported) {
				t.Fatalf("%s: error %v wraps neither ErrFormat nor ErrUnsupported", name, err)
			}
		}
	}
}

func TestHostileSizes(t *testing.T) {
	// A fmt chunk and a LIST chunk of 4 GB in a file of 100 bytes must not allocate that.
	b := riff("RIFF", chunk("LIST", append([]byte("INFO"), make([]byte, 50)...)), chunk("fmt ", fmtBody(1, 2, 44100, 16)), chunk("data", ramp16(10)))
	binary.LittleEndian.PutUint32(b[16:], 0xFFFFFFF0)
	if _, err := decodeBytes(t, b, false); err == nil {
		t.Fatal("no error")
	}
	b = riff("RIFF", chunk("fmt ", fmtBody(1, 2, 44100, 16)), chunk("data", ramp16(10)))
	binary.LittleEndian.PutUint32(b[16:], 0xFFFFFFF0)
	if _, err := decodeBytes(t, b, false); err == nil {
		t.Fatal("no error")
	}
}

func TestDecoderAllocs(t *testing.T) {
	for _, name := range []string{"s16_stereo.wav", "s24_stereo.wav", "f32_stereo.wav", "alaw_mono.wav"} {
		d, _ := NewDecoder(bytes.NewReader(readFile(t, name)))
		buf := make([]float32, 100*d.Format().Channels)
		if a := testing.AllocsPerRun(5, func() { d.Read(buf) }); a != 0 {
			t.Fatalf("%s: Read allocates %v times", name, a)
		}
	}
}

// memFile is a io.WriteSeeker in memory.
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

func TestRoundTripIntegers(t *testing.T) {
	// Decode a 16- and a 24-bit file, encode, decode: the same samples.
	for _, tc := range []struct {
		name string
		bits int
	}{{"s16_stereo.wav", 16}, {"s24_stereo.wav", 24}, {"s24_71.wav", 24}, {"s16_51.wav", 16}, {"u8_mono.wav", 16}} {
		d, _ := NewDecoder(bytes.NewReader(readFile(t, tc.name)))
		samples := decodeAll(t, d, 333)
		for _, seeker := range []bool{true, false} {
			var buf bytes.Buffer
			var w io.Writer = &buf
			var mf memFile
			if seeker {
				w = &mf
			}
			e, err := NewEncoder(w, d.Format(), tc.bits, pcm.Tags{})
			if err != nil {
				t.Fatal(err)
			}
			ch := d.Format().Channels
			for s := samples; len(s) > 0; {
				m := min(len(s), 7*ch)
				if err := e.Write(s[:m]); err != nil {
					t.Fatal(err)
				}
				s = s[m:]
			}
			if err := e.Close(); err != nil {
				t.Fatal(err)
			}
			out := buf.Bytes()
			if seeker {
				out = mf.b
			}
			d2, err := NewDecoder(noSeek{bytes.NewReader(out)})
			if seeker {
				d2, err = NewDecoder(bytes.NewReader(out))
			}
			if err != nil {
				t.Fatal(err)
			}
			if d2.Format() != d.Format() {
				t.Fatalf("format %+v", d2.Format())
			}
			if seeker && d2.Length() != int64(len(samples)/ch) {
				t.Fatalf("length %d", d2.Length())
			}
			got := decodeAll(t, d2, 4096)
			if len(got) != len(samples) {
				t.Fatalf("%s: %d samples back, %d written", tc.name, len(got), len(samples))
			}
			for i := range got {
				if got[i] != samples[i] {
					t.Fatalf("%s (seeker %v): sample %d: %v, was %v", tc.name, seeker, i, got[i], samples[i])
				}
			}
			if seeker {
				// the sizes of the header are right
				le := binary.LittleEndian
				if int(le.Uint32(out[4:])) != len(out)-8 {
					t.Fatalf("RIFF size %d of %d", le.Uint32(out[4:]), len(out))
				}
			} else if le := binary.LittleEndian; le.Uint32(out[4:]) != 0xFFFFFFFF {
				t.Fatal("the stream's header has sizes")
			}
		}
	}
}

func TestEncoderRounding(t *testing.T) {
	f := pcm.Format{Rate: 44100, Channels: 1}
	var mf memFile
	e, _ := NewEncoder(&mf, f, 16, pcm.Tags{})
	// beyond full scale clips; NaN is 0; halves round away from zero
	in := []float32{2, -2, 1, -1, float32(math.NaN()), 0.5 / 32768, -0.5 / 32768, 1.5 / 32768}
	e.Write(in)
	e.Close()
	d, _ := NewDecoder(bytes.NewReader(mf.b))
	got := decodeAll(t, d, 100)
	want := []float32{32767. / 32768, -1, 32767. / 32768, -1, 0, 1. / 32768, -1. / 32768, 2. / 32768}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sample %d: %v, want %v", i, got[i], want[i])
		}
	}
	// float passes samples as they are
	mf = memFile{}
	e, _ = NewEncoder(&mf, f, 32, pcm.Tags{})
	e.Write(in[:4])
	e.Close()
	d, _ = NewDecoder(bytes.NewReader(mf.b))
	got = decodeAll(t, d, 100)
	for i := 0; i < 4; i++ {
		if got[i] != in[i] {
			t.Fatalf("float sample %d: %v", i, got[i])
		}
	}
}

func TestEncoderErrors(t *testing.T) {
	if _, err := NewEncoder(io.Discard, pcm.Format{Rate: 44100, Channels: 2}, 12, pcm.Tags{}); err == nil {
		t.Fatal("12 bits accepted")
	}
	if _, err := NewEncoder(io.Discard, pcm.Format{Rate: 44100, Channels: 0}, 16, pcm.Tags{}); !errors.Is(err, pcm.ErrUnsupported) {
		t.Fatalf("0 channels: %v", err)
	}
	e, _ := NewEncoder(io.Discard, pcm.Format{Rate: 44100, Channels: 2}, 16, pcm.Tags{})
	if err := e.Write(make([]float32, 3)); err == nil {
		t.Fatal("3 samples of 2 channels accepted")
	}
}

// sparse is a WriteSeeker that keeps only the first and last bytes it is given.
type sparse struct {
	head []byte
	pos  int64
	size int64
}

func (s *sparse) Write(p []byte) (int, error) {
	if s.pos < 1024 {
		if int(s.pos)+len(p) > len(s.head) {
			s.head = append(s.head, make([]byte, int(s.pos)+len(p)-len(s.head))...)
		}
		copy(s.head[s.pos:], p[:min(len(p), 1024-int(s.pos))])
	}
	s.pos += int64(len(p))
	s.size = max(s.size, s.pos)
	return len(p), nil
}

func (s *sparse) Seek(off int64, w int) (int64, error) {
	switch w {
	case io.SeekCurrent:
		off += s.pos
	case io.SeekEnd:
		off += s.size
	}
	s.pos = off
	return off, nil
}

func TestEncoderRF64(t *testing.T) {
	f := pcm.Format{Rate: 48000, Channels: 2}
	var s sparse
	e, err := NewEncoder(&s, f, 32, pcm.Tags{})
	if err != nil {
		t.Fatal(err)
	}
	chunkSamples := make([]float32, 1<<22)
	const frames = (1 << 32) / 8
	var wantFrames int64
	for written := 0; written < frames+100; written += len(chunkSamples) / 2 {
		if err := e.Write(chunkSamples); err != nil {
			t.Fatal(err)
		}
		wantFrames += int64(len(chunkSamples) / 2)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	h := s.head
	if string(h[:4]) != "RF64" || string(h[12:16]) != "ds64" {
		t.Fatalf("header %q", h[:20])
	}
	le := binary.LittleEndian
	if le.Uint32(h[4:]) != 0xFFFFFFFF || int64(le.Uint64(h[36:])) != wantFrames {
		t.Fatalf("RIFF size %#x, %d frames, want %d", le.Uint32(h[4:]), le.Uint64(h[36:]), wantFrames)
	}
	if got := int64(le.Uint64(h[28:])); got != wantFrames*8 || s.size != 80+got {
		t.Fatalf("data %d bytes of a file of %d", got, s.size)
	}
	d, err := NewDecoder(&big{head: h, size: s.size})
	if err != nil {
		t.Fatal(err)
	}
	if d.Length() != wantFrames {
		t.Fatalf("Length %d, want %d", d.Length(), wantFrames)
	}
	if err := d.SeekFrame(wantFrames - 2); err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, 16)
	if n, err := d.Read(buf); n != 2 || err != nil {
		t.Fatalf("last frames: %d, %v", n, err)
	}
}

// big is a file whose first bytes are head and the rest zeros.
type big struct {
	head      []byte
	size, pos int64
}

func (b *big) Read(p []byte) (int, error) {
	if b.pos >= b.size {
		return 0, io.EOF
	}
	p = p[:min(int64(len(p)), b.size-b.pos)]
	for i := range p {
		p[i] = 0
		if b.pos+int64(i) < int64(len(b.head)) {
			p[i] = b.head[b.pos+int64(i)]
		}
	}
	b.pos += int64(len(p))
	return len(p), nil
}

func (b *big) Seek(off int64, w int) (int64, error) {
	switch w {
	case io.SeekCurrent:
		off += b.pos
	case io.SeekEnd:
		off += b.size
	}
	b.pos = off
	return off, nil
}

func BenchmarkDecode(b *testing.B) {
	for _, name := range []string{"s16_stereo.wav", "s24_stereo.wav", "f32_stereo.wav"} {
		data := readFile(b, name)
		b.Run(name, func(b *testing.B) {
			d, _ := NewDecoder(bytes.NewReader(data))
			buf := make([]float32, 1024*d.Format().Channels)
			var frames int64
			for i := 0; i < b.N; i++ {
				n, err := d.Read(buf)
				frames += int64(n)
				if err == io.EOF {
					d.SeekFrame(0)
				}
			}
			b.ReportMetric(float64(frames)/float64(d.Format().Rate)/b.Elapsed().Seconds(), "xrealtime")
		})
	}
}

func FuzzDecoder(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join("testdata", "*.wav"))
	for _, name := range files {
		if b, err := os.ReadFile(name); err == nil {
			f.Add(b)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, seek := range []bool{true, false} {
			var r io.Reader = bytes.NewReader(data)
			if !seek {
				r = noSeek{r}
			}
			d, err := NewDecoder(r)
			if err != nil {
				continue
			}
			ch := d.Format().Channels
			buf := make([]float32, 33*ch)
			total := 0
			for {
				n, err := d.Read(buf)
				total += n
				if err != nil || n == 0 || total > 4*len(data)+100 {
					break
				}
			}
			if seek {
				d.SeekFrame(int64(len(data)) / 3)
				d.Read(buf)
				d.SeekFrame(0)
			}
			d.Length()
			d.Tags()
		}
	})
}

// TestEncoderWriters writes to a pipe, which is an *os.File whose Seek fails,
// and to a file that has something before.
func TestEncoderWriters(t *testing.T) {
	f := pcm.Format{Rate: 8000, Channels: 1}
	samples := []float32{0, 0.25, -0.5, 0.75}
	encode := func(w io.Writer) {
		e, err := NewEncoder(w, f, 16, pcm.Tags{})
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(e.Write(samples), e.Close()); err != nil {
			t.Fatal(err)
		}
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	encode(pw)
	pw.Close()
	b, err := io.ReadAll(pr)
	pr.Close()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := decodeBytes(t, b, false); err != nil || !slices.Equal(got, samples) {
		t.Errorf("a pipe: %v, %v", got, err)
	}

	file, err := os.Create(filepath.Join(t.TempDir(), "x"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	file.WriteString("before")
	encode(file)
	file.WriteString("after")
	b, err = os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	b, before := bytes.CutPrefix(b, []byte("before"))
	b, after := bytes.CutSuffix(b, []byte("after"))
	if !before || !after {
		t.Fatalf("%q", b)
	}
	if got, err := decodeBytes(t, b, true); err != nil || !slices.Equal(got, samples) {
		t.Errorf("after something else: %v, %v", got, err)
	}
	if size := binary.LittleEndian.Uint32(b[4:]); int(size) != len(b)-8 {
		t.Errorf("the size in the header is %d, of %d", size, len(b)-8)
	}
}

// TestNotNumbers plays a float file with samples that are not numbers.
func TestNotNumbers(t *testing.T) {
	inf := math.Inf(1)
	var f32, f64 []byte
	for _, v := range []float64{0.5, math.NaN(), inf, -inf, 2} {
		f32 = binary.LittleEndian.AppendUint32(f32, math.Float32bits(float32(v)))
		f64 = binary.LittleEndian.AppendUint64(f64, math.Float64bits(v))
	}
	want := []float32{0.5, 0, 1, -1, 2}
	for bits, data := range map[int][]byte{32: f32, 64: f64} {
		got, err := decodeBytes(t, riff("RIFF", chunk("fmt ", fmtBody(3, 1, 8000, bits)), chunk("data", data)), true)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%d bits: %v, %v", bits, got, err)
		}
	}
}
