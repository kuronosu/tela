// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// TestIMDCT is ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.

package vorbis

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"testing"

	"github.com/kuronosu/tela/internal/audio/ogg"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// The tests of whole files are in package ogg, codecs_test.go.

func TestIMDCT(t *testing.T) {
	for _, size := range []int{64, 256, 2048} {
		n := size / 2
		in := make([]float32, n)
		for i := range in {
			in[i] = rand.Float32()*2 - 1
		}
		want := make([]float64, size)
		for i := range want {
			for k, s := range in {
				want[i] += float64(s) * math.Cos(math.Pi/float64(n)*(float64(i)+.5+float64(n)/2)*(float64(k)+.5))
			}
		}
		var lookup imdctLookup
		generateIMDCTLookup(size, &lookup)
		out := make([]float32, size)
		imdct(&lookup, in, out)
		for i := range out {
			if math.Abs(float64(out[i])-want[i]) > 1e-5*math.Sqrt(float64(n))*4 {
				t.Fatalf("%d: sample %d is %g, want %g", size, i, out[i], want[i])
			}
		}
	}
}

func TestLookup1Values(t *testing.T) {
	for _, c := range []struct{ entries, dim, want int }{
		{1, 1, 1}, {6561, 8, 3}, {6560, 8, 2}, {125, 3, 5}, {124, 3, 4}, {7, 1, 7}, {2, 65535, 1}, {1 << 18, 18, 2},
	} {
		if got := lookup1Values(c.entries, c.dim); got != c.want {
			t.Errorf("%d entries of %d: %d, want %d", c.entries, c.dim, got, c.want)
		}
	}
}

func TestHuffman(t *testing.T) {
	// The example of Vorbis I, 3.2.1.
	var h huffmanCode
	if !h.build([]uint8{2, 4, 4, 4, 4, 2, 3, 3}) {
		t.Fatal("the code is not valid")
	}
	for entry, code := range []string{"00", "0100", "0101", "0110", "0111", "10", "110", "111"} {
		w := new(bitWriter)
		for _, b := range code {
			w.write(uint32(b-'0'), 1)
		}
		r := &bitReader{data: w.out}
		if got := h.lookup(r); got != entry || r.eof || r.left() != 8-len(code) {
			t.Errorf("%s is %d, want %d; %d bits left", code, got, entry, r.left())
		}
	}
	if new(huffmanCode).build([]uint8{1, 1, 1}) {
		t.Error("three codewords of one bit")
	}
	// Codewords longer than the table, of every length.
	lengths := []uint8{}
	for n := uint8(1); n <= 32; n++ {
		lengths = append(lengths, n)
	}
	h = huffmanCode{}
	if !h.build(append(lengths, 32)) {
		t.Fatal("the long code is not valid")
	}
	for n := range 32 {
		w := new(bitWriter)
		w.write(1<<n-1, uint(n)) // n ones and a zero
		w.write(0, 1)
		if got := h.lookup(&bitReader{data: w.out}); got != n {
			t.Errorf("%d ones: %d", n, got)
		}
	}
	// A packet that ends inside a codeword.
	r := &bitReader{data: []byte{0xff}}
	if h.lookup(r); !r.eof {
		t.Error("no end")
	}
	// A code of one entry, and one with codewords that mean nothing.
	h = huffmanCode{}
	if !h.build([]uint8{0, 0, 1, 0}) || h.lookup(&bitReader{data: []byte{0}}) != 2 || h.lookup(&bitReader{data: []byte{1}}) != 2 {
		t.Error("a code of one entry")
	}
	h = huffmanCode{}
	r = &bitReader{data: []byte{0xff, 0xff}}
	if h.build([]uint8{12, 12}); h.lookup(r) != 0 || !r.eof {
		t.Error("a codeword that is not there")
	}
}

// spy keeps the headers of a stream.
type spy struct {
	stream
	headers [3][]byte
}

func (s *spy) Header(i int, packet []byte) (bool, error) {
	s.headers[i] = bytes.Clone(packet)
	return s.stream.Header(i, packet)
}

// headers returns the three headers of a file of testdata.
func headers(t testing.TB) [3][]byte {
	data, err := os.ReadFile("testdata/music.ogg")
	if err != nil {
		t.Fatal(err)
	}
	var s spy
	if _, err := ogg.NewDecoder(bytes.NewReader(data), &s); err != nil {
		t.Fatal(err)
	}
	return s.headers
}

