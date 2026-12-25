package videotoolbox

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

// clock logs how long the calls take, and may ask for a decoder in software.
type clock struct {
	mac
	t    *testing.T
	soft bool
	say  bool
}

func (c clock) time(what string, start time.Time) {
	if d := time.Since(start); c.say || d > 200*time.Millisecond {
		c.t.Logf("    %s took %v", what, d)
	}
}

func (c clock) open(format ref, px uint32, id uintptr) (ref, error) {
	defer c.time("open", time.Now())
	defer darwin.Pool()()
	attributes, spec := darwin.NewDictionary(), darwin.NewDictionary()
	darwin.DictionarySet(attributes, pixelFormat, darwin.NSNumberInt(int(px)))
	darwin.DictionarySet(spec, vtConstant("kVTVideoDecoderSpecification_EnableHardwareAcceleratedVideoDecoder"), darwin.NSBool(!c.soft))
	var session uintptr
	if code := sessionCreate(0, uintptr(format), uintptr(spec), uintptr(attributes), &callbackRecord{output, id}, &session); code != 0 {
		return 0, &status{"VTDecompressionSessionCreate", code}
	}
	if c.say {
		var value uintptr
		code := copyProperty(session, uintptr(vtConstant("kVTDecompressionPropertyKey_UsingHardwareAcceleratedVideoDecoder")), 0, &value)
		c.t.Logf("    in hardware: %v (%d)", value == uintptr(vtTrue()), code)
	}
	return ref(session), nil
}

func (c clock) invalidate(s ref) {
	defer c.time("invalidate", time.Now())
	c.mac.invalidate(s)
}

func (c clock) finish(s ref) {
	defer c.time("finish", time.Now())
	c.mac.finish(s)
}

func (c clock) decode(s, f ref, n uintptr, data []byte) error {
	defer c.time("decode", time.Now())
	return c.mac.decode(s, f, n, data)
}

var copyProperty func(session, key, allocator uintptr, out *uintptr) int32

func lib(name string) uintptr {
	l, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	return l
}

func symbol(l, name string) darwin.ID {
	p, err := purego.Dlsym(lib(l), name)
	if err != nil {
		panic(err)
	}
	return darwin.ID(*(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p))))
}

func vtConstant(name string) darwin.ID { return symbol("VideoToolbox", name) }
func vtTrue() darwin.ID                { return symbol("CoreFoundation", "kCFBooleanTrue") }

func TestDiagnoseVP9(t *testing.T) {
	if err := load(); err != nil {
		t.Fatal(err)
	}
	purego.RegisterLibFunc(&copyProperty, lib("VideoToolbox"), "VTSessionCopyProperty")
	for _, clip := range []string{"vp9.webm", "av1.mp4", "h264-high.mp4"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/"+clip)
		for _, soft := range []bool{false, true} {
			t.Logf("== %s, software %v", clip, soft)
			p := driver(clock{t: t, soft: soft, say: true}).Platform()
			start := time.Now()
			d, err := p.New(track)
			if err != nil {
				t.Logf("  %v", err)
				continue
			}
			want := map[time.Duration]string{}
			for round := range 3 {
				n, first := 0, time.Now()
				var failed error
				for i, q := range ps[:12] {
					fs, err := d.Decode(q)
					if i < 2 {
						t.Logf("  round %d: packet %d after %v: %d frames, %v", round, i, time.Since(first), len(fs), err)
					}
					if err != nil && failed == nil {
						failed = err
					}
					for _, f := range fs {
						h := codectest.Hash(f)
						if w := want[f.PTS]; w != "" && w != h {
							t.Logf("  round %d: another frame at %v", round, f.PTS)
						}
						want[f.PTS] = h
						f.Done()
					}
					n += len(fs)
				}
				r := time.Now()
				d.Reset()
				t.Logf("  round %d: %d frames, %v; reset in %v", round, n, failed, time.Since(r))
			}
			r := time.Now()
			d.Close()
			t.Logf("  closed in %v, all in %v", time.Since(r), time.Since(start))
		}
	}
	track, ps := sysdectest.Read(t, "../sysdec/testdata/vp9.webm")
	for _, soft := range []bool{false, true} {
		for _, n := range []int{1, 2, 3, 4, 5, 8} {
			var ds []media.Decoder
			var last error
			for range n {
				d, err := driver(clock{t: t, soft: soft}).Platform().New(track)
				if err != nil {
					last = err
					continue
				}
				ds = append(ds, d)
			}
			bad, good := 0, 0
			var all sync.WaitGroup
			var mu sync.Mutex
			for _, d := range ds {
				all.Go(func() {
					for _, p := range ps {
						fs, err := d.Decode(p)
						mu.Lock()
						good += len(fs)
						if err != nil {
							bad++
							last = err
						}
						mu.Unlock()
					}
				})
			}
			all.Wait()
			start := time.Now()
			for _, d := range ds {
				d.Close()
			}
			t.Logf("soft %v, %d at once: %d made, %d frames, %d failures (%v), closed in %v", soft, n, len(ds), good, bad, last, time.Since(start))
		}
	}
}

func TestDiagnoseUnsaid(t *testing.T) {
	track, all := sysdectest.Read(t, "../sysdec/testdata/h264-unsaid.mp4")
	for seed := range uint64(10) {
		r := rand.New(rand.NewPCG(seed, 1))
		var ps []media.Packet
		for i, p := range all {
			if i != 0 && i < 5 {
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
		d, err := Video().New(track)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for i, tries := 0, 0; i <= len(ps) && tries < 14; i++ {
			var fs []media.Frame
			var err error
			if i < len(ps) {
				fs, err = d.Decode(ps[i])
			} else {
				fs, err = d.Flush()
			}
			for _, f := range fs {
				f.Done()
			}
			n += len(fs)
			if err != nil {
				t.Logf("seed %d: packet %d after %d frames, lost %v: %v", seed, i, n, errors.Is(err, media.ErrLost), err)
			}
			if errors.Is(err, media.ErrLost) {
				tries++
				n = 0
				d.Reset()
				i = -1
			}
		}
		d.Close()
	}
}
