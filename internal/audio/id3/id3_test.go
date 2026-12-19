package id3

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

func TestFiles(t *testing.T) {
	cover := load(t, "cover.png")
	for name, artist := range map[string]string{
		"ffmpeg-v23.mp3": "Ana & Бор", // UTF-16
		"ffmpeg-v24.mp3": "Ana & Бор", // UTF-8
		"lame.mp3":       "Ana",       // Latin-1
	} {
		b := load(t, name)
		tag, n, err := Read(bytes.NewReader(b))
		if err != nil || n != int64(Size(b)) || b[n] != 0xff {
			t.Errorf("%s: read %d of %d, %v", name, n, Size(b), err)
		}
		want := pcm.Tags{Title: "Canción nº 1", Artist: artist, Album: "Álbum", Track: 3, Cover: cover}
		check(t, name, tag.Tags, want)
		if strings.HasPrefix(name, "ffmpeg") {
			v1, ok := ParseV1(b[len(b)-V1Size:])
			if !ok || v1.Album == "" || v1.Track != 3 {
				t.Errorf("%s: ID3v1 %+v, %v", name, v1, ok)
			}
		}
	}
}

func load(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func check(t *testing.T, name string, got, want pcm.Tags) {
	t.Helper()
	if got.Title != want.Title || got.Artist != want.Artist || got.Album != want.Album || got.Track != want.Track {
		t.Errorf("%s: %q, %q, %q, %d; want %q, %q, %q, %d", name,
			got.Title, got.Artist, got.Album, got.Track, want.Title, want.Artist, want.Album, want.Track)
	}
	if !bytes.Equal(got.Cover, want.Cover) {
		t.Errorf("%s: a cover of %d bytes (%.20q), want %d (%.20q)", name, len(got.Cover), got.Cover, len(want.Cover), want.Cover)
	}
}

func safe(n int) []byte {
	return []byte{byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}
}

func tagOf(version, flags byte, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	return bytes.Join([][]byte{{'I', 'D', '3', version, 0, flags}, safe(len(b)), b}, nil)
}

// frame writes a frame of 2.2, 2.3 or 2.4, by its name and version.
func frame(version byte, id string, flags byte, data string) []byte {
	n := len(data)
	switch version {
	case 2:
		return append([]byte{id[0], id[1], id[2], byte(n >> 16), byte(n >> 8), byte(n)}, data...)
	case 3:
		b := binary.BigEndian.AppendUint32([]byte(id), uint32(n))
		return append(append(b, 0, flags), data...)
	}
	return append(append(append([]byte(id), safe(n)...), 0, flags), data...)
}

func wide(order binary.AppendByteOrder, s string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = order.AppendUint16(b, u)
	}
	return string(b)
}

// unsync puts a 0 after every 255.
func unsync(b string) string { return strings.ReplaceAll(b, "\xff", "\xff\x00") }

