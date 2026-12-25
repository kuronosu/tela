package media

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// fake is a decoder that gives each packet's frame after hold others, and
// fails at the packet of the time failAt.
type fake struct {
	name   string
	hold   int
	failAt time.Duration
	err    error
	held   []Frame
	key    bool
	log    *[]string
}

func (f *fake) Decode(p Packet) ([]Frame, error) {
	if !f.key && !p.Key {
		return nil, errors.New("not a key frame")
	}
	f.key = true
	if f.err != nil && p.PTS == f.failAt {
		return nil, f.err
	}
	f.held = append(f.held, Frame{PTS: p.PTS})
	if len(f.held) <= f.hold {
		return nil, nil
	}
	out := f.held[:1:1]
	f.held = f.held[1:]
	*f.log = append(*f.log, fmt.Sprint(f.name, int(out[0].PTS)))
	return out, nil
}

func (f *fake) Flush() ([]Frame, error) {
	out := f.held
	f.held = nil
	for _, o := range out {
		*f.log = append(*f.log, fmt.Sprint(f.name, int(o.PTS)))
	}
	return out, nil
}
func (f *fake) Reset()       { f.held, f.key = nil, false }
func (f *fake) Close() error { *f.log = append(*f.log, "close "+f.name); return nil }

type fakePlatform struct {
	d   Decoder
	err error
}

func (p fakePlatform) Supports(Track) error       { return p.err }
func (p fakePlatform) New(Track) (Decoder, error) { return p.d, p.err }

// The decoder of the platform comes first, and Tela's takes its place when it
// fails: from the start if no frame came yet, or from the next key frame.
func TestPlatform(t *testing.T) {
	defer SetPlatform(nil)
	var log []string
	mu.Lock()
	registry[VP8] = func(Track) (Decoder, error) { return &fake{name: "own", log: &log}, nil }
	mu.Unlock()
	defer func() { mu.Lock(); delete(registry, VP8); mu.Unlock() }()
	broken := errors.New("broken")
	for _, c := range []struct {
		name string
		p    fakePlatform
		want string
	}{
		{"none", fakePlatform{err: ErrPlatform{"no"}}, "[own0 own1 own2 own3 own4 own5 own6 own7 close own]"},
		{"sound", fakePlatform{d: &fake{name: "web", hold: 2, log: &log}}, "[web0 web1 web2 web3 web4 web5 web6 web7 close web]"},
		{"at the start", fakePlatform{d: &fake{name: "web", hold: 2, failAt: 1, err: broken, log: &log}}, "[close web own0 own1 own2 own3 own4 own5 own6 own7 close own]"},
		{"in the middle", fakePlatform{d: &fake{name: "web", failAt: 2, err: broken, log: &log}}, "[web0 web1 close web lost own4 own5 own6 own7 close own]"},
	} {
		log = nil
		SetPlatform(c.p)
		d, err := DecoderFor(Track{Codec: VP8})
		if err != nil {
			t.Fatal(err)
		}
		for i := range 8 {
			if _, err := d.Decode(Packet{PTS: time.Duration(i), Key: i%4 == 0}); errors.Is(err, ErrLost) {
				log = append(log, "lost")
			} else if err != nil {
				t.Errorf("%s: packet %d: %v", c.name, i, err)
			}
		}
		if _, err := d.Flush(); err != nil {
			t.Error(err)
		}
		d.Close()
		if got := fmt.Sprint(log); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestOwnFirst(t *testing.T) {
	defer SetPlatform(nil)
	defer OwnFirst(false)
	OwnFirst(true)
	own, its := &fake{name: "own"}, &fake{name: "web"}
	mu.Lock()
	registry[VP8] = func(Track) (Decoder, error) { return own, nil }
	mu.Unlock()
	defer func() { mu.Lock(); delete(registry, VP8); mu.Unlock() }()
	SetPlatform(fakePlatform{d: its})
	for _, c := range []struct {
		codec Codec
		want  Decoder
	}{{VP8, own}, {H264, its}, {VP9, its}} {
		if d, err := DecoderFor(Track{Codec: c.codec}); d != c.want || err != nil {
			t.Errorf("%v: %v, %v", c.codec, d, err)
		}
	}
}

func TestCheck(t *testing.T) {
	defer SetPlatform(nil)
	no := fakePlatform{err: ErrPlatform{"because"}}
	defer func(b bool) { inBrowser = b }(inBrowser)
	inBrowser = false
	for _, c := range []struct {
		p    Platform
		c    Codec
		want string
	}{
		{nil, H264, ErrUnsupported.Error()},
		{no, H264, "video: because"},
		{fakePlatform{d: &fake{}}, H264, "<nil>"},
		{nil, VP9, `video: no decoder for VP9: to add Tela's, import _ "github.com/kuronosu/tela/video/codecs" or build with tela build -codecs`},
		{no, VP9, `video: no decoder for VP9: because. To add Tela's, import _ "github.com/kuronosu/tela/video/codecs" or build with tela build -codecs`},
		{fakePlatform{d: &fake{}}, VP9, "<nil>"},
		{fakePlatform{d: &fake{}}, CodecUnknown, ErrUnsupported.Error()},
	} {
		SetPlatform(c.p)
		err := Check(Track{Codec: c.c})
		if got := fmt.Sprint(err); got != c.want || err != nil && !errors.Is(err, ErrUnsupported) {
			t.Errorf("%v on %v: %v, want %v", c.c, c.p, err, c.want)
		}
	}

	// DecoderFor says the same, and in a browser only the flag adds Tela's
	// decoder.
	SetPlatform(no)
	const native = `video: no decoder for AV1: because. To add Tela's, import _ "github.com/kuronosu/tela/video/codecs" or build with tela build -codecs`
	const web = "video: no decoder for AV1: because. To add Tela's, build with tela build -web -codecs"
	for _, c := range []struct {
		browser bool
		c       Codec
		want    string
	}{{false, AV1, native}, {true, AV1, web}, {true, H264, "video: because"}} {
		inBrowser = c.browser
		_, err := DecoderFor(Track{Codec: c.c})
		for _, err := range []error{err, Check(Track{Codec: c.c})} {
			if fmt.Sprint(err) != c.want || !errors.Is(err, ErrUnsupported) {
				t.Errorf("%v, in a browser %v: %v, want %v", c.c, c.browser, err, c.want)
			}
		}
	}
}
