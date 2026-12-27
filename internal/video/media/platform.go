package media

import (
	"errors"
	"fmt"
	"runtime"
)

// Platform is the decoders of the platform that the program runs on, such as
// those of a browser (internal/video/webcodecs, ADR-367) or those of a desktop
// or a phone (sysdec, ADR-415, ADR-398). They come before the registered ones,
// which take over when one of them fails (ADR-422). Its methods may block their goroutine: they are
// not for the UI thread.
type Platform interface {
	// Supports returns nil when the platform decodes the track, and else an
	// ErrPlatform that says why not.
	Supports(Track) error
	// New makes its decoder.
	New(Track) (Decoder, error)
}

var platform Platform

// inBrowser is whether the program is one for a browser, where the import of
// Tela's decoders does not put them in (ADR-422).
var inBrowser = runtime.GOOS == "js"

// SetPlatform gives the decoders of the platform, from an init.
func SetPlatform(p Platform) {
	mu.Lock()
	defer mu.Unlock()
	platform = p
}

// Here is what messages call what the program runs on.
func Here() string {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return "this device"
	}
	return "this computer"
}

var ownFirst bool

// OwnFirst has the registered decoders come before the platform's, as in the tests of an
// app (package telatest): what they see does not depend on the computer.
func OwnFirst(on bool) {
	mu.Lock()
	defer mu.Unlock()
	ownFirst = on
}

// ErrPlatform is why the platform does not decode a track.
type ErrPlatform struct{ Why string }

func (e ErrPlatform) Error() string        { return "video: " + e.Why }
func (e ErrPlatform) Is(target error) bool { return target == ErrUnsupported }

// ErrLost is the error of a decoder that lost its references and can go on: it
// drops what comes before the next key frame. A caller that can seek goes back
// to the key frame before its place instead (Reset, and the packets from
// there).
var ErrLost = errors.New("video: the decoder starts again at a key frame")

// Check returns nil when there is a decoder for the track, and else why there
// is none: an ErrNotRegistered for a codec of Tela's, an ErrPlatform for
// another that the platform might decode, or ErrUnsupported. It makes no
// decoder, and may block (Platform).
func Check(t Track) error {
	mu.RLock()
	own, p := registry[t.Codec], platform
	mu.RUnlock()
	if own != nil {
		return nil
	}
	var err error = ErrUnsupported
	if p != nil && t.Codec != CodecUnknown {
		if err = p.Supports(t); err == nil {
			return nil
		}
	}
	switch t.Codec {
	case VP8, VP9, AV1:
		return notRegistered(t.Codec, err)
	}
	return err
}

// notRegistered is the error of a codec of Tela's that the platform does not
// decode, with err.
func notRegistered(c Codec, err error) error {
	var no ErrPlatform
	errors.As(err, &no)
	return ErrNotRegistered{Codec: c, Why: no.Why}
}

// DecoderFor makes the decoder of a track: the platform's, with the registered
// one behind it, or the registered one, or else it returns the error of Check. It
// makes another where the packets are of another (Packet.Config).
func DecoderFor(t Track) (Decoder, error) {
	d, err := decoderFor(t)
	if err != nil {
		return nil, err
	}
	return &changing{track: t, d: d}, nil
}

func decoderFor(t Track) (Decoder, error) {
	mu.RLock()
	own, p := registry[t.Codec], platform
	if ownFirst && own != nil {
		p = nil
	}
	mu.RUnlock()
	var err error
	if p != nil && t.Codec != CodecUnknown {
		var d Decoder
		if d, err = p.New(t); err == nil {
			if own == nil {
				return d, nil
			}
			return &backed{d: d, own: own, track: t}, nil
		} else if own == nil && t.Codec != VP8 && t.Codec != VP9 && t.Codec != AV1 {
			return nil, err
		}
	}
	if own == nil {
		return nil, notRegistered(t.Codec, err)
	}
	return own(t)
}

// maxStart is the most packets that a backed decoder keeps for its other one:
// more than any decoder holds before its first frame.
const maxStart = 64

// backed is a decoder of the platform with one of Tela's behind it, which
// takes over for good when it fails: from the start, if no frame came yet, and
// else from the next key frame.
type backed struct {
	d     Decoder
	own   NewDecoder
	track Track
	// swapped is whether d is Tela's, and skip whether it waits for a key
	// frame.
	swapped, skip bool
	// start are the packets since the start or a Reset, until the first frame.
	start   []Packet
	started bool
}

func (b *backed) Decode(p Packet) ([]Frame, error) {
	if b.skip && !p.Key {
		return nil, nil
	}
	b.skip = false
	if b.swapped {
		return b.d.Decode(p)
	}
	if !b.started {
		b.start = append(b.start, p)
	}
	frames, err := b.d.Decode(p)
	if len(frames) > 0 || len(b.start) > maxStart {
		b.start, b.started = nil, true
	}
	if err == nil || errors.Is(err, ErrLost) {
		return frames, err
	}
	return b.swap(frames, err)
}

func (b *backed) Flush() ([]Frame, error) {
	if b.swapped {
		return b.d.Flush()
	}
	frames, err := b.d.Flush()
	if len(frames) > 0 {
		b.start, b.started = nil, true
	}
	if err == nil || errors.Is(err, ErrLost) {
		return frames, err
	}
	if frames, err = b.swap(frames, err); err != nil {
		return frames, err
	}
	more, err := b.d.Flush()
	return append(frames, more...), err
}

// swap puts Tela's decoder in the place of the platform's, which failed with
// err after frames.
func (b *backed) swap(frames []Frame, err error) ([]Frame, error) {
	own, e := b.own(b.track)
	if e != nil {
		return frames, err
	}
	b.d.Close()
	b.d, b.swapped = own, true
	if b.started {
		b.skip = true
		return frames, fmt.Errorf("%w: %w", ErrLost, err)
	}
	start := b.start
	b.start = nil
	for _, p := range start {
		f, err := own.Decode(p)
		frames = append(frames, f...)
		if err != nil {
			return frames, err
		}
	}
	return frames, nil
}

func (b *backed) Reset() {
	b.d.Reset()
	b.skip, b.started, b.start = false, false, nil
}

func (b *backed) Close() error { return b.d.Close() }
