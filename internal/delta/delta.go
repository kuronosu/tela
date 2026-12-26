// Package delta makes and applies the patches of updates (ADR-434): what turns
// the package of one version of an app into the next one's.
//
// The two are compared as the bytes they hold uncompressed: in a compressed
// file, one byte that changes changes all those after it. That goes for the
// package and for what a program in it has compressed, as its debug information.
// A patch is bsdiff's
// (Colin Percival, "Naive differences of executable code"): stretches of the old
// bytes with the differences to add to them, few and alike when only addresses
// moved, and new bytes between them. What comes out is compressed again as it
// was, to the same bytes: so the compress/flate of the program that applies the
// patch has to write what that of the one that made it did. Make checks its own;
// another version of Go may write something else, which the hash of the result
// tells.
//
// Apply holds a few hundred kilobytes, and the old bytes in a file.
package delta

import (
	"bufio"
	"compress/flate"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Kind is the name of these patches in a manifest.
const Kind = "tela-bsdiff-1"

const (
	magic = "TELADLT1"
	// maxContent bounds the uncompressed bytes of a package, and maxHeader
	// those of a patch's header.
	maxContent = 1 << 30
	maxHeader  = 4 << 20
)

// ErrOld is the error of Apply for an old content that is not the one that the
// patch was made from.
var ErrOld = errors.New("the installed files are not those that the patch was made from")

// A patch is magic, the lengths of its four streams as little-endian uint64s,
// and the streams, deflated: the header in JSON, and those that a differ makes.
type header struct {
	// Files are the files of the old package, which is what they hold one
	// after the other; none when it is one file.
	Files []string `json:"files,omitempty"`
	// Old and New are how the packages are packed: each layer is of what the
	// one before it has unpacked. The last one's is the content.
	Old [][]part `json:"old"`
	New [][]part `json:"new"`
	// OldSize and OldSHA256 are those of the old content.
	OldSize   int64  `json:"oldSize"`
	OldSHA256 string `json:"oldSha256"`
}

// part is a stretch of a layer.
type part struct {
	// Pack is how it is compressed: "" (not at all), "deflate" or "zlib",
	// with compress/flate's level.
	Pack  string `json:"z,omitempty"`
	Level int    `json:"l,omitempty"`
	// Size is its length uncompressed, and Packed compressed.
	Size   int64 `json:"n"`
	Packed int64 `json:"p,omitempty"`
}

// contentSize returns the length of the content that has these layers, whose
// sizes it checks.
func contentSize(layers [][]part) (size int64, err error) {
	if len(layers) == 0 || len(layers) > 4 {
		return 0, errors.New("the patch has no layers, or too many")
	}
	for _, parts := range layers {
		size = 0
		for _, p := range parts {
			if p.Size < 0 || p.Packed < 0 || p.Size > maxContent-size {
				return 0, errors.New("the patch has sizes out of bounds")
			}
			size += p.Size
		}
	}
	return size, nil
}

// Apply writes to dst the new package that patch, size bytes long, makes from
// the old one. open opens a file of the old one by its slash-separated path in
// the unpacked package, or the package itself for "". The old content is written
// to tmp, an empty file, and read from it.
//
// The patch is not trusted with anything but time, the space of tmp, which is a
// gigabyte at most, and what dst takes: the caller checks what comes out.
func Apply(dst io.Writer, patch io.ReaderAt, size int64, tmp interface {
	io.Writer
	io.ReaderAt
}, open func(name string) (io.ReadCloser, error)) error {
	var fixed [len(magic) + 4*8]byte
	if _, err := patch.ReadAt(fixed[:], 0); err != nil || string(fixed[:len(magic)]) != magic {
		return errors.New("not a patch")
	}
	var streams [4]*bufio.Reader
	at := int64(len(fixed))
	for i := range streams {
		n := binary.LittleEndian.Uint64(fixed[len(magic)+8*i:])
		if n > uint64(size-at) {
			return errors.New("the patch is cut short")
		}
		streams[i] = bufio.NewReader(flate.NewReader(bufio.NewReader(io.NewSectionReader(patch, at, int64(n)))))
		at += int64(n)
	}
	data, err := io.ReadAll(io.LimitReader(streams[0], maxHeader+1))
	if err != nil {
		return fmt.Errorf("the patch's header: %w", err)
	}
	if len(data) > maxHeader {
		return errors.New("the patch's header is too long")
	}
	var h header
	if err := json.Unmarshal(data, &h); err != nil {
		return fmt.Errorf("the patch's header: %w", err)
	}
	if n, err := contentSize(h.Old); err != nil || n != h.OldSize {
		return errors.Join(errors.New("the patch's old content"), err)
	}
	newSize, err := contentSize(h.New)
	if err != nil {
		return err
	}
	if err := h.readOld(tmp, open); err != nil {
		return err
	}
	content := &patcher{old: tmp, oldSize: h.OldSize, left: newSize, control: streams[1], diff: streams[2], extra: streams[3]}
	return packLayers(dst, content, h.New)
}

// packLayers writes the content r to dst, packed as the layers say.
func packLayers(dst io.Writer, r io.Reader, layers [][]part) error {
	last := len(layers) - 1
	if last == 0 {
		return pack(dst, r, layers[0])
	}
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		pw.CloseWithError(pack(pw, r, layers[last]))
		close(done)
	}()
	err := packLayers(dst, pr, layers[:last])
	pr.CloseWithError(io.ErrClosedPipe)
	<-done
	return err
}

