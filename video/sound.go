package video

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/audio/ogg"
	"github.com/kuronosu/tela/internal/audio/opus"
	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/audio/vorbis"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
)

// The sound of a video is decoded by a pcm.Decoder of the container's packets,
// which the audio.Player of the video plays: its clock is the one that the
// frames follow.
//
// The output of each packet is placed at the packet's time, so the pre-skip of
// Opus and the delay of AAC's encoder (whose first packets have negative times)
// and the gaps of the file come out as the container says: what is before the start is dropped, and a hole is
// silence. A file without sound, or whose sound is not decoded, gives
// silence for as long as the video lasts, which the player plays on no device
// (Nowhere): the frames then follow the clock of the computer.

const (
	// behind is how far the sound may be behind the other tracks, where it
	// may be absent (sound.absent), before it is taken for absent there:
	// silence plays up to them, less behind.
	behind = 2 * time.Second
	// silentRate is the format of the silence of a video without sound.
	silentRate = 48000
)

// sink takes the packets of the video of a stream, and its end.
type sink interface {
	push(media.Packet)
	end()
}

// sound is the pcm.Decoder of the sound of a video.
type sound struct {
	dmx   media.Demuxer // nil for a silence that needs no packets
	track int           // the ID of the audio track, -1 for none
	codec ogg.Stream    // nil for silence, and for the system's
	// system decodes AAC in place of codec: a packet's samples come later.
	system aac.Decoder
	ready  []aac.Block // of system
	// base is the track, and config what its packets are of (media.Packet.Config).
	// mute is whether nothing decodes them: silence, and warn, which may be nil, is
	// told why, once.
	base   media.Track
	config *media.Track
	mute   bool
	warn   func(why string)
	format pcm.Format
	length int64 // in frames, -1 if unknown
	// last is where the sound track ends, as the file says, in frames; -1 if
	// it does not say.
	last int64
	tags pcm.Tags
	// preroll is how far before a seek's target decoding starts, for the
	// codec's state: the demuxer goes to the key frame at or before it.
	preroll time.Duration
	// video takes the packets of the video track when the source is a
	// stream, which only this decoder reads; nil otherwise.
	video sink
	// gate holds the sound of a seek until its frame is shown; nil without
	// video.
	gate *gate
	ctx  context.Context // of the player's load: done when it closes

	pos      int64     // the next frame that Read gives
	pend     []float32 // decoded frames, from pendAt on
	pendAt   int64
	buf      []float32
	next     int64 // where the next packet's output follows, -1 after a seek
	state    int   // of codec.Duration
	end      int64 // the furthest end of the packets read, in frames
	eof      bool  // of the file
	done     bool  // Read returned io.EOF
	err      error // for the next Read
	waitFrom bool  // the next Read waits for the frame of pos (gate)
}

// newSound makes the decoder of the sound of dmx, with the audio track a (nil
// for none). A file whose duration is known and that has no sound needs no
// packets, unless they go to video.
func newSound(ctx context.Context, dmx media.Demuxer, a *media.Track, video sink, g *gate) (*sound, error) {
	s := &sound{dmx: dmx, track: -1, video: video, gate: g, ctx: ctx, next: -1, last: -1}
	if a != nil {
		s.base = *a
	}
	if a != nil && video == nil && dmx.Duration() > 0 {
		media.Select(dmx, a.ID) // else the end of the other tracks is that of the file
	}
	switch {
	case a != nil && a.Codec == media.AAC:
		var err error
		if s.dmx, s.system, s.format.Rate, s.format.Channels, err = aac.Open(dmx, *a); err != nil {
			return nil, err
		}
		s.track, s.preroll = a.ID, aac.Preroll(s.format.Rate)
	case a != nil:
		codec, err := newCodec(*a)
		if err != nil {
			return nil, err
		}
		info := codec.Info()
		s.track, s.codec, s.format = a.ID, codec, info.Format
		// The packet whose output has the target starts up to a packet before
		// it, and the one before that may give nothing but what the next one
		// overlaps with: the first one of Vorbis after a reset.
		s.preroll = info.Format.Duration(int64(info.Warmup + 2*info.MaxFrames))
		s.buf = make([]float32, info.MaxFrames*info.Format.Channels)
	default:
		s.format = pcm.Format{Rate: silentRate, Channels: 1}
	}
	if a != nil && a.Duration > 0 {
		s.last = s.frames(a.Duration)
	}
	s.length = -1
	if d := dmx.Duration(); d > 0 {
		s.length = s.frames(d)
	}
	tags := dmx.Tags()
	s.tags = pcm.Tags{Title: tags["title"], Artist: tags["artist"], Album: tags["album"]}
	if a == nil && s.length >= 0 && video == nil {
		s.dmx = nil
	}
	return s, nil
}

