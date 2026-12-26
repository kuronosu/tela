package delta

import (
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"index/suffixarray"
	"io"
	"slices"
	"strings"
)

// Make returns the patch that makes newPackage from oldPackage, which it has
// applied once. unpacked says that they are zips, and that the old one is
// installed as its files; without it, the old one is installed as it is, such as
// an AppImage.
//
// It holds both, uncompressed, and an index of four times the old one.
func Make(oldPackage, newPackage []byte, unpacked bool) ([]byte, error) {
	var h header
	var old, new []byte
	var parts []part
	open := func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(oldPackage)), nil }
	if unpacked {
		zr, err := zip.NewReader(bytes.NewReader(oldPackage), int64(len(oldPackage)))
		if err != nil {
			return nil, err
		}
		var top string
		if top, h.Files, old, err = zipContents(oldPackage); err != nil {
			return nil, err
		}
		open = func(name string) (io.ReadCloser, error) { return zr.Open(top + name) }
		if parts, new, err = zipParts(newPackage); err != nil {
			return nil, err
		}
		h.New = append(h.New, parts)
	} else {
		parts, old = zlibParts(oldPackage)
		h.Old = append(h.Old, parts)
		parts, new = zlibParts(newPackage)
		h.New = append(h.New, parts)
	}
	// What is in the files, such as the debug information of a Go program.
	inOld, from := zlibParts(old)
	inNew, to := zlibParts(new)
	h.Old, h.New = append(h.Old, inOld), append(h.New, inNew)
	if len(from) > maxContent || len(to) > maxContent {
		return nil, fmt.Errorf("a package of more than %d bytes", maxContent)
	}
	sum := sha256.Sum256(from)
	h.OldSize, h.OldSHA256 = int64(len(from)), hex.EncodeToString(sum[:])

	var streams [4]bytes.Buffer
	var ws [4]*flate.Writer
	for i := range ws {
		ws[i], _ = flate.NewWriter(&streams[i], flate.BestCompression)
	}
	if err := json.NewEncoder(ws[0]).Encode(h); err != nil {
		return nil, err
	}
	last := 0
	diff(from, to, func(at, pos, diffs, extras int) {
		c := binary.AppendVarint(nil, int64(pos-last))
		c = binary.AppendUvarint(c, uint64(diffs))
		c = binary.AppendUvarint(c, uint64(extras))
		ws[1].Write(c)
		last = pos + diffs
		d := bytes.Clone(to[at : at+diffs])
		for i := range d {
			d[i] -= from[pos+i]
		}
		ws[2].Write(d)
		ws[3].Write(to[at+diffs : at+diffs+extras])
	})
	out := []byte(magic)
	for i := range ws {
		ws[i].Close() // to a buffer
		out = binary.LittleEndian.AppendUint64(out, uint64(streams[i].Len()))
	}
	for i := range streams {
		out = append(out, streams[i].Bytes()...)
	}

	check := &comparer{want: newPackage}
	err := Apply(check, bytes.NewReader(out), int64(len(out)), &memory{}, open)
	if err == nil && len(check.want) > 0 {
		err = errors.New("it makes less than the package")
	}
	if err != nil {
		return nil, fmt.Errorf("checking the patch: %w", err)
	}
	return out, nil
}

// memory is a file in memory for Apply.
type memory struct{ bytes.Buffer }

func (m *memory) ReadAt(b []byte, at int64) (int, error) {
	return bytes.NewReader(m.Bytes()).ReadAt(b, at)
}

// diff calls emit with the steps that make the bytes new from old: the diffs
// bytes from at are near those of old from pos, and the extras after them are
// new.
//
// It is bsdiff's: a match is taken for a new alignment of the two when it is
// more than 8 bytes better than the last one, which goes on through what
// differs; and both are then extended while most of the bytes are equal.
func diff(old, new []byte, emit func(at, pos, diffs, extras int)) {
	index := suffixarray.New(old)
	// The current alignment: new[at] goes with old[pos].
	at, pos := 0, 0
	// forward returns how far from at, up to end, it holds.
	forward := func(end int) (n int) {
		best, s := 0, 0
		for i := at; i < end && i+pos-at < len(old); i++ {
			if old[i+pos-at] == new[i] {
				s++
			} else {
				s--
			}
			if s > best {
				best, n = s, i+1-at
			}
		}
		return n
	}
	for scan := 0; scan < len(new); {
		shift := pos - at
		same := func(i int) bool { return i+shift >= 0 && i+shift < len(old) && old[i+shift] == new[i] }
		run := 0
		for scan+run < len(new) && same(scan+run) {
			run++
		}
		m, n := match(index, new[scan:], run+9)
		score := 0
		for i := scan; i < scan+n; i++ {
			if same(i) {
				score++
			}
		}
		if n <= score+8 {
			scan += max(run, 1)
			continue
		}

		fwd := forward(scan)
		back, best := 0, 0
		for i, s := 1, 0; i <= scan-at && i <= m; i++ {
			if old[m-i] == new[scan-i] {
				s++
			} else {
				s--
			}
			if s > best {
				best, back = s, i
			}
		}
		// Where both cover the same bytes, each takes those that it has more
		// of.
		if over := at + fwd - (scan - back); over > 0 {
			split, s, best := 0, 0, 0
			for i := range over {
				j := scan - back + i
				if same(j) {
					s++
				}
				if old[m-back+i] == new[j] {
					s--
				}
				if s > best {
					best, split = s, i+1
				}
			}
			fwd += split - over
			back -= split
		}
		end := scan - back
		if end > at {
			emit(at, pos, fwd, end-at-fwd)
		}
		at, pos = end, m-back
		scan += n
	}
	if at < len(new) {
		n := forward(len(new))
		emit(at, pos, n, len(new)-at-n)
	}
}

