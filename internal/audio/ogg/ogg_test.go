package ogg

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// readAll reads the first channel to the end, with buffers of random sizes.
func readAll(t *testing.T, d *Decoder, rnd *rand.Rand) []float32 {
	t.Helper()
	var out []float32
	buf := make([]float32, 2*3000)
	for {
		dst := buf[:2*(1+rnd.IntN(3000))]
		if rnd.IntN(4) == 0 {
			dst = buf[:2]
		}
		n, err := d.Read(dst)
		if err == io.EOF {
			if n != 0 {
				t.Fatalf("%d frames with the end", n)
			}
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if n <= 0 {
			t.Fatal("no frames and no error")
		}
		for i := range n {
			if dst[2*i] != dst[2*i+1] {
				t.Fatal("the channels are not together")
			}
			out = append(out, dst[2*i])
		}
	}
}

func differ(t *testing.T, what string, got, want []float32) {
	t.Helper()
	for i := range min(len(got), len(want)) {
		if got[i] != want[i] {
			t.Fatalf("%s: frame %d of %d is %v, want %v", what, i, len(want), got[i], want[i])
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%s: %d frames, want %d", what, len(got), len(want))
	}
}

// rounds returns how many of n random cases to try.
func rounds(n int) int {
	if testing.Short() {
		return (n + 5) / 6
	}
	return n
}

// files are layouts that the tests go through.
var files = map[string][]testLink{
	"plain":         {{serial: 1, packets: 400, largest: 300, perPage: 20}},
	"one per page":  {{serial: 1, packets: 100, largest: 2000, perPage: 1}},
	"large packets": {{serial: 1, packets: 60, largest: 150_000, perPage: 3}},
	"skip and trim": {{serial: 1, packets: 400, largest: 300, perPage: 20, skip: 312, warmup: 3840, trim: 200}},
	"cut at start":  {{serial: 1, packets: 200, largest: 300, perPage: 10, start: 77_777, skip: 312}},
	"early":         {{serial: 1, packets: 200, largest: 300, perPage: 10, early: 100}},
	"video":         {{serial: 1, packets: 300, largest: 600, perPage: 5, video: true, trim: 3}},
	"no end":        {{serial: 1, packets: 200, largest: 300, perPage: 10, noEOS: true}},
	"one page":      {{serial: 1, packets: 5, largest: 100, perPage: 1000, trim: 100}},
	"chain": {
		{serial: 1, packets: 200, largest: 300, perPage: 20, trim: 5},
		{serial: 2, packets: 300, largest: 3000, perPage: 7, video: true, skip: 100, warmup: 500},
		{serial: 3, packets: 3, largest: 30, perPage: 7},
		{serial: 4, packets: 100, largest: 300, perPage: 20, start: 5000, noEOS: true},
		{serial: 5, packets: 150, largest: 300, perPage: 20},
	},
	// Files joined, whose streams have the serials of others.
	"joined": {
		{serial: 1, packets: 400, largest: 3000, perPage: 7},
		{serial: 1, packets: 400, largest: 3000, perPage: 7},
	},
	"joined, a long one last": {
		{serial: 1, packets: 200, largest: 3000, perPage: 7, video: true},
		{serial: 1, packets: 900, largest: 3000, perPage: 7, video: true, trim: 9},
	},
	"joined, a short one last": {
		{serial: 1, packets: 900, largest: 3000, perPage: 7},
		{serial: 1, packets: 3, largest: 30, perPage: 7},
	},
	"joined with others": {
		{serial: 1, packets: 300, largest: 3000, perPage: 7},
		{serial: 1, packets: 300, largest: 3000, perPage: 7},
		{serial: 2, packets: 300, largest: 3000, perPage: 7},
		{serial: 3, packets: 200, largest: 3000, perPage: 7},
		{serial: 1, packets: 300, largest: 3000, perPage: 7},
		{serial: 3, packets: 300, largest: 3000, perPage: 7},
		{serial: 1, packets: 300, largest: 3000, perPage: 7},
	},
}

func TestDecoder(t *testing.T) {
	for name, links := range files {
		t.Run(name, func(t *testing.T) {
			for seed := range uint64(rounds(5)) {
				rnd := rand.New(rand.NewPCG(seed, 1))
				var m muxer
				length, want := m.file(rnd, links...)

				d, err := NewDecoder(bytes.NewReader(m.out), new(testStream))
				if err != nil {
					t.Fatal(err)
				}
				if d.Length() != length {
					t.Fatalf("the length is %d, want %d", d.Length(), length)
				}
				differ(t, "from the start", readAll(t, d, rnd), want)
				for i := range 60 {
					at := rnd.Int64N(length + 1)
					if i < 5 {
						at = min(int64(i), length)
					}
					if err := d.SeekFrame(at); err != nil {
						t.Fatal(err)
					}
					if i%10 == 0 {
						differ(t, "after a seek", readAll(t, d, rnd), want[at:])
						continue
					}
					buf := make([]float32, 2*700)
					n, err := d.Read(buf)
					if at == length {
						if err != io.EOF {
							t.Fatalf("at the end: %v", err)
						}
						continue
					}
					if err != nil {
						t.Fatal(err)
					}
					for i := range n {
						if buf[2*i] != want[int(at)+i] {
							t.Fatalf("%d after frame %d: %v, want %v", i, at, buf[2*i], want[int(at)+i])
						}
					}
				}
				if n := d.s.(*testStream).broken; n > 0 {
					t.Fatalf("%d packets without the one before", n)
				}

				// The same from a source that cannot seek.
				f := &forward{r: bytes.NewReader(m.out)}
				d, err = NewDecoder(f, new(testStream))
				if err != nil {
					t.Fatal(err)
				}
				if f.n > d.data+headerSize {
					t.Fatalf("%d bytes read, the headers end at %d", f.n, d.data)
				}
				if err := d.SeekFrame(0); err != pcm.ErrNotSeekable || d.Length() != -1 {
					t.Fatalf("SeekFrame: %v, Length: %d", err, d.Length())
				}
				differ(t, "forward", readAll(t, d, rnd), want)
			}
		})
	}
}

// A source that starts after other data, and has junk after the end.
func TestAround(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 1))
	m := muxer{out: []byte("ID3 not the start of a page: OggS")}
	_, want := m.file(rnd, files["plain"][0])
	m.out = append(m.out, strings.Repeat("TAG junk OggS", 5000)...)
	r := bytes.NewReader(append([]byte("before"), m.out...))
	r.Seek(6, io.SeekStart)
	d, err := NewDecoder(r, new(testStream))
	if err != nil {
		t.Fatal(err)
	}
	differ(t, "all", readAll(t, d, rnd), want)
	if err := d.SeekFrame(1000); err != nil {
		t.Fatal(err)
	}
	differ(t, "after a seek", readAll(t, d, rnd), want[1000:])
}

