package sysdec

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
)

var (
	errTaken  = errors.New("taken")
	errBroken = errors.New("broken")
)

// fake is a system whose decoders give a picture for each packet, some packets
// later.
type fake struct {
	delay  int
	sorted bool // the pictures come in the order they are shown, and else in that of the packets
	noOpen error
	fail   map[int]error    // what the nth packet fails with, once
	always map[string]error // what a packet fails with, always

	open_, made, held, packets int
	datas                      [][]byte
	stream                     Stream
}

func (f *fake) open(s Stream) (Codec, error) {
	if f.noOpen != nil {
		return nil, f.noOpen
	}
	f.open_++
	f.made++
	f.stream = s
	return &fakeCodec{f: f}, nil
}

func (f *fake) driver() Driver {
	return Driver{Open: f.open, AnnexB: true, Gone: func(err error) bool { return errors.Is(err, errTaken) }}
}

type fakeCodec struct {
	f   *fake
	has []int64
}

func (c *fakeCodec) Decode(at int64, data []byte) ([]Picture, error) {
	c.f.packets++
	c.f.datas = append(c.f.datas, bytes.Clone(data))
	if err := c.f.fail[c.f.packets]; err != nil {
		return nil, err
	}
	for d, err := range c.f.always {
		if bytes.HasSuffix(data, []byte(d)) {
			return nil, err
		}
	}
	c.has = append(c.has, at)
	return c.give(c.f.delay), nil
}

func (c *fakeCodec) give(but int) (out []Picture) {
	for len(c.has) > but {
		i := 0
		if c.f.sorted {
			for j := range c.has {
				if c.has[j] < c.has[i] {
					i = j
				}
			}
		}
		p := Picture{At: c.has[i]}
		p.Width, p.Height = c.f.stream.Width, c.f.stream.Height
		c.f.held++
		p.Release = func() { c.f.held-- }
		c.has = slices.Delete(c.has, i, i+1)
		out = append(out, p)
	}
	return out
}

func (c *fakeCodec) Flush() ([]Picture, error) { return c.give(0), nil }
func (c *fakeCodec) Reset() error              { c.has = nil; return nil }
func (c *fakeCodec) Close()                    { c.f.open_-- }

func (f *fake) idle(t *testing.T) {
	t.Helper()
	if f.open_ != 0 || f.held != 0 {
		t.Errorf("%d decoders and %d pictures are left", f.open_, f.held)
	}
}

// clip is an H.264 track with B-frames, and its packets.
func clip(t *testing.T) (media.Track, []media.Packet) {
	t.Helper()
	f, err := os.Open("../../../video/testdata/h264.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := container.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	var ps []media.Packet
	track := d.Tracks()[0]
	for {
		p, err := d.ReadPacket()
		if err != nil {
			return track, ps
		}
		if p.Track == track.ID {
			ps = append(ps, p)
		}
	}
}

func open(t *testing.T, d Driver, track media.Track) media.Decoder {
	t.Helper()
	dec, err := d.Platform().New(track)
	if err != nil {
		t.Fatal(err)
	}
	return dec
}

func times(frames []media.Frame) (out []time.Duration) {
	for i := range frames {
		out = append(out, frames[i].PTS)
		frames[i].Done()
	}
	return out
}

func shown(ps []media.Packet) (out []time.Duration) {
	for _, p := range ps {
		out = append(out, p.PTS)
	}
	slices.Sort(out)
	return out
}

func decodeAll(t *testing.T, d media.Decoder, ps []media.Packet) []media.Frame {
	t.Helper()
	var frames []media.Frame
	for _, p := range ps {
		f, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, f...)
	}
	f, err := d.Flush()
	if err != nil {
		t.Fatal(err)
	}
	return append(frames, f...)
}

