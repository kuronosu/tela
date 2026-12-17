// Package id3 reads the tags of MP3 files: ID3v2.2, 2.3 and 2.4, which come
// before the audio, and ID3v1, its last 128 bytes (ADR-338).
//
// Written from the specifications at id3.org. A damaged tag gives what can be
// read of it: there are no errors but those of the source.
package id3

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	// HeaderSize is how many bytes [Size] needs.
	HeaderSize = 10
	// V1Size is the length of an ID3v1 tag.
	V1Size = 128
	// maxTag is how much of a tag [Read] looks at. Past it there can only be
	// pictures, and who reads one that big has other plans than a thumbnail.
	maxTag = 32 << 20
	// maxInflated is the most that the compressed frames of a tag may add up
	// to: zlib makes a thousand bytes of one, and what is worth compressing in
	// a tag is text.
	maxInflated = 4 << 20
)

// The flags of the tag's header.
const (
	tagUnsync   = 0x80
	tagExtended = 0x40 // in 2.2, compressed
	tagFooter   = 0x10
)

// Tag is what an ID3v2 tag says.
type Tag struct {
	pcm.Tags
	// SMPB is the comment that Apple's encoders name iTunSMPB, "" if there is
	// none: numbers in hexadecimal, of which the second and the third are the
	// samples added at both ends and the fourth how many there were.
	SMPB string
}

// Size returns the length of the ID3v2 tag that b starts with, header
// included, or 0 if it does not start with one.
func Size(b []byte) int {
	if len(b) < HeaderSize || string(b[:3]) != "ID3" || b[3] == 0xff || b[4] == 0xff ||
		(b[6]|b[7]|b[8]|b[9])&0x80 != 0 {
		return 0
	}
	n := HeaderSize + synchsafe(b[6:])
	if b[3] >= 4 && b[5]&tagFooter != 0 {
		n += HeaderSize
	}
	return n
}

// synchsafe reads a number of 4 bytes of 7 bits.
func synchsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

// Read reads the ID3v2 tag that r starts with and returns what it says and how
// many bytes it read: those of the tag, fewer if r ends before or the tag is
// huge, or [HeaderSize] at most if there is none. It takes memory for what r
// has, not for what the tag says.
func Read(r io.Reader) (tag Tag, n int64, err error) {
	var b bytes.Buffer
	n, err = io.CopyN(&b, r, HeaderSize)
	size := Size(b.Bytes())
	if err == io.EOF {
		err = nil
	}
	if size == 0 || err != nil {
		return tag, n, err
	}
	m, err := io.Copy(&b, io.LimitReader(r, int64(min(size, maxTag)-HeaderSize)))
	return Parse(b.Bytes()), n + m, err
}

// Merge returns a with what only b says.
func Merge(a, b pcm.Tags) pcm.Tags {
	if a.Title == "" {
		a.Title = b.Title
	}
	if a.Artist == "" {
		a.Artist = b.Artist
	}
	if a.Album == "" {
		a.Album = b.Album
	}
	if a.Track == 0 {
		a.Track = b.Track
	}
	if a.Cover == nil {
		a.Cover = b.Cover
	}
	return a
}

// parser holds what is read of a tag.
type parser struct {
	tags        Tag
	albumArtist string
	front       bool // the cover is said to be the front one
}

// Parse reads the ID3v2 tag that b starts with. It may be cut.
func Parse(b []byte) Tag {
	size := Size(b)
	if size == 0 || b[3] < 2 || b[3] > 4 {
		return Tag{}
	}
	version, flags := b[3], b[5]
	if version == 2 && flags&tagExtended != 0 {
		return Tag{} // compressed, in a way that was never defined
	}
	b = b[HeaderSize:min(len(b), HeaderSize+synchsafe(b[6:]))]
	if version < 4 && flags&tagUnsync != 0 {
		b = resync(b)
	}
	if version > 2 && flags&tagExtended != 0 && len(b) >= 4 {
		n := synchsafe(b) // 2.4 counts these 4 bytes
		if version == 3 {
			n = int(min(binary.BigEndian.Uint32(b), maxTag)) + 4
		}
		b = b[min(max(n, 4), len(b)):]
	}

	var p parser
	inflate := maxInflated
	for len(b) > 0 && b[0] != 0 { // zeros are the padding
		var id string
		var data []byte
		var ok bool
		if id, data, b, ok = nextFrame(b, version, flags&tagUnsync != 0, &inflate); !ok {
			break
		}
		p.frame(id, data)
	}
	if p.tags.Artist == "" {
		p.tags.Artist = p.albumArtist
	}
	return p.tags
}