// Damage leaves holes, and everything else where it was.
func TestDamage(t *testing.T) {
	damage := map[string]func(rnd *rand.Rand, pages [][]byte) [][]byte{
		"missing pages": func(rnd *rand.Rand, pages [][]byte) [][]byte {
			for range 3 {
				i := 8 + rnd.IntN(len(pages)-9)
				pages = slices.Delete(slices.Clone(pages), i, i+1)
			}
			return pages
		},
		"changed bytes": func(rnd *rand.Rand, pages [][]byte) [][]byte {
			for range 4 {
				p := pages[8+rnd.IntN(len(pages)-9)]
				p[rnd.IntN(len(p))] ^= 0x10
			}
			return pages
		},
		"junk between": func(rnd *rand.Rand, pages [][]byte) [][]byte {
			junk := []byte("OggS\x00\x00OggS not")
			return slices.Insert(slices.Clone(pages), 8+rnd.IntN(len(pages)-9), junk)
		},
		"cut": func(rnd *rand.Rand, pages [][]byte) [][]byte {
			pages = pages[:len(pages)-5]
			last := pages[len(pages)-1]
			pages[len(pages)-1] = last[:len(last)/2]
			return pages
		},
	}
	for _, file := range []string{"plain", "one per page", "large packets", "skip and trim", "video"} {
		for name, f := range damage {
			t.Run(file+"/"+name, func(t *testing.T) {
				for seed := range uint64(rounds(8)) {
					rnd := rand.New(rand.NewPCG(seed, 2))
					var m muxer
					_, want := m.file(rnd, files[file]...)
					data := bytes.Join(f(rnd, Pages(m.out)), nil)
					d, err := NewDecoder(bytes.NewReader(data), new(testStream))
					if err != nil {
						t.Fatal(err)
					}
					all := readAll(t, d, rnd)
					if int64(len(all)) != d.Length() || len(all) > len(want) {
						t.Fatalf("%d frames, Length is %d, %d before the damage", len(all), d.Length(), len(want))
					}
					if name != "cut" && len(all) != len(want) {
						t.Fatalf("%d frames, %d before the damage", len(all), len(want))
					}
					hole := 0
					for i, s := range all {
						if s == concealed {
							hole++
						} else if s != want[i] {
							t.Fatalf("frame %d is %v, want %v", i, s, want[i])
						}
					}
					if name == "junk between" && hole > 0 {
						t.Fatalf("%d frames are missing, and nothing is", hole)
					}
					for range rounds(30) {
						at := rnd.IntN(len(all))
						if err := d.SeekFrame(int64(at)); err != nil {
							t.Fatal(err)
						}
						differ(t, "after a seek", readAll(t, d, rnd), all[at:])
					}
					// Forward the end may be missing, which nothing says.
					d, err = NewDecoder(&forward{r: bytes.NewReader(data)}, new(testStream))
					if err != nil {
						t.Fatal(err)
					}
					differ(t, "forward", readAll(t, d, rnd), all)
				}
			})
		}
	}
}

