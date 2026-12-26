//go:build !js

package aac

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// fakeCodec gives 1024 frames for each packet, a call later, in two channels:
// the number of the packet, by its data, and that of the frame in it.
type fakeCodec struct {
	numbers map[string]int
	bad     map[int]bool // the packets that it fails at
	once    map[int]bool // those that only the first Codec fails at
	kept    []float32
	open    *int
}

func (c *fakeCodec) Decode(b []byte) ([]float32, error) {
	n, ok := c.numbers[string(b)]
	if !ok || c.bad[n] || c.once[n] {
		delete(c.once, n)
		return nil, errors.New("damaged")
	}
	out := c.kept
	c.kept = nil
	for i := range frame {
		c.kept = append(c.kept, float32(n), float32(i))
	}
	return out, nil
}

func (c *fakeCodec) Flush() ([]float32, error) { out := c.kept; c.kept = nil; return out, nil }
func (c *fakeCodec) Reset()                    { c.kept = nil }
func (c *fakeCodec) Format() (int, int)        { return 44100, 2 }
func (c *fakeCodec) Close()                    { *c.open-- }

func TestSystemCodec(t *testing.T) {
	defer SetSystem(nil)
	numbers, open := map[string]int{}, 0
	bad := map[int]bool{}
	SetSystem(func(p Params) (Codec, error) {
		if p.Object != 2 || p.Rate != 44100 || p.Channels != 2 {
			t.Errorf("the parameters are %+v", p)
		}
		open++
		return &fakeCodec{numbers: numbers, bad: bad, open: &open}, nil
	})
	src, err := os.Open("testdata/chirp.m4a")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	f, err := OpenFile(src)
	if err != nil {
		t.Fatal(err) // its first packets fail, for they have no numbers yet
	}
	if f.Rate != 44100 || f.Channels != 2 || f.Length != 30870 {
		t.Fatalf("%d Hz, %d channels, %d frames", f.Rate, f.Channels, f.Length)
	}
	if err := f.SeekFrame(0); err != nil {
		t.Fatal(err)
	}
	for i, p := range packets(t, f.dmx) {
		numbers[string(p.Data)] = i
	}
	const delay = 1024 // of ffmpeg's encoder
	check := func(from int64, silent int) {
		t.Helper()
		if err := f.SeekFrame(from); err != nil {
			t.Fatal(err)
		}
		buf := make([]float32, 2*700)
		at := from
		for {
			n, err := f.Read(buf)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			for i := range n {
				packet, in := (at+delay)/frame, (at+delay)%frame
				if int(packet) == silent {
					packet, in = 0, 0
				}
				if buf[2*i] != float32(packet) || buf[2*i+1] != float32(in) {
					t.Fatalf("the frame %d is that of %v, %v, want %d, %d", at, buf[2*i], buf[2*i+1], packet, in)
				}
				at++
			}
		}
		if at != f.Length {
			t.Errorf("it ends at %d, want %d", at, f.Length)
		}
	}
	for _, from := range []int64{0, 1, 1023, 1024, 20000, 0} {
		check(from, -1)
	}
	f.Close()
	if open != 0 {
		t.Errorf("%d codecs are open", open)
	}
}

// What a damaged packet had is silence, and too many of them are an error. The
// codec that failed is not used again.
func TestSystemDamaged(t *testing.T) {
	defer SetSystem(nil)
	open, made := 0, 0
	bad := map[int]bool{2: true}
	numbers := map[string]int{"0": 0, "1": 1, "2": 2, "3": 3, "4": 4, "9": 2}
	SetSystem(func(Params) (Codec, error) {
		open++
		made++
		return &fakeCodec{numbers: numbers, bad: bad, open: &open}, nil
	})
	d, err := New(media.Track{Codec: media.AAC, CodecPrivate: []byte{0x12, 0x10}})
	if err != nil {
		t.Fatal(err)
	}
	at := func(n int) time.Duration { return time.Duration(n) * frame * time.Second / 44100 }
	var got []float32
	for i, data := range []string{"0", "1", "2", "3", "4"} {
		blocks, err := d.Decode(media.Packet{PTS: at(i), Data: []byte(data)})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range blocks {
			if b.At != at(int(b.Samples[0])) {
				t.Errorf("the block of the packet %v is at %v", b.Samples[0], b.At)
			}
			got = append(got, b.Samples[0])
		}
	}
	blocks, err := d.Flush()
	if err != nil || len(blocks) != 1 {
		t.Fatalf("Flush: %d blocks, %v", len(blocks), err)
	}
	// The packet before it was in the codec still, and in the one that had both again.
	if got = append(got, blocks[0].Samples[0]); !slices.Equal(got, []float32{0, 3, 4}) || made != 3 {
		t.Errorf("the packets %v came, of %d codecs", got, made)
	}
	n := 0
	for ; err == nil && n < 100; n++ {
		_, err = d.Decode(media.Packet{Data: []byte("9")})
	}
	if n != failures+1 || !errors.Is(err, media.ErrFormat) {
		t.Errorf("after %d damaged packets: %v", n, err)
	}
	d.Close()
	if open != 0 {
		t.Errorf("%d codecs are open", open)
	}
}

// lateCodec is one that keeps the last frames of what it has, and says which packets it
// had.
type lateCodec struct {
	fakeCodec
	late int
	had  *[]int
}

