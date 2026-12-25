package ogg_test

// The tests of the decoders of package vorbis and package opus through their
// files, which go through this package's Decoder.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/audio/ogg"
	"github.com/kuronosu/tela/internal/audio/opus"
	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/audio/vorbis"
)

// fixture is a file of the testdata of the codecs, see their README.md.
type fixture struct {
	path   string
	open   func(io.Reader) (pcm.Decoder, error)
	format pcm.Format
	frames int64 // of the source
	// The largest difference, and the RMS one, of the samples from the 16,384
	// on with the ones of ffmpeg in the file beside it, if there is one.
	// Vorbis's are float samples of ffmpeg's decoder; Opus's are of libopus,
	// in 16 bits, which is all the difference.
	max, rms float64
}

var fixtures = []fixture{
	{"../vorbis/testdata/music.ogg", vorbis.NewDecoder, pcm.Format{Rate: 44100, Channels: 2}, 88200, 3e-7, 5e-8},
	{"../vorbis/testdata/voice.ogg", vorbis.NewDecoder, pcm.Format{Rate: 22050, Channels: 1}, 22050, 3e-7, 5e-8},
	{"../vorbis/testdata/surround51.ogg", vorbis.NewDecoder, pcm.Format{Rate: 48000, Channels: 6}, 24000, 0, 0},
	{"../vorbis/testdata/surround71.ogg", vorbis.NewDecoder, pcm.Format{Rate: 48000, Channels: 8}, 24000, 0, 0},
	{"../opus/testdata/music.opus", opus.NewDecoder, pcm.Format{Rate: 48000, Channels: 2}, 96000, 1.6e-5, 1e-5},
	{"../opus/testdata/silk.opus", opus.NewDecoder, pcm.Format{Rate: 48000, Channels: 1}, 96000, 1.6e-5, 1e-5},
	{"../opus/testdata/hybrid.opus", opus.NewDecoder, pcm.Format{Rate: 48000, Channels: 1}, 96000, 1.6e-5, 1e-5},
	{"../opus/testdata/mixed.opus", opus.NewDecoder, pcm.Format{Rate: 48000, Channels: 1}, 96000, 1.6e-5, 1e-5},
	{"../opus/testdata/surround51.opus", opus.NewDecoder, pcm.Format{Rate: 48000, Channels: 6}, 24000, 0, 0},
	{"../opus/testdata/surround71.opus", opus.NewDecoder, pcm.Format{Rate: 48000, Channels: 8}, 24000, 0, 0},
	{"../opus/testdata/discrete3.opus", opus.NewDecoder, pcm.Format{Rate: 48000, Channels: 3}, 24000, 0, 0},
}

func (f *fixture) isOpus() bool { return strings.HasSuffix(f.path, ".opus") }