// newCodec makes the decoder of an Opus or Vorbis track, from its
// CodecPrivate: Matroska's OpusHead or MP4's dOps, and the three headers of
// Vorbis in Xiph lacing.
func newCodec(t media.Track) (ogg.Stream, error) {
	var headers [][]byte
	var c ogg.Stream
	switch t.Codec {
	case media.Opus:
		head := t.CodecPrivate
		if len(head) < 8 || string(head[:8]) != "OpusHead" {
			var err error
			if head, err = opusHead(head); err != nil {
				return nil, err
			}
		}
		// The tags are the container's.
		headers = [][]byte{head, []byte("OpusTags\x00\x00\x00\x00\x00\x00\x00\x00")}
		c = opus.NewStream()
	case media.Vorbis:
		var err error
		if headers, err = unlace(t.CodecPrivate); err != nil {
			return nil, err
		}
		c = vorbis.NewStream()
	default:
		return nil, fmt.Errorf("%w: %s sound", media.ErrUnsupported, codecName(t))
	}
	for i, h := range headers {
		done, err := c.Header(i, h)
		if err != nil {
			return nil, err
		}
		if done != (i == len(headers)-1) {
			return nil, fmt.Errorf("%w: the headers of the %v track", media.ErrFormat, t.Codec)
		}
	}
	return c, nil
}

// opusHead makes the OpusHead of RFC 7845 from the body of an MP4 dOps box,
// which has the same fields, big-endian.
func opusHead(dOps []byte) ([]byte, error) {
	if len(dOps) < 11 || dOps[0] != 0 {
		return nil, fmt.Errorf("%w: the dOps box of an Opus track", media.ErrFormat)
	}
	h := make([]byte, 19, 19+len(dOps)-11)
	copy(h, "OpusHead")
	h[8] = 1                                                                 // version
	h[9] = dOps[1]                                                           // channels
	binary.LittleEndian.PutUint16(h[10:], binary.BigEndian.Uint16(dOps[2:])) // pre-skip
	binary.LittleEndian.PutUint32(h[12:], binary.BigEndian.Uint32(dOps[4:])) // input rate
	binary.LittleEndian.PutUint16(h[16:], binary.BigEndian.Uint16(dOps[8:])) // gain
	h[18] = dOps[10]                                                         // mapping family
	return append(h, dOps[11:]...), nil                                      // the mapping table
}

// unlace splits the CodecPrivate of a Vorbis track: the number of packets
// less one, the sizes of all but the last in Xiph lacing, then the packets.
func unlace(b []byte) ([][]byte, error) {
	bad := fmt.Errorf("%w: the headers of a Vorbis track", media.ErrFormat)
	if len(b) < 1 || b[0] != 2 {
		return nil, bad
	}
	b = b[1:]
	var sizes [2]int
	for i := range sizes {
		for {
			if len(b) == 0 {
				return nil, bad
			}
			v := b[0]
			b = b[1:]
			sizes[i] += int(v)
			if v < 255 {
				break
			}
		}
	}
	if sizes[0]+sizes[1] > len(b) {
		return nil, bad
	}
	return [][]byte{b[:sizes[0]], b[sizes[0] : sizes[0]+sizes[1]], b[sizes[0]+sizes[1]:]}, nil
}

// frames converts a time of the file to a frame, rounded.
func (s *sound) frames(t time.Duration) int64 {
	return int64(math.Round(t.Seconds() * float64(s.format.Rate)))
}

// Format implements pcm.Decoder.
func (s *sound) Format() pcm.Format { return s.format }

// Length implements pcm.Decoder.
func (s *sound) Length() int64 { return s.length }

// Tags implements pcm.Decoder.
func (s *sound) Tags() pcm.Tags { return s.tags }

// Nowhere tells package audio that there is no sound to play.
func (s *sound) Nowhere() bool { return s.silent() }

// silent reports whether there is no sound track.
func (s *sound) silent() bool { return s.codec == nil && s.system == nil }

