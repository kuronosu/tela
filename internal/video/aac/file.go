package aac

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/kuronosu/tela/internal/video/container/mp4"
	"github.com/kuronosu/tela/internal/video/media"
)

// File is the sound of a file of AAC: the first track of it in an MP4, or
// ADTS frames.
type File struct {
	Rate, Channels int
	// Length is in frames, -1 if unknown.
	Length int64
	// Tags are those of media.Demuxer.
	Tags map[string]string

	dmx   media.Demuxer
	track media.Track
	dec   Decoder // nil with whole
	whole *whole
	zero  int64 // the frame of the file that is the first one of whole

	pos   int64
	next  int64 // where the next block follows, -1 after a seek
	ready []block
	eof   bool
}

// block is a Block with its place.
type block struct {
	at      int64
	samples []float32
}

// OpenFile opens the file of r, which is one that seeks when it is an
// io.Seeker. In a browser with no AudioDecoder it decodes all of it.
func OpenFile(r io.Reader) (*File, error) {
	src, seek := isSeeker(r)
	var head []byte
	var err error
	if seek {
		at, _ := src.Seek(0, io.SeekCurrent)
		head = make([]byte, 8)
		n, _ := io.ReadFull(src, head)
		head = head[:n]
		_, err = src.Seek(at, io.SeekStart)
	} else {
		b := bufio.NewReader(r)
		head, _ = b.Peek(8)
		src = forward{b}
	}
	if err != nil {
		return nil, err
	}
	f := &File{next: -1, Length: -1}
	if len(head) == 8 && string(head[4:]) == "ftyp" {
		f.dmx, err = mp4.Open(src)
	} else {
		f.dmx, err = openADTS(src, seek)
	}
	if err != nil {
		return nil, err
	}
	other := ""
	for _, t := range f.dmx.Tracks() {
		switch {
		case t.Kind != media.KindAudio:
		case t.Codec != media.AAC:
			other = t.CodecName
		case f.track.ID == 0 || t.Default && !f.track.Default:
			f.track = t
		}
	}
	switch {
	case f.track.Codec == media.AAC:
	case other != "":
		return nil, fmt.Errorf("%w: %s in an MP4 file", media.ErrUnsupported, other)
	default:
		return nil, fmt.Errorf("%w: an MP4 file without sound", media.ErrUnsupported)
	}
	media.Select(f.dmx, f.track.ID)
	f.Tags = f.dmx.Tags()
	length := f.track.Duration
	if length <= 0 {
		length = f.dmx.Duration()
	}
	if hasWhole { // else Open says the same
		err = Check(f.track)
	}
	if err != nil {
		var no media.ErrPlatform
		if !errors.As(err, &no) || !hasWhole {
			return nil, err
		}
		if !seek {
			return nil, media.ErrPlatform{Why: no.Why + "; without that a stream of it does not play"}
		}
		if err := f.openWhole(length, no.Why); err != nil {
			return nil, err
		}
	} else if f.dmx, f.dec, f.Rate, f.Channels, err = Open(f.dmx, f.track); err != nil {
		return nil, err
	}
	if length > 0 {
		f.Length = frames(length, f.Rate)
		if f.whole != nil { // the browser stops where a file is damaged
			f.Length = min(f.Length, f.zero+f.whole.length)
		}
	}
	return f, nil
}