// The headers ask for what cannot be, or for gigabytes.
func TestHostileHeaders(t *testing.T) {
	h := headers(t)
	open := func(i int, packet []byte) error {
		s := new(stream)
		for k := range 3 {
			p := h[k]
			if k == i {
				p = packet
			}
			if _, err := s.Header(k, p); err != nil {
				return err
			}
		}
		return nil
	}
	if err := open(0, h[0]); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(b []byte){
		"version":     func(b []byte) { b[7] = 1 },
		"no channels": func(b []byte) { b[11] = 0 },
		"no rate":     func(b []byte) { clear(b[12:16]) },
		"block sizes": func(b []byte) { b[28] = 0x8b },
		"small block": func(b []byte) { b[28] = 0xb5 },
		"large block": func(b []byte) { b[28] = 0xe8 },
		"framing":     func(b []byte) { b[29] = 0 },
	} {
		b := bytes.Clone(h[0])
		change(b)
		if err := open(0, b); !errors.Is(err, pcm.ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b := bytes.Clone(h[0])
	b[11] = 255
	if err := open(0, b); !errors.Is(err, pcm.ErrUnsupported) {
		t.Errorf("255 channels: %v", err)
	}

	setup := func(f func(w *bitWriter)) []byte {
		w := &bitWriter{out: []byte("\x05vorbis"), bits: 7 * 8}
		w.write(0, 8)
		w.write(codebookPattern, 24)
		f(w)
		w.write(0, 8*64)
		return w.out
	}
	ordered := func(entries, dim, bits uint32) func(w *bitWriter) {
		return func(w *bitWriter) {
			w.write(dim, 16)
			w.write(entries, 24)
			w.write(1, 1)
			w.write(bits-1, 5)
			w.write(entries, ilog(int(entries)))
			w.write(1, 4) // lookup type 1
		}
	}
	for name, c := range map[string]struct {
		setup []byte
		want  error
	}{
		"no entries":    {setup(func(w *bitWriter) { w.write(1, 16); w.write(0, 24) }), pcm.ErrFormat},
		"no dimensions": {setup(ordered(4, 0, 2)), pcm.ErrFormat},
		"16M entries":   {setup(func(w *bitWriter) { w.write(1, 16); w.write(1<<24-1, 24) }), pcm.ErrUnsupported},
		"2G values":     {setup(ordered(1<<15, 65535, 15)), pcm.ErrUnsupported},
		// 2^17 by 2^15, 0 in 32 bits.
		"4G values":      {setup(ordered(1<<17, 1<<15, 17)), pcm.ErrUnsupported},
		"too many codes": {setup(ordered(5, 1, 2)), pcm.ErrFormat},
		"empty":          {[]byte("\x05vorbis"), pcm.ErrFormat},
		"cut":            {h[2][:1000], pcm.ErrFormat},
	} {
		if err := open(2, c.setup); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// TestManyCodebooks opens a setup of 3 KB with 256 books of 2^18 entries and no
// values, whose codes took 2 GB.
func TestManyCodebooks(t *testing.T) {
	h := headers(t)
	w := &bitWriter{out: []byte("\x05vorbis"), bits: 7 * 8}
	w.write(255, 8)
	for range 256 {
		w.write(codebookPattern, 24)
		w.write(1, 16)
		w.write(1<<18, 24)
		w.write(1, 1)
		w.write(17, 5)
		w.write(1<<18, 19)
		w.write(0, 4)
	}
	s := new(stream)
	var err error
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i, p := range [][]byte{h[0], h[1], w.out} {
		_, err = s.Header(i, p)
	}
	runtime.ReadMemStats(&after)
	if !errors.Is(err, pcm.ErrUnsupported) {
		t.Error(err)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 128<<20 {
		t.Errorf("took %d MB", used>>20)
	}
}

// FuzzPackets decodes what is left after a setup, whole, as packets with
// the length before each.
func FuzzPackets(f *testing.F) {
	h := headers(f)
	f.Add(uint8(2), uint8(0xb8), h[2], bytes.Repeat([]byte{40, 2, 0x55, 0xaa, 0x12, 0x34, 0, 0xff}, 40))
	for i := range synthetics {
		var audio []byte
		p := synthetics[i].packets()
		for _, p := range p[3:13] {
			audio = append(append(audio, 200), p[:200]...)
		}
		f.Add(uint8(synthetics[i].channels), uint8(0xa8), p[2], audio)
	}
	f.Fuzz(func(t *testing.T, channels, blocks uint8, setup, audio []byte) {
		s := new(stream)
		head := []byte("\x01vorbis\x00\x00\x00\x00")
		head = append(head, channels%9)
		head = binary.LittleEndian.AppendUint32(head, 48000)
		head = append(append(head, make([]byte, 12)...), blocks, 1)
		for i, p := range [][]byte{head, []byte("\x03vorbis"), setup} {
			if _, err := s.Header(i, p); err != nil {
				return
			}
		}
		info := s.Info()
		dst := make([]float32, info.MaxFrames*info.Format.Channels)
		prev, total := 0, 0
		for len(audio) > 0 && total < 1<<17 {
			n := min(int(audio[0]), len(audio)-1)
			p := audio[1 : 1+n]
			audio = audio[1+n:]
			var frames int
			if frames, prev = s.Duration(p, prev); frames > info.MaxFrames {
				t.Fatalf("a packet of %d frames", frames)
			}
			out := dst[:frames*info.Format.Channels]
			s.Decode(out, p)
			for i, v := range out {
				if v-v != 0 {
					t.Fatalf("sample %d is %v", i, v)
				}
			}
			total += info.MaxFrames
		}
	})
}
