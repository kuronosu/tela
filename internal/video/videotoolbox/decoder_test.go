package videotoolbox

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// fake is a system whose sessions decode on goroutines, a packet each, which
// end in any order.
type fake struct {
	mu       sync.Mutex
	open_    int // the sessions that are open
	held     int // the pictures that are held
	made     int
	noOpen   int32           // what the next opens fail with
	fail     map[int]int32   // what the nth packet fails with, once
	always   map[string]bool // the packets that fail always
	silent   bool            // it never calls out
	forgets  map[int]bool    // the packets that it does not call out for
	noChip   bool
	packets  int
	pictures int
}

func (f *fake) hardware(uint32) bool { return !f.noChip }

func (f *fake) open(c config, out func(uintptr, picture, int32)) (session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noOpen != 0 {
		return nil, &status{"open", f.noOpen}
	}
	f.open_++
	f.made++
	return &fakeSession{f: f, out: out}, nil
}

type fakeSession struct {
	f   *fake
	out func(uintptr, picture, int32)
}

func (s *fakeSession) decode(n uintptr, data []byte) error {
	f := s.f
	f.mu.Lock()
	defer f.mu.Unlock()
	f.packets++
	code := f.fail[f.packets]
	if f.always[string(data)] {
		code = badData
	}
	if f.silent || f.forgets[f.packets] {
		return nil
	}
	if code != 0 && f.packets%2 == 0 {
		return &status{"decode", code}
	}
	go func() {
		time.Sleep(time.Duration(n*7%4) * time.Millisecond / 4)
		if code != 0 {
			s.out(n, nil, code)
			return
		}
		f.mu.Lock()
		f.held++
		f.mu.Unlock()
		s.out(n, fakePicture{f}, 0)
	}()
	return nil
}

func (s *fakeSession) flush() {}

func (s *fakeSession) close() {
	s.f.mu.Lock()
	s.f.open_--
	s.f.mu.Unlock()
}

type fakePicture struct{ f *fake }

func (p fakePicture) copy(*media.Frame, *planes.Pool) error { return nil }

func (p fakePicture) release() {
	p.f.mu.Lock()
	p.f.held--
	p.f.pictures++
	p.f.mu.Unlock()
}