// nextFrame returns the first frame of b and what follows it. ok is false if
// there is none. The data is nil if it cannot be read. inflate is how much the
// compressed frames may still take.
func nextFrame(b []byte, version byte, unsync bool, inflate *int) (id string, data, rest []byte, ok bool) {
	if version == 2 {
		if len(b) < 6 || !frameID(b[:3]) {
			return "", nil, nil, false
		}
		id, b = string(b[:3]), b[3:]
		n := int(b[0])<<16 | int(b[1])<<8 | int(b[2])
		b = b[3:]
		n = min(n, len(b))
		return id, b[:n], b[n:], true
	}
	if len(b) < 10 || !frameID(b[:4]) {
		return "", nil, nil, false
	}
	id = string(b[:4])
	size := int(min(binary.BigEndian.Uint32(b[4:]), 1<<30))
	if version == 4 {
		// Some programs (iTunes) wrote plain sizes in 2.4. They differ from
		// 128 bytes on: take the one that a frame or the end follows.
		plain := size
		size = synchsafe(b[4:])
		if plain != size && !frameAt(b[10:], size) && frameAt(b[10:], plain) {
			size = plain
		}
	}
	flags := b[9]
	b = b[10:]
	size = min(size, len(b))
	data, rest = b[:size], b[size:]

	var compressed, encrypted, grouped, length bool
	if version == 3 {
		compressed, encrypted, grouped = flags&0x80 != 0, flags&0x40 != 0, flags&0x20 != 0
		length = compressed
	} else {
		grouped, compressed, encrypted = flags&0x40 != 0, flags&8 != 0, flags&4 != 0
		unsync = unsync || flags&2 != 0
		length = flags&1 != 0
		if unsync {
			data = resync(data)
		}
	}
	// In front of the data: in 2.3 its length and then its group, in 2.4 the
	// other way around.
	skip := 0
	if length {
		skip += 4
	}
	if grouped {
		skip++
	}
	if encrypted || skip > len(data) {
		return id, nil, rest, true
	}
	data = data[skip:]
	if compressed {
		z, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return id, nil, rest, true
		}
		data, _ = io.ReadAll(io.LimitReader(z, int64(*inflate)+1))
		if *inflate -= len(data); *inflate < 0 {
			*inflate = 0
			return id, nil, rest, true
		}
	}
	return id, data, rest, true
}

