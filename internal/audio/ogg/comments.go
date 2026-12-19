package ogg

import (
	"encoding/base64"
	"encoding/binary"
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Comments reads a comment header, without what the codec puts before it
// (Vorbis I, 5.2.1; RFC 7845, 5.2), which is also FLAC's block of comments. What follows a damaged part is left out.
func Comments(b []byte) pcm.Tags {
	var t pcm.Tags
	var artists []string
	best := 0
	next := func() (string, bool) {
		if len(b) < 4 {
			return "", false
		}
		n := binary.LittleEndian.Uint32(b)
		if b = b[4:]; uint64(n) > uint64(len(b)) {
			return "", false
		}
		s := string(b[:n])
		b = b[n:]
		return s, true
	}
	if _, ok := next(); !ok || len(b) < 4 { // the vendor
		return t
	}
	count := binary.LittleEndian.Uint32(b)
	b = b[4:]
	for ; count > 0; count-- {
		s, ok := next()
		if !ok {
			break
		}
		name, value, _ := strings.Cut(s, "=")
		switch strings.ToUpper(name) {
		case "TITLE":
			setText(&t.Title, value)
		case "ALBUM":
			setText(&t.Album, value)
		case "ARTIST":
			if value = text(value); value != "" {
				artists = append(artists, value)
			}
		case "TRACKNUMBER":
			value, _, _ = strings.Cut(value, "/") // "3/12"
			if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && n > 0 && t.Track == 0 {
				t.Track = n
			}
		case "METADATA_BLOCK_PICTURE":
			if p, err := base64.StdEncoding.DecodeString(value); err == nil {
				if image, rank := Picture(p); rank > best {
					t.Cover, best = image, rank
				}
			}
		}
	}
	t.Artist = strings.Join(artists, ", ")
	return t
}

// setText keeps the first value of a tag that is there twice.
func setText(dst *string, value string) {
	if *dst == "" {
		*dst = text(value)
	}
}

// text makes the value of a comment one that can be shown and sent to the
// system's media session: without zeros, and with a mark for what is not UTF-8.
func text(value string) string {
	value, _, _ = strings.Cut(value, "\x00")
	return strings.TrimSpace(strings.ToValidUTF8(value, "�"))
}

// Picture returns the image of a picture block of FLAC, and how good it is
// as a cover: 2 for the front cover, 1 for another picture, 0 for none.
func Picture(b []byte) (image []byte, rank int) {
	u32 := func() uint32 {
		if len(b) < 4 {
			b = nil
			return 0
		}
		n := binary.BigEndian.Uint32(b)
		b = b[4:]
		return n
	}
	bytes := func() []byte {
		n := u32()
		if uint64(n) > uint64(len(b)) {
			b = nil
			return nil
		}
		s := b[:n]
		b = b[n:]
		return s
	}
	kind := u32()
	mime := string(bytes())
	bytes() // the description
	for range 4 {
		u32() // the width, height, depth and number of colors
	}
	image = bytes()
	if len(image) == 0 || mime == "-->" { // a link
		return nil, 0
	}
	if kind == 3 {
		return image, 2
	}
	return image, 1
}