func TestParse(t *testing.T) {
	le, be := binary.LittleEndian, binary.BigEndian
	picture := "\x89PNG\xff\xe0\xff\x00\xffdata"
	deflated := func(s string) string {
		var b bytes.Buffer
		w := zlib.NewWriter(&b)
		w.Write([]byte(s))
		w.Close()
		return b.String()
	}
	long := strings.Repeat("long ", 40) // 200 bytes: its size is another if taken for plain
	for name, c := range map[string]struct {
		tag  []byte
		want pcm.Tags
	}{
		"2.2": {
			tagOf(2, 0, frame(2, "TT2", 0, "\x00Title\x00"), frame(2, "TP1", 0, "\x01\xff\xfe"+wide(le, "Ärtist")),
				frame(2, "TAL", 0, "\x00Album"), frame(2, "TRK", 0, "\x0007"),
				frame(2, "PIC", 0, "\x00PNG\x03front\x00"+picture), make([]byte, 50)),
			pcm.Tags{Title: "Title", Artist: "Ärtist", Album: "Album", Track: 7, Cover: []byte(picture)},
		},
		"UTF-16": {
			tagOf(3, 0, frame(3, "TIT2", 0, "\x01\xfe\xff"+wide(be, "Big 𝄞")+"\x00\x00"), frame(3, "TPE1", 0, "\x01"+wide(le, "No mark")),
				frame(3, "TALB", 0, "\x02"+wide(be, "BE")), frame(3, "TRCK", 0, "\x01\xff\xfe"+wide(le, "3/12")),
				frame(3, "APIC", 0, "\x01image/png\x00\x03\xff\xfe"+wide(le, "Āb")+"\x00\x00"+picture)),
			pcm.Tags{Title: "Big 𝄞", Artist: "No mark", Album: "BE", Track: 3, Cover: []byte(picture)},
		},
		"2.4, several values, extended header, footer": {
			append(tagOf(4, tagExtended|tagFooter, []byte{0, 0, 0, 6, 1, 0}, frame(4, "TPE1", 0, "\x03One\x00Two\x00"),
				frame(4, "TIT2", 0, "\x03Bad \xff UTF-8")), "3DI\x04\x00\x10\x00\x00\x00\x00"...),
			pcm.Tags{Artist: "One; Two", Title: "Bad � UTF-8"},
		},
		"2.3, extended header": {
			tagOf(3, tagExtended, []byte{0, 0, 0, 6, 0, 0, 0, 0, 0, 0}, frame(3, "TIT2", 0, "\x00T")),
			pcm.Tags{Title: "T"},
		},
		"2.3, unsynchronized": {
			tagOf(3, tagUnsync, []byte(unsync(string(frame(3, "APIC", 0, "\x00image/png\x00\x00\x00"+picture))+
				string(frame(3, "TIT2", 0, "\x01\xff\xfe"+wide(le, "ÿÿ")))))),
			pcm.Tags{Title: "ÿÿ", Cover: []byte(picture)},
		},
		"2.4, unsynchronized": {
			tagOf(4, 0, frame(4, "APIC", 2, unsync("\x00image/png\x00\x00\x00"+picture)), frame(4, "TIT2", 0, "\x00T")),
			pcm.Tags{Title: "T", Cover: []byte(picture)},
		},
		"2.4, unsynchronized by the header": {
			tagOf(4, tagUnsync, frame(4, "APIC", 0, unsync("\x00image/png\x00\x00\x00"+picture)), frame(4, "TIT2", 0, "\x00T")),
			pcm.Tags{Title: "T", Cover: []byte(picture)},
		},
		"compressed, grouped, encrypted": {
			tagOf(3, 0, frame(3, "TIT2", 0x80, "\x00\x00\x00\x06"+deflated("\x00Title")), frame(3, "TALB", 0x20, "G\x00Album"),
				frame(3, "TPE1", 0x40, "Esecret")),
			pcm.Tags{Title: "Title", Album: "Album"},
		},
		"compressed, 2.4": {
			tagOf(4, 0, frame(4, "TIT2", 9, "\x00\x00\x00\x06"+deflated("\x00Title")), frame(4, "TALB", 0x40, "G\x00Album")),
			pcm.Tags{Title: "Title", Album: "Album"},
		},
		"2.4 with plain sizes": {
			tagOf(4, 0, append(binary.BigEndian.AppendUint32([]byte("TIT2"), uint32(len(long))), "\x00\x00\x00"+long[:len(long)-1]...),
				frame(4, "TALB", 0, "\x00Album")),
			pcm.Tags{Title: strings.TrimSpace(long[:len(long)-1]), Album: "Album"},
		},
		"2.4 with a long frame": {
			tagOf(4, 0, frame(4, "TIT2", 0, "\x00"+long), frame(4, "TALB", 0, "\x00Album")),
			pcm.Tags{Title: strings.TrimSpace(long), Album: "Album"},
		},
		"covers": {
			tagOf(3, 0, frame(3, "APIC", 0, "\x00-->\x00\x03\x00http://x"), frame(3, "APIC", 0, "\x00image/png\x00\x04\x00back"),
				frame(3, "APIC", 0, "\x00image/png\x00\x03\x00front"), frame(3, "APIC", 0, "\x00image/png\x00\x03\x00other")),
			pcm.Tags{Cover: []byte("front")},
		},
		"only the album's artist": {
			tagOf(3, 0, frame(3, "TPE2", 0, "\x00Band"), frame(3, "TRCK", 0, "\x00x")),
			pcm.Tags{Artist: "Band"},
		},
		"cut": {
			tagOf(3, 0, frame(3, "TIT2", 0, "\x00T"), frame(3, "TALB", 0, "\x00Album"))[:30],
			pcm.Tags{Title: "T"},
		},
		"a version to come": {tagOf(5, 0, frame(4, "TIT2", 0, "\x00T")), pcm.Tags{}},
		"2.2, compressed":   {tagOf(2, tagExtended, frame(2, "TT2", 0, "\x00T")), pcm.Tags{}},
		"not a tag":         {[]byte("ID4 and so on"), pcm.Tags{}},
	} {
		check(t, name, Parse(c.tag).Tags, c.want)
		got, n, err := Read(iotest.OneByteReader(bytes.NewReader(append(bytes.Clone(c.tag), "audio"...))))
		size := Size(c.tag)
		if name == "cut" {
			size = len(c.tag) + 5
		}
		if err != nil || size > 0 && n != int64(size) || size == 0 && n != HeaderSize {
			t.Errorf("%s: read %d, %v, want %d", name, n, err, size)
		}
		if name != "cut" {
			check(t, name+", read", got.Tags, c.want)
		}
	}
}

