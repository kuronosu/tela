package sysdec

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
)

const tenth = 100 * time.Millisecond // a frame of the clip

// cutClip is that of clip with two edits, which leave out the frames of the media from
// one to another. Between them there is no key frame.
func cutClip(t *testing.T, from, to int) (media.Track, []media.Packet) {
	t.Helper()
	b, err := os.ReadFile("../../../video/testdata/h264.mp4")
	if err != nil {
		t.Fatal(err)
	}
	be := binary.BigEndian
	const start, frame = 2048, 1024 // of the media, in its ticks
	i := bytes.Index(b, []byte("elst")) + 8
	e := be.AppendUint32(nil, 2)
	for _, x := range [][2]int{{100 * from, start}, {2000 - 100*to, start + frame*to}} {
		e = be.AppendUint32(e, uint32(x[0]))
		e = be.AppendUint32(e, uint32(x[1]))
		e = be.AppendUint32(e, 1<<16)
	}
	b = slices.Concat(b[:i], e, b[i+16:])
	for _, box := range []string{"moov", "trak", "edts", "elst"} {
		size := b[bytes.Index(b, []byte(box))-4:]
		be.PutUint32(size, be.Uint32(size)+12)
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

// sorter is a decoder that shows the pictures in their order and sorts the times apart:
// the first one goes to the first picture.
type sorter struct {
	order []int // the picture of each packet that comes
	delay int
	pics  []int
	times []int64
}

func (c *sorter) Decode(at int64, _ []byte) ([]Picture, error) {
	c.pics, c.times, c.order = append(c.pics, c.order[0]), append(c.times, at), c.order[1:]
	return c.give(c.delay), nil
}

func (c *sorter) give(but int) (out []Picture) {
	slices.Sort(c.pics)
	slices.Sort(c.times)
	for len(c.pics) > but {
		p := Picture{At: c.times[0]}
		p.Width, p.Height = 1000+c.pics[0], 1
		c.pics, c.times = c.pics[1:], c.times[1:]
		out = append(out, p)
	}
	return out
}

func (c *sorter) Flush() ([]Picture, error) { return c.give(0), nil }
func (c *sorter) Reset() error              { c.pics, c.times = nil, nil; return nil }
func (c *sorter) Close()                    {}

// A part that is cut out where there is no key frame after it is decoded and not shown,
// and all the frames around it are, also those that are decoded before the cut and shown
// after it.
func TestCut(t *testing.T) {
	_, whole := clip(t)
	var order []int
	for _, p := range whole {
		order = append(order, int(p.PTS/tenth))
	}
	for _, c := range [][2]int{{6, 8}, {3, 7}, {3, 9}, {5, 9}, {4, 8}, {4, 5}} {
		from, to := c[0], c[1]
		track, ps := cutClip(t, from, to)
		if len(ps) != len(whole) {
			t.Fatalf("%v: %d packets, want all %d", c, len(ps), len(whole))
		}
		for _, sorted := range []bool{false, true} {
			t.Run(fmt.Sprint(c, sorted), func(t *testing.T) {
				var codec Codec = &fakeCodec{f: &fake{}}
				if sorted {
					codec = &sorter{delay: 3, order: order}
				}
				d := open(t, Driver{AnnexB: true, Sorted: sorted, Open: func(Stream) (Codec, error) { return codec, nil }}, track)
				var got, want []int
				for i, f := range decodeAll(t, d, ps) {
					if f.PTS == media.Hidden {
						continue
					}
					if sorted {
						got = append(got, f.Width-1000)
					} else {
						got = append(got, i)
					}
					if at := time.Duration(len(got)-1) * tenth; f.PTS != at {
						t.Errorf("a frame at %v, want %v", f.PTS, at)
					}
				}
				for i := range len(whole) {
					if i < from || i >= to {
						want = append(want, i)
					}
				}
				if !slices.Equal(got, want) {
					t.Errorf("the frames of the media %v, want %v", got, want)
				}
			})
		}
	}
}

// whole is a Codec that gives pictures of the whole size at once, whose samples tell their
// place.
type whole struct{ Stream }

func (w whole) Decode(at int64, data []byte) ([]Picture, error) {
	if w.Left != 0 || w.Top != 0 || w.Width%8 != 0 || w.Height%8 != 0 {
		return nil, fmt.Errorf("a stream of %dx%d at %d, %d", w.Width, w.Height, w.Left, w.Top)
	}
	p := Picture{At: at}
	p.Width, p.Height, p.BitDepth = w.Width, w.Height, w.BitDepth
	size := (w.BitDepth + 7) / 8
	for i := range p.Planes {
		width, height := w.Width, w.Height
		if i > 0 {
			width, height = width/2, height/2
		}
		p.Stride[i] = size*width + 8
		p.Planes[i] = make([]byte, p.Stride[i]*height)
		for y := range height {
			for x := range width {
				p.Planes[i][y*p.Stride[i]+size*x] = byte(x + 3*y)
			}
		}
	}
	return []Picture{p}, nil
}
func (whole) Flush() ([]Picture, error) { return nil, nil }
func (whole) Reset() error              { return nil }
func (whole) Close()                    {}

// The systems get streams that cut nothing at the left or the top, whether the file or a
// packet says it, and what they give is cut.
func TestWhole(t *testing.T) {
	for _, name := range []string{"h264-corner.mp4", "h265-corner.mp4"} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := container.Open(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		track := f.Tracks()[0]
		file, err := nal.Parse(track)
		if err != nil || file.Left != 6 || file.Top != 4 {
			t.Fatalf("%s: %+v, %v", name, file, err)
		}
		all, box := file.Whole(track.Codec, track.CodecPrivate)
		track.CodecPrivate = box
		again, err := nal.Parse(track)
		if err != nil || again.Left != 0 || again.Top != 0 || again.Width != all.Width || again.Height != all.Height ||
			again.Reorder != file.Reorder || again.Matrix != file.Matrix || again.FullRange != file.FullRange ||
			!slices.EqualFunc(again.Sets, all.Sets, bytes.Equal) {
			t.Errorf("%s: %+v became %+v, %v", name, file, again, err)
		}
		track = f.Tracks()[0]

		var streams []Stream
		d := open(t, Driver{Open: func(s Stream) (Codec, error) {
			streams = append(streams, s)
			return whole{s}, nil
		}}, track)
		p, err := f.ReadPacket()
		if err != nil {
			t.Fatal(err)
		}
		var sets []byte
		for _, s := range file.Sets {
			sets = append(binary.BigEndian.AppendUint32(sets, uint32(len(s))), s...)
		}
		if got := nal.Whole(track.Codec, append(sets, p.Data...), file.LengthSize); !bytes.HasSuffix(got, p.Data) ||
			!bytes.Contains(got, all.Sets[len(all.Sets)-2]) || bytes.Contains(got, file.Sets[len(file.Sets)-2]) {
			t.Errorf("%s: the sets of a packet are not whole", name)
		}
		if got := nal.Whole(track.Codec, p.Data, file.LengthSize); &got[0] != &p.Data[0] {
			t.Errorf("%s: a packet without sets is copied", name)
		}
		frames, err := d.Decode(p)
		more, _ := d.Flush()
		if frames = append(frames, more...); err != nil || len(frames) != 1 {
			t.Fatalf("%s: %d frames, %v", name, len(frames), err)
		}
		m := frames[0]
		if m.Width != 124 || m.Height != 70 {
			t.Fatalf("%s: a frame of %dx%d", name, m.Width, m.Height)
		}
		for i, plane := range m.Planes {
			w, h, first := 124, 70, 6+3*4
			if i > 0 {
				w, h, first = 62, 35, 3+3*2
			}
			if a, b := plane[0], plane[(h-1)*m.Stride[i]+w-1]; int(a) != first || b != byte(first+w-1+3*(h-1)) {
				t.Errorf("%s: the corners of the plane %d are %d and %d", name, i, a, b)
			}
		}
	}
}

// A packet of a stream without colors may cut an odd number of columns and rows, and its
// picture comes in 4:2:0 all the same.
func TestCutOdd(t *testing.T) {
	for _, depth := range []int{8, 10} {
		size := (depth + 7) / 8
		f := media.Frame{Width: 4, Height: 4, BitDepth: depth}
		for i := range f.Planes {
			w, h := 4, 4
			if i > 0 {
				w, h = 2, 2
			}
			f.Stride[i] = size * w
			for n := range w * h {
				f.Planes[i] = append(f.Planes[i], []byte{byte(n), 0xee}[:size]...)
			}
		}
		cut(&f, nal.Params{Left: 1, Top: 1, Width: 3, Height: 3})
		for i, want := range [][]byte{{5, 6, 7, 9, 10, 11, 13, 14, 15}, {0, 1, 2, 3}, {0, 1, 2, 3}} {
			w := 3
			if i > 0 {
				w = 2
			}
			var got []byte
			for n := range want {
				got = append(got, f.Planes[i][n/w*f.Stride[i]+n%w*size])
			}
			if f.Width != 3 || f.Height != 3 || !bytes.Equal(got, want) {
				t.Errorf("%d bits: the plane %d has %v, want %v", depth, i, got, want)
			}
		}
	}
}