// The frames come in the order they are shown, whichever that of the system is,
// and after a Reset only those of what follows.
func TestOrder(t *testing.T) {
	track, ps := clip(t)
	for _, sorted := range []bool{false, true} {
		for _, delay := range []int{0, 5} {
			f := &fake{delay: delay, sorted: sorted}
			driver := f.driver()
			if driver.Sorted = sorted; sorted {
				f.delay += 4
			}
			if err := driver.Platform().Supports(track); err != nil {
				t.Fatal(err)
			}
			d := open(t, driver, track)
			for i := range 3 {
				got := decodeAll(t, d, ps)
				if len(got) == 0 || got[0].Width != 64 || got[0].Height != 48 {
					t.Fatalf("%d frames", len(got))
				}
				if at := times(got); !slices.Equal(at, shown(ps)) {
					t.Fatalf("sorted %v, delay %d: %v, want %v", sorted, delay, at, shown(ps))
				}
				d.Reset()
				for _, p := range ps[:i+2] {
					frames, err := d.Decode(p)
					if err != nil {
						t.Fatal(err)
					}
					times(frames)
				}
				if frames, err := d.Decode(media.Packet{}); len(frames) != 0 || err != nil {
					t.Errorf("an empty packet: %d frames, %v", len(frames), err)
				}
				d.Reset()
				if frames, err := d.Decode(ps[1]); len(frames) != 0 || err != nil {
					t.Errorf("after Reset, a packet that is not a key frame: %d frames, %v", len(frames), err)
				}
			}
			frames, _ := d.Decode(ps[0])
			times(frames)
			if err := d.Close(); err != nil {
				t.Error(err)
			}
			if _, err := d.Decode(ps[0]); err == nil {
				t.Error("Decode after Close")
			}
			f.idle(t)
			if f.made != 2 {
				t.Errorf("%d decoders, want that of Supports and one more", f.made)
			}
		}
	}
}

// The frames that an edit does not show have their place among the others, and those
// of the next edit, whose times go back, come after the ones before.
func TestEdits(t *testing.T) {
	track, clip := clip(t)
	const from, length = 300 * time.Millisecond, 500 * time.Millisecond
	var ps []media.Packet
	var want []time.Duration
	for part := range 2 {
		at := time.Duration(part) * length
		for _, p := range clip {
			p.Place = p.PTS - from + at
			if p.PTS = p.Place; p.PTS < at || p.PTS >= at+length {
				p.PTS = media.Hidden
			}
			ps = append(ps, p)
		}
		part := ps[len(ps)-len(clip):]
		for _, p := range slices.SortedFunc(slices.Values(part), func(p, q media.Packet) int { return cmp.Compare(p.Place, q.Place) }) {
			want = append(want, p.PTS)
		}
	}
	for _, sorted := range []bool{false, true} {
		f := &fake{delay: 5, sorted: sorted}
		driver := f.driver()
		driver.Sorted = sorted
		d := open(t, driver, track)
		if got := times(decodeAll(t, d, ps)); !slices.Equal(got, want) {
			t.Errorf("sorted %v: %v, want %v", sorted, got, want)
		}
		d.Close()
		f.idle(t)
	}
}

// A system that sorts the pictures and loses the count of their times is changed at the
// next key frame, after all that it had.
func TestAstray(t *testing.T) {
	track, ps := clip(t)
	f := &fake{delay: 3, sorted: true}
	driver := f.driver()
	driver.Sorted = true
	d := open(t, driver, track)
	decode := func(ps []media.Packet) (n int) {
		for _, p := range ps {
			frames, err := d.Decode(p)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range frames {
				f.Done()
				n++
			}
		}
		return n
	}
	x := d.(*decoder)
	decode(ps[:6])
	x.shown = 1 << 50 // as if a later picture had come
	decode(ps[6:7])
	if !x.astray {
		t.Fatal("a time that goes back is not seen")
	}
	n := slices.IndexFunc(ps[7:], func(p media.Packet) bool { return p.Key }) + 7
	decode(ps[7:n])
	if got := decode(ps[n : n+1]); got != 3 || x.astray {
		t.Errorf("%d frames at the key frame, want the 3 that waited; astray %v", got, x.astray)
	}
	if f.made != 2 {
		t.Errorf("%d codecs, want another", f.made)
	}
	if got := times(decodeAll(t, d, ps[n+1:])); len(got) != len(ps)-n {
		t.Errorf("%d frames after it, want %d", len(got), len(ps)-n)
	}
	d.Close()
	f.idle(t)
}