func TestSMPB(t *testing.T) {
	const s = " 00000000 00000210 00000A2C 00000000000F31C4"
	for name, b := range map[string][]byte{
		"2.2": tagOf(2, 0, frame(2, "COM", 0, "\x00eng\x00Nice"), frame(2, "COM", 0, "\x00engiTunSMPB\x00"+s+"\x00")),
		"2.3": tagOf(3, 0, frame(3, "COMM", 0, "\x01eng\xff\xfe"+wide(binary.LittleEndian, "iTunSMPB\x00")+"\xff\xfe"+wide(binary.LittleEndian, s))),
	} {
		if got := Parse(b).SMPB; got != strings.TrimSpace(s) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestV1(t *testing.T) {
	b := make([]byte, V1Size)
	copy(b, "TAG")
	copy(b[3:], "Title that takes all its room.")
	copy(b[33:], "Caf\xe9 \x00rest")
	copy(b[63:], "Album   ")
	b[126] = 9
	got, ok := ParseV1(b)
	if !ok {
		t.Error("not a tag")
	}
	check(t, "v1.1", got, pcm.Tags{Title: "Title that takes all its room.", Artist: "Café", Album: "Album", Track: 9})
	b[125] = 'x' // a comment of 30 bytes
	if got, _ := ParseV1(b); got.Track != 0 {
		t.Errorf("v1.0 has the track %d", got.Track)
	}
	if _, ok := ParseV1(b[1:]); ok {
		t.Error("127 bytes are a tag")
	}
}

func TestMerge(t *testing.T) {
	got := Merge(pcm.Tags{Title: "a"}, pcm.Tags{Title: "b", Artist: "b", Album: "b", Track: 2, Cover: []byte("b")})
	check(t, "merge", got, pcm.Tags{Title: "a", Artist: "b", Album: "b", Track: 2, Cover: []byte("b")})
}

// TestHostileSize reads a small tag that says it is of 256 MB.
func TestHostileSize(t *testing.T) {
	b := append([]byte("ID3\x03\x00\x00\x7f\x7f\x7f\x7f"), frame(3, "TIT2", 0, "\x00T")...)
	b = append(b, "APIC\x7f\xff\xff\xff\x00\x00\x00image/png\x00\x03\x00some"...)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	tag, n, err := Read(bytes.NewReader(b))
	runtime.ReadMemStats(&after)
	if err != nil || n != int64(len(b)) {
		t.Errorf("read %d of %d, %v", n, len(b), err)
	}
	check(t, "hostile", tag.Tags, pcm.Tags{Title: "T", Cover: []byte("some")})
	if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
		t.Errorf("took %d bytes", used)
	}
	if Size(b) != 1<<28-1+HeaderSize {
		t.Errorf("Size is %d", Size(b))
	}
}

func TestReadError(t *testing.T) {
	broken := errors.New("broken")
	if _, _, err := Read(iotest.ErrReader(broken)); err != broken {
		t.Error(err)
	}
	if _, n, err := Read(strings.NewReader("ID3")); n != 3 || err != nil {
		t.Errorf("%d, %v", n, err)
	}
}

func FuzzParse(f *testing.F) {
	for _, name := range []string{"ffmpeg-v23.mp3", "ffmpeg-v24.mp3", "lame.mp3"} {
		b := load(f, name)
		f.Add(b[:Size(b)])
		f.Add(b[len(b)-V1Size:])
	}
	f.Add(tagOf(2, tagUnsync, frame(2, "TT2", 0, "\x01\xff\xfe"), frame(2, "PIC", 0, "\x01PNG\x03\x00\x00x")))
	f.Add(tagOf(4, tagExtended, safe(6), []byte{1, 0}, frame(4, "TIT2", 0x4f, "\x00\x00\x00\x00\x09x")))
	f.Fuzz(func(t *testing.T, b []byte) {
		tag, n, err := Read(bytes.NewReader(b))
		if err != nil || n > int64(len(b)) {
			t.Fatal(n, err)
		}
		if size := Size(b); size > 0 && n != int64(min(size, len(b))) {
			t.Fatalf("read %d of %d", n, size)
		}
		if tag.Track < 0 || tag.Cover != nil && len(tag.Cover) == 0 {
			t.Fatalf("%+v", tag)
		}
		ParseV1(b)
		if len(b) >= V1Size {
			ParseV1(b[len(b)-V1Size:])
		}
	})
}

// TestInflated reads a tag of compressed frames that are a thousand times as
// long: 20 of 32 MB in 640 KB.
func TestInflated(t *testing.T) {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	zero := make([]byte, 1<<20)
	for range 32 {
		w.Write(zero)
	}
	w.Close()
	pack := func(id string, b []byte) []byte { return frame(3, id, 0x80, "\x00\x00\x00\x00"+string(b)) }
	var frames [][]byte
	for range 20 {
		frames = append(frames, pack("PRIV", z.Bytes()))
	}
	frames = append(frames, frame(3, "TIT2", 0, "\x00T"))
	b := tagOf(3, 0, frames...)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	check(t, "inflated", Parse(b).Tags, pcm.Tags{Title: "T"})
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 64<<20 {
		t.Errorf("took %d MB", used>>20)
	}
}
