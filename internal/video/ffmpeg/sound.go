package ffmpeg

import (
	"encoding/binary"
	"math"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// Sound makes the decoder of a track of AAC (aac.SetSystem).
func Sound(p aac.Params) (aac.Codec, error) {
	prog, name, err := decoder(media.AAC)
	if err != nil {
		return nil, err
	}
	return &sound{program: prog, name: name, params: p}, nil
}

// flying is how many packets are on their way, besides the first ones: their sound takes
// less than a millisecond.
const flying = 8

// sound is an aac.Codec. As that of a video, its process starts with the first packet and
// goes on after a seek.
type sound struct {
	program *program
	name    string
	params  aac.Params

	p     *process
	pool  planes.Pool
	fresh bool // the next packet comes after a Reset
	// sent is how many packets it was given, whose times are one after another, and given
	// how many of them, from first on, gave their sound or nothing.
	sent, given    int64
	came           bool // some, since the start or a Reset
	rate, channels int
	out            []float32
}

// at is the time of a packet, in units of 100 ns.
func (s *sound) at(n int64) int64 {
	return int64(math.Round(float64(n) * 1024 * 1e7 / float64(s.params.CoreRate)))
}

func (s *sound) Decode(packet []byte) ([]float32, error) {
	if s.p == nil {
		t := input{codec: "A_AAC", private: s.params.Config, rate: s.params.Rate, channels: s.params.Channels}
		p, err := s.program.start(s.program.args(s.name, []string{"-threads", "1"},
			[]string{"-c", "pcm_f32le"}), t.header(), &s.pool)
		if err != nil {
			return nil, err
		}
		s.p, s.sent, s.given, s.came = p, 0, 0, false
	} else if s.fresh {
		if quiet := silence(s.params.Channels); quiet != nil {
			// The sound of a packet has the end of the one before, and that of HE-AAC of
			// some more, which are not of here.
			for range 3 {
				s.p.send(s.at(s.sent), true, quiet)
				s.sent++
			}
		}
		s.p.skip(s.at(s.sent) - s.at(1)/2)
		s.given = s.sent
	}
	s.fresh = false
	s.p.send(s.at(s.sent), true, packet)
	s.sent++
	keeps := flying
	if !s.came {
		keeps = 0 // the caller may want to know what the sound is
	}
	return s.samples(s.p.next(int(s.sent-s.given), keeps))
}

// samples returns the sound of what came, with silence for the packets that gave none.
func (s *sound) samples(all []output, err error) ([]float32, error) {
	s.out = s.out[:0]
	for _, o := range all {
		s.p.mu.Lock()
		s.rate, s.channels = s.p.rate, s.p.channels
		s.p.mu.Unlock()
		// The replication of HE-AAC doubles the rate and the samples.
		each := 1024 * s.rate / s.params.CoreRate * s.channels
		n := int64(math.Round(float64(o.at) * float64(s.params.CoreRate) / 1024 / 1e7))
		if n = min(n, s.sent-1); n > s.given {
			s.out = append(s.out, make([]float32, int(n-s.given)*each)...)
			s.given = n
		}
		for b := o.data; len(b) >= 4; b = b[4:] {
			s.out = append(s.out, math.Float32frombits(binary.LittleEndian.Uint32(b)))
		}
		s.given++
		s.came = true
		s.pool.Put(o.data)
	}
	if err != nil {
		err = s.p.failure(err)
		s.p = nil
	}
	return s.out, err
}

func (s *sound) Flush() ([]float32, error) {
	if s.p == nil {
		return nil, nil
	}
	out, err := s.samples(s.p.end())
	s.Close()
	return out, err
}

func (s *sound) Reset() {
	s.fresh, s.came = s.p != nil, false
	if s.p != nil {
		s.p.drop(s.at(s.sent) - s.at(1)/2)
	}
}

func (s *sound) Format() (rate, channels int) { return s.rate, s.channels }

func (s *sound) Close() {
	if s.p != nil {
		s.p.close()
		s.p = nil
	}
	s.fresh = false
}

// silence is a packet of AAC-LC without sound, nil for channels that have no usual order.
func silence(channels int) []byte {
	const one, two, low = 0, 1, 3 // the elements: a channel, a pair, the low one
	elements, ok := map[int][]int{1: {one}, 2: {two}, 3: {one, two}, 4: {one, two, one},
		5: {one, two, two}, 6: {one, two, two, low}, 8: {one, two, two, two, low}}[channels]
	if !ok {
		return nil
	}
	var b []byte
	bits := 0
	put := func(v, n int) {
		for n--; n >= 0; n-- {
			if bits%8 == 0 {
				b = append(b, 0)
			}
			b[bits/8] |= byte(v>>n&1) << (7 - bits%8)
			bits++
		}
	}
	var tags [4]int
	for _, e := range elements {
		put(e, 3)
		put(tags[e], 4)
		tags[e]++
		streams := 1
		if e == two {
			put(0, 1) // each has its window
			streams = 2
		}
		for range streams {
			put(0, 8+1+2+1+6+1) // the gain, and a long window with no bands
			put(0, 3)           // no pulses, no noise shaping, no gain control
		}
	}
	put(7, 3) // the end
	return b
}