func (f *fixture) read(t testing.TB) []byte {
	t.Helper()
	b, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func eachFixture(t *testing.T, test func(t *testing.T, f *fixture, data []byte)) {
	for i := range fixtures {
		f := &fixtures[i]
		t.Run(f.path[strings.LastIndex(f.path, "/")+1:], func(t *testing.T) { test(t, f, f.read(t)) })
	}
}

// readAll reads to the end, size frames at a time.
func readAll(t testing.TB, d pcm.Decoder, size int) []float32 {
	t.Helper()
	ch := d.Format().Channels
	buf := make([]float32, size*ch)
	var out []float32
	for {
		n, err := d.Read(buf)
		if err == io.EOF && n == 0 {
			return out
		}
		if err != nil || n == 0 {
			t.Fatalf("%d frames, %v", n, err)
		}
		out = append(out, buf[:n*ch]...)
	}
}

func decode(t testing.TB, f *fixture, data []byte) (pcm.Decoder, []float32) {
	t.Helper()
	d, err := f.open(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return d, readAll(t, d, 4096)
}

// difference returns the largest and the RMS difference.
func difference(a, b []float32) (most, rms float64) {
	for i := range a {
		e := math.Abs(float64(a[i]) - float64(b[i]))
		most = max(most, e)
		rms += e * e
	}
	return most, math.Sqrt(rms / float64(len(a)))
}

func TestFormatAndLength(t *testing.T) {
	eachFixture(t, func(t *testing.T, f *fixture, data []byte) {
		d, all := decode(t, f, data)
		if d.Format() != f.format {
			t.Errorf("the format is %v, want %v", d.Format(), f.format)
		}
		if n := int64(len(all) / f.format.Channels); n != f.frames || d.Length() != n {
			t.Errorf("%d frames, the length is %d, want %d", n, d.Length(), f.frames)
		}
	})
}

func TestReference(t *testing.T) {
	eachFixture(t, func(t *testing.T, f *fixture, data []byte) {
		if f.max == 0 {
			return // its channels are checked by TestChannels
		}
		_, all := decode(t, f, data)
		var want []float32
		if f.isOpus() {
			b, err := os.ReadFile(strings.TrimSuffix(f.path, ".opus") + ".s16")
			if err != nil {
				t.Fatal(err)
			}
			for ; len(b) > 0; b = b[2:] {
				want = append(want, float32(int16(binary.LittleEndian.Uint16(b)))/32768)
			}
		} else {
			b, err := os.ReadFile(strings.TrimSuffix(f.path, ".ogg") + ".f32")
			if err != nil {
				t.Fatal(err)
			}
			for ; len(b) > 0; b = b[4:] {
				want = append(want, math.Float32frombits(binary.LittleEndian.Uint32(b)))
			}
		}
		if len(want) != 2048*f.format.Channels {
			t.Fatalf("%d samples in the reference", len(want))
		}
		most, rms := difference(want, all[16384*f.format.Channels:])
		t.Logf("the largest difference is %.2g, the RMS one %.2g", most, rms)
		if most > f.max || rms > f.rms {
			t.Errorf("want up to %g and %g", f.max, f.rms)
		}
	})
}

// Every channel of the surround files has a tone of its own.
func TestChannels(t *testing.T) {
	tones := []float64{400, 600, 800, 60, 1000, 1200, 1400, 1600}
	eachFixture(t, func(t *testing.T, f *fixture, data []byte) {
		ch := f.format.Channels
		if ch < 3 {
			return
		}
		_, all := decode(t, f, data)
		for c := range ch {
			for i, tone := range tones {
				sum := complex(0, 0)
				const from, n = 8000, 9600 // whole periods of them all
				for k := range n {
					sum += complex(float64(all[(from+k)*ch+c]), 0) * cmplx.Rect(1, 2*math.Pi*tone*float64(k)/48000)
				}
				want := 0.
				if i == c {
					want = .2
				}
				if got := 2 * cmplx.Abs(sum) / n; math.Abs(got-want) > .05 {
					t.Errorf("channel %d has %.3f of the tone of %d, want %.1f", c, got, i, want)
				}
			}
		}
	})
}

// After a seek Vorbis gives the same samples, and Opus close ones: it has
// 160 ms to come to the state it would have. The bound is the one of the
// steady tones of the fixtures, which SILK predicts from far behind, with an
// RMS level of 0.09 to 0.14: from the start of the samples given, -38 dB of
// it at worst.
func TestSeek(t *testing.T) {
	eachFixture(t, func(t *testing.T, f *fixture, data []byte) {
		d, all := decode(t, f, data)
		ch := f.format.Channels
		rnd := rand.New(rand.NewPCG(1, 1))
		seeks := 400
		if testing.Short() {
			seeks = 60
		}
		worst, worstRMS := 0., 0.
		buf := make([]float32, 3000*ch)
		for i := range seeks {
			at := rnd.IntN(int(f.frames))
			if i < 4 {
				at = []int{int(f.frames) - 1, 0, 1, 4000}[i]
			}
			if err := d.SeekFrame(int64(at)); err != nil {
				t.Fatal(err)
			}
			got := buf[:0]
			for len(got) < len(buf) {
				n, err := d.Read(buf[len(got):])
				if err == io.EOF {
					if at+len(got)/ch != int(f.frames) {
						t.Fatalf("after %d it ends at %d", at, at+len(got)/ch)
					}
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				got = buf[:len(got)+n*ch]
			}
			want := all[at*ch:][:len(got)]
			if !f.isOpus() {
				if !slices.Equal(got, want) {
					t.Fatalf("other samples after a seek to %d", at)
				}
				continue
			}
			most, rms := difference(got, want)
			worst, worstRMS = max(worst, most), max(worstRMS, rms)
		}
		if f.isOpus() {
			t.Logf("the largest difference is %.2g, the RMS one of 62 ms %.2g", worst, worstRMS)
			if worst > .005 || worstRMS > .0015 {
				t.Error("want up to 0.005 and 0.0015")
			}
		}
		for _, at := range []int64{f.frames, f.frames + 1e9} {
			if err := d.SeekFrame(at); err != nil {
				t.Fatal(err)
			}
			if n, err := d.Read(buf); n != 0 || err != io.EOF {
				t.Errorf("at %d: %d, %v", at, n, err)
			}
		}
	})
}

// oneWay is a source that cannot seek, and gives little at a time.
type oneWay struct{ r io.Reader }

func (o *oneWay) Read(b []byte) (int, error) { return o.r.Read(b[:min(len(b), 100)]) }

func TestForwardAndSmallBuffers(t *testing.T) {
	eachFixture(t, func(t *testing.T, f *fixture, data []byte) {
		d, all := decode(t, f, data)
		if err := d.SeekFrame(0); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(readAll(t, d, 1), all) {
			t.Error("other samples one by one")
		}
		d, err := f.open(&oneWay{bytes.NewReader(data)})
		if err != nil {
			t.Fatal(err)
		}
		if d.Length() != -1 || d.SeekFrame(0) != pcm.ErrNotSeekable {
			t.Error("it can seek")
		}
		if !slices.Equal(readAll(t, d, 1000), all) {
			t.Error("other samples from a source that cannot seek")
		}
	})
}

func TestTags(t *testing.T) {
	for _, i := range []int{0, 4} {
		d, _ := decode(t, &fixtures[i], fixtures[i].read(t))
		tags := d.Tags()
		if !bytes.HasPrefix(tags.Cover, []byte("\x89PNG\r\n")) {
			t.Errorf("the cover is %d bytes", len(tags.Cover))
		}
		tags.Cover = nil
		if want := (pcm.Tags{Title: "Señal", Artist: "Tela", Album: "Fixtures", Track: 3}); tags.Title != want.Title ||
			tags.Artist != want.Artist || tags.Album != want.Album || tags.Track != want.Track {
			t.Errorf("%+v, want %+v", tags, want)
		}
	}
}

// serial changes the serial number of the pages of a file.
func serial(data []byte, to uint32) (pages [][]byte) {
	for _, p := range ogg.Pages(bytes.Clone(data)) {
		binary.LittleEndian.PutUint32(p[14:], to)
		ogg.FixChecksum(p)
		pages = append(pages, p)
	}
	return pages
}

func TestChain(t *testing.T) {
	eachFixture(t, func(t *testing.T, f *fixture, data []byte) {
		_, all := decode(t, f, data)
		chain := bytes.Join(slices.Concat(serial(data, 1), serial(data, 2), serial(data, 3)), nil)
		want := slices.Concat(all, all, all)
		d, got := decode(t, f, chain)
		if !slices.Equal(got, want) || d.Length() != 3*f.frames {
			t.Fatalf("%d samples, want %d; the length is %d", len(got), len(want), d.Length())
		}
		// Into the second link, and back to the first.
		for _, at := range []int64{f.frames + 1, 2 * f.frames, 0} {
			if err := d.SeekFrame(at); err != nil {
				t.Fatal(err)
			}
			got := readAll(t, d, 4096)
			if rest := want[int(at)*f.format.Channels:]; len(got) != len(rest) {
				t.Fatalf("%d samples from %d on, want %d", len(got), at, len(rest))
			} else if most, _ := difference(got, rest); most > .07 {
				t.Fatalf("a difference of %g from %d on", most, at)
			}
		}
		d, err := f.open(&oneWay{bytes.NewReader(chain)})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(readAll(t, d, 4096), want) {
			t.Fatal("other samples from a source that cannot seek")
		}
	})
}

func TestMultiplex(t *testing.T) {
	a, b := fixtures[0].read(t), fixtures[4].read(t)
	mix := func(a, b [][]byte) []byte {
		all := [][]byte{a[0], b[0]}
		a, b = a[1:], b[1:]
		for len(a)+len(b) > 0 {
			if len(a) > 0 {
				all, a = append(all, a[0]), a[1:]
			}
			if len(b) > 0 {
				all, b = append(all, b[0]), b[1:]
			}
		}
		return bytes.Join(all, nil)
	}
	for i, data := range [][]byte{mix(serial(a, 1), serial(b, 2)), mix(serial(b, 2), serial(a, 1))} {
		// The first one is played.
		f, other, codec := &fixtures[0], &fixtures[4], ogg.Vorbis
		if i == 1 {
			f, other, codec = other, f, ogg.Opus
		}
		if c, err := ogg.Identify(bytes.NewReader(data)); c != codec || err != nil {
			t.Errorf("%v, %v, want %v", c, err, codec)
		}
		_, want := decode(t, f, f.read(t))
		d, got := decode(t, f, data)
		if !slices.Equal(got, want) || d.Length() != f.frames {
			t.Errorf("%v: other samples with another stream", codec)
		}
		if _, err := other.open(bytes.NewReader(data)); !errors.Is(err, pcm.ErrFormat) {
			t.Errorf("the other decoder: %v", err)
		}
	}
}

// A page that is missing is as long as it was, and what comes after a while
// is the same.
func TestMissingPage(t *testing.T) {
	for _, i := range []int{0, 4, 5, 6, 7} {
		f := &fixtures[i]
		data := f.read(t)
		_, want := decode(t, f, data)
		pages := ogg.Pages(data)
		k := 2 + (len(pages)-2)/2
		_, got := decode(t, f, bytes.Join(slices.Delete(pages, k, k+1), nil))
		if len(got) != len(want) {
			t.Errorf("%s: %d samples, want %d", f.path, len(got), len(want))
			continue
		}
		same := 0
		for same < len(got) && got[same] == want[same] {
			same++
		}
		tail := len(want) * 9 / 10
		if most, _ := difference(got[tail:], want[tail:]); same == 0 || same == len(got) || most > .02 {
			t.Errorf("%s: the same up to %d of %d, %g off at the end", f.path, same, len(got), most)
		}
	}
}

func TestReadDoesNotAllocate(t *testing.T) {
	eachFixture(t, func(t *testing.T, f *fixture, data []byte) {
		d, err := f.open(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]float32, 1024*f.format.Channels)
		for range 5 {
			if _, err := d.Read(buf); err != nil {
				t.Fatal(err)
			}
		}
		n := testing.AllocsPerRun(8, func() { d.Read(buf) })
		t.Logf("%v allocations", n)
		if n > 0 && !f.isOpus() {
			t.Errorf("%v allocations per Read", n)
		}
	})
}

func BenchmarkDecode(b *testing.B) {
	for i := range fixtures {
		f := &fixtures[i]
		b.Run(f.path[strings.LastIndex(f.path, "/")+1:], func(b *testing.B) {
			data := f.read(b)
			d, err := f.open(bytes.NewReader(data))
			if err != nil {
				b.Fatal(err)
			}
			buf := make([]float32, 4096*f.format.Channels)
			b.ReportAllocs()
			for b.Loop() {
				d.SeekFrame(0)
				for {
					if _, err := d.Read(buf); err != nil {
						break
					}
				}
			}
			audio := f.format.Duration(f.frames).Seconds() * float64(b.N)
			b.ReportMetric(audio/b.Elapsed().Seconds(), "x-realtime")
		})
	}
}

func BenchmarkSeek(b *testing.B) {
	for _, i := range []int{0, 4} {
		f := &fixtures[i]
		b.Run(f.path[strings.LastIndex(f.path, "/")+1:], func(b *testing.B) {
			d, err := f.open(bytes.NewReader(f.read(b)))
			if err != nil {
				b.Fatal(err)
			}
			buf := make([]float32, 2)
			for i := 0; b.Loop(); i++ {
				d.SeekFrame(int64(i) * 7919 % f.frames)
				d.Read(buf)
			}
		})
	}
}

// counter counts what is read from a source that can seek.
type counter struct {
	*bytes.Reader
	n int
}

func (c *counter) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.n += n
	return n, err
}

// Opening a long file and seeking in it read a small part of it.
func TestLongFileIO(t *testing.T) {
	// The audio of the fixture over and over, as one stream.
	f := &fixtures[4]
	pages := ogg.Pages(f.read(t))
	var out [][]byte
	seq, granule := uint32(0), uint64(0)
	add := func(p []byte, g uint64) {
		p = bytes.Clone(p)
		p[5] &^= 4 // not the last
		binary.LittleEndian.PutUint64(p[6:], g)
		binary.LittleEndian.PutUint32(p[18:], seq)
		seq++
		ogg.FixChecksum(p)
		out = append(out, p)
	}
	add(pages[0], 0)
	add(pages[1], 0)
	audio := pages[2 : len(pages)-1]
	span := binary.LittleEndian.Uint64(audio[len(audio)-1][6:])
	for granule < 600*48000 {
		for _, p := range audio {
			add(p, granule+binary.LittleEndian.Uint64(p[6:]))
		}
		granule += span
	}
	data := bytes.Join(out, nil)
	c := &counter{Reader: bytes.NewReader(data)}
	d, err := f.open(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes, %v: %d read to open it", len(data), f.format.Duration(d.Length()), c.n)
	if d.Length() != int64(granule)-312 || c.n > 80_000 {
		t.Errorf("the length is %d, want %d", d.Length(), granule-312)
	}
	rnd := rand.New(rand.NewPCG(1, 1))
	most := 0
	buf := make([]float32, 2)
	for range 100 {
		c.n = 0
		if err := d.SeekFrame(rnd.Int64N(d.Length())); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Read(buf); err != nil {
			t.Fatal(err)
		}
		most = max(most, c.n)
	}
	t.Logf("up to %d read for a seek", most)
	if most > 400_000 {
		t.Error("too much")
	}
}

// fix makes the checksums of the pages of damaged data right, so that a
// fuzzer gets past them.
func fix(data []byte) []byte {
	for i := 0; i+27 <= len(data); {
		if string(data[i:i+4]) != "OggS" {
			i++
			continue
		}
		n := 27 + int(data[i+26])
		if i+n > len(data) {
			break
		}
		for _, v := range data[i+27 : i+n] {
			n += int(v)
		}
		if i+n > len(data) {
			i++
			continue
		}
		ogg.FixChecksum(data[i : i+n])
		i += n
	}
	return data
}

// FuzzFile opens anything with both decoders, plays some of it and seeks.
func FuzzFile(f *testing.F) {
	voice, silk := fixtures[1].read(f), fixtures[5].read(f)
	f.Add(voice, uint32(1))
	f.Add(silk, uint32(20000))
	f.Add(bytes.Join(slices.Concat(serial(silk, 1), serial(silk, 2)), nil), uint32(100_000))
	f.Add(bytes.Join(slices.Concat(serial(voice, 1), serial(silk, 2)), nil), uint32(3000))
	f.Add(bytes.Join(slices.Concat(serial(silk, 1), serial(silk, 1), serial(silk, 2), serial(silk, 1)), nil), uint32(70_000))
	f.Fuzz(func(t *testing.T, data []byte, at uint32) {
		data = fix(bytes.Clone(data))
		if _, err := ogg.Identify(bytes.NewReader(data)); err != nil && !errors.Is(err, pcm.ErrFormat) {
			t.Fatal(err)
		}
		for _, open := range []func(io.Reader) (pcm.Decoder, error){vorbis.NewDecoder, opus.NewDecoder} {
			for _, r := range []io.Reader{bytes.NewReader(data), &oneWay{bytes.NewReader(data)}} {
				d, err := open(r)
				if err != nil {
					if !errors.Is(err, pcm.ErrFormat) && !errors.Is(err, pcm.ErrUnsupported) {
						t.Fatal(err)
					}
					continue
				}
				ch := d.Format().Channels
				buf := make([]float32, 4096*ch)
				play := func() (total int64, err error) {
					for total < 1<<18 {
						n, err := d.Read(buf)
						if err != nil {
							if n != 0 || err != io.EOF && !errors.Is(err, pcm.ErrFormat) && !errors.Is(err, pcm.ErrUnsupported) {
								t.Fatal(n, err)
							}
							return total, err
						}
						if n <= 0 {
							t.Fatal("nothing read")
						}
						total += int64(n)
					}
					return total, nil
				}
				total, err := play()
				if d.Length() < 0 {
					continue
				}
				if err == io.EOF && total != d.Length() {
					t.Fatalf("%d frames, the length is %d", total, d.Length())
				}
				start := int64(at) % (d.Length() + 2)
				if err := d.SeekFrame(start); err != nil {
					continue
				}
				if total, err := play(); err == io.EOF && total != max(d.Length()-start, 0) {
					t.Fatalf("%d frames from %d on, the length is %d", total, start, d.Length())
				}
			}
		}
	})
}