// readOld writes the old content to w and checks it.
func (h *header) readOld(w io.Writer, open func(string) (io.ReadCloser, error)) error {
	names := h.Files
	if len(names) == 0 {
		names = []string{""}
	}
	in := &files{names: names, open: open}
	defer in.Close() // nothing reads the last one to its end
	var r io.Reader = in
	for _, parts := range h.Old {
		r = &unpacker{r: bufio.NewReaderSize(r, 64<<10), parts: parts}
	}
	sum := sha256.New()
	// Its sizes bound what it gives.
	if _, err := io.Copy(io.MultiWriter(w, sum), r); err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != h.OldSHA256 {
		return ErrOld
	}
	return nil
}

// files reads files one after the other.
type files struct {
	names []string
	open  func(string) (io.ReadCloser, error)
	f     io.ReadCloser
}

func (f *files) Read(b []byte) (int, error) {
	for {
		if f.f == nil {
			if len(f.names) == 0 {
				return 0, io.EOF
			}
			r, err := f.open(f.names[0])
			if err != nil {
				return 0, err
			}
			f.f, f.names = r, f.names[1:]
		}
		n, err := f.f.Read(b)
		if err != nil {
			f.f.Close()
			f.f = nil
		}
		if err == io.EOF {
			err = nil // of this file
		}
		if n > 0 || err != nil {
			return n, err
		}
	}
}

// Close closes the file that is open.
func (f *files) Close() error {
	if f.f == nil {
		return nil
	}
	return f.f.Close()
}

// unpacker reads what is packed in r as parts say.
type unpacker struct {
	r     *bufio.Reader
	parts []part
	part  io.Reader         // the current one, nil before it
	in    *io.LimitedReader // its bytes in r, when it is compressed
	left  int64             // of what it gives
}

func (u *unpacker) Read(b []byte) (int, error) {
	for u.part == nil || u.left == 0 {
		if u.in != nil { // a stream's end, or what an altered one has left
			if _, err := io.Copy(io.Discard, u.in); err != nil {
				return 0, err
			}
			u.in = nil
		}
		if len(u.parts) == 0 {
			return 0, io.EOF
		}
		p := u.parts[0]
		u.parts, u.left = u.parts[1:], p.Size
		if p.Pack == "" {
			u.part = u.r
			continue
		}
		u.in = &io.LimitedReader{R: u.r, N: p.Packed}
		switch p.Pack {
		case "deflate":
			u.part = flate.NewReader(u.in)
		case "zlib":
			r, err := zlib.NewReader(u.in)
			if err != nil {
				return 0, fmt.Errorf("%w (%v)", ErrOld, err)
			}
			u.part = r
		default:
			return 0, fmt.Errorf("the patch has parts of a kind %q", p.Pack)
		}
	}
	n, err := u.part.Read(b[:min(int64(len(b)), u.left)])
	u.left -= int64(n)
	if err != nil && (err != io.EOF || u.left > 0) {
		return n, fmt.Errorf("%w (%v)", ErrOld, err)
	}
	return n, nil
}

