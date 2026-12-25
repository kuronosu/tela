// Package mediacodec decodes with the codecs of an Android device, through the
// AMediaCodec of its NDK (ADR-398): H.264 and H.265, which Tela has no decoder
// for, and VP9 and AV1 where the chip decodes them, before Tela's own, as a
// driver of package sysdec, and AAC for package aac. On other systems it is only
// what its tests need, all but the calls of the NDK.
package mediacodec

import (
	"errors"
	"fmt"
	"time"
)

// field is a value of an AMediaFormat: an int32, a string or bytes.
type field struct {
	key   string
	value any
}

// system is the NDK. The tests have one of their own.
type system interface {
	// open makes the decoder of a name, or the one that the device prefers for a
	// MIME type, or fails with errNone, and starts it.
	open(name, mime string, format []field) (device, error)
}

// device is an AMediaCodec that was started, used from one goroutine at a time.
type device interface {
	name() string
	// input returns a buffer for a packet, waiting for one; i is -1 for none.
	input(wait time.Duration) (i int, b []byte, err error)
	queue(i, n int, at int64, flags uint32) error
	// output returns the next output, waiting for it.
	output(wait time.Duration) (output, error)
	release(i int) error
	// layout is that of the pictures, and sound that of the samples: their
	// rate, their channels and their "pcm-encoding".
	layout() layout
	sound() (rate, channels, encoding int)
	flush() error
	close()
}

// output is what a codec gives.
type output struct {
	i     int // the buffer to release, or -1 for none yet
	b     []byte
	at    int64 // microseconds
	flags uint32
	// format is whether the format of the next ones is another.
	format bool
}

const (
	flagConfig = 2 // AMEDIACODEC_BUFFER_FLAG_CODEC_CONFIG
	flagEnd    = 4 // AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM
)

// errNone is that the device has no decoder.
var errNone = errors.New("there is none")

// status is a media_status_t that is not AMEDIA_OK.
type status struct {
	call string
	code int
}

const (
	insufficient = 1100 // AMEDIACODEC_ERROR_INSUFFICIENT_RESOURCE
	reclaimed    = 1101 // AMEDIACODEC_ERROR_RECLAIMED
)

func (e *status) Error() string {
	switch e.code {
	case insufficient:
		return e.call + ": the device has no codec free"
	case reclaimed:
		return e.call + ": the system took the codec for another app"
	}
	return fmt.Sprintf("%s: media_status_t %d", e.call, e.code)
}

// gone reports whether the system took the codec, or has none free: it is to be
// made again, and the packet is not to blame.
func gone(err error) bool {
	var s *status
	return errors.As(err, &s) && (s.code == insufficient || s.code == reclaimed)
}

// limit is how long a codec may do nothing before it is taken for stuck. It is
// a variable for the tests.
var limit = 10 * time.Second

// poll is how long a wait of a codec's for one of its two sides is, before the
// other one is looked at.
const poll = 10 * time.Millisecond

// feed gives a packet to a codec, whose outputs it takes meanwhile, so that it
// has room. fill copies the packet to a buffer and returns its length, or false
// if it does not fit.
func feed(d device, at int64, flags uint32, fill func([]byte) (int, bool), take func(output) error) error {
	start := time.Now()
	for {
		// What is ready first: the codec may have no room for the packet until
		// it gives it out.
		if err := drain(d, 0, take); err != nil {
			return err
		}
		i, b, err := d.input(poll)
		if err != nil {
			return err
		}
		if i >= 0 {
			n, ok := fill(b)
			if !ok {
				// The buffer goes back empty.
				if err := d.queue(i, 0, at, 0); err != nil {
					return err
				}
				return fmt.Errorf("a packet that does not fit in the %d bytes of the codec's buffer", len(b))
			}
			if err := d.queue(i, n, at, flags); err != nil {
				return err
			}
			return drain(d, 0, take)
		}
		if time.Since(start) > limit {
			return errors.New("it does not answer")
		}
	}
}

// errEnd ends a drain at the end of the stream.
var errEnd = errors.New("the end")

// drain takes the outputs that are ready, and waits for the first one.
func drain(d device, wait time.Duration, take func(output) error) error {
	for {
		o, err := d.output(wait)
		if err != nil {
			return err
		}
		wait = 0
		if o.i < 0 && !o.format {
			return nil
		}
		err = take(o)
		if o.i >= 0 {
			if e := d.release(o.i); err == nil {
				err = e
			}
		}
		if err != nil {
			return err
		}
		if o.flags&flagEnd != 0 {
			return errEnd
		}
	}
}

// finish tells a codec of the end and takes the rest. It has to be flushed
// before it takes anything else.
func finish(d device, take func(output) error) error {
	err := feed(d, 0, flagEnd, func([]byte) (int, bool) { return 0, true }, take)
	last := time.Now()
	for err == nil {
		if time.Since(last) > limit {
			return errors.New("it does not answer")
		}
		err = drain(d, poll, func(o output) error { last = time.Now(); return take(o) })
	}
	if err == errEnd {
		return nil
	}
	return err
}