// The tags are those of the link that Read gives, also after a seek.
func TestTagsOfLinks(t *testing.T) {
	for _, name := range []string{"plain", "chain", "joined"} {
		rnd := rand.New(rand.NewPCG(1, 1))
		var m muxer
		length, want := m.file(rnd, files[name]...)
		check := func(d *Decoder, from int64) {
			t.Helper()
			buf := make([]float32, 2*512)
			for at := from; at < length; {
				n, err := d.Read(buf)
				if err != nil {
					t.Fatal(err)
				}
				// The samples of a link tell which it is.
				if got, want := d.Tags().Title, m.titles[int(want[at])/1_000_000]; got != want {
					t.Fatalf("%s: the title at frame %d is %q, want %q", name, at, got, want)
				}
				at += int64(n)
			}
		}
		d, err := NewDecoder(bytes.NewReader(m.out), new(testStream))
		if err != nil {
			t.Fatal(err)
		}
		if got := d.Tags().Title; got != m.titles[0] {
			t.Fatalf("%s: the title is %q once open, want %q", name, got, m.titles[0])
		}
		check(d, 0)
		for range 20 {
			at := rnd.Int64N(length)
			if err := d.SeekFrame(at); err != nil {
				t.Fatal(err)
			}
			check(d, at)
		}
		if d, err = NewDecoder(&forward{r: bytes.NewReader(m.out)}, new(testStream)); err != nil {
			t.Fatal(err)
		}
		check(d, 0)
	}
}

// Opening a file with one stream reads a few parts of it.
func TestOpenReads(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 1))
	var m muxer
	m.file(rnd, testLink{serial: 1, packets: 6000, largest: 3000, perPage: 7})
	r := &counting{ReadSeeker: bytes.NewReader(m.out)}
	d, err := NewDecoder(r, new(testStream))
	if err != nil {
		t.Fatal(err)
	}
	if r.n -= d.data; r.n > 3*(maxPage+chunk) {
		t.Errorf("%d bytes of %d read after the headers", r.n, len(m.out))
	}
}

// counting counts what is read.
type counting struct {
	io.ReadSeeker
	n int64
}

func (c *counting) Read(b []byte) (int, error) {
	n, err := c.ReadSeeker.Read(b)
	c.n += int64(n)
	return n, err
}

