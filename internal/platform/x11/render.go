//go:build linux

package x11

import (
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

// RENDER, hand-written like the other extensions (ext.go): only what makes
// cursors with colors and alpha (cursor.go).

const (
	renderOpQueryVersion     = 0
	renderOpQueryPictFormats = 1
	renderOpCreatePicture    = 4
	renderOpFreePicture      = 7
	renderOpCreateCursor     = 27 // 0.5
	renderOpCreateAnimCursor = 31 // 0.8
)

// renderExt is the RENDER extension, queried for the first cursor.
type renderExt struct {
	checked  bool
	ok       bool // it has CreateCursor
	animated bool // it has CreateAnimCursor
	opcode   byte
	argb32   uint32 // the PICTFORMAT of 32-bit premultiplied pixels
}

// animFrame is a cursor of an animated one, and its time in milliseconds.
type animFrame struct {
	cursor xproto.Cursor
	delay  uint32
}

func (b *Backend) ensureRender() bool {
	r := &b.theme.render
	if r.checked {
		return r.ok
	}
	r.checked = true
	e := b.queryExtension("RENDER")
	if !e.present {
		return false
	}
	req := newRequest(e.opcode, renderOpQueryVersion, 12)
	le.PutUint32(req[8:], 11) // 0.11
	v, err := b.roundTrip(req, 16)
	if err != nil {
		return false
	}
	major, minor := le.Uint32(v[8:]), le.Uint32(v[12:])
	if major == 0 && minor < 5 {
		return false
	}
	formats, err := b.roundTrip(newRequest(e.opcode, renderOpQueryPictFormats, 4), 32)
	if err != nil {
		return false
	}
	r.opcode, r.argb32 = e.opcode, findARGB32(formats)
	r.ok, r.animated = r.argb32 != 0, major > 0 || minor >= 8
	return r.ok
}

// findARGB32 returns the format of a QueryPictFormats reply whose pixels are
// alpha, red, green and blue from the top byte, or 0. A PICTFORMINFO has an id,
// a type (1: direct), a depth, two bytes of padding, the shift and mask of red,
// green, blue and alpha, and a colormap.
func findARGB32(reply []byte) uint32 {
	const size = 28
	n := int(min(le.Uint32(reply[8:]), uint32(len(reply)/size)))
	for f := reply[32:]; n > 0 && len(f) >= size; n, f = n-1, f[size:] {
		if f[4] != 1 || f[5] != 32 {
			continue
		}
		match := true
		for i, shift := range []uint16{16, 8, 0, 24} {
			match = match && le.Uint16(f[8+4*i:]) == shift && le.Uint16(f[10+4*i:]) == 0xff
		}
		if match {
			return le.Uint32(f)
		}
	}
	return 0
}

func createPictureRequest(opcode byte, pic uint32, pm xproto.Pixmap, format uint32) []byte {
	req := newRequest(opcode, renderOpCreatePicture, 20) // no attributes
	le.PutUint32(req[4:], pic)
	le.PutUint32(req[8:], uint32(pm))
	le.PutUint32(req[12:], format)
	return req
}

func freePictureRequest(opcode byte, pic uint32) []byte {
	req := newRequest(opcode, renderOpFreePicture, 8)
	le.PutUint32(req[4:], pic)
	return req
}

func createCursorRequest(opcode byte, id xproto.Cursor, pic uint32, hotX, hotY int) []byte {
	req := newRequest(opcode, renderOpCreateCursor, 16)
	le.PutUint32(req[4:], uint32(id))
	le.PutUint32(req[8:], pic)
	le.PutUint16(req[12:], uint16(hotX))
	le.PutUint16(req[14:], uint16(hotY))
	return req
}

func createAnimCursorRequest(opcode byte, id xproto.Cursor, frames []animFrame) []byte {
	req := newRequest(opcode, renderOpCreateAnimCursor, 8+8*len(frames))
	le.PutUint32(req[4:], uint32(id))
	for i, f := range frames {
		le.PutUint32(req[8+8*i:], uint32(f.cursor))
		le.PutUint32(req[12+8*i:], f.delay)
	}
	return req
}