// Read implements pcm.Decoder.
func (s *sound) Read(dst []float32) (int, error) {
	if s.waitFrom {
		s.waitFrom = false
		s.gate.wait(s.ctx, s.format.Duration(s.pos))
	}
	if err := s.err; err != nil {
		s.err = nil
		return 0, err
	}
	ch := int64(s.format.Channels)
	want := int64(len(dst)) / ch
	if s.length >= 0 {
		want = min(want, s.length-s.pos)
	}
	n := int64(0)
	for n < want {
		out := dst[n*ch : want*ch]
		var k int64
		switch {
		case len(s.pend) > 0:
			k = s.fromPending(out)
		case len(s.ready) > 0:
			b := s.ready[0]
			s.ready[0] = aac.Block{}
			s.ready = s.ready[1:]
			samples := b.Samples
			if f := (pcm.Format{Rate: b.Rate, Channels: b.Channels}); f != s.format {
				s.lacks(fmt.Sprintf("goes on at %d Hz in %d channels, and began at %d Hz in %d", f.Rate, f.Channels, s.format.Rate, s.format.Channels))
				samples = s.silence(f.Duration(int64(len(samples) / f.Channels)))
			}
			s.place(samples, aac.Place(b.At, s.next, s.format.Rate))
			if s.pendAt < s.last && s.last < s.next { // the rest is what filled the encoder's last packet
				s.pend = s.pend[:(s.last-s.pendAt)*ch]
			}
			continue
		case s.dmx == nil: // silence to the end, which is known
			k = int64(len(out)) / ch
			clear(out)
		case s.eof:
			last := s.length
			if last < 0 {
				last = s.end // the end of the last packet, of any track
			}
			if s.pos >= last {
				want = n // the end
				continue
			}
			k = min(last-s.pos, int64(len(out))/ch)
			clear(out[:k*ch])
		case s.silent() && s.pos < s.end, s.absent() && s.pos < s.end-s.frames(behind):
			// The file went on without sound: silence up to it.
			lim := s.end
			if !s.silent() {
				lim -= s.frames(behind)
			}
			k = min(lim-s.pos, int64(len(out))/ch)
			clear(out[:k*ch])
		default:
			if err := s.readPacket(); err != nil {
				if n > 0 {
					s.err = err
					return int(n), nil
				}
				return 0, err
			}
			continue
		}
		n += k
		s.pos += k
	}
	if n == 0 && want <= 0 {
		s.done = true
		return 0, io.EOF
	}
	return int(n), nil
}

// absent reports whether the sound may be absent where it is: then the
// packets of the other tracks, once they are behind ahead of it, make it
// silence there. In a file, only past the end of its sound track: a file may
// store its sound far from its picture (an MP4's packets come in the order of
// their offsets), so the sound of a place may come after the picture of the
// seconds after it. Where the file does not say where its sound ends, the
// sound is read on to its next packet, or to the end. A stream is read once,
// and its picture cannot wait for a sound that may not come: there, always.
func (s *sound) absent() bool {
	return s.video != nil || s.last >= 0 && s.pos >= s.last
}

// fromPending copies what was decoded and is not before pos into out, after
// silence up to where it starts, and returns the frames written.
func (s *sound) fromPending(out []float32) int64 {
	ch := int64(s.format.Channels)
	if s.pendAt < s.pos { // before the start, or a seek's target
		drop := min(s.pos-s.pendAt, int64(len(s.pend))/ch)
		s.pend = s.pend[drop*ch:]
		s.pendAt += drop
		if len(s.pend) == 0 {
			return 0
		}
	}
	room := int64(len(out)) / ch
	if gap := s.pendAt - s.pos; gap > 0 {
		k := min(gap, room)
		clear(out[:k*ch])
		return k
	}
	k := min(int64(len(s.pend))/ch, room)
	copy(out, s.pend[:k*ch])
	s.pend = s.pend[k*ch:]
	s.pendAt += k
	return k
}