func TestChainOfAnotherFormat(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 1))
	var m muxer
	l := files["plain"][0]
	_, want := m.file(rnd, l)
	l.serial, l.rate = 2, 44100
	m.file(rnd, l)
	for _, r := range []io.Reader{bytes.NewReader(m.out), &forward{r: bytes.NewReader(m.out)}} {
		d, err := NewDecoder(r, new(testStream))
		if err != nil {
			t.Fatal(err)
		}
		if d.links != nil && d.Length() != int64(len(want)) {
			t.Fatalf("the length is %d, want %d", d.Length(), len(want))
		}
		buf := make([]float32, 2*len(want))
		n := 0
		for err == nil {
			var k int
			k, err = d.Read(buf[2*n:])
			if k == 0 && err == nil {
				k, err = d.Read(make([]float32, 2))
			}
			n += k
		}
		if n != len(want) || !errors.Is(err, pcm.ErrUnsupported) {
			t.Fatalf("%d frames of %d, then %v", n, len(want), err)
		}
		if d.links != nil {
			if err := d.SeekFrame(int64(len(want))); err != nil {
				t.Fatal(err)
			}
			if _, err := d.Read(buf); err != io.EOF {
				t.Fatalf("past the end: %v", err)
			}
		}
	}
}

// Pages of a stream that never began are nothing, between links and before.
func TestStrayPages(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 1))
	var m muxer
	chain := files["chain"]
	_, first := m.file(rnd, chain[0])
	m.page(77, 0, 5, []byte{1}, []byte{0})
	m.page(78, 0, 5, []byte{1}, []byte{0})
	m.page(77, 0, 5, []byte{1}, []byte{0})
	_, second := m.file(rnd, chain[1])
	m.page(79, 0, 5, []byte{1}, []byte{0})
	want := slices.Concat(first, second)
	for _, r := range []io.Reader{bytes.NewReader(m.out), &forward{r: bytes.NewReader(m.out)}} {
		d, err := NewDecoder(r, new(testStream))
		if err != nil {
			t.Fatal(err)
		}
		differ(t, "all", readAll(t, d, rnd), want)
	}

	m = muxer{}
	m.page(77, 0, 5, []byte{1}, []byte{0})
	if _, err := NewDecoder(bytes.NewReader(m.out), new(testStream)); !errors.Is(err, pcm.ErrFormat) {
		t.Fatalf("without headers: %v", err)
	}
}

// The timestamps of other containers are rounded to a millisecond; the
// samples all come, one after another.
func TestRoundedPositions(t *testing.T) {
	rnd := rand.New(rand.NewPCG(3, 1))
	var m muxer
	_, want := m.file(rnd, testLink{serial: 1, packets: 500, largest: 100, perPage: 3})
	pages := Pages(m.out)
	for _, p := range pages[2 : len(pages)-1] {
		if g := int64(p[6]) | int64(p[7])<<8 | int64(p[8])<<16; g > 0 && p[9] != 0xff {
			g += int64(rnd.IntN(90)) - 45
			p[6], p[7], p[8] = byte(g), byte(g>>8), byte(g>>16)
			FixChecksum(p)
		}
	}
	d, err := NewDecoder(bytes.NewReader(m.out), new(testStream))
	if err != nil {
		t.Fatal(err)
	}
	got := readAll(t, d, rnd)
	// What is missing to the position of the last page goes to the end.
	if i := slices.Index(got, concealed); d.s.(*testStream).broken > 0 || i >= 0 && i < len(got)-45 {
		t.Fatal("packets were dropped")
	}
	if off := got[0] - want[0]; off > 45 || len(got) > len(want) || len(got) < len(want)-45 {
		t.Fatalf("%d frames from %v, want %d from %v", len(got), got[0], len(want), want[0])
	}
	if int64(len(got)) != d.Length() {
		t.Fatalf("%d frames, Length is %d", len(got), d.Length())
	}
}

// A hole that nothing real has ends the stream.
func TestHugeHole(t *testing.T) {
	var m muxer
	m.file(rand.New(rand.NewPCG(1, 1)), files["plain"][0])
	pages := Pages(m.out)
	last := pages[len(pages)-1]
	last[12] = 1 // of the granule position
	FixChecksum(last)
	d, err := NewDecoder(bytes.NewReader(m.out), new(testStream))
	if err != nil {
		t.Fatal(err)
	}
	for buf := make([]float32, 4096); err == nil; {
		_, err = d.Read(buf)
	}
	if !errors.Is(err, pcm.ErrFormat) {
		t.Fatalf("it ends with %v", err)
	}
}

