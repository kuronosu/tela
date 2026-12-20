package mp4

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

func errf(format string, a ...any) error {
	return fmt.Errorf("mp4: "+format+": %w", append(a, media.ErrFormat)...)
}

// header is a box's header in the file: where it starts, its type, where
// its content starts and its size in all (-1: to the end of the file).
type header struct {
	pos  int64
	typ  string
	data int64
	size int64
}

func (h header) end() int64 {
	if h.size < 0 {
		return -1
	}
	return h.pos + h.size
}

// readHeader reads the header of the box at the reader's position: io.EOF
// at the end of the file.
func readHeader(r *cio.Reader) (header, error) {
	h := header{pos: r.Pos()}
	var b [16]byte
	if err := r.ReadFull(b[:8]); err != nil {
		if err == io.ErrUnexpectedEOF {
			return h, io.EOF // a cut file
		}
		return h, err
	}
	size := int64(binary.BigEndian.Uint32(b[:4]))
	h.typ = string(b[4:8])
	n := int64(8)
	switch size {
	case 0:
		size = -1
	case 1:
		if err := r.ReadFull(b[8:16]); err != nil {
			return h, io.EOF
		}
		u := binary.BigEndian.Uint64(b[8:16])
		if u > 1<<62 {
			return h, errf("box %q of %d bytes", h.typ, u)
		}
		size = int64(u)
		n = 16
	}
	if h.typ == "uuid" {
		if err := r.Skip(16); err != nil {
			return h, io.EOF
		}
		n += 16
	}
	if size >= 0 && size < n {
		return h, errf("box %q of %d bytes", h.typ, size)
	}
	h.size = size
	h.data = h.pos + n
	return h, nil
}

// box is a box held in memory.
type box struct {
	typ  string
	data []byte
}

// children calls fn for each box in b. A box that runs past the end of b is
// an error.
func children(b []byte, fn func(box) error) error {
	for len(b) > 0 {
		if len(b) < 8 {
			if len(b) < 4 || binary.BigEndian.Uint32(b) == 0 {
				return nil // padding, as QuickTime writes
			}
			return errf("%d stray bytes", len(b))
		}
		size := uint64(binary.BigEndian.Uint32(b))
		typ := string(b[4:8])
		n := uint64(8)
		switch size {
		case 0:
			size = uint64(len(b))
		case 1:
			if len(b) < 16 {
				return errf("box %q cut", typ)
			}
			size = binary.BigEndian.Uint64(b[8:])
			n = 16
		}
		if typ == "uuid" {
			n += 16
		}
		if size < n || size > uint64(len(b)) {
			return errf("box %q of %d bytes in %d", typ, size, len(b))
		}
		if err := fn(box{typ, b[n:size]}); err != nil {
			return err
		}
		b = b[size:]
	}
	return nil
}

// find returns the first child of b of type typ.
func find(b []byte, typ string) []byte {
	var out []byte
	_ = children(b, func(c box) error {
		if c.typ == typ && out == nil {
			out = c.data
		}
		return nil
	})
	return out
}

// buf reads big-endian fields of a box; reading past the end sets bad and
// returns zeros.
type buf struct {
	b   []byte
	bad bool
}

func (p *buf) take(n int) []byte {
	if n < 0 || n > len(p.b) {
		p.bad = true
		p.b = nil
		return make([]byte, max(n, 0))
	}
	v := p.b[:n]
	p.b = p.b[n:]
	return v
}

func (p *buf) u8() uint8   { return p.take(1)[0] }
func (p *buf) u16() uint16 { return binary.BigEndian.Uint16(p.take(2)) }
func (p *buf) u32() uint32 { return binary.BigEndian.Uint32(p.take(4)) }
func (p *buf) u64() uint64 { return binary.BigEndian.Uint64(p.take(8)) }
func (p *buf) skip(n int)  { p.take(n) }

// full reads the version and flags of a full box.
func (p *buf) full() (version uint8, flags uint32) {
	v := p.u32()
	return uint8(v >> 24), v & 0xffffff
}

func u32(b []byte, i int) uint32 { return binary.BigEndian.Uint32(b[i:]) }
