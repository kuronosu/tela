package videotoolbox

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/sysdec"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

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

// How a session of VP9 ends without waiting.
func TestDiagnoseEnds(t *testing.T) {
	if err := load(); err != nil {
		t.Fatal(err)
	}
	var wait func(uintptr) int32
	purego.RegisterLibFunc(&wait, lib("VideoToolbox"), "VTDecompressionSessionWaitForAsynchronousFrames")
	var setProperty func(session, key, value uintptr) int32
	purego.RegisterLibFunc(&setProperty, lib("VideoToolbox"), "VTSessionSetProperty")
	mac{}.register()
	for _, clip := range []string{"vp9.webm", "h265-main.mp4"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/"+clip)
		s := sysdec.Stream{Codec: track.Codec, Box: track.CodecPrivate}
		if track.Codec == media.VP9 {
			s.Params = head.Parse(track)
			s.Box = head.Box(s.Codec, s.Params, track.CodecPrivate, nil)
		} else {
			s.Params, _ = nal.Parse(track)
			s.Box = nil
		}
		format, err := mac{}.describe(s)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range []string{"as it is", "finish", "wait", "finish and wait", "sleep", "only released", "synchronous", "synchronous and wait", "not real time", "real time", "no pixels", "one packet", "key again, then finish and wait"} {
			attributes := darwin.NewDictionary()
			if v != "no pixels" {
				darwin.DictionarySet(attributes, pixelFormat, darwin.NSNumberInt(int(pixelsOf(s.Params))))
			}
			var session uintptr
			start := time.Now()
			code := sessionCreate(0, uintptr(format), 0, uintptr(attributes), &callbackRecord{output, 1 << 40}, &session)
			opened := time.Since(start)
			if code != 0 {
				t.Logf("%s, %s: open %v: %d", clip, v, opened, code)
				time.Sleep(2500 * time.Millisecond)
				continue
			}
			switch v {
			case "real time":
				setProperty(session, uintptr(vtConstant("kVTDecompressionPropertyKey_RealTime")), uintptr(vtTrue()))
			case "not real time":
				setProperty(session, uintptr(vtConstant("kVTDecompressionPropertyKey_RealTime")), uintptr(symbol("CoreFoundation", "kCFBooleanFalse")))
			}
			list := ps[:12]
			if v == "one packet" {
				list = ps[:1]
			}
			if strings.HasPrefix(v, "key again") {
				list = append(slices.Clone(list), ps[0])
			}
			decodeFlags = 1
			if strings.HasPrefix(v, "synchronous") {
				decodeFlags = 0
			}
			var bad error
			for i, p := range list {
				if err := decodeWith(ref(session), format, uintptr(i), p.Data); err != nil && bad == nil {
					bad = err
				}
			}
			decoded := time.Since(start) - opened
			start = time.Now()
			if strings.Contains(v, "finish") {
				sessionFinish(session)
			}
			if strings.Contains(v, "wait") {
				wait(session)
			}
			if v == "sleep" {
				time.Sleep(300 * time.Millisecond)
			}
			waited := time.Since(start)
			start = time.Now()
			if v != "only released" {
				sessionInvalidate(session)
			}
			ended := time.Since(start)
			darwin.CFRelease(session)
			t.Logf("%s, %s: open %v, decode %v (%v), wait %v, end %v, release %v", clip, v, opened, decoded, bad, waited, ended, time.Since(start)-ended)
		}
	}
}

var decodeFlags uint32

func decodeWith(session, format ref, n uintptr, data []byte) error {
	var block, sample uintptr
	size := len(data)
	if code := blockBufferCreate(0, 0, size, 0, 0, 0, size, memoryNow, &block); code != 0 {
		return &status{"block", code}
	}
	defer darwin.CFRelease(block)
	blockBufferReplace(&data[0], block, 0, size)
	if code := sampleBufferCreate(0, block, uintptr(format), 1, 0, 0, 1, &size, &sample); code != 0 {
		return &status{"sample", code}
	}
	defer darwin.CFRelease(sample)
	if code := sessionDecode(uintptr(session), sample, decodeFlags, n, nil); code != 0 {
		return &status{"decode", code}
	}
	return nil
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