// The parameter sets go with the first packet, and with the one after a Reset.
func TestAnnexB(t *testing.T) {
	track, ps := clip(t)
	f := &fake{}
	d := open(t, f.driver(), track)
	for _, p := range []media.Packet{ps[0], ps[1], ps[0]} {
		frames, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		times(frames)
	}
	d.Reset()
	frames, _ := d.Decode(ps[0])
	times(frames)
	for i, with := range []bool{true, false, false, true} {
		if b := f.datas[i]; !bytes.HasPrefix(b, []byte{0, 0, 0, 1}) || (b[4]&31 == 7) != with {
			t.Errorf("the packet %d begins with % x", i, b[:5])
		}
	}
	d.Close()
	f.idle(t)
	g := &fake{}
	driver := g.driver()
	driver.AnnexB = false
	d = open(t, driver, track)
	frames, _ = d.Decode(ps[0])
	times(frames)
	if !bytes.Equal(g.datas[0], ps[0].Data) || !bytes.Equal(g.stream.Box, track.CodecPrivate) {
		t.Error("a system that takes the packets of the file has others")
	}
	d.Close()
}

// The system takes the decoder, at any packet: it says that it lost the place, and
// goes on at the key frame, whenever there are decoders again.
func TestLost(t *testing.T) {
	track, ps := clip(t)
	for n := 1; n <= 4; n++ {
		f := &fake{fail: map[int]error{n: errTaken}}
		d := open(t, f.driver(), track)
		var err error
		for _, p := range ps {
			var frames []media.Frame
			frames, err = d.Decode(p)
			times(frames)
			if err != nil {
				break
			}
		}
		if !errors.Is(err, media.ErrLost) || !errors.Is(err, errTaken) {
			t.Fatalf("at packet %d: %v", n, err)
		}
		f.noOpen = errTaken
		for range 100 {
			d.Reset()
			if _, err := d.Decode(ps[0]); !errors.Is(err, media.ErrLost) {
				t.Fatalf("with no decoder: %v", err)
			}
		}
		f.noOpen = nil
		d.Reset()
		if got := times(decodeAll(t, d, ps)); !slices.Equal(got, shown(ps)) {
			t.Errorf("after it: %v", got)
		}
		d.Close()
		f.idle(t)
	}
}

// A system that takes the decoder at the same packet every time, after frames, is not
// asked for ever: the packet is damaged.
func TestTakenAtTheSamePacket(t *testing.T) {
	track, ps := clip(t)
	f := &fake{always: map[string]error{string(ps[6].Data[4:]): errTaken}}
	d := open(t, f.driver(), track)
	n := 0
	var err error
	for ; n < 1000 && !errors.Is(err, media.ErrFormat); n++ {
		d.Reset()
		for _, p := range ps[:7] {
			var frames []media.Frame
			frames, err = d.Decode(p)
			times(frames)
		}
		if err == nil {
			t.Fatal("it did not fail")
		}
	}
	if n < 10 || n > 100 {
		t.Errorf("it is asked for %d times", n)
	}
	d.Close()
	f.idle(t)
}

// A damaged packet is an error the second time, and the frames after the next key
// frame come still.
func TestDamaged(t *testing.T) {
	track, ps := clip(t)
	for _, cut := range []bool{false, true} { // the system fails, or the packet does not add up
		f := &fake{always: map[string]error{}}
		bad := slices.Clone(ps)
		if cut {
			bad[2].Data = bad[2].Data[:len(bad[2].Data)-1]
		} else {
			f.always[string(ps[2].Data[4:])] = errBroken
		}
		d := open(t, f.driver(), track)
		var errs []error
		for range 3 {
			for _, p := range bad {
				frames, err := d.Decode(p)
				times(frames)
				if err != nil {
					errs = append(errs, err)
					break
				}
			}
			if frames, err := d.Flush(); len(frames) != 0 || err != nil {
				t.Errorf("Flush after a failure: %d frames, %v", len(frames), err)
			}
			d.Reset()
		}
		if len(errs) != 3 || !errors.Is(errs[0], media.ErrLost) || !errors.Is(errs[1], media.ErrFormat) {
			t.Errorf("the errors are %v", errs)
		}
		f.always = nil
		if got := times(decodeAll(t, d, ps)); len(got) != len(ps) {
			t.Errorf("%d frames after it, want %d", len(got), len(ps))
		}
		d.Close()
		f.idle(t)
	}
}

