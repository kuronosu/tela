package videotoolbox

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

func shared(t *testing.T, file string) (media.Track, []media.Packet) {
	t.Helper()
	return sysdectest.Read(t, "../sysdec/testdata/"+file)
}

// The clips of VP9 and AV1 give the frames that are shown, with their depth and range,
// by a session of their box.
func TestCodecs(t *testing.T) {
	for _, c := range sysdectest.Clips {
		if c.Codec != media.VP9 && c.Codec != media.AV1 {
			continue
		}
		t.Run(c.File, func(t *testing.T) {
			track, ps := shared(t, c.File)
			f := &fake{}
			d := newDecoder(t, f, track)
			for range 2 {
				frames := decodeAll(t, d, ps)
				if len(frames) != c.Frames {
					t.Errorf("%d frames, want %d", len(frames), c.Frames)
				}
				for i, m := range frames {
					w, h := c.Width, c.Height
					if strings.Contains(c.File, "-sizes.") && i >= sysdectest.Change {
						w, h = 98, 66
					}
					if m.Width != w || m.Height != h || m.BitDepth != c.Depth || m.FullRange != c.FullRange {
						t.Errorf("the frame %d is of %dx%d in %d bits, full range %v", i, m.Width, m.Height, m.BitDepth, m.FullRange)
					}
				}
				if got := times(frames); !slices.IsSorted(got) {
					t.Errorf("the times %v", got)
				}
				d.Reset()
			}
			d.Close()
			if f.registered != 1 {
				t.Errorf("the decoders are registered %d times", f.registered)
			}
			for _, s := range f.streams {
				if s.Codec != c.Codec || c.Codec == media.VP9 && len(s.Box) != 12 || c.Codec == media.AV1 && head.Sequence(s.Box[4:]) == nil {
					t.Errorf("a session of %v with the box %x", s.Codec, s.Box)
				}
			}
			f.isFree(t)
		})
	}
}

// What there is no decoder of is refused with the reason, and so is what fails without
// hardware for it. With it, the reason is that of the failure, or it is waited for.
func TestRefused(t *testing.T) {
	vp8, _ := shared(t, "vp8.webm")
	vp9, _ := shared(t, "vp9-10bit.mp4")
	av1, _ := shared(t, "av1.mp4")
	bare := av1
	bare.CodecPrivate = nil
	parts := map[media.Codec]bool{media.VP9: true, media.AV1: true}
	for _, c := range []struct {
		name  string
		f     *fake
		track media.Track
		want  string
	}{
		{"VP8", &fake{parts: parts}, vp8, "macOS has no decoder of VP8"},
		{"VP9", &fake{noOpen: noDecoder}, vp9, "this Mac has no decoder of VP9"},
		{"AV1", &fake{noOpen: notAvailable}, av1, "this Mac has no decoder of AV1"},
		{"AV1 without its parameters", &fake{}, bare, "this Mac has no decoder of AV1"},
		{"AV1 without its parameters and with hardware", &fake{parts: parts}, bare, ""},
		{"AV1 that it only says it has", &fake{noOpen: noDecoder, parts: parts}, av1, "this Mac has no decoder of AV1"},
		{"an older macOS", &fake{old: true, parts: parts}, vp9, "this version of macOS has no decoder of VP9"},
		{"another failure", &fake{noOpen: badData, parts: parts}, vp9, "this computer has no decoder for VP9 of 131x75 in 10 bits (open: the data is damaged)"},
		{"not now", &fake{noOpen: notAvailable, parts: parts}, av1, ""},
	} {
		p := driver(c.f).Platform()
		for range 2 {
			err := p.Supports(c.track)
			if c.want == "" && err != nil || c.want != "" && (fmt.Sprint(err) != "video: "+c.want || !errors.As(err, new(media.ErrPlatform))) {
				t.Errorf("%s: %v", c.name, err)
			}
		}
		if c.track.Codec == media.VP8 != (c.f.registered == 0) || c.f.registered > 1 {
			t.Errorf("%s: the decoders are registered %d times", c.name, c.f.registered)
		}
		if len(decoders.all) != 0 {
			t.Errorf("%s: %d decoders are left", c.name, len(decoders.all))
		}
		c.f.isFree(t)
	}
}