// frameID reports whether b can be the name of a frame.
func frameID(b []byte) bool {
	for _, c := range b {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// frameAt reports whether a frame, the padding or the end is at i.
func frameAt(b []byte, i int) bool {
	return i == len(b) || i < len(b) && (b[i] == 0 || i+10 <= len(b) && frameID(b[i:i+4]))
}

// resync undoes the unsynchronization, which puts a 0 after every 255 that
// could be taken for the start of an MPEG frame.
func resync(b []byte) []byte {
	if !bytes.Contains(b, []byte{0xff, 0}) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if b[i] == 0xff && i+1 < len(b) && b[i+1] == 0 {
			i++
		}
	}
	return out
}

// frame notes what a frame says, if it is of interest. The first of its kind
// counts.
func (p *parser) frame(id string, data []byte) {
	if len(data) == 0 {
		return
	}
	set := func(s *string) {
		if *s == "" {
			*s = text(data)
		}
	}
	switch id {
	case "TIT2", "TT2":
		set(&p.tags.Title)
	case "TPE1", "TP1":
		set(&p.tags.Artist)
	case "TPE2", "TP2":
		set(&p.albumArtist)
	case "TALB", "TAL":
		set(&p.tags.Album)
	case "TRCK", "TRK":
		if p.tags.Track == 0 {
			p.tags.Track = track(text(data))
		}
	case "COMM", "COM":
		// An encoding, a language of 3 letters, a name and the comment.
		if len(data) < 4 {
			return
		}
		name, rest, ok := cutText(data[0], data[4:])
		if ok && len(rest) > 0 && decode(data[0], name) == "iTunSMPB" {
			p.tags.SMPB = strings.TrimSpace(strings.TrimRight(decode(data[0], rest), "\x00"))
		}
	case "APIC", "PIC":
		p.picture(data, id == "PIC")
	}
}

// track reads the number of "3" and "3/12".
func track(s string) int {
	s, _, _ = strings.Cut(s, "/")
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 || n > 1<<20 {
		return 0
	}
	return n
}

// picture keeps the image of a frame if it is the front cover, or the first
// of all.
func (p *parser) picture(data []byte, v22 bool) {
	enc, data := data[0], data[1:]
	var kind string
	if v22 {
		if len(data) < 3 {
			return
		}
		kind, data = string(data[:3]), data[3:]
	} else {
		i := bytes.IndexByte(data, 0)
		if i < 0 {
			return
		}
		kind, data = string(data[:i]), data[i+1:]
	}
	if kind == "-->" || len(data) < 1 {
		return // a link
	}
	front := data[0] == 3
	_, data, ok := cutText(enc, data[1:])
	if !ok || len(data) == 0 || p.front || p.tags.Cover != nil && !front {
		return
	}
	p.tags.Cover, p.front = bytes.Clone(data), front
}

// The encodings of a text.
const (
	latin1 = iota
	utf16BOM
	utf16BE
	utf8Enc
)

// cutText splits b after the first text in an encoding. ok is false if it does
// not end.
func cutText(enc byte, b []byte) (first, rest []byte, ok bool) {
	if enc != utf16BOM && enc != utf16BE {
		return bytes.Cut(b, []byte{0})
	}
	for i := 0; i+1 < len(b); i += 2 {
		if b[i] == 0 && b[i+1] == 0 {
			return b[:i], b[i+2:], true
		}
	}
	return b, nil, false
}

// text reads the text of a frame: an encoding and one string, or several in
// 2.4, which "; " joins.
func text(b []byte) string {
	enc, b := b[0], b[1:]
	var out strings.Builder
	for more := true; more && len(b) > 0; {
		var part []byte
		part, b, more = cutText(enc, b)
		s := strings.TrimSpace(decode(enc, part))
		if s == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("; ")
		}
		out.WriteString(s)
	}
	return out.String()
}

func decode(enc byte, b []byte) string {
	switch enc {
	case utf16BOM, utf16BE:
		var order binary.ByteOrder = binary.BigEndian
		if enc == utf16BOM {
			order = binary.LittleEndian // what those who forget the mark write
			if len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff {
				order = binary.BigEndian
			}
		}
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = order.Uint16(b[2*i:])
		}
		if len(u) > 0 && u[0] == 0xfeff {
			u = u[1:]
		}
		return string(utf16.Decode(u))
	case utf8Enc:
		return strings.ToValidUTF8(string(b), string(utf8.RuneError))
	}
	return pcm.Latin1(b) // and any encoding that does not exist
}

// ParseV1 reads an ID3v1 tag, b, of [V1Size] bytes. ok is false if it is not
// one.
func ParseV1(b []byte) (tags pcm.Tags, ok bool) {
	if len(b) != V1Size || string(b[:3]) != "TAG" {
		return tags, false
	}
	field := func(from, to int) string {
		s, _, _ := bytes.Cut(b[from:to], []byte{0})
		return strings.TrimSpace(decode(latin1, s))
	}
	tags.Title = field(3, 33)
	tags.Artist = field(33, 63)
	tags.Album = field(63, 93)
	if b[125] == 0 { // v1.1 has the track at the end of the comment
		tags.Track = int(b[126])
	}
	return tags, true
}