// Two packets that no edit shows are not the same one.
func TestDamagedHidden(t *testing.T) {
	track, ps := clip(t)
	for i := range ps {
		ps[i].PTS = media.Hidden
	}
	f := &fake{fail: map[int]error{3: errBroken, 3 + 8: errBroken}}
	d := open(t, f.driver(), track)
	for range 2 {
		var err error
		for i := 0; err == nil && i < len(ps); i++ {
			_, err = d.Decode(ps[i])
		}
		if !errors.Is(err, media.ErrLost) {
			t.Errorf("another packet is not tried again: %v", err)
		}
		d.Reset()
	}
	d.Close()
}

func TestUnsupported(t *testing.T) {
	track, _ := clip(t)
	advice := media.ErrPlatform{Why: "install it"}
	for _, c := range []struct {
		f     *fake
		track media.Track
		want  string
	}{
		{&fake{noOpen: errBroken}, track, "video: this computer has no decoder for H.264 of 64x48 in 8 bits (broken)"},
		{&fake{noOpen: fmt.Errorf("opening: %w", advice)}, track, "video: install it"},
		{&fake{}, media.Track{Codec: media.H264}, "video: the file does not say the parameters of its H.264 track"},
		{&fake{noOpen: errBroken}, media.Track{Codec: media.VP8, Width: 8, Height: 8}, "video: this computer has no decoder for VP8 of 8x8 in 8 bits (broken)"},
		{&fake{}, media.Track{Codec: media.VP9}, "video: the file does not say the size of its VP9 track"},
		{&fake{}, media.Track{Codec: media.Opus, Width: 8, Height: 8}, "video: this computer has no decoder for Opus"},
	} {
		if err := c.f.driver().Platform().Supports(c.track); fmt.Sprint(err) != c.want || !errors.Is(err, media.ErrUnsupported) {
			t.Errorf("%v\nwant %s", err, c.want)
		}
	}
	// It cannot tell now, and says so when it plays.
	if err := (&fake{noOpen: errTaken}).driver().Platform().Supports(track); err != nil {
		t.Error(err)
	}
}

// A system that fails at them gets no pictures from before the key frame that it starts at,
// and the others do.
func TestFromKey(t *testing.T) {
	b, err := os.Open("testdata/h264-high.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	c, err := container.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	var ps []media.Packet
	for {
		p, err := c.ReadPacket()
		if err != nil {
			break
		}
		ps = append(ps, p)
	}
	const key = 5 // it has three after it that are shown before
	if !ps[key].Key || ps[key+3].PTS > ps[key].PTS || ps[key+4].PTS < ps[key].PTS {
		t.Fatal("the clip is another")
	}
	for _, from := range []bool{false, true} {
		f := &fake{}
		d := open(t, Driver{Open: f.open, FromKey: from}, c.Tracks()[0])
		send := func(ps []media.Packet) (got int) {
			f.packets = 0
			for _, p := range ps {
				frames, err := d.Decode(p)
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range frames {
					m.Done()
				}
			}
			return f.packets
		}
		if n := send(ps); n != len(ps) {
			t.Errorf("FromKey %v: %d packets from the start, want %d", from, n, len(ps))
		}
		d.Reset()
		want := len(ps) - key
		if from {
			want -= 3
		}
		if n := send(ps[key:]); n != want {
			t.Errorf("FromKey %v: %d packets from a key frame, want %d", from, n, want)
		}
		d.Close()
		f.idle(t)
	}
}
