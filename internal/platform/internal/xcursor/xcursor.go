//go:build linux

// Package xcursor reads the cursors of the user's Xcursor theme: the file
// format and the lookup of Xcursor(3), as libXcursor and libwayland-cursor do
// them. The files are untrusted: their sizes are limited, and a broken one is
// an error.
package xcursor

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	magic     = 0x72756358 // "Xcur"
	typeImage = 0xfffd0002

	headerSize = 16 // magic, header size, version, entries of the table
	entrySize  = 12 // type, subtype, position
	chunkSize  = 36 // header size, type, subtype, version, width, height, hot x and y, delay

	maxEntries = 0x10000 // libXcursor's
	maxSide    = 1024
	maxPixels  = 1 << 22 // of all the frames of one size: 60 of 256x256 fit
	maxFrames  = 1 << 10 // of one size: X11 makes a cursor of each, with a round trip
)

// Image is a cursor, or a frame of an animated one.
type Image struct {
	// Nominal is the size of the cursor that the image is for, which its own
	// size may not be: 24 for an image of 32x32 with a margin.
	Nominal       int
	Width, Height int
	HotX, HotY    int
	Delay         time.Duration // until the next frame
	// Pix has 4*Width bytes for each row, premultiplied: blue, green, red,
	// alpha (wl_shm's argb8888).
	Pix []byte
}

// Decode returns the frames of the file's size nearest to size.
func Decode(r io.ReaderAt, size int) ([]Image, error) {
	var head [headerSize]byte
	if err := readAt(r, head[:], 0); err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	if le.Uint32(head[:]) != magic {
		return nil, errors.New("xcursor: not an Xcursor file")
	}
	tableAt, entries := le.Uint32(head[4:]), le.Uint32(head[12:])
	if tableAt < headerSize || entries > maxEntries {
		return nil, fmt.Errorf("xcursor: a header of %d bytes and %d entries", tableAt, entries)
	}
	table := make([]byte, entrySize*int(entries))
	if err := readAt(r, table, int64(tableAt)); err != nil {
		return nil, err
	}

	images := func(yield func(nominal, at uint32) bool) {
		for e := table; len(e) > 0; e = e[entrySize:] {
			if le.Uint32(e) == typeImage && !yield(le.Uint32(e[4:]), le.Uint32(e[8:])) {
				return
			}
		}
	}
	var best uint32
	distance := int64(-1)
	for nominal := range images {
		d := int64(nominal) - int64(size)
		if d = max(d, -d); distance < 0 || d < distance {
			best, distance = nominal, d
		}
	}
	if distance < 0 {
		return nil, errors.New("xcursor: a file without images")
	}

	var frames []Image
	pixels := 0
	for nominal, at := range images {
		if nominal != best {
			continue
		}
		var c [chunkSize]byte
		if err := readAt(r, c[:], int64(at)); err != nil {
			return nil, err
		}
		if le.Uint32(c[4:]) != typeImage || le.Uint32(c[8:]) != nominal {
			return nil, errors.New("xcursor: an image is not where the table says")
		}
		w, h, hotX, hotY := le.Uint32(c[16:]), le.Uint32(c[20:]), le.Uint32(c[24:]), le.Uint32(c[28:])
		if w == 0 || h == 0 || w > maxSide || h > maxSide || hotX > w || hotY > h {
			return nil, fmt.Errorf("xcursor: an image of %dx%d with its hotspot at %d,%d", w, h, hotX, hotY)
		}
		if pixels += int(w * h); pixels > maxPixels || len(frames) == maxFrames {
			return nil, errors.New("xcursor: the animation is too large")
		}
		img := Image{
			Nominal: int(nominal),
			Width:   int(w), Height: int(h),
			HotX: int(hotX), HotY: int(hotY),
			Delay: time.Duration(le.Uint32(c[32:])) * time.Millisecond,
			Pix:   make([]byte, 4*w*h),
		}
		if err := readAt(r, img.Pix, int64(at)+chunkSize); err != nil {
			return nil, err
		}
		frames = append(frames, img)
	}
	return frames, nil
}

// readAt fills b from the offset at.
func readAt(r io.ReaderAt, b []byte, at int64) error {
	if n, err := r.ReadAt(b, at); n < len(b) {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return fmt.Errorf("xcursor: %w", err)
	}
	return nil
}
