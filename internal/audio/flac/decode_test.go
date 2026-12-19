package flac

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/rand"
	"reflect"
	"testing"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

func TestTags(t *testing.T) {
	d, err := NewDecoder(bytes.NewReader(readFile(t, "s16_stereo_seek.flac")))
	if err != nil {
		t.Fatal(err)
	}
	tg := d.Tags()
	if tg.Title != "Tela etude" || tg.Artist != "The Tones" || tg.Album != "Synthetic" || tg.Track != 3 {
		t.Fatalf("tags %+v", tg)
	}
	if len(tg.Cover) < 20 || string(tg.Cover[1:4]) != "PNG" {
		t.Fatalf("cover of %d bytes: %q", len(tg.Cover), tg.Cover[:min(8, len(tg.Cover))])
	}
	// the same from a stream
	d, err = NewDecoder(noSeek{bytes.NewReader(readFile(t, "s16_stereo_seek.flac"))})
	if err != nil || d.Tags().Title != "Tela etude" || len(d.Tags().Cover) != len(tg.Cover) {
		t.Fatalf("stream: %v %+v", err, d.Tags().Title)
	}
}

// seekCheck compares many seeks of d with the samples of decoding from the start.
func seekCheck(t *testing.T, name string, d pcm.Decoder, all []float32, rng *rand.Rand, n int) {
	t.Helper()
	ch := d.Format().Channels
	total := int64(len(all) / ch)
	if d.Length() != total {
		t.Fatalf("%s: Length %d, decoded %d", name, d.Length(), total)
	}
	buf := make([]float32, 300*ch)
	targets := []int64{0, 1, total - 1, total, total + 5, total / 2}
	for i := 0; i < n; i++ {
		targets = append(targets, rng.Int63n(total+2))
	}
	for _, fr := range targets {
		if err := d.SeekFrame(fr); err != nil {
			t.Fatalf("%s: seek to %d: %v", name, fr, err)
		}
		// read in two pieces, to cross frames
		pos := fr
		for piece := 0; piece < 2; piece++ {
			size := 1 + rng.Intn(300)
			got, err := d.Read(buf[:size*ch])
			if pos >= total {
				if got != 0 || err != io.EOF {
					t.Fatalf("%s: after seeking to %d: %d frames, %v; want EOF", name, fr, got, err)
				}
				break
			}
			if err != nil {
				t.Fatalf("%s: seek to %d: %v", name, fr, err)
			}
			want := all[pos*int64(ch) : pos*int64(ch)+int64(got*ch)]
			for j := range want {
				if buf[j] != want[j] {
					t.Fatalf("%s: seek to %d, piece %d: sample %d differs", name, fr, piece, j)
				}
			}
			pos += int64(got)
		}
	}
}