// match returns the longest match of the start of b in the index and its length,
// 0 when there is none of least bytes.
func match(index *suffixarray.Index, b []byte, least int) (pos, n int) {
	find := func(n int) bool {
		if n > len(b) {
			return false
		}
		if at := index.Lookup(b[:n], 1); len(at) > 0 {
			pos = at[0]
			return true
		}
		return false
	}
	if !find(least) {
		return 0, 0
	}
	old := index.Bytes()
	for {
		// The match itself may be longer; past it, another one may.
		n = least
		for n < len(b) && pos+n < len(old) && old[pos+n] == b[n] {
			n++
		}
		if !find(n + 1) {
			return pos, n
		}
		least = n + 1
	}
}

// zlibParts returns the parts of a file that has zlib streams, such as the
// blocks of a squashfs image, and its content.
func zlibParts(file []byte) (parts []part, content []byte) {
	var raw int64
	for i := 0; i < len(file); {
		if s, n, level := zlibAt(file[i:]); n > 0 {
			parts = addRaw(parts, raw)
			raw = 0
			parts = append(parts, part{Pack: "zlib", Level: level, Size: int64(len(s)), Packed: int64(n)})
			content = append(content, s...)
			i += n
			continue
		}
		content = append(content, file[i])
		raw++
		i++
	}
	return addRaw(parts, raw), content
}

func addRaw(parts []part, n int64) []part {
	if n == 0 {
		return parts
	}
	return append(parts, part{Size: n})
}

// zlibAt returns the content of the zlib stream that b starts with, its length
// in b and its level; 0 when there is none, or none that compress/flate writes.
func zlibAt(b []byte) (content []byte, n, level int) {
	if len(b) < 2 || b[0] != 0x78 || b[1] != 0x01 && b[1] != 0x9c && b[1] != 0xda {
		return nil, 0, 0
	}
	r := bytes.NewReader(b) // an io.ByteReader: nothing past the stream is read
	zr, err := zlib.NewReader(r)
	if err != nil {
		return nil, 0, 0
	}
	content, err = io.ReadAll(io.LimitReader(zr, maxContent+1))
	if err != nil || len(content) > maxContent {
		return nil, 0, 0
	}
	n = len(b) - r.Len()
	if level = levelOf("zlib", content, b[:n]); level < 0 {
		return nil, 0, 0
	}
	return content, n, level
}

// levelOf returns the level at which content is compressed to packed, -1 when
// none of those in use does.
func levelOf(kind string, content, packed []byte) int {
	for _, level := range []int{9, 5, 6, 1} { // squashfs's, archive/zip's, the default, the Go linker's
		c := &comparer{want: packed}
		err := pack(c, bytes.NewReader(content), []part{{Pack: kind, Level: level, Size: int64(len(content))}})
		if err == nil && len(c.want) == 0 {
			return level
		}
	}
	return -1
}

// comparer is a writer that fails at the first byte that is not that of want.
type comparer struct{ want []byte }

func (c *comparer) Write(b []byte) (int, error) {
	if !bytes.HasPrefix(c.want, b) {
		return 0, errors.New("not the same")
	}
	c.want = c.want[len(b):]
	return len(b), nil
}

// zipParts returns the parts of a zip and its content.
func zipParts(file []byte) (parts []part, content []byte, err error) {
	files, err := zipFiles(file)
	if err != nil {
		return nil, nil, err
	}
	done := int64(0)
	for _, f := range files {
		at, err := f.DataOffset()
		if err != nil {
			return nil, nil, err
		}
		if f.Method != zip.Deflate || at < done {
			continue
		}
		data, err := readZip(f)
		if err != nil {
			return nil, nil, err
		}
		end := at + int64(f.CompressedSize64)
		level := levelOf("deflate", data, file[at:end])
		if level < 0 {
			continue
		}
		parts = append(addRaw(parts, at-done), part{Pack: "deflate", Level: level, Size: int64(len(data)), Packed: end - at})
		content = append(append(content, file[done:at]...), data...)
		done = end
	}
	return addRaw(parts, int64(len(file))-done), append(content, file[done:]...), nil
}

// zipContents returns the folder that all the files of a zip are in, with its
// slash ("" when there is none), their paths in it, and their contents one after
// the other.
func zipContents(file []byte) (top string, names []string, content []byte, err error) {
	files, err := zipFiles(file)
	if err != nil {
		return "", nil, nil, err
	}
	for i, f := range files {
		dir, _, in := strings.Cut(f.Name, "/")
		if dir += "/"; !in || i > 0 && dir != top {
			top = ""
			break
		}
		top = dir
	}
	for _, f := range files {
		if !f.Mode().IsRegular() {
			continue
		}
		data, err := readZip(f)
		if err != nil {
			return "", nil, nil, err
		}
		names, content = append(names, f.Name[len(top):]), append(content, data...)
	}
	if len(names) == 0 {
		return "", nil, nil, errors.New("a zip without files")
	}
	return top, names, content, nil
}

// zipFiles returns the entries of a zip in the order they are in it.
func zipFiles(file []byte) ([]*zip.File, error) {
	zr, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, err
	}
	at := func(f *zip.File) int64 { o, _ := f.DataOffset(); return o }
	slices.SortStableFunc(zr.File, func(a, b *zip.File) int { return cmp.Compare(at(a), at(b)) })
	return zr.File, nil
}

func readZip(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, maxContent+1))
	if err == nil && len(b) > maxContent {
		err = fmt.Errorf("%s has more than %d bytes", f.Name, maxContent)
	}
	return b, err
}
