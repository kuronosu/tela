// Package mediafoundation decodes H.264, H.265, VP8, VP9, AV1 and AAC with the decoders
// of Windows (ADR-415, ADR-422), through Media Foundation's transforms: that of H.264 and
// that of AAC, which every Windows but an N edition has, and those of the extensions of
// the Microsoft Store: HEVC Video Extensions, VP9 Video Extensions, which decode VP8 too,
// and AV1 Video Extension. They decode on the processor: with Direct3D the pictures would
// be on the GPU, and Tela's frames are in memory.
//
// Only the calls are Windows'. The rest is here for the tests of every system.
//
// References: Microsoft's "Basic MFT Processing Model", "H.264 Video Decoder" and "AAC
// Decoder", and the drivers of Chromium (media/gpu/windows) and Firefox
// (dom/media/platforms/wmf).
package mediafoundation

import (
	"errors"
	"fmt"

	"github.com/kuronosu/tela/internal/mfapi"
	"github.com/kuronosu/tela/internal/video/media"
)

// transform is a synchronous IMFTransform whose input format is set. The tests have
// one of their own.
type transform interface {
	// give gives it a packet, with a time of our own. mfapi.ENotAccepting asks for
	// take before.
	give(data []byte, at int64) error
	// take returns the next output, to free, or nil if it says that there is one and
	// gives none. mfapi.ENeedMoreInput asks for give before, and
	// mfapi.EStreamChange for choose.
	take() (output, error)
	// choose sets the format of the output again, one of those that it can give now.
	choose() error
	// format is that of the output since the last choose.
	format() format
	// drain tells it that no packets come, so that it gives all that it has.
	drain() error
	// restart drops all that it has, and it takes packets again.
	restart() error
	close()
}

// output is a sample of a transform.
type output interface {
	// at is the time of the packet that it came of.
	at() (int64, error)
	// lock returns its memory, until free. Of a picture whose memory says how its
	// rows are, pitch is the bytes from one to the next, negative if they are from the
	// bottom up, and top where the first one begins; else pitch is 0.
	lock() (mem []byte, pitch, top int, err error)
	free()
}

// format is what the output is.
type format struct {
	// Of pictures: 8 bits are NV12 and 10 are P010. width and height are the size in
	// memory, and visible the part to show, if it is said.
	depth, width, height, stride int
	visible                      area
	// Of sound: samples of 32 bits in floating point.
	rate, channels int
}

type area struct{ left, top, width, height int }

// idle is how many times in a row a transform may do nothing of use before it is
// taken for broken. None does it twice.
const idle = 16

var errStuck = errors.New("the decoder takes nothing and gives nothing")

// feed gives a packet to a transform, and what is ready by then to use.
func feed(t transform, data []byte, at int64, use func(output) error) error {
	for range idle {
		err := t.give(data, at)
		if err == nil {
			_, err = pull(t, use)
			return err
		}
		if !errors.Is(err, mfapi.ENotAccepting) {
			return err
		}
		if _, err := pull(t, use); err != nil {
			return err
		}
	}
	return errStuck
}

// pull gives use the outputs until the transform wants a packet.
func pull(t transform, use func(output) error) (n int, err error) {
	for nothing := 0; nothing < idle; {
		o, err := t.take()
		switch {
		case errors.Is(err, mfapi.ENeedMoreInput):
			return n, nil
		case errors.Is(err, mfapi.EStreamChange):
			if err := t.choose(); err != nil {
				return n, err
			}
			nothing++
		case err != nil:
			return n, err
		case o == nil:
			nothing++
		default:
			err := use(o)
			o.free()
			if err != nil {
				return n, err
			}
			n++
			nothing = 0
		}
	}
	return n, errStuck
}

// finish gives use all that is left, after which the transform is as new.
func finish(t transform, use func(output) error) error {
	if err := t.drain(); err != nil {
		return err
	}
	if _, err := pull(t, use); err != nil {
		return err
	}
	return t.restart()
}

// extensions are the names in the Microsoft Store of the decoders that Windows may not
// have.
var extensions = map[media.Codec]string{
	media.HEVC: "HEVC Video Extensions",
	media.VP8:  "VP9 Video Extensions",
	media.VP9:  "VP9 Video Extensions",
	media.AV1:  "AV1 Video Extension",
}

// refusal says why Windows has no decoder and what to do about it, for an error of
// opening one.
func refusal(codec media.Codec, err error) error {
	missing := errors.Is(err, mfapi.ErrMissing)
	switch {
	case errors.Is(err, mfapi.ErrRefused):
		return media.ErrPlatform{Why: err.Error()}
	case !missing && !errors.Is(err, mfapi.ECodecNotFound):
		return err
	case !missing && extensions[codec] != "":
		return media.ErrPlatform{Why: fmt.Sprintf("Windows has no decoder for it: install %q from the Microsoft Store", extensions[codec])}
	}
	return media.ErrPlatform{Why: "this edition of Windows has no decoder for it: install the Media Feature Pack, in the optional features of Windows' Settings, and restart"}
}
