package aac

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
)

func TestConfig(t *testing.T) {
	for _, c := range []struct {
		name string
		asc  []byte
		want config
	}{
		{"LC", []byte{0x12, 0x10}, config{object: 2, core: 2, coreRate: 44100, rate: 44100, index: 4, layout: 2, channels: 2}},
		{"HE-AAC", []byte{0x2b, 0x11, 0x88}, config{object: 5, core: 2, coreRate: 24000, rate: 48000, index: 6, layout: 2, channels: 2}},
		{"7.1", []byte{0x11, 0xb8}, config{object: 2, core: 2, coreRate: 48000, rate: 48000, index: 3, layout: 7, channels: 8}},
		{"a rate of its own", []byte{0x17, 0x80, 0x5d, 0xc0, 0x08}, config{object: 2, core: 2, coreRate: 48000, rate: 48000, index: 15, layout: 1, channels: 1}},
	} {
		if got, err := parseConfig(c.asc); err != nil || got != c.want {
			t.Errorf("%s: %+v, %v, want %+v", c.name, got, err, c.want)
		}
	}
	for _, b := range [][]byte{nil, {0x12}, {0, 0}, {0x16, 0x90}} {
		if c, err := parseConfig(b); err == nil {
			t.Errorf("%x: %+v, want an error", b, c)
		}
	}
}

func packets(t *testing.T, d media.Demuxer) (all []media.Packet) {
	t.Helper()
	for {
		p, err := d.ReadPacket()
		if err == io.EOF {
			return all
		}
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, p)
	}
}

// The frames of an ADTS file are the packets of the MP4 that it was made from,
// a delay later, and their headers those that adts makes.
func TestADTS(t *testing.T) {
	file, err := os.ReadFile("testdata/chirp.aac")
	if err != nil {
		t.Fatal(err)
	}
	m4a, err := os.ReadFile("testdata/chirp.m4a")
	if err != nil {
		t.Fatal(err)
	}
	dmx, err := container.Open(bytes.NewReader(m4a))
	if err != nil {
		t.Fatal(err)
	}
	want := packets(t, dmx)
	track := dmx.Tracks()[0]
	if track.Codec != media.AAC || track.Duration != 700*time.Millisecond || want[0].PTS >= 0 {
		t.Fatalf("the MP4: %+v, from %v", track, want[0].PTS)
	}
	junk := append([]byte{0xff, 0xf1, 1, 2}, file...)
	for name, src := range map[string]io.Reader{
		"file": bytes.NewReader(file), "stream": struct{ io.Reader }{bytes.NewReader(file)}, "after junk": bytes.NewReader(junk),
	} {
		s, seek := isSeeker(src)
		d, err := openADTS(s, seek)
		if err != nil {
			t.Fatal(err)
		}
		got := packets(t, d)
		length := time.Duration(0)
		if seek {
			length = d.time(int64(len(want)))
		}
		if len(got) != len(want) || d.Duration() != length || !bytes.Equal(d.track.CodecPrivate, track.CodecPrivate[:2]) {
			t.Fatalf("%s: %d packets in %v, want %d in %v; config %x", name, len(got), d.Duration(), len(want), length, d.track.CodecPrivate)
		}
		var again []byte
		for i, p := range got {
			if !bytes.Equal(p.Data, want[i].Data) || p.PTS != d.time(int64(i)) {
				t.Errorf("%s: packet %d differs, at %v", name, i, p.PTS)
			}
			h, ok := d.c.adts(len(p.Data))
			if !ok {
				t.Fatal("no header")
			}
			again = append(append(again, h[:]...), p.Data...)
		}
		// The bits of the buffer's fullness are not the encoder's.
		for i := range again {
			if again[i]|0x1f != file[i]|0x1f && again[i]|3 != file[i]|3 {
				t.Fatalf("%s: byte %d is %x, want %x", name, i, again[i], file[i])
			}
		}
		for _, at := range []time.Duration{0, 30 * time.Millisecond, 300 * time.Millisecond, time.Hour} {
			got, err := d.Seek(at)
			if !seek {
				if err != media.ErrNoSeek {
					t.Errorf("%s: a seek: %v", name, err)
				}
				continue
			}
			p, e := d.ReadPacket()
			if err != nil || at < d.Duration() && (e != nil || p.PTS != got || p.PTS > at || p.PTS+p.Duration <= at) || at >= d.Duration() && e != io.EOF {
				t.Errorf("%s: a seek to %v: at %v (%v), a packet at %v (%v)", name, at, got, err, p.PTS, e)
			}
		}
	}
}

// A frame of several blocks is not decoded, and one in the middle of a file is damage.
func TestADTSBlocks(t *testing.T) {
	file, err := os.ReadFile("testdata/chirp.aac")
	if err != nil {
		t.Fatal(err)
	}
	h, _ := parseADTS(file)
	whole, err := openADTS(bytes.NewReader(file), true)
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.Clone(file)
	damaged[h.size+6] |= 1
	d, err := openADTS(bytes.NewReader(damaged), true)
	if err != nil || d.count != whole.count {
		t.Fatalf("damaged: %v", err)
	}
	for i := range d.count {
		if _, err := d.ReadPacket(); err != nil {
			t.Fatalf("the packet %d: %v", i, err)
		}
	}
	damaged[6] |= 1
	if _, err := openADTS(bytes.NewReader(damaged), true); !errors.Is(err, media.ErrUnsupported) {
		t.Errorf("a file of several blocks: %v", err)
	}
}

// What is between the frames, such as the ID3 tag before each segment of an HLS
// stream saved as one file, does not move the places of a seek.
func TestADTSTags(t *testing.T) {
	file, err := os.ReadFile("testdata/chirp.aac")
	if err != nil {
		t.Fatal(err)
	}
	src, err := openADTS(bytes.NewReader(file), true)
	if err != nil {
		t.Fatal(err)
	}
	frames := packets(t, src)
	tag := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x3f"), make([]byte, 63)...)
	var tagged []byte
	for i := range 2000 { // the data of each starts with its number
		if i%50 == 0 {
			tagged = append(tagged, tag...)
		}
		data := bytes.Clone(frames[i%len(frames)].Data)
		binary.BigEndian.PutUint32(data, uint32(i))
		h, _ := src.c.adts(len(data))
		tagged = append(append(tagged, h[:]...), data...)
	}
	d, err := openADTS(bytes.NewReader(tagged), true)
	if err != nil {
		t.Fatal(err)
	}
	if d.Duration() != d.time(2000) {
		t.Errorf("it lasts %v, want %v", d.Duration(), d.time(2000))
	}
	for _, n := range []int64{0, 49, 50, 700, 1999} {
		at, err := d.Seek(d.time(n))
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.ReadPacket()
		if err != nil {
			t.Fatal(err)
		}
		if got := binary.BigEndian.Uint32(p.Data); int64(got) != n || at != d.time(n) || p.PTS != at {
			t.Errorf("a seek to the frame %d gives the frame %d, at %v", n, got, p.PTS)
		}
	}
}

// A seek to the start gives the packets before it, for the decoder's state.
func TestPriming(t *testing.T) {
	b, err := os.ReadFile("testdata/h264-aac.mp4")
	if err != nil {
		t.Fatal(err)
	}
	dmx, err := container.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	all := packets(t, dmx)
	if _, err := dmx.Seek(0); err != nil {
		t.Fatal(err)
	}
	if got := packets(t, dmx); len(got) != len(all) || got[0].PTS != all[0].PTS {
		t.Errorf("%d packets from %v after a seek to the start, want %d from %v", len(got), got[0].PTS, len(all), all[0].PTS)
	}
}