// AV1 whose file does not have the sequence header is decoded with that of the key frame.
func TestParametersOfKeyFrame(t *testing.T) {
	track, ps := shared(t, "av1-10bit.webm")
	track.CodecPrivate = nil
	f := &fake{parts: map[media.Codec]bool{media.AV1: true}}
	d := newDecoder(t, f, track)
	frames := decodeAll(t, d, ps)
	if len(frames) != 24 || frames[0].BitDepth != 10 || f.opened != 1 {
		t.Errorf("%d frames, %d sessions", len(frames), f.opened)
	}
	times(frames)
	d.Close()
	f.isFree(t)
}

// apart returns the packets of VP9 with a packet for each frame.
func apart(t *testing.T, ps []media.Packet) (out []media.Packet, hidden int) {
	t.Helper()
	for _, p := range ps {
		b := p.Data
		mark := b[len(b)-1]
		if mark&0xe0 != 0xc0 {
			out = append(out, p)
			continue
		}
		n, size := int(mark&7)+1, int(mark>>3&3)+1
		index := b[len(b)-2-n*size:][1:]
		for i := range n {
			length := 0
			for j := range size {
				length |= int(index[i*size+j]) << (8 * j)
			}
			q := p
			q.Data, b = b[:length], b[length:]
			q.Key = p.Key && i == 0
			if out = append(out, q); !head.Shown(media.VP9, q.Data) {
				hidden++
			}
		}
	}
	return out, hidden
}

// macOS gets each frame of VP9 that is not shown in a superframe with the one after it,
// however the file has them, and none from before a seek.
func TestHidden(t *testing.T) {
	track, ps := shared(t, "vp9.webm")
	split, hidden := apart(t, ps)
	if hidden == 0 {
		t.Fatal("the clip has no hidden frames")
	}
	f := &fake{}
	d := newDecoder(t, f, track)
	if got := times(decodeAll(t, d, split)); !slices.Equal(got, shown(ps)) {
		t.Errorf("the times %v, want %v", got, shown(ps))
	}
	if len(f.data) != len(ps) {
		t.Fatalf("%d packets, want %d", len(f.data), len(ps))
	}
	for i, b := range f.data {
		if !bytes.Equal(b, ps[i].Data) && !bytes.Equal(b, head.Join(ps[i].Data)) {
			t.Errorf("the packet %d is another", i)
		}
	}

	i := slices.IndexFunc(split, func(p media.Packet) bool { return !head.Shown(media.VP9, p.Data) })
	d.Reset()
	for _, p := range split[:i+1] {
		frames, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		times(frames)
	}
	d.Reset()
	f.data = nil
	times(decodeAll(t, d, ps[:1]))
	if len(f.data) != 1 || !bytes.Equal(f.data[0], ps[0].Data) {
		t.Errorf("after a seek, %d packets", len(f.data))
	}
	d.Close()
	f.isFree(t)
}

// A frame between key frames may have a size of its own; what is around one of the size of
// the key frame is left out.
func TestSizes(t *testing.T) {
	track, ps := shared(t, "vp9-10bit.mp4")
	f := &fake{sizes: map[int][2]int{2: {262, 150}, 3: {66, 38}, 4: {132, 76}, 5: {144, 80}, 6: {136, 60}}}
	d := newDecoder(t, f, track)
	want := [][2]int{{131, 75}, {262, 150}, {66, 38}, {131, 75}, {131, 75}, {136, 60}, {131, 75}}
	frames := decodeAll(t, d, ps[:7])
	for i, m := range frames {
		if got := [2]int{m.Width, m.Height}; got != want[i] {
			t.Errorf("the frame %d is of %v, want %v", i, got, want[i])
		}
	}
	times(frames)
	d.Close()
	f.isFree(t)
}