// pack writes the content r to dst, packed as parts say.
func pack(dst io.Writer, r io.Reader, parts []part) error {
	writers := map[part]packer{} // by kind and level
	for _, p := range parts {
		if p.Pack == "" {
			if _, err := io.CopyN(dst, r, p.Size); err != nil {
				return err
			}
			continue
		}
		kind := part{Pack: p.Pack, Level: p.Level}
		w := writers[kind]
		if w == nil {
			var err error
			switch p.Pack {
			case "deflate":
				w, err = flate.NewWriter(dst, p.Level)
			case "zlib":
				w, err = zlib.NewWriterLevel(dst, p.Level)
			default:
				err = fmt.Errorf("the patch has parts of a kind %q", p.Pack)
			}
			if err != nil {
				return err
			}
			writers[kind] = w
		} else {
			w.Reset(dst)
		}
		if _, err := io.CopyN(w, r, p.Size); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
	}
	return nil
}

type packer interface {
	io.WriteCloser
	Reset(io.Writer)
}

// patcher reads the new content. Its control stream has, for each step, by how
// much it moves in the old content, how many bytes are then the old ones from
// there plus those of diff, and how many come from extra after them.
type patcher struct {
	old     io.ReaderAt
	oldSize int64
	left    int64 // of the new content

	control, diff, extra *bufio.Reader

	pos           int64 // in old
	diffs, extras int64 // left of the step
	buf           []byte
}

func (p *patcher) Read(b []byte) (int, error) {
	b = b[:min(int64(len(b)), p.left)]
	if len(b) == 0 {
		return 0, io.EOF
	}
	n := 0
	for n < len(b) {
		if p.diffs == 0 && p.extras == 0 {
			if err := p.step(); err != nil {
				return n, err
			}
		}
		if p.diffs > 0 {
			d := b[n:][:min(int64(len(b)-n), p.diffs)]
			if cap(p.buf) < len(d) {
				p.buf = make([]byte, len(b))
			}
			olds := p.buf[:len(d)]
			if _, err := p.old.ReadAt(olds, p.pos); err != nil {
				return n, noEOF(err)
			}
			if _, err := io.ReadFull(p.diff, d); err != nil {
				return n, noEOF(err)
			}
			for i, o := range olds {
				d[i] += o
			}
			p.diffs -= int64(len(d))
			p.pos += int64(len(d))
			n += len(d)
			continue
		}
		e := b[n:][:min(int64(len(b)-n), p.extras)]
		if _, err := io.ReadFull(p.extra, e); err != nil {
			return n, noEOF(err)
		}
		p.extras -= int64(len(e))
		n += len(e)
	}
	p.left -= int64(n)
	return n, nil
}

// step reads the next step.
func (p *patcher) step() error {
	move, err := binary.ReadVarint(p.control)
	if err != nil {
		return noEOF(err)
	}
	d, err := binary.ReadUvarint(p.control)
	if err != nil {
		return noEOF(err)
	}
	e, err := binary.ReadUvarint(p.control)
	if err != nil {
		return noEOF(err)
	}
	if d > maxContent || e > maxContent || d+e == 0 || move < -p.pos || move > p.oldSize-p.pos-int64(d) {
		return errors.New("the patch has a step out of bounds")
	}
	p.pos += move
	p.diffs, p.extras = int64(d), int64(e)
	return nil
}

// noEOF is err, which is no end when it is io.EOF.
func noEOF(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