func TestSeek(t *testing.T) {
	names := []string{"s16_stereo_seek.flac", "s16_stereo_5.flac", "ff_mid_side.flac", "ff_indep.flac", "s16_mono_b250.flac",
		"s16_mono_b1000.flac", "s24_51.flac", "s8_mono.flac", "silence16.flac", "s32_stereo.flac"}
	for _, name := range names {
		data := readFile(t, name)
		d, err := NewDecoder(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		all := decodeAll(t, d, 4096)
		rng := rand.New(rand.NewSource(7))
		seekCheck(t, name, d, all, rng, 60)
		// a seeker that returns little at a time
		d2, _ := NewDecoder(slowSeek{bytes.NewReader(data), 13})
		seekCheck(t, name+" (slow)", d2, all, rng, 10)
		// after going to the end, back to the start
		d.SeekFrame(1 << 40)
		if n, err := d.Read(make([]float32, 8*d.Format().Channels)); n != 0 || err != io.EOF {
			t.Fatalf("%s: past the end: %d %v", name, n, err)
		}
		if err := d.SeekFrame(0); err != nil {
			t.Fatal(err)
		}
		if got := decodeAll(t, d, 999); hashOf(got) != hashOf(all) {
			t.Fatalf("%s: decoding after seeking to 0 differs", name)
		}
		if err := d.SeekFrame(-3); err == nil {
			t.Fatalf("%s: negative seek: no error", name)
		}
	}
	d, _ := NewDecoder(noSeek{bytes.NewReader(readFile(t, "s16_stereo_5.flac"))})
	if err := d.SeekFrame(3); !errors.Is(err, pcm.ErrNotSeekable) {
		t.Fatalf("seek of a stream: %v", err)
	}
}

// withoutTotal returns the file with STREAMINFO saying nothing of the length and the MD5, and no seek table.
func stripped(t *testing.T, data []byte, dropSeekTable bool) []byte {
	out := append([]byte(nil), data...)
	// STREAMINFO is at 8: 34 bytes; total samples are in 10..17 (low 36 bits), MD5 at 18
	out[8+13] &= 0xF0
	copy(out[8+14:8+18], []byte{0, 0, 0, 0})
	for i := 8 + 18; i < 8+34; i++ {
		out[i] = 0
	}
	if dropSeekTable {
		// turn each metadata block after STREAMINFO into padding, except the last flag
		pos := 4 + 4 + 34
		for out[4]&0x80 == 0 {
			typ := out[pos] & 0x7F
			n := int(out[pos+1])<<16 | int(out[pos+2])<<8 | int(out[pos+3])
			if typ == 3 {
				out[pos] = out[pos]&0x80 | 1
			}
			if out[pos]&0x80 != 0 {
				break
			}
			pos += 4 + n
		}
	}
	return out
}

func TestUnknownLength(t *testing.T) {
	for _, name := range []string{"s16_stereo_seek.flac", "s16_mono_b250.flac", "ff_mid_side.flac", "s24_51.flac"} {
		data := readFile(t, name)
		d, _ := NewDecoder(bytes.NewReader(data))
		all := decodeAll(t, d, 4096)
		nd := stripped(t, data, true)
		d2, err := NewDecoder(bytes.NewReader(nd))
		if err != nil {
			t.Fatal(err)
		}
		if d2.Length() != d.Length() {
			t.Fatalf("%s: Length %d without a total, want %d", name, d2.Length(), d.Length())
		}
		seekCheck(t, name+" (no total, no table)", d2, all, rand.New(rand.NewSource(3)), 30)
		d3, _ := NewDecoder(noSeek{bytes.NewReader(nd)})
		if d3.Length() != -1 {
			t.Fatalf("%s: Length of a stream without a total: %d", name, d3.Length())
		}
		if got := decodeAll(t, d3, 777); hashOf(got) != hashOf(all) {
			t.Fatalf("%s: stream without a total decodes differently", name)
		}
		if err := Verify(bytes.NewReader(nd)); !errors.Is(err, ErrNoMD5) {
			t.Fatalf("%s: Verify without MD5: %v", name, err)
		}
	}
}

func id3(size int, footer bool) []byte {
	b := []byte("ID3\x04\x00")
	flags := byte(0)
	if footer {
		flags = 0x10
	}
	b = append(b, flags, byte(size>>21&0x7F), byte(size>>14&0x7F), byte(size>>7&0x7F), byte(size&0x7F))
	b = append(b, bytes.Repeat([]byte{0xFF, 0xF8, 'x'}, size/3+1)[:size]...) // sync-looking junk
	if footer {
		b = append(b, []byte("3DI\x04\x00\x10\x00\x00\x00\x00")...)
	}
	return b
}

func TestID3(t *testing.T) {
	for _, name := range []string{"s16_stereo_seek.flac", "ff_left_side.flac", "s16_mono_b250.flac"} {
		data := readFile(t, name)
		d, _ := NewDecoder(bytes.NewReader(data))
		all := decodeAll(t, d, 4096)
		for _, pre := range [][]byte{id3(0, false), id3(1000, false), id3(70000, true), append(id3(30, false), id3(200, false)...)} {
			for _, post := range [][]byte{nil, []byte("TAG" + string(make([]byte, 125))), id3(5000, false)} {
				file := append(append(append([]byte(nil), pre...), data...), post...)
				for _, seek := range []bool{true, false} {
					var r io.Reader = bytes.NewReader(file)
					if !seek {
						r = noSeek{r}
					}
					d2, err := NewDecoder(r)
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					if got := decodeAll(t, d2, 1500); hashOf(got) != hashOf(all) {
						t.Fatalf("%s: with an ID3 tag (%d, %d bytes, seek %v): %d samples, differ", name, len(pre), len(post), seek, len(got))
					}
					if seek {
						seekCheck(t, name+" (ID3)", d2, all, rand.New(rand.NewSource(5)), 10)
					}
				}
			}
		}
	}
}

// frameSpans returns where each frame of a file starts, by the sync codes that check.
func frameStarts(t *testing.T, data []byte) []int {
	d, err := newDecoder(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var starts []int
	for i := int(d.firstFrame); i < len(data)-6; i++ {
		if h, ok := parseHeader(data[i:], &d.si); ok {
			starts = append(starts, i)
			_ = h
		}
	}
	return starts
}

func TestDamagedFrames(t *testing.T) {
	data := readFile(t, "s16_stereo_seek.flac") // 7000 samples in blocks of 1152
	d, _ := NewDecoder(bytes.NewReader(data))
	all := decodeAll(t, d, 4096)
	ch := 2
	starts := frameStarts(t, data)
	if len(starts) < 5 {
		t.Fatalf("%d frames", len(starts))
	}
	// 1152 samples per frame
	check := func(name string, file []byte, silent map[int]bool, shorter bool) {
		t.Helper()
		for _, seek := range []bool{true, false} {
			var r io.Reader = bytes.NewReader(file)
			if !seek {
				r = noSeek{r}
			}
			d2, err := NewDecoder(r)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			got := decodeAll(t, d2, 500)
			if len(got) != len(all) {
				t.Fatalf("%s: %d samples, want %d", name, len(got)/ch, len(all)/ch)
			}
			for f := 0; f*1152 < len(all)/ch; f++ {
				lo, hi := f*1152*ch, min((f+1)*1152*ch, len(all))
				same := hashOf(got[lo:hi]) == hashOf(all[lo:hi])
				zero := true
				for _, x := range got[lo:hi] {
					if x != 0 {
						zero = false
					}
				}
				switch {
				case silent[f] && !zero:
					t.Fatalf("%s: frame %d is not silent", name, f)
				case !silent[f] && !same:
					t.Fatalf("%s: frame %d differs", name, f)
				}
			}
			if err := Verify(bytes.NewReader(file)); !errors.Is(err, pcm.ErrFormat) {
				t.Fatalf("%s: Verify: %v", name, err)
			}
		}
	}
	// a flipped bit in the data of a frame: CRC-16
	bad := append([]byte(nil), data...)
	bad[starts[2]+(starts[3]-starts[2])/2] ^= 0x10
	check("data bit", bad, map[int]bool{2: true}, false)
	// the last two bytes of a frame, its CRC
	bad = append([]byte(nil), data...)
	bad[starts[3]-1] ^= 0xFF
	check("crc", bad, map[int]bool{2: true}, false)
	// a header that does not check is not a frame: its time is silence all the same
	bad = append([]byte(nil), data...)
	bad[starts[1]+4] ^= 0x01 // the frame number
	check("header", bad, map[int]bool{1: true}, false)
	// two damaged frames in a row
	bad = append([]byte(nil), data...)
	bad[starts[1]+20] ^= 0x01
	bad[starts[2]+30] ^= 0x80
	check("two", bad, map[int]bool{1: true, 2: true}, false)
	// zeros over a frame and part of the next
	bad = append([]byte(nil), data...)
	for i := starts[3] + 5; i < starts[4]+40; i++ {
		bad[i] = 0
	}
	check("zeros", bad, map[int]bool{3: true, 4: true}, false)
	// garbage in the middle of the file
	bad = append([]byte(nil), data[:starts[4]]...)
	bad = append(bad, bytes.Repeat([]byte{0xFF, 0xF8, 0x00, 0x7A, 0xA9}, 400)...)
	bad = append(bad, data[starts[4]:]...)
	d2, err := NewDecoder(bytes.NewReader(bad))
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeAll(t, d2, 4096); hashOf(got) != hashOf(all) {
		t.Fatalf("garbage between frames: %d samples, want %d, differ", len(got), len(all))
	}
}

func TestTruncated(t *testing.T) {
	data := readFile(t, "s16_stereo_seek.flac")
	d, _ := NewDecoder(bytes.NewReader(data))
	all := decodeAll(t, d, 4096)
	starts := frameStarts(t, data)
	for _, cut := range []int{starts[len(starts)-1] + 3, starts[len(starts)-1] + 100, len(data) - 1, starts[2], starts[2] + 7} {
		for _, seek := range []bool{true, false} {
			var r io.Reader = bytes.NewReader(data[:cut])
			if !seek {
				r = noSeek{r}
			}
			d2, err := NewDecoder(r)
			if err != nil {
				t.Fatal(err)
			}
			got := decodeAll(t, d2, 1000)
			// the frames before the cut are right, and the one that was cut is silence or missing
			whole := 0
			for _, s := range starts {
				if s < cut && (s == starts[len(starts)-1] && cut == len(data) || s != starts[len(starts)-1]) {
					whole++
				}
			}
			n := min(len(got), (whole-1)*1152*2)
			if n > 0 && hashOf(got[:n]) != hashOf(all[:n]) {
				t.Fatalf("cut at %d: the frames before it differ", cut)
			}
			if len(got) > len(all) {
				t.Fatalf("cut at %d: %d samples, more than %d", cut, len(got), len(all))
			}
		}
	}
	// header only, and less
	for _, n := range []int{0, 3, 4, 10, 8 + 34, 8 + 34 - 1} {
		if _, err := NewDecoder(bytes.NewReader(data[:n])); err == nil {
			if n < 8+34 {
				t.Fatalf("%d bytes: no error", n)
			}
		} else if !errors.Is(err, pcm.ErrFormat) {
			t.Fatalf("%d bytes: %v does not wrap ErrFormat", n, err)
		}
	}
}

// Handmade streams.

type stream struct {
	bytes.Buffer
	bps, ch, rate int
}

func newStream(bps, ch, rate int, total int64) *stream {
	s := &stream{bps: bps, ch: ch, rate: rate}
	s.WriteString("fLaC")
	s.Write([]byte{0x80, 0, 0, 34})
	var si [34]byte
	binary.BigEndian.PutUint16(si[0:], 16)
	binary.BigEndian.PutUint16(si[2:], 65535)
	binary.BigEndian.PutUint64(si[10:], uint64(rate)<<44|uint64(ch-1)<<41|uint64(bps-1)<<36|uint64(total))
	s.Write(si[:])
	return s
}

// frame writes a frame of n samples with the channel assignment assign (and the
// frame number num); body writes the subframes.
func (s *stream) frame(num, n, assign int, body func(w *bitWriter)) {
	b := []byte{0xFF, 0xF8, 7 << 4, byte(assign << 4)} // block size from 16 bits, the rate and depth of STREAMINFO
	b = putUTF8(b, uint64(num))
	b = append(b, byte((n-1)>>8), byte(n-1))
	b = append(b, crc8(b))
	var w bitWriter
	w.buf = b
	body(&w)
	w.align()
	b = w.buf
	c := crc16(b)
	s.Write(append(b, byte(c>>8), byte(c)))
}

func decodeFloats(t *testing.T, data []byte) ([]float32, error) {
	d, err := NewDecoder(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return decodeAll(t, d, 100), nil
}

func TestRiceEscape(t *testing.T) {
	// A fixed predictor of order 1 whose residual is in partitions, one of them escaped
	// with 5 bits per sample, one escaped with 0 bits (all zeros), and the others Rice coded.
	const n = 64
	s := newStream(16, 1, 44100, n)
	want := make([]int32, n)
	res := make([]int32, n)
	rng := rand.New(rand.NewSource(1))
	for i := 1; i < n; i++ {
		res[i] = int32(rng.Intn(31) - 15)
	}
	for i := 16; i < 32; i++ {
		res[i] = 0
	}
	want[0] = 1000
	for i := 1; i < n; i++ {
		want[i] = want[i-1] + res[i]
	}
	s.frame(0, n, 0, func(w *bitWriter) {
		w.write((8+1)<<1, 8) // fixed, order 1
		w.writeSigned(int64(want[0]), 16)
		w.write(0, 2) // method 0
		w.write(2, 4) // 4 partitions of 16
		for p := 0; p < 4; p++ {
			lo, hi := p*16, (p+1)*16
			if p == 0 {
				lo = 1
			}
			switch p {
			case 1: // escape, 0 bits
				w.write(15, 4)
				w.write(0, 5)
			case 2: // escape, 5 bits
				w.write(15, 4)
				w.write(5, 5)
				for _, r := range res[lo:hi] {
					w.writeSigned(int64(r), 5)
				}
			default:
				w.write(3, 4)
				for _, r := range res[lo:hi] {
					u := zigzag(r)
					w.unary(uint(u >> 3))
					w.write(uint64(u&7), 3)
				}
			}
		}
	})
	got, err := decodeFloats(t, s.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n {
		t.Fatalf("%d samples", len(got))
	}
	for i, v := range got {
		if v != float32(want[i])/32768 {
			t.Fatalf("sample %d: %v, want %v", i, v, float32(want[i])/32768)
		}
	}
	if err := Verify(bytes.NewReader(s.Bytes())); !errors.Is(err, ErrNoMD5) {
		t.Fatalf("Verify: %v", err)
	}
}

func TestExtremes32Bit(t *testing.T) {
	// 32-bit stereo in the three decorrelations, with verbatim subframes of 32 and 33 bits.
	left := []int64{math.MaxInt32, math.MinInt32, 0, -1, 123456789, math.MinInt32, math.MaxInt32, 1}
	right := []int64{math.MinInt32, math.MaxInt32, 0, 1, -987654321, math.MinInt32, math.MaxInt32, 0}
	n := len(left)
	for _, assign := range []int{1, 8, 9, 10} {
		s := newStream(32, 2, 96000, int64(n))
		s.frame(0, n, assign, func(w *bitWriter) {
			vals := func(bps int, f func(i int) int64) {
				w.write(1<<1, 8) // verbatim
				for i := 0; i < n; i++ {
					w.writeSigned(f(i), uint(bps))
				}
			}
			mid := func(i int) int64 { return (left[i] + right[i]) >> 1 }
			side := func(i int) int64 { return left[i] - right[i] }
			switch assign {
			case 1:
				vals(32, func(i int) int64 { return left[i] })
				vals(32, func(i int) int64 { return right[i] })
			case 8:
				vals(32, func(i int) int64 { return left[i] })
				vals(33, side)
			case 9:
				vals(33, side)
				vals(32, func(i int) int64 { return right[i] })
			case 10:
				vals(32, mid)
				vals(33, side)
			}
		})
		got, err := decodeFloats(t, s.Bytes())
		if err != nil || len(got) != 2*n {
			t.Fatalf("assign %d: %d samples, %v", assign, len(got), err)
		}
		for i := 0; i < n; i++ {
			if got[2*i] != float32(left[i])*(1.0/2147483648) || got[2*i+1] != float32(right[i])*(1.0/2147483648) {
				t.Fatalf("assign %d, sample %d: %v %v, want %v %v", assign, i, got[2*i], got[2*i+1], float32(left[i])/2147483648, float32(right[i])/2147483648)
			}
		}
	}
}

func TestInvalidFrames(t *testing.T) {
	// Each of these has a header that checks and a body that does not: silence.
	bodies := map[string]func(w *bitWriter){
		"padding bit":   func(w *bitWriter) { w.write(0x80, 8); w.write(0, 40) },
		"reserved type": func(w *bitWriter) { w.write(2<<1, 8); w.write(0, 40) },
		"wasted >= bps": func(w *bitWriter) { w.write(1, 8); w.unary(30); w.write(0, 40) },
		"lpc precision": func(w *bitWriter) { w.write((32+1)<<1, 8); w.write(0, 32); w.write(15, 4); w.write(0, 40) },
		"negative shift": func(w *bitWriter) {
			w.write((32+1)<<1, 8)
			w.write(0, 32)
			w.write(5, 4)
			w.write(31, 5)
			w.write(0, 40)
		},
		"reserved method": func(w *bitWriter) { w.write((8+1)<<1, 8); w.write(0, 16); w.write(2, 2); w.write(0, 40) },
		"partition order": func(w *bitWriter) { w.write((8+0)<<1, 8); w.write(0, 2); w.write(10, 4); w.write(0, 40) },
	}
	for name, body := range bodies {
		s := newStream(16, 1, 44100, 40)
		s.frame(0, 40, 0, body)
		s.frame(1, 40, 0, func(w *bitWriter) { w.write(0, 8); w.writeSigned(5, 16) })
		got, err := decodeFloats(t, s.Bytes())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got) != 80 {
			t.Fatalf("%s: %d samples", name, len(got))
		}
		for i, v := range got {
			want := float32(5) / 32768
			if i < 40 {
				want = 0
			}
			if v != want {
				t.Fatalf("%s: sample %d is %v, want %v", name, i, v, want)
			}
		}
		if err := Verify(bytes.NewReader(s.Bytes())); !errors.Is(err, pcm.ErrFormat) {
			t.Fatalf("%s: Verify: %v", name, err)
		}
	}
}

func TestHeaderErrors(t *testing.T) {
	good := readFile(t, "s16_stereo_5.flac")
	for name, b := range map[string][]byte{
		"empty":         nil,
		"not flac":      bytes.Repeat([]byte("RIFF"), 50),
		"no streaminfo": append(append([]byte("fLaC"), 0x84, 0, 0, 4), 1, 2, 3, 4),
		"bad size":      append([]byte("fLaC\x80\x00\x00\x10"), make([]byte, 16)...),
		"block 0":       append([]byte("fLaC\x80\x00\x00\x22"), make([]byte, 34)...),
		"type 127":      append(append([]byte("fLaC"), good[4:8+34]...), 0xFF, 0, 0, 0),
	} {
		_, err := NewDecoder(bytes.NewReader(b))
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		if !errors.Is(err, pcm.ErrFormat) && !errors.Is(err, pcm.ErrUnsupported) {
			t.Fatalf("%s: error %v wraps neither ErrFormat nor ErrUnsupported", name, err)
		}
	}
}

func TestHostileMetadata(t *testing.T) {
	// Blocks that say they have 16 MB in a file of a hundred bytes must not allocate that.
	good := readFile(t, "s16_stereo_5.flac")
	for _, typ := range []byte{1, 2, 3, 4, 5, 6, 100} {
		b := append([]byte("fLaC"), good[4:8+34]...)
		b[4] &^= 0x80
		b = append(b, typ|0x80, 0xFF, 0xFF, 0xFF)
		b = append(b, make([]byte, 100)...)
		if _, err := NewDecoder(bytes.NewReader(b)); err == nil {
			t.Fatalf("type %d: no error", typ)
		}
	}
}

func TestDecoderAllocs(t *testing.T) {
	for _, name := range []string{"s16_stereo_5.flac", "s24_stereo.flac", "ff_mid_side.flac", "s16_mono_b250.flac", "s24_51.flac"} {
		for _, seek := range []bool{true, false} {
			var r io.Reader = bytes.NewReader(readFile(t, name))
			if !seek {
				r = noSeek{r}
			}
			d, err := NewDecoder(r)
			if err != nil {
				t.Fatal(err)
			}
			buf := make([]float32, 300*d.Format().Channels)
			if a := testing.AllocsPerRun(5, func() { d.Read(buf) }); a != 0 {
				t.Fatalf("%s: Read allocates %v times", name, a)
			}
		}
	}
}

func TestMutations(t *testing.T) {
	// Random damage never panics, hangs or makes the decoder return more than it can have.
	names := []string{"s16_stereo_seek.flac", "s24_51.flac", "ff_mid_side.flac", "s16_mono_b250.flac", "s32_stereo.flac", "noise16.flac"}
	rounds := 150
	if testing.Short() {
		rounds = 25
	}
	rng := rand.New(rand.NewSource(99))
	for _, name := range names {
		orig := readFile(t, name)
		for i := 0; i < rounds; i++ {
			data := append([]byte(nil), orig...)
			for k := rng.Intn(8) + 1; k > 0; k-- {
				data[rng.Intn(len(data))] = byte(rng.Intn(256))
			}
			if rng.Intn(4) == 0 {
				data = data[:rng.Intn(len(data))]
			}
			for _, seek := range []bool{true, false} {
				var r io.Reader = bytes.NewReader(data)
				if !seek {
					r = noSeek{r}
				}
				d, err := NewDecoder(r)
				if err != nil {
					continue
				}
				readSome(d, len(data), seek)
			}
			Verify(bytes.NewReader(data))
		}
	}
}

// readSome reads what d gives, to a limit, and seeks.
func readSome(d pcm.Decoder, size int, seek bool) {
	ch := d.Format().Channels
	buf := make([]float32, 777*ch)
	total := 0
	for total < 1<<23 {
		n, err := d.Read(buf)
		total += n
		if err != nil || n == 0 {
			break
		}
	}
	d.Length()
	d.Tags()
	if seek {
		for _, f := range []int64{int64(size), 12345, 0, 1 << 33, 7} {
			d.SeekFrame(f)
			d.Read(buf)
		}
	}
}

func BenchmarkDecode(b *testing.B) {
	for _, name := range []string{"s16_stereo_5.flac", "s24_stereo.flac", "s24_51.flac"} {
		data := readFile(b, name)
		b.Run(name, func(b *testing.B) {
			d, _ := NewDecoder(bytes.NewReader(data))
			buf := make([]float32, 4096*d.Format().Channels)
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
	for _, fx := range fixtures(f) {
		f.Add(readFile(f, fx.name))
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
			readSome(d, len(data), seek)
		}
		Verify(bytes.NewReader(data))
	})
}

// withBlocks returns a file with more blocks of metadata before the frames.
func withBlocks(data []byte, blocks ...[]byte) []byte {
	out := append([]byte("fLaC\x00"), data[5:8+34]...)
	for _, b := range blocks {
		out = append(out, b...)
	}
	out = append(out, 0x81, 0, 0, 0) // the last one, of padding
	pos := 4
	for last := false; !last; {
		last = data[pos]&0x80 != 0
		pos += 4 + int(data[pos+1])<<16 | int(data[pos+2])<<8 | int(data[pos+3])
	}
	return append(out, data[pos:]...)
}

func block(typ byte, body []byte) []byte {
	return append([]byte{typ, byte(len(body) >> 16), byte(len(body) >> 8), byte(len(body))}, body...)
}

func pictureBlock(kind uint32, mime, image string) []byte {
	b := binary.BigEndian.AppendUint32(nil, kind)
	b = append(binary.BigEndian.AppendUint32(b, uint32(len(mime))), mime...)
	b = binary.BigEndian.AppendUint32(b, 0)
	b = append(b, make([]byte, 16)...)
	return block(6, append(binary.BigEndian.AppendUint32(b, uint32(len(image))), image...))
}

func commentBlock(comments ...string) []byte {
	b := binary.LittleEndian.AppendUint32(nil, 0)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(comments)))
	for _, c := range comments {
		b = append(binary.LittleEndian.AppendUint32(b, uint32(len(c))), c...)
	}
	return block(4, b)
}

func TestMoreTags(t *testing.T) {
	data := readFile(t, "s16_mono_b576.flac")
	for _, c := range []struct {
		name   string
		blocks [][]byte
		want   pcm.Tags
	}{
		// Many taggers give the only picture the type 0, "other".
		{"a picture of no type", [][]byte{pictureBlock(0, "image/png", "other")}, pcm.Tags{Cover: []byte("other")}},
		{"the front one is better", [][]byte{pictureBlock(4, "image/png", "back"), commentBlock("title=T"), pictureBlock(3, "image/png", "front"), pictureBlock(3, "image/png", "more")},
			pcm.Tags{Title: "T", Cover: []byte("front")}},
		{"a link", [][]byte{pictureBlock(3, "-->", "http://example.com")}, pcm.Tags{}},
		{"two artists", [][]byte{commentBlock("ARTIST=One", "ARTIST=Two", "TITLE= a ", "TITLE=b", "TRACKNUMBER=03/12")}, pcm.Tags{Title: "a", Artist: "One, Two", Track: 3}},
		{"not UTF-8, and a zero", [][]byte{commentBlock("TITLE=Canci\xf3n", "ALBUM=A\x00B")}, pcm.Tags{Title: "Canci\uFFFDn", Album: "A"}},
	} {
		d, err := NewDecoder(bytes.NewReader(withBlocks(data, c.blocks...)))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := d.Tags(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestNoPositions opens a stream without a total and whose frames do not say
// where they are: STREAMINFO has two sizes of block, and they count frames. The
// length is not known, and it still seeks.
func TestNoPositions(t *testing.T) {
	data := readFile(t, "s16_mono_b576.flac")
	d, err := NewDecoder(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	all := decodeAll(t, d, 4096)
	data = stripped(t, data, true)
	data[8], data[9] = 0, 16 // the smallest block
	if d, err = NewDecoder(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if d.Length() != -1 {
		t.Errorf("Length is %d", d.Length())
	}
	const at = 1000
	if err := d.SeekFrame(at); err != nil {
		t.Fatal(err)
	}
	if got := decodeAll(t, d, 777); hashOf(got) != hashOf(all[at:]) {
		t.Errorf("other samples after a seek, %d of %d", len(got), len(all)-at)
	}
}