func TestIdentify(t *testing.T) {
	file := func(packets ...string) []byte {
		var m muxer
		for i, p := range packets {
			m.page(uint32(i), flagBOS, 0, []byte{byte(len(p))}, []byte(p))
		}
		m.page(0, 0, 0, []byte{1}, []byte{0})
		return m.out
	}
	for _, c := range []struct {
		data []byte
		want Codec
	}{
		{file("\x01vorbis..."), Vorbis},
		{file("\x80theora", "OpusHead..."), Opus},
		{file("\x7fFLAC\x01\x00", "\x01vorbis..."), FLAC},
		{file("Speex   1.2"), Speex},
		{file("fishead\x00"), Other},
	} {
		f := &forward{r: bytes.NewReader(c.data)}
		got, err := Identify(f)
		if err != nil || got != c.want {
			t.Errorf("%v, %v, want %v", got, err, c.want)
		}
	}
	for _, data := range [][]byte{nil, []byte("OggS"), make([]byte, 1<<20)} {
		f := &forward{r: bytes.NewReader(data)}
		if _, err := Identify(f); !errors.Is(err, pcm.ErrFormat) || f.n > firstWithin+2*headerSize {
			t.Errorf("%d bytes: %v after %d", len(data), err, f.n)
		}
	}

	for codec, want := range map[string]error{
		"\x7fFLAC\x01\x00": pcm.ErrUnsupported,
		"Speex   1.2":      pcm.ErrUnsupported,
		"OpusHead...":      pcm.ErrFormat,
		"nothing":          pcm.ErrFormat,
	} {
		if _, err := NewDecoder(bytes.NewReader(file(codec)), new(testStream)); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", codec, err, want)
		}
	}
}

// failing returns an error in the middle.
type failing struct {
	*bytes.Reader
	fail bool
}

var errDisk = errors.New("disk")

func (f *failing) Read(b []byte) (int, error) {
	if f.fail {
		return 0, errDisk
	}
	return f.Reader.Read(b)
}

func TestSourceError(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 1))
	var m muxer
	_, want := m.file(rnd, files["one per page"][0])
	f := &failing{Reader: bytes.NewReader(m.out)}
	d, err := NewDecoder(f, new(testStream))
	if err != nil {
		t.Fatal(err)
	}
	f.fail = true
	for buf := make([]float32, 4096); err == nil; {
		_, err = d.Read(buf)
	}
	if err != errDisk {
		t.Fatalf("got %v", err)
	}
	f.fail = false
	if err := d.SeekFrame(500); err != nil {
		t.Fatal(err)
	}
	differ(t, "after the error", readAll(t, d, rnd), want[500:])
}

func TestNoAllocation(t *testing.T) {
	var m muxer
	m.file(rand.New(rand.NewPCG(1, 1)), testLink{serial: 1, packets: 9000, largest: 400, perPage: 9})
	d, err := NewDecoder(&forward{r: bytes.NewReader(m.out)}, new(testStream))
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, 512)
	for range 2000 {
		d.Read(buf)
	}
	if n := testing.AllocsPerRun(2000, func() {
		if _, err := d.Read(buf); err != nil {
			t.Fatal(err)
		}
	}); n > 0 {
		t.Fatalf("%v allocations per Read", n)
	}
}

func TestChecksum(t *testing.T) {
	b := make([]byte, 300)
	for i := range b {
		b[i] = byte(i * 7)
	}
	for n := range b {
		want := uint32(0)
		for _, v := range b[:n] {
			want ^= uint32(v) << 24
			for range 8 {
				if want>>31 != 0 {
					want = want<<1 ^ 0x04c11db7
				} else {
					want <<= 1
				}
			}
		}
		if got := crc(0, b[:n]); got != want {
			t.Fatalf("%d bytes: %08x, want %08x", n, got, want)
		}
	}
}
