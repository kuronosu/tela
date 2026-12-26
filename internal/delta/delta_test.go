package delta

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// program returns bytes as a program's: words that repeat, with addresses that
// all move by shift, and then debug information, compressed.
func program(shift uint32, insert string) []byte {
	r := rand.New(rand.NewPCG(1, 2))
	words := make([][]byte, 300)
	for i := range words {
		words[i] = make([]byte, 3+r.IntN(12))
		for j := range words[i] {
			words[i][j] = byte(r.Uint32())
		}
	}
	gen := func(n int) (b []byte) {
		for i := range n {
			b = append(b, words[r.IntN(len(words))]...)
			b = binary.LittleEndian.AppendUint32(b, r.Uint32N(1<<22)+shift)
			if i == n/3 {
				b = append(b, insert...)
			}
		}
		return b
	}
	code := gen(20000)
	var debug bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&debug, zlib.BestSpeed)
	zw.Write(gen(20000))
	zw.Close()
	return append(append(code, debug.Bytes()...), "the end"...)
}

// blocks returns b as a squashfs image has it: in blocks, each compressed when
// that makes it smaller.
func blocks(b []byte) (out []byte) {
	out = append(out, "a header"...)
	for c := range slices.Chunk(b, 128<<10) {
		var buf bytes.Buffer
		zw, _ := zlib.NewWriterLevel(&buf, zlib.BestCompression)
		zw.Write(c)
		zw.Close()
		if buf.Len() < len(c) {
			c = buf.Bytes()
		}
		out = append(out, c...)
	}
	return append(out, "the tables"...)
}

type entry struct {
	name string
	data []byte
}

func zipOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if len(e.data) > 0 {
			w.Write(e.data)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// opened counts the files that apply has open.
var opened int

type counted struct{ io.Reader }

func (counted) Close() error { opened--; return nil }

// apply applies patch to the files (one named "" is a package that is one).
func apply(patch []byte, files map[string][]byte) ([]byte, error) {
	var out bytes.Buffer
	opened = 0
	err := Apply(&out, bytes.NewReader(patch), int64(len(patch)), &memory{}, func(name string) (io.ReadCloser, error) {
		b, ok := files[name]
		if !ok {
			return nil, errors.New("no file " + name)
		}
		opened++
		return counted{bytes.NewReader(b)}, nil
	})
	if opened != 0 {
		err = fmt.Errorf("%d files are still open, and %v", opened, err)
	}
	return out.Bytes(), err
}

func TestPatchFile(t *testing.T) {
	old, new := blocks(program(0, "")), blocks(program(4096, "a new function"))
	patch, err := Make(old, new, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(patch) > len(new)/4 {
		t.Errorf("the patch has %d bytes, and the package %d", len(patch), len(new))
	}
	got, err := apply(patch, map[string][]byte{"": old})
	if err != nil || !bytes.Equal(got, new) {
		t.Fatalf("the patch makes %d bytes, %v", len(got), err)
	}
	old[len(old)/2]++
	if got, err := apply(patch, map[string][]byte{"": old}); !errors.Is(err, ErrOld) || len(got) != 0 {
		t.Errorf("an altered package: %v, and %d bytes", err, len(got))
	}
	if _, err := apply(patch, map[string][]byte{"": old[:len(old)/2]}); !errors.Is(err, ErrOld) {
		t.Errorf("half a package: %v", err)
	}
}

func TestPatchFolder(t *testing.T) {
	exe, dll := program(0, ""), []byte(strings.Repeat("a library. ", 1000))
	old := zipOf(t, entry{"Notes/", nil}, entry{"Notes/notes.exe", exe}, entry{"Notes/lib/a.dll", dll})
	new := zipOf(t, entry{"Notes/", nil}, entry{"Notes/b.dll", dll}, entry{"Notes/notes.exe", program(64, "new")})
	patch, err := Make(old, new, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(patch) > len(new)/4 {
		t.Errorf("the patch has %d bytes, and the package %d", len(patch), len(new))
	}
	got, err := apply(patch, map[string][]byte{"notes.exe": exe, "lib/a.dll": dll})
	if err != nil || !bytes.Equal(got, new) {
		t.Fatalf("the patch makes %d bytes, %v", len(got), err)
	}
	for _, files := range []map[string][]byte{
		{"notes.exe": exe, "lib/a.dll": append([]byte("x"), dll...)},
		{"notes.exe": exe, "lib/a.dll": dll[1:]},
		{"notes.exe": exe},
	} {
		if got, err := apply(patch, files); err == nil || opened != 0 || len(got) != 0 {
			t.Errorf("other files: %v, and %d bytes", err, len(got))
		}
	}
}

// The steps of bytes that share nothing, everything or a little.
func TestDiff(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	random := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(r.IntN(3))
		}
		return b
	}
	pairs := [][2][]byte{{nil, nil}, {nil, []byte("new")}, {[]byte("old"), nil}, {random(9), random(9)}}
	for range 300 {
		old := random(r.IntN(400))
		new := random(r.IntN(100))
		for range r.IntN(6) { // pieces of the old one, with some changed
			if a := r.IntN(len(old) + 1); a < len(old) {
				piece := bytes.Clone(old[a : a+r.IntN(len(old)-a)+1])
				piece[r.IntN(len(piece))]++
				new = append(append(new, piece...), random(r.IntN(9))...)
			}
		}
		pairs = append(pairs, [2][]byte{old, new})
	}
	for _, p := range pairs {
		// Make applies what it makes.
		if _, err := Make(p[0], p[1], false); err != nil {
			t.Fatalf("%v -> %v: %v", p[0], p[1], err)
		}
	}
}

// deflated is a patch with the streams.
func deflated(streams ...[]byte) []byte {
	out := []byte(magic)
	var all []byte
	for _, s := range streams {
		var buf bytes.Buffer
		w, _ := flate.NewWriter(&buf, 9)
		w.Write(s)
		w.Close()
		out = binary.LittleEndian.AppendUint64(out, uint64(buf.Len()))
		all = append(all, buf.Bytes()...)
	}
	return append(out, all...)
}

func TestHostilePatches(t *testing.T) {
	old := []byte("the old content")
	sum := sha256.Sum256(old)
	head := func(edit func(*header)) []byte {
		h := header{Old: [][]part{{{Size: 15}}}, New: [][]part{{{Size: 5}}}, OldSize: 15, OldSHA256: hex.EncodeToString(sum[:])}
		edit(&h)
		b, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	good := head(func(*header) {})
	step := func(move int64, diffs, extras uint64) []byte {
		return binary.AppendUvarint(binary.AppendUvarint(binary.AppendVarint(nil, move), diffs), extras)
	}
	files := map[string][]byte{"": old}
	if got, err := apply(deflated(good, step(4, 3, 2), make([]byte, 3), []byte("er")), files); err != nil || string(got) != "older" {
		t.Fatalf("a good patch makes %q, %v", got, err)
	}
	whole := deflated(good, step(4, 3, 2), make([]byte, 3), []byte("er"))
	for name, patch := range map[string][]byte{
		"nothing":             nil,
		"another magic":       append([]byte("BSDIFF40"), whole[8:]...),
		"cut short":           whole[:len(whole)-3],
		"a huge stream":       append(binary.LittleEndian.AppendUint64([]byte(magic), 1<<63+5), whole[16:]...),
		"no steps":            deflated(good, nil, nil, nil),
		"a step before":       deflated(good, step(-1, 3, 2), make([]byte, 3), []byte("er")),
		"a step past the end": deflated(good, step(13, 3, 2), make([]byte, 3), []byte("er")),
		"a huge step":         deflated(good, step(0, 1<<63, 2), make([]byte, 3), []byte("er")),
		"an empty step":       deflated(good, step(0, 0, 0), nil, nil),
		"no differences":      deflated(good, step(4, 3, 2), nil, []byte("er")),
		"a long header":       deflated(make([]byte, maxHeader+1), nil, nil, nil),
		"huge sizes":          deflated(head(func(h *header) { h.New[0] = []part{{Size: 1 << 62}, {Size: 1 << 62}} }), nil, nil, nil),
		"a negative size":     deflated(head(func(h *header) { h.New[0][0].Size = -5 }), nil, nil, nil),
		"many layers":         deflated(head(func(h *header) { h.New = slices.Repeat(h.New, 9) }), nil, nil, nil),
		"no layers":           deflated(head(func(h *header) { h.New = nil }), nil, nil, nil),
		"another pack":        deflated(head(func(h *header) { h.New[0][0].Pack = "lzma" }), step(4, 3, 2), make([]byte, 3), []byte("er")),
		"another level":       deflated(head(func(h *header) { h.New[0][0] = part{Pack: "zlib", Level: 99, Size: 5} }), step(4, 3, 2), make([]byte, 3), []byte("er")),
		"another old size":    deflated(head(func(h *header) { h.OldSize = 5 }), step(4, 3, 2), make([]byte, 3), []byte("er")),
		"a longer old file":   deflated(head(func(h *header) { h.Old[0][0].Size, h.OldSize = 5, 5 }), step(0, 3, 2), make([]byte, 3), []byte("er")),
	} {
		if got, err := apply(patch, files); err == nil || opened != 0 {
			t.Errorf("%s makes %q, %v", name, got, err)
		}
	}
}