// readPacket reads the next packet of the file, and decodes it if it is of the
// sound.
func (s *sound) readPacket() error {
	p, err := s.dmx.ReadPacket()
	if err == io.EOF {
		s.eof = true
		if s.video != nil {
			s.video.end()
		}
		if s.system != nil {
			s.ready, err = s.system.Flush()
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	if end := s.frames(p.PTS + p.Duration); end > s.end {
		s.end = end
	}
	if p.Track != s.track || s.silent() {
		if s.video != nil {
			s.video.push(p)
		}
		return nil
	}
	if s.system != nil {
		if s.format.Duration(s.pos)-p.PTS-p.Duration < s.preroll { // or it is of no use to a seek
			s.ready, err = s.system.Decode(p)
		}
		if p.Config == nil || !errors.Is(err, media.ErrUnsupported) {
			return err
		}
		s.lacks(err.Error())
		if len(s.ready) == 0 {
			s.pass(p)
		}
		return nil
	}
	if p.Config != s.config {
		s.change(p.Config)
	}
	if s.mute {
		s.pass(p)
		return nil
	}
	n, state := s.codec.Duration(p.Data, s.state)
	s.state = state
	ch := s.format.Channels
	buf := s.buf[:n*ch]
	// Also a packet that gives nothing: the first one of Vorbis after a reset
	// gives the block that the next one overlaps with, as ogg.Decoder does.
	s.codec.Decode(buf, p.Data)
	if n == 0 {
		return nil
	}
	s.place(buf, aac.Place(p.PTS, s.next, s.format.Rate))
	s.end = max(s.end, s.next)
	return nil
}

// place has Read give samples at a frame.
func (s *sound) place(samples []float32, at int64) {
	s.pend, s.pendAt = samples, at
	s.next = at + int64(len(samples)/s.format.Channels)
}

// silence is that of a packet, whose time a damaged file may say wrong.
func (s *sound) silence(d time.Duration) []float32 {
	return make([]float32, s.frames(min(max(d, 0), time.Second))*int64(s.format.Channels))
}

// lacks says why a part of the sound is silence.
func (s *sound) lacks(why string) {
	if s.warn != nil {
		s.warn(why)
		s.warn = nil
	}
}

// pass plays silence for a packet that is not decoded.
func (s *sound) pass(p media.Packet) {
	s.place(s.silence(p.Duration), aac.Place(p.PTS, s.next, s.format.Rate))
}

// change goes on with the packets of another configuration: the player has one format,
// that of the first ones, and nothing here makes it of another.
func (s *sound) change(config *media.Track) {
	s.config, s.mute = config, true
	t := s.base
	if config != nil {
		t = *config
	}
	codec, err := newCodec(t)
	if err != nil {
		s.lacks(err.Error())
		return
	}
	info := codec.Info()
	if info.Format != s.format {
		s.lacks(fmt.Sprintf("goes on at %d Hz in %d channels, and began at %d Hz in %d", info.Format.Rate, info.Format.Channels, s.format.Rate, s.format.Channels))
		return
	}
	s.codec, s.state, s.mute = codec, 0, false
	s.buf = make([]float32, info.MaxFrames*info.Format.Channels)
}

// Close ends the decoder of the system, if there is one.
func (s *sound) Close() error {
	if s.system == nil {
		return nil
	}
	return s.system.Close()
}

// SeekFrame implements pcm.Decoder. The next Read waits until the frame of the
// place is shown, but when a loop starts over after the end, whose frame the
// player has ready. Play after the end, or a Seek(0) there, waits.
func (s *sound) SeekFrame(f int64) error {
	if s.video != nil {
		return pcm.ErrNotSeekable // a stream
	}
	// The player goes around at the end of the sound when it loops, without
	// reading its end when it knows the length.
	around := f == 0 && s.gate != nil && s.gate.loops() && (s.done || s.length >= 0 && s.pos >= s.length)
	s.pend, s.err, s.next, s.state, s.done = nil, nil, -1, 0, false
	s.pos = max(f, 0)
	s.waitFrom = !around && s.gate != nil
	if s.gate != nil && !around {
		s.gate.want(s.format.Duration(s.pos))
	}
	if s.dmx == nil {
		return nil
	}
	if s.length >= 0 && s.pos >= s.length {
		s.eof = true
		return nil
	}
	if _, err := s.dmx.Seek(max(s.format.Duration(s.pos)-s.preroll, 0)); err != nil {
		if errors.Is(err, media.ErrNoSeek) {
			return pcm.ErrNotSeekable
		}
		return err
	}
	if s.codec != nil {
		s.codec.Reset()
	}
	if s.system != nil {
		s.system.Reset()
		s.ready = nil
	}
	s.eof, s.end = false, s.pos
	return nil
}
