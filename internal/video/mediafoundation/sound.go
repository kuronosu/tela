package mediafoundation

import (
	"encoding/binary"
	"math"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
)

// newSound returns the decoders of AAC of a system.
func newSound(open func(aac.Params) (transform, error)) func(aac.Params) (aac.Codec, error) {
	return func(p aac.Params) (_ aac.Codec, err error) {
		s := &sound{calls: make(chan func()), done: make(chan struct{})}
		go s.serve()
		s.run(func() { s.t, err = open(p) })
		if err != nil {
			close(s.calls)
			return nil, refusal(media.AAC, err)
		}
		return s, nil
	}
}

// sound is an aac.Codec. It has a goroutine, until Close: an app may open a sound on that
// of its windows, whose thread is not of the apartment that Media Foundation is used from
// (mfapi.Start).
type sound struct {
	calls chan func()
	done  chan struct{}
	t     transform
	out   []float32
	at    int64
}

func (s *sound) serve() {
	for f := range s.calls {
		f()
		s.done <- struct{}{}
	}
}

// run calls f on the goroutine of the sound and waits for it.
func (s *sound) run(f func()) {
	s.calls <- f
	<-s.done
}

func (s *sound) Decode(packet []byte) (out []float32, err error) {
	s.run(func() {
		s.at += 1e5 // 10 ms: only that they go on
		s.out = s.out[:0]
		err = feed(s.t, packet, s.at, s.take)
	})
	return s.out, err
}

func (s *sound) Flush() (out []float32, err error) {
	s.run(func() {
		s.out = s.out[:0]
		err = finish(s.t, s.take)
	})
	return s.out, err
}

// take appends the samples of an output.
func (s *sound) take(o output) error {
	mem, _, _, err := o.lock()
	if err != nil {
		return err
	}
	for ; len(mem) >= 4; mem = mem[4:] {
		s.out = append(s.out, math.Float32frombits(binary.LittleEndian.Uint32(mem)))
	}
	return nil
}

func (s *sound) Format() (rate, channels int) {
	f := s.t.format()
	return f.rate, f.channels
}

func (s *sound) Reset() { s.run(func() { _ = s.t.restart() }) }

func (s *sound) Close() {
	s.run(s.t.close)
	close(s.calls)
}