func (c *lateCodec) Decode(b []byte) ([]float32, error) {
	*c.had = append(*c.had, c.numbers[string(b)])
	before, err := c.fakeCodec.Decode(b)
	if err != nil {
		return nil, err
	}
	all := append(before, c.kept...)
	n := max(len(all)-2*c.late, 0)
	c.kept = append([]float32(nil), all[n:]...)
	return all[:n], nil
}

// A packet that a codec fails at once loses no sound: another has it again, after the
// one before it.
func TestSystemAgain(t *testing.T) {
	defer SetSystem(nil)
	numbers := map[string]int{"0": 0, "1": 1, "2": 2, "3": 3, "4": 4}
	at := func(frames int) time.Duration { return time.Duration(frames) * time.Second / 44100 }
	for _, late := range []int{0, 300, 1024, 1500} {
		for fail := range 5 {
			open, once := 0, map[int]bool{fail: true}
			var had [][]int
			SetSystem(func(Params) (Codec, error) {
				open++
				had = append(had, nil)
				return &lateCodec{fakeCodec{numbers: numbers, once: once, open: &open}, late, &had[len(had)-1]}, nil
			})
			d, err := New(media.Track{Codec: media.AAC, CodecPrivate: []byte{0x12, 0x10}})
			if err != nil {
				t.Fatal(err)
			}
			next := 0
			add := func(blocks []Block, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				for _, b := range blocks {
					if off := b.At - at(next); off < -time.Microsecond || off > time.Microsecond {
						t.Fatalf("late %d, failing at %d: a block at %v, want %v", late, fail, b.At, at(next))
					}
					for i := 0; i < len(b.Samples); i += 2 {
						if n := int(b.Samples[i])*frame + int(b.Samples[i+1]); n != next {
							t.Fatalf("late %d, failing at %d: the frame %d comes for the %d", late, fail, n, next)
						}
						next++
					}
				}
			}
			for i, data := range []string{"0", "1", "2", "3", "4"} {
				add(d.Decode(media.Packet{PTS: at(i * frame), Data: []byte(data)}))
			}
			add(d.Flush())
			if next != 5*frame {
				t.Errorf("late %d, failing at %d: %d frames", late, fail, next)
			}
			if len(had) != 2 || fail > 0 && (len(had[1]) == 0 || had[1][0] >= fail) {
				t.Errorf("late %d, failing at %d: the codecs had %v", late, fail, had)
			}
			d.Close()
			if open != 0 {
				t.Errorf("%d codecs are open", open)
			}
		}
	}
}

func TestSystemMissing(t *testing.T) {
	defer SetSystem(nil)
	track := media.Track{Codec: media.AAC, CodecPrivate: []byte{0x12, 0x10}}
	if err := Check(track); err != media.ErrUnsupported {
		t.Error(err)
	}
	SetSystem(func(Params) (Codec, error) { return nil, errors.New("none") })
	if err := Check(track); err == nil || err.Error() != "video: this computer has no decoder for AAC of 2 channels at 44100 Hz (none)" {
		t.Error(err)
	}
	advice := media.ErrPlatform{Why: "install it"}
	SetSystem(func(Params) (Codec, error) { return nil, fmt.Errorf("opening: %w", advice) })
	if err := Check(track); err != advice {
		t.Error(err)
	}
}

// A track that goes on with another configuration gets another decoder, once the samples
// of the first one are out, and one that nothing decodes is an error for as long as it lasts.
func TestSystemChange(t *testing.T) {
	defer SetSystem(nil)
	open := 0
	var made []int
	SetSystem(func(p Params) (Codec, error) {
		if p.Object != 2 {
			return nil, media.ErrPlatform{Why: "it has none"}
		}
		open++
		made = append(made, p.Rate)
		return &fakeCodec{numbers: map[string]int{"0": 0, "1": 1, "2": 2, "3": 3}, open: &open}, nil
	})
	track := media.Track{ID: 1, Codec: media.AAC, CodecPrivate: []byte{0x12, 0x10}}
	other, he := track, track
	other.CodecPrivate, he.CodecPrivate = []byte{0x11, 0x90}, []byte{0x2b, 0x92, 0x08, 0x00}
	d, err := New(track)
	if err != nil {
		t.Fatal(err)
	}
	var got []float32
	for i, c := range []*media.Track{nil, &other, &he, &he, nil} {
		n := []string{"0", "1", "2", "2", "3"}[i]
		blocks, err := d.Decode(media.Packet{Data: []byte(n), Config: c})
		if errors.Is(err, media.ErrUnsupported) != (c == &he) || c != &he && err != nil {
			t.Errorf("packet %d: %v", i, err)
		}
		for _, b := range blocks {
			got = append(got, b.Samples[0])
		}
	}
	blocks, err := d.Flush()
	if err != nil || len(blocks) != 1 || !slices.Equal(append(got, blocks[0].Samples[0]), []float32{0, 1, 3}) {
		t.Errorf("the sound is of the packets %v and %d more, %v", got, len(blocks), err)
	}
	if d.Close(); open != 0 || !slices.Equal(made, []int{44100, 48000, 44100}) {
		t.Errorf("the decoders are of %v, and %d are open", made, open)
	}
}
