package media

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// parts is a Platform whose decoders keep one frame back and tell, in log, what is
// asked of them. It has none for H.264.
type parts struct{ log []string }

func (p *parts) Supports(t Track) error {
	if t.Codec == H264 {
		return ErrPlatform{Why: "it has none"}
	}
	return nil
}

func (p *parts) New(t Track) (Decoder, error) {
	if err := p.Supports(t); err != nil {
		return nil, err
	}
	p.log = append(p.log, "open "+t.CodecName)
	return &part{p: p, name: t.CodecName}, nil
}

type part struct {
	p    *parts
	name string
	has  []Frame
}

func (d *part) Decode(p Packet) ([]Frame, error) {
	d.has = append(d.has, Frame{PTS: p.PTS})
	if len(d.has) < 2 {
		return nil, nil
	}
	f := d.has[:1:1]
	d.has = d.has[1:]
	return f, nil
}

func (d *part) Flush() ([]Frame, error) { f := d.has; d.has = nil; return f, nil }
func (d *part) Reset()                  { d.has = nil }
func (d *part) Close() error            { d.p.log = append(d.p.log, "close "+d.name); return nil }

// Each part of a track gets its decoder, at a key frame, once the frames of the one
// before are out. Nothing comes of a part that nobody decodes, and what follows it plays.
func TestChange(t *testing.T) {
	p := &parts{}
	SetPlatform(p)
	defer SetPlatform(nil)
	a, b, c := Track{Codec: HEVC, CodecName: "a"}, &Track{Codec: HEVC, CodecName: "b"}, &Track{Codec: H264, CodecName: "c"}
	d, err := DecoderFor(a)
	if err != nil {
		t.Fatal(err)
	}
	var got []time.Duration
	fails := 0
	take := func(frames []Frame, err error) {
		t.Helper()
		if errors.Is(err, ErrUnsupported) {
			fails++
		} else if err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			got = append(got, f.PTS)
		}
	}
	expect := func(log string, frames ...time.Duration) {
		t.Helper()
		if !slices.Equal(got, frames) {
			t.Errorf("the frames are %v, want %v", got, frames)
		}
		if s := fmt.Sprint(p.log); s != log {
			t.Errorf("%s, want %s", s, log)
		}
		got, p.log = nil, nil
	}
	send := func(at time.Duration, key bool, config *Track) {
		t.Helper()
		take(d.Decode(Packet{PTS: at, Key: key, Config: config}))
	}

	send(0, true, nil)
	send(1, false, nil)
	send(2, false, b) // which does not begin with a key frame
	send(3, true, b)
	send(4, false, b)
	send(5, true, c)
	send(6, false, c)
	send(7, true, c)
	expect("[open a close a open b close b]", 0, 1, 3, 4)
	if fails != 1 {
		t.Errorf("the part without a decoder failed %d times", fails)
	}
	send(8, true, nil)
	take(d.Flush())
	expect("[open a]", 8)

	// A seek to another part leaves out what the decoder had.
	send(0, true, nil)
	d.Reset()
	send(3, true, b)
	take(d.Flush())
	expect("[close a open b]", 3)
	// And one within a part that failed asks again.
	send(5, true, c)
	d.Reset()
	send(7, true, c)
	if fails != 3 {
		t.Errorf("after a seek: %d failures", fails)
	}
	send(8, true, nil)
	d.Close()
	expect("[close b open a close a]")
}
