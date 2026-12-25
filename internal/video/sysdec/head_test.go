package sysdec

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
)

// The tests of the streams of VP8, VP9 and AV1, whose headers package head reads.

// packets are those of a file with one track.
func packets(t *testing.T, path string) (media.Track, []media.Packet) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := container.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	var ps []media.Packet
	for {
		p, err := d.ReadPacket()
		if err != nil {
			return d.Tracks()[0], ps
		}
		ps = append(ps, p)
	}
}

// maker is a system whose decoders give the pictures some packets later, and none of
// those that are not shown.
type maker struct {
	delay   int
	streams []Stream // those that it was asked for
	datas   [][]byte
	fake    fake
}

func (m *maker) driver() Driver {
	return Driver{AnnexB: true, Sorted: true, Open: func(s Stream) (Codec, error) {
		m.streams = append(m.streams, s)
		m.fake.stream, m.fake.delay = s, m.delay
		m.fake.open_++
		return &headCodec{m, &fakeCodec{f: &m.fake}}, nil
	}}
}

type headCodec struct {
	m *maker
	*fakeCodec
}

func (c *headCodec) Decode(at int64, data []byte) ([]Picture, error) {
	c.m.datas = append(c.m.datas, bytes.Clone(data))
	if !head.Shown(c.m.fake.stream.Codec, data) {
		return nil, nil
	}
	return c.fakeCodec.Decode(at, data)
}

// The frames come with their times, also when a packet that is not shown has that of
// another, and with their size, which another decoder makes when it changes. That one is
// asked for after the frames of the one before.
func TestHeads(t *testing.T) {
	for _, c := range []struct {
		file    string
		streams int // with the one that the file makes
	}{
		{"testdata/vp8.webm", 1},
		{"testdata/vp8-sizes.webm", 2},
		{"testdata/vp9.webm", 2}, // the file does not say that its range is full
		{"testdata/vp9-10bit.mp4", 1},
		{"testdata/vp9-sizes.webm", 2},
		{"testdata/av1.mp4", 1},
		{"testdata/av1-10bit.webm", 1},
		{"testdata/av1-sizes.webm", 2},
		{"../../../video/av1/testdata/av1-160x90.ivf", 2}, // without a box
	} {
		t.Run(c.file, func(t *testing.T) {
			track, ps := packets(t, c.file)
			m := &maker{delay: 3}
			d := open(t, m.driver(), track)
			var want []time.Duration
			for _, p := range ps {
				if head.Shown(track.Codec, p.Data) {
					want = append(want, p.PTS)
				}
			}
			for n := range 2 {
				frames := decodeAll(t, d, ps)
				for i, f := range frames {
					w, h := track.Width, track.Height
					if len(ps) == 16 && i >= 8 {
						w, h = 98, 66
					}
					if f.Width != w || f.Height != h {
						t.Errorf("the frame %d is of %dx%d, want %dx%d", i, f.Width, f.Height, w, h)
					}
				}
				if got := times(frames); !slices.Equal(got, want) {
					t.Errorf("%v, want %v", got, want)
				}
				if n == 0 && len(m.streams) != c.streams {
					t.Errorf("%d decoders, want %d", len(m.streams), c.streams)
				}
				d.Reset()
			}
			for i, data := range m.datas {
				p := ps[i%len(ps)]
				if track.Codec != media.AV1 {
					if !bytes.Equal(data, p.Data) {
						t.Errorf("the packet %d is not that of the file", i)
					}
				} else if p.Key != (head.Sequence(data) != nil) || !bytes.HasSuffix(data, head.Undelimited(p.Data)) || data[0]>>3 == 2 {
					t.Errorf("the packet %d begins with % x", i, data[:4])
				}
			}
			last := m.streams[len(m.streams)-1]
			if (last.Box == nil) != (track.Codec == media.VP8) {
				t.Errorf("the box is %x", last.Box)
			}
			d.Close()
			m.fake.idle(t)
		})
	}
}

// The packets of a part with another sequence header are not those of the file: after a
// seek to the start, whose packets have none, it is that of the file again.
func TestSequenceOfTheFile(t *testing.T) {
	track, ps := packets(t, "testdata/av1.mp4")
	_, others := packets(t, "testdata/av1-sizes.webm")
	m := &maker{}
	d := open(t, m.driver(), track)
	for _, p := range []media.Packet{ps[0], others[8], ps[8]} {
		frames, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		times(frames)
	}
	d.Reset()
	frames, err := d.Decode(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	times(frames)
	of := func(i int) []byte { return head.Sequence(m.datas[i]) }
	if !bytes.Equal(of(0), Stream{Codec: media.AV1, Box: track.CodecPrivate}.sequence()) || !bytes.Equal(of(2), of(1)) ||
		bytes.Equal(of(1), of(0)) || !bytes.Equal(of(3), of(0)) {
		t.Errorf("the sequence headers are %x, %x, %x, %x", of(0), of(1), of(2), of(3))
	}
	if len(m.streams) != 3 || m.streams[1].Width != 98 || m.streams[2].Width != 131 {
		t.Errorf("%d decoders", len(m.streams))
	}
	d.Close()
	m.fake.idle(t)
}

// A driver that has only 4:2:0 is not asked for anything else. If only the first key
// frame says so, that is an error for good, so that Tela's own takes over with no frame
// lost.
func TestPixels(t *testing.T) {
	const why = "video: this computer has no decoder for %v but in 4:2:0 of 8 or 10 bits"
	for _, file := range []string{"vp9/testdata/vp9-444-160x90.ivf", "vp9/testdata/vp9-440-160x90.ivf", "av1/testdata/av1-mono-160x90.ivf"} {
		track, ps := packets(t, "../../../video/"+file)
		m := &maker{}
		d := open(t, m.driver(), track)
		_, err := d.Decode(ps[0])
		if !errors.Is(err, media.ErrUnsupported) || errors.Is(err, media.ErrLost) || len(m.streams) != 1 {
			t.Errorf("%s: %v, and %d decoders", file, err, len(m.streams))
		}
		d.Close()
		m.fake.idle(t)

		if track.Codec == media.AV1 {
			seq := head.Sequence(ps[0].Data)
			p, _ := head.Key(track.Codec, head.Parse(track), nil, seq)
			track.CodecPrivate = head.Box(track.Codec, p, nil, seq)
			if err := m.driver().Platform().Supports(track); fmt.Sprint(err) != fmt.Sprintf(why, track.Codec) {
				t.Errorf("%s: %v", file, err)
			}
		}

		driver := m.driver()
		driver.AnyPixels = true
		d = open(t, driver, track)
		if got := times(decodeAll(t, d, ps)); len(got) != len(ps) {
			t.Errorf("%s: %d frames, want %d", file, len(got), len(ps))
		}
		d.Close()
		m.fake.idle(t)
	}
}