// idle waits until the fake holds nothing.
func (f *fake) idle(t *testing.T) {
	t.Helper()
	for range 500 {
		f.mu.Lock()
		held, open := f.held, f.open_
		f.mu.Unlock()
		if held == 0 && open == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Errorf("%d pictures and %d sessions are left", f.held, f.open_)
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

func times(frames []media.Frame) (out []time.Duration) {
	for _, f := range frames {
		out = append(out, f.PTS)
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

func TestOrder(t *testing.T) {
	track, ps := clip(t)
	f := &fake{}
	p := platform{f}
	if err := p.Supports(track); err != nil {
		t.Fatal(err)
	}
	d, err := p.New(track)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		got := decodeAll(t, d, ps)
		if !slices.Equal(times(got), shown(ps)) || got[0].Width != 64 || got[0].Height != 48 {
			t.Fatalf("%dx%d, the times %v, want %v", got[0].Width, got[0].Height, times(got), shown(ps))
		}
		d.Reset()
		for _, p := range ps[:i+2] { // with frames in flight
			if _, err := d.Decode(p); err != nil {
				t.Fatal(err)
			}
		}
		if frames, err := d.Decode(media.Packet{}); len(frames) != 0 || err != nil {
			t.Errorf("an empty packet: %d frames, %v", len(frames), err)
		}
		d.Reset()
		if frames, err := d.Decode(ps[1]); len(frames) != 0 || err != nil {
			t.Errorf("after Reset, a packet that is not a key frame: %d frames, %v", len(frames), err)
		}
	}
	_, _ = d.Decode(ps[0])
	if err := d.Close(); err != nil {
		t.Error(err)
	}
	if _, err := d.Decode(ps[0]); err == nil {
		t.Error("Decode after Close")
	}
	f.idle(t)
	if f.made != 2 {
		t.Errorf("%d sessions, want that of Supports and one more", f.made)
	}
}

// The system takes the session, at any packet: the decoder says that it lost
// the place, and goes on at the key frame, whenever there are sessions again.
func TestLost(t *testing.T) {
	track, ps := clip(t)
	for n := 1; n <= 4; n++ {
		f := &fake{fail: map[int]int32{n: invalidSession}}
		d, err := platform{f}.New(track)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if _, err = d.Decode(p); err != nil {
				break
			}
		}
		if err == nil {
			_, err = d.Flush()
		}
		if !errors.Is(err, media.ErrLost) {
			t.Fatalf("at packet %d: %v", n, err)
		}
		f.mu.Lock()
		f.noOpen = notAvailable
		f.mu.Unlock()
		for range 100 {
			d.Reset()
			if _, err := d.Decode(ps[0]); !errors.Is(err, media.ErrLost) {
				t.Fatalf("in the background: %v", err)
			}
		}
		f.mu.Lock()
		f.noOpen = 0
		f.mu.Unlock()
		d.Reset()
		if got := decodeAll(t, d, ps); !slices.Equal(times(got), shown(ps)) {
			t.Errorf("after it: %v", times(got))
		}
		d.Close()
		f.idle(t)
	}
}

// A damaged packet is an error the second time, and the frames after the next
// key frame come still.
func TestDamaged(t *testing.T) {
	track, ps := clip(t)
	f := &fake{always: map[string]bool{string(ps[2].Data): true}}
	d, err := platform{f}.New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var errs []error
	for range 3 {
		for _, p := range ps {
			if _, err := d.Decode(p); err != nil {
				errs = append(errs, err)
				break
			}
		}
		if _, err := d.Flush(); err != nil {
			errs = append(errs, err)
		}
		d.Reset()
	}
	if len(errs) != 3 || !errors.Is(errs[0], media.ErrLost) || !errors.Is(errs[1], media.ErrFormat) {
		t.Errorf("the errors are %v", errs)
	}
	f.always = nil
	if got := decodeAll(t, d, ps); len(got) != len(ps) {
		t.Errorf("%d frames after it, want %d", len(got), len(ps))
	}
}

// The system may forget a packet: its frame is not shown, and all others are.
func TestForgotten(t *testing.T) {
	track, ps := clip(t)
	for _, n := range []int{2, len(ps) / 2, len(ps) - 1, len(ps)} {
		f := &fake{forgets: map[int]bool{n: true}}
		d, err := platform{f}.New(track)
		if err != nil {
			t.Fatal(err)
		}
		want := slices.DeleteFunc(shown(ps), func(at time.Duration) bool { return at == ps[n-1].PTS })
		var got []media.Frame
		for _, p := range ps {
			frames, err := d.Decode(p)
			if err != nil {
				t.Fatalf("without the packet %d: %v", n, err)
			}
			got = append(got, frames...)
		}
		frames, err := d.Flush()
		if got = append(got, frames...); err != nil || !slices.Equal(times(got), want) {
			t.Errorf("without the packet %d: %v, want %v: %v", n, times(got), want, err)
		}
		d.Close()
		f.idle(t)
	}
}

func TestStuck(t *testing.T) {
	defer func(d time.Duration) { limit = d }(limit)
	limit = 20 * time.Millisecond
	track, ps := clip(t)
	d, err := platform{&fake{silent: true}}.New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, _ = d.Decode(ps[0])
	if _, err := d.Flush(); !errors.Is(err, media.ErrLost) {
		t.Errorf("a system that does not answer: %v", err)
	}
}

func TestUnsupported(t *testing.T) {
	track, _ := clip(t)
	for _, c := range []struct {
		f     *fake
		track media.Track
		want  string
	}{
		{&fake{noOpen: noDecoder}, track, "video: this device has no decoder for H.264 of 64x48 in 8 bits (open: there is no decoder)"},
		{&fake{}, media.Track{Codec: media.H264}, "video: the file does not say the parameters of its H.264 track"},
		{&fake{}, media.Track{Codec: media.VP8, Width: 8, Height: 8}, "video: this device has no decoder for VP8"},
		{&fake{noChip: true}, media.Track{Codec: media.VP9, Width: 8, Height: 8}, "video: this device has no hardware decoder for VP9"},
		{&fake{}, media.Track{Codec: media.AV1, Width: 8, Height: 8, CodecPrivate: []byte{0x81, 0, 0, 0}}, "video: this device has no decoder for AV1 but in 4:2:0 of 8 or 10 bits"},
	} {
		if err := (platform{c.f}).Supports(c.track); fmt.Sprint(err) != c.want || !errors.Is(err, media.ErrUnsupported) {
			t.Errorf("%v\nwant %s", err, c.want)
		}
	}
	// In the background it cannot tell, and says so when it plays.
	if err := (platform{&fake{noOpen: invalidSession}}).Supports(track); err != nil {
		t.Error(err)
	}
}

// The box that VideoToolbox needs for a VP9 track of WebM, which has none.
func TestVP9Box(t *testing.T) {
	f, err := os.Open("../../../video/testdata/ramp-vp9-opus.webm")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := container.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	var track media.Track
	for _, track = range m.Tracks() {
		if track.Codec == media.VP9 {
			break
		}
	}
	p, err := m.ReadPacket()
	for err == nil && p.Track != track.ID {
		p, err = m.ReadPacket()
	}
	c, err := describe(track, p.Data)
	if err != nil || c.depth != 8 || c.atom != "vpcC" || len(c.box) != 12 || c.box[4] != 0 {
		t.Errorf("%+v, %v", c, err)
	}
	// Profile 2: 10 bits, BT.2020, full range.
	head := []byte{0b10_01_0_0_0_0, 0x49, 0x83, 0x42, 0b0_101_1_000}
	if c, err = describe(media.Track{Codec: media.VP9, Width: 1920, Height: 1080}, head); err != nil ||
		c.depth != 10 || !c.fullRange || c.matrix != media.MatrixBT2020 || c.box[4] != 2 || c.box[5] != 40 {
		t.Errorf("%+v, %v", c, err)
	}
}