// openWhole decodes the file whole, as ADTS frames: what a browser does with
// the edits of an MP4 is its own. why is why there is no AudioDecoder.
func (f *File) openWhole(length time.Duration, why string) error {
	c, err := parseConfig(f.track.CodecPrivate)
	if err != nil {
		return err
	}
	channels := c.channels
	if channels == 0 {
		channels = max(f.track.Channels, 1)
	}
	tooLong := func(d time.Duration) error {
		if size := d.Seconds() * float64(c.rate*channels*4); size <= MaxWhole {
			return nil
		}
		return media.ErrPlatform{Why: fmt.Sprintf("%s; without that a file is decoded whole, and this one is longer than the %d minutes that fit in %d MB",
			why, MaxWhole/4/60/(c.rate*channels), MaxWhole>>20)}
	}
	if err := tooLong(length); err != nil {
		return err
	}
	var data []byte
	var first time.Duration
	n := 0
	for {
		p, err := f.dmx.ReadPacket()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if p.Track != f.track.ID {
			continue
		}
		if n == 0 {
			first = p.PTS
		}
		n++
		if err := tooLong(time.Duration(n) * frame * time.Second / time.Duration(c.coreRate)); err != nil {
			return err
		}
		if p.Config != nil {
			return media.ErrPlatform{Why: why + "; without that a file whose AAC changes midway does not play"}
		}
		h, ok := c.adts(len(p.Data))
		if !ok {
			return media.ErrPlatform{Why: "this kind of it plays only with the browser's AudioDecoder, on a page from https or localhost"}
		}
		data = append(append(data, h[:]...), p.Data...)
	}
	if n == 0 {
		return fmt.Errorf("%w: a track without packets", media.ErrFormat)
	}
	if f.whole, err = decodeWhole(data, c.rate); err != nil {
		return err
	}
	f.Rate, f.Channels = f.whole.rate, f.whole.channels
	// A browser may drop the delay of the encoder, up to three packets, which
	// gives fewer frames.
	f.zero = frames(first, f.Rate)
	if lost := int64(n)*frame*int64(f.Rate)/int64(c.coreRate) - f.whole.length; lost > 0 && lost <= 3*2*frame {
		f.zero += lost
	}
	return nil
}

// Read fills dst with whole frames and returns how many, or io.EOF.
func (f *File) Read(dst []float32) (int, error) {
	ch := f.Channels
	room := int64(len(dst) / ch)
	if f.Length >= 0 {
		room = min(room, f.Length-f.pos)
	}
	if room <= 0 {
		return 0, io.EOF
	}
	n, err := f.read(dst[:room*int64(ch)], room)
	f.pos += n
	return int(n), err
}

func (f *File) read(dst []float32, room int64) (int64, error) {
	ch := int64(f.Channels)
	if w := f.whole; w != nil {
		at := f.pos - f.zero
		if at < 0 {
			n := min(room, -at)
			clear(dst[:n*ch])
			return n, nil
		}
		if n := min(room, w.length-at); n > 0 {
			return n, w.read(dst[:n*ch], at)
		}
		return 0, io.EOF
	}
	for {
		for len(f.ready) > 0 {
			b := &f.ready[0]
			skip := f.pos - b.at
			if skip < 0 { // a hole
				n := min(room, -skip)
				clear(dst[:n*ch])
				return n, nil
			}
			if skip*ch < int64(len(b.samples)) {
				return int64(copy(dst, b.samples[skip*ch:])) / ch, nil
			}
			f.ready[0] = block{}
			f.ready = f.ready[1:]
		}
		if f.eof {
			return 0, io.EOF
		}
		p, err := f.dmx.ReadPacket()
		var blocks []Block
		switch {
		case err == io.EOF:
			f.eof = true
			blocks, err = f.dec.Flush()
		case err != nil:
		case p.Track == f.track.ID:
			blocks, err = f.dec.Decode(p)
		}
		if err != nil {
			return 0, err
		}
		for _, b := range blocks {
			if b.Rate != f.Rate || b.Channels != f.Channels {
				return 0, fmt.Errorf("%w: AAC whose format changes", media.ErrUnsupported)
			}
			at := Place(b.At, f.next, f.Rate)
			f.next = at + int64(len(b.Samples))/ch
			f.ready = append(f.ready, block{at, b.Samples})
		}
	}
}

// Place is the frame where a block of a time goes: next, where the one before
// ends (-1 for none), unless there is a hole.
func Place(t time.Duration, next int64, rate int) int64 {
	at := frames(t, rate)
	if d := at - next; next >= 0 && max(d, -d) <= frames(jitter, rate) {
		return next
	}
	return at
}

// SeekFrame goes to a frame.
func (f *File) SeekFrame(to int64) error {
	to = max(to, 0)
	if f.whole == nil {
		at := time.Duration(float64(to) / float64(f.Rate) * float64(time.Second))
		if _, err := f.dmx.Seek(max(at-Preroll(f.Rate), 0)); err != nil {
			return err
		}
		f.dec.Reset()
		f.ready, f.next, f.eof = nil, -1, false
	}
	f.pos = to
	return nil
}

// Close ends the decoder; the source stays open.
func (f *File) Close() error {
	if f.dec != nil {
		f.dec.Close()
	}
	f.whole, f.ready = nil, nil
	return f.dmx.Close()
}