// macOS takes the session of VP9 and AV1 in the middle: it goes on at the key frame, with
// one that was made for it.
func TestLostCodecs(t *testing.T) {
	for _, file := range []string{"vp9.webm", "av1.mp4"} {
		track, ps := shared(t, file)
		f := &fake{fail: map[int]int32{4: invalidSession}, parts: map[media.Codec]bool{media.VP9: true, media.AV1: true}}
		d := newDecoder(t, f, track)
		var err error
		for _, p := range ps {
			var frames []media.Frame
			frames, err = d.Decode(p)
			times(frames)
			if err != nil {
				break
			}
		}
		if err == nil {
			_, err = d.Flush()
		}
		if !errors.Is(err, media.ErrLost) {
			t.Fatalf("%s: %v", file, err)
		}
		before := f.opened
		d.Reset()
		if got := times(decodeAll(t, d, ps)); !slices.Equal(got, shown(ps)) {
			t.Errorf("%s: after it, %v", file, got)
		}
		if f.opened != before+1 {
			t.Errorf("%s: %d more sessions", file, f.opened-before)
		}
		d.Close()
		f.isFree(t)
	}
}

// A seek in VP9 or AV1 ends no session.
func TestSeekKeeps(t *testing.T) {
	for _, file := range []string{"vp9.webm", "av1.mp4"} {
		track, ps := shared(t, file)
		f := &fake{parts: map[media.Codec]bool{media.VP9: true, media.AV1: true}}
		d := newDecoder(t, f, track)
		times(decodeAll(t, d, ps)) // the first key frame may have another one made
		opened := f.opened
		for i := range 5 {
			for _, p := range ps[:2+i] {
				frames, err := d.Decode(p)
				if err != nil {
					t.Fatal(err)
				}
				times(frames)
			}
			d.Reset()
		}
		if got := times(decodeAll(t, d, ps)); !slices.Equal(got, shown(ps)) {
			t.Errorf("%s: after the seeks, %v", file, got)
		}
		if f.opened != opened {
			t.Errorf("%s: %d more sessions", file, f.opened-opened)
		}
		d.Close()
		f.isFree(t)
	}
}

// The end of a session of VP9 takes long: Close does not wait for it, and the next one
// that is opened, of any codec, does.
func TestSlowEnd(t *testing.T) {
	track, ps := shared(t, "vp9.webm")
	other, more := clip(t)
	f := &fake{slow: 200 * time.Millisecond}
	for range 2 {
		d := newDecoder(t, f, track)
		times(decodeAll(t, d, ps))
		start := time.Now()
		d.Close()
		if took := time.Since(start); took >= f.slow {
			t.Errorf("Close took %v", took)
		}
	}
	d := newDecoder(t, f, other)
	f.slow = 0
	times(decodeAll(t, d, more))
	d.Close()
	f.isFree(t)
}

// A session of VP9 that forgot a packet may never end: nobody waits for it.
func TestStuckEnd(t *testing.T) {
	track, ps := shared(t, "vp9.webm")
	f := &fake{forgets: map[int]bool{2: true}, stuck: make(chan struct{})}
	d := newDecoder(t, f, track)
	times(decodeAll(t, d, ps))
	closed := make(chan struct{})
	go func() {
		d.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Error("Close waits for the session")
	}
	close(f.stuck)
	f.isFree(t)
}

// Interlaced H.264 has a session for each group of pictures that needs none before it.
func TestInterlaced(t *testing.T) {
	track, ps := shared(t, "h264-interlaced.mp4")
	f := &fake{}
	d := newDecoder(t, f, track)
	n := len(decodeAll(t, d, ps))
	if n != len(ps) || f.opened != 2 {
		t.Errorf("%d frames of %d, %d sessions, want 2", n, len(ps), f.opened)
	}
	d.Close()
	f.isFree(t)
}
