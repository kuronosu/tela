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
