package mp4

import (
	"encoding/binary"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxTag bounds the length of one tag's value.
const maxTag = 4 << 10

// ilstKeys names the items of an iTunes-style list as ffmpeg does.
var ilstKeys = map[string]string{
	"\xa9nam": "title",
	"\xa9ART": "artist",
	"aART":    "album_artist",
	"\xa9alb": "album",
	"\xa9cmt": "comment",
	"\xa9day": "date",
	"\xa9gen": "genre",
	"\xa9too": "encoder",
	"\xa9wrt": "composer",
	"\xa9grp": "grouping",
	"\xa9lyr": "lyrics",
	"cprt":    "copyright",
	"desc":    "description",
	"ldes":    "synopsis",
	"tvsh":    "show",
	"trkn":    "track",
	"disk":    "disc",
}

// readMeta reads the item list of a meta box into tags. The meta box is a
// full box in MP4 and a plain one in QuickTime.
func readMeta(b []byte, tags map[string]string) {
	if len(b) >= 8 && string(b[4:8]) != "hdlr" {
		b = b[4:]
	} else if len(b) < 8 {
		return
	}
	ilst := find(b, "ilst")
	_ = children(ilst, func(item box) error {
		key := ilstKeys[item.typ]
		var value string
		_ = children(item.data, func(c box) error {
			switch c.typ {
			case "name":
				if len(c.data) > 4 && item.typ == "----" {
					key = strings.ToLower(text(c.data[4:]))
				}
			case "data":
				if len(c.data) < 8 || value != "" {
					return nil
				}
				kind, v := binary.BigEndian.Uint32(c.data)&0xffffff, c.data[8:]
				switch {
				case kind == 1:
					value = text(v)
				case (item.typ == "trkn" || item.typ == "disk") && len(v) >= 6:
					n, total := binary.BigEndian.Uint16(v[2:]), binary.BigEndian.Uint16(v[4:])
					value = strconv.Itoa(int(n))
					if total > 0 {
						value += "/" + strconv.Itoa(int(total))
					}
				}
			}
			return nil
		})
		if key != "" && value != "" {
			if _, ok := tags[key]; !ok {
				tags[key] = value
			}
		}
		return nil
	})
}

// text is a tag's value: UTF-8, cut to maxTag bytes.
func text(b []byte) string {
	if len(b) > maxTag {
		b = b[:maxTag]
	}
	s := strings.TrimRight(string(b), "\x00")
	return strings.ToValidUTF8(s, string(utf8.RuneError))
}
