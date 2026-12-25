package videotoolbox

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

type spy struct {
	mac
	look func(ref, pixels)
}

func (s spy) read(p ref, f func(pixels) error) error {
	return s.mac.read(p, func(h pixels) error { s.look(p, h); return f(h) })
}

// What is around the pictures with a crop.
func TestDiagnoseCorner(t *testing.T) {
	cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	var extended func(b uintptr, l, r, top, bottom *uintptr)
	purego.RegisterLibFunc(&extended, cv, "CVPixelBufferGetExtendedPixels")
	var base func(b, plane uintptr) unsafe.Pointer
	purego.RegisterLibFunc(&base, cv, "CVPixelBufferGetBaseAddressOfPlane")
	want, err := os.ReadFile("testdata/corner.yuv")
	if err != nil {
		t.Fatal(err)
	}
	for _, clip := range []string{"h264-corner.mp4", "h265-corner.mp4"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/"+clip)
		n := 0
		d, err := driver(spy{look: func(p ref, h pixels) {
			if n++; n > 1 {
				return
			}
			var l, r, top, bottom uintptr
			extended(uintptr(p), &l, &r, &top, &bottom)
			t.Logf("%s: %dx%d strides %v, extended left %d right %d top %d bottom %d", clip, h.width, h.height, h.stride, l, r, top, bottom)
			if int(r) < 6 || int(bottom) < 4 {
				return
			}
			luma := unsafe.Slice((*byte)(base(uintptr(p), 0)), (h.height+int(bottom))*h.stride[0])
			off := 0
			for y := range 70 {
				for x := range 124 {
					if luma[(y+4)*h.stride[0]+x+6] != want[y*124+x] {
						off++
					}
				}
			}
			t.Logf("  with what is around it %d samples are others", off)
		}}).Platform().New(track)
		if err != nil {
			t.Log(err)
			continue
		}
		codectest.Decode(t, d, ps, func(media.Frame) {})
		d.Close()
	}
}

// Several VP9 at once.
func TestDiagnoseMany(t *testing.T) {
	track, ps := sysdectest.Read(t, "../sysdec/testdata/vp9.webm")
	if err := Video().Supports(track); err != nil {
		t.Skip(err)
	}
	for _, c := range []struct {
		n    int
		idle bool
	}{{1, false}, {1, true}, {2, false}, {3, false}, {1, false}} {
		var all sync.WaitGroup
		if c.idle {
			d, err := Video().New(track)
			t.Logf("an idle one: %v", err)
			if err == nil {
				f, err := d.Decode(ps[0])
				t.Logf("  its first packet: %d, %v", len(f), err)
				defer d.Close()
			}
		}
		for i := range c.n {
			all.Go(func() {
				d, err := Video().New(track)
				if err != nil {
					t.Logf("%d at once, idle %v: %v", c.n, c.idle, err)
					return
				}
				defer d.Close()
				got, start := 0, time.Now()
				for k, p := range ps {
					f, err := d.Decode(p)
					got += len(f)
					if err != nil {
						t.Logf("%d at once, idle %v: %d, packet %d after %v: %v", c.n, c.idle, i, k, time.Since(start), err)
					}
				}
				f, err := d.Flush()
				t.Logf("%d at once, idle %v: %d frames, %v in %v", c.n, c.idle, got+len(f), err, time.Since(start))
			})
		}
		all.Wait()
	}
}

func TestDiagnoseInterlaced(t *testing.T) {
	track, all := sysdectest.Read(t, "../sysdec/testdata/h264-interlaced.mp4")
	open := func() media.Decoder {
		d, err := Video().New(track)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	want := map[time.Duration]string{}
	d := open()
	codectest.Decode(t, d, all, func(f media.Frame) { want[f.PTS] = codectest.Hash(f) })
	d.Close()
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 1))
		var ps []media.Packet
		for i, p := range all {
			if i > 0 && i < 5 {
				p.Data = bytes.Clone(p.Data)
				from := r.IntN(len(p.Data))
				if seed%3 == 0 {
					from = 0
				}
				for j := from; j < min(len(p.Data), from+20); j++ {
					p.Data[j] = byte(r.Uint32())
				}
				if seed%4 == 1 {
					p.Data = p.Data[:from+1]
				}
			}
			ps = append(ps, p)
		}
		for n := range time.Duration(2) {
			for _, p := range all {
				p.PTS += (n + 1) * 10 * time.Second
				ps = append(ps, p)
			}
		}
		var mu sync.Mutex
		var log []string
		say := func(f string, a ...any) { mu.Lock(); log = append(log, fmt.Sprintf(f, a...)); mu.Unlock() }
		trace = func(id, n uintptr, code int32, flags uint32, image uintptr) {
			if code != 0 || flags&^1 != 0 || image == 0 {
				say("%d.%d: %d flags %x image %v", id, n, code, flags, image != 0)
			}
		}
		d := open()
		got := map[time.Duration]string{}
		for i, tries := 0, 0; i <= len(ps); i++ {
			var frames []media.Frame
			var err error
			if i < len(ps) {
				frames, err = d.Decode(ps[i])
			} else {
				frames, err = d.Flush()
			}
			for _, f := range frames {
				got[f.PTS] = codectest.Hash(f)
				f.Done()
			}
			if err != nil {
				say("packet %d: %v", i, err)
			}
			if errors.Is(err, media.ErrLost) {
				if tries++; tries > 10 {
					break
				}
				d.Reset()
				i = -1
			}
		}
		d.Close()
		trace = nil
		var bad []time.Duration
		for _, p := range all {
			for n := range time.Duration(3) {
				if got[p.PTS+n*10*time.Second] != want[p.PTS] {
					bad = append(bad, p.PTS+n*10*time.Second)
				}
			}
		}
		slices.Sort(bad)
		if len(bad) > 0 && bad[len(bad)-1] >= 10*time.Second {
			mu.Lock()
			t.Logf("seed %d: others %v\n%s", seed, bad, strings.Join(log[:min(len(log), 30)], "\n"))
			mu.Unlock()
		}
	}
}
