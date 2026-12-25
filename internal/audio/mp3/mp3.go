// Package mp3 decodes MPEG audio: Layers I, II and III of MPEG-1, 2 and 2.5
// (ADR-338).
//
// The decoding of a frame (header.go, layer12.go, layer3.go, frame.go,
// tables.go) is a port of the scalar code of minimp3 with its float output; on
// amd64 it gives the same samples, bit by bit. The search of frames (sync.go)
// and the tag of LAME (info.go) follow minimp3 and minimp3_ex, with their
// changes noted there. The rest is Tela's:
//
//   - Every frame in sync gives its samples. One that is damaged, or whose
//     data began in a frame that is not there (the first ones of a cut file),
//     is silence, so that the rest stays in its time; minimp3 drops it.
//   - The samples that the encoder and the decoder add at both ends are
//     dropped when the file says how many they are (the tag of LAME), in each
//     part of a stream made of files one after another.
//   - A frame decodes to the same samples after a seek as from the start: see
//     [Decoder.SeekFrame].
package mp3

import (
	"errors"
	"fmt"
	"io"

	"github.com/kuronosu/tela/internal/audio/id3"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	// maxGarbage is how many bytes that are not audio may come before the
	// first frame, and maxGarbageID3 the same after an ID3v2 tag: some
	// taggers leave padding outside it.
	maxGarbage    = 64 << 10
	maxGarbageID3 = 1 << 20
)

// Decoder decodes a stream of MPEG audio. It implements [pcm.Decoder].
type Decoder struct {
	s      *stream
	format pcm.Format
	tags   pcm.Tags

	// What all frames share: a header, the size in free format and the
	// samples per channel.
	lock header
	free int
	size int64

	info    infoFrame
	trusted bool // info counts the frames of the whole source

	// The raw position of a sample counts all those of the frames before it;
	// cuts are the ranges of them that are not part of the recording, in
	// order and apart.
	cuts    []cut
	infoEnd int64 // offset up to which infoFrames are in cuts

	index index

	dec   frameDecoder
	frame int64 // the next one to decode
	warm  int64 // frames before this one are only skimmed
	from  int64 // raw positions before this one are dropped
	pcm   [maxSamples * 2]float32
	out   []float32 // of pcm, not read yet
	err   error     // ends the stream
}

type cut struct{ from, to int64 }

// index says where the frames are, as far as it was scanned.
type index struct {
	marks  []mark // of one frame in markStep
	frames int64
	main   int64 // bytes of main data in those frames
	off    int64 // after them
	done   bool  // they are all
}

type mark struct{ off, main int64 }

const markStep = 32

// NewDecoder opens a stream of MPEG audio, which may have tags around it and
// up to [maxGarbage] bytes of something else before. Its error wraps
// [pcm.ErrFormat] if r is not one. It reads the first frames of r, whose
// headers must agree.
func NewDecoder(r io.Reader) (pcm.Decoder, error) {
	s, err := newStream(r)
	if err != nil {
		return nil, err
	}
	d := &Decoder{s: s}
	var v1 pcm.Tags
	if s.seeker != nil {
		if v1, err = s.trimTail(); err != nil {
			return nil, err
		}
	}
	limit := maxGarbage
	smpb := ""
	for s.need(headerSize) {
		n := s.tagSize()
		if n == 0 {
			break
		}
		end := s.off + n
		if id3.Size(s.ahead()) > 0 {
			limit = maxGarbageID3
			t, _, err := id3.Read(s)
			if err != nil {
				return nil, err
			}
			d.tags = id3.Merge(d.tags, t.Tags)
			if smpb == "" {
				smpb = t.SMPB
			}
		}
		if err := s.skip(end - s.off); err != nil {
			return nil, err
		}
	}
	d.tags = id3.Merge(d.tags, v1)

	ok := false
	if !s.container() {
		d.lock, d.free, ok = s.findFirst(limit)
	}
	if !ok {
		if s.err != nil && s.err != io.EOF {
			return nil, s.err
		}
		return nil, fmt.Errorf("mp3: %w: no MPEG audio frames", pcm.ErrFormat)
	}
	d.size = int64(d.lock.samples())
	d.format = pcm.Format{Rate: d.lock.rate(), Channels: d.lock.channels()}

	if n := d.lock.size(d.free); s.need(n) {
		if info, ok := readInfo(s.ahead()[:n]); ok {
			d.info = info
			d.trusted = info.exact && info.frames > 0 && info.bytes == s.end-s.off
			d.addInfo(info, s.off, 0)
			if err := s.skip(int64(n)); err != nil {
				return nil, err
			}
			// The channels of that frame may not be those of the audio.
			if s.need(headerSize) && d.lock.matches(s.header(0)) {
				d.format.Channels = s.header(0).channels()
			}
		}
	}
	if d.info == (infoFrame{}) && smpb != "" && d.lock.layer3() {
		d.info = readSMPB(smpb, d.size)
		d.addInfo(d.info, s.off-1, 0)
	}
	d.index.off = s.off
	return d, nil
}

// container reports whether the data is a container of other formats, which
// may hold MPEG audio that is not for this decoder to look for.
func (s *stream) container() bool {
	if !s.need(8) {
		return false
	}
	b := s.ahead()
	switch string(b[:4]) {
	case "RIFF", "RF64", "FORM", "OggS", "fLaC", "caff", "\x1a\x45\xdf\xa3":
		return true
	}
	return string(b[4:8]) == "ftyp"
}

// trimTail sets the end of the data before the tags at the end of the source,
// and returns those of ID3v1.
func (s *stream) trimTail() (tags pcm.Tags, err error) {
	read := func(size int64) []byte {
		if err != nil || s.end < size {
			return nil
		}
		b := make([]byte, size)
		if err = s.seek(s.end - size); err == nil {
			_, err = io.ReadFull(s, b)
		}
		return b
	}
	if b := read(id3.V1Size); err == nil && b != nil {
		if t, ok := id3.ParseV1(b); ok {
			tags = t
			s.end -= id3.V1Size
		}
	}
	if b := read(apeSize); err == nil && b != nil {
		if n := apeTagSize(b, true); n <= s.end {
			s.end -= n
		}
	}
	if err == nil {
		err = s.seek(0)
	}
	return tags, err
}

// Format implements [pcm.Decoder]. It has the channels of the first frame;
// the others are converted.
func (d *Decoder) Format() pcm.Format { return d.format }

// Tags implements [pcm.Decoder], with those of ID3.
func (d *Decoder) Tags() pcm.Tags { return d.tags }

// Read implements [pcm.Decoder]. It returns the samples of at most one MPEG
// frame.
func (d *Decoder) Read(dst []float32) (int, error) {
	ch := d.format.Channels
	if len(dst) < ch {
		return 0, nil
	}
	for len(d.out) == 0 {
		if d.err == nil {
			d.err = d.fill()
		}
		if d.err != nil {
			return 0, d.err
		}
	}
	n := copy(dst[:len(dst)/ch*ch], d.out)
	d.out = d.out[n:]
	return n / ch, nil
}

// fill decodes the next frame into d.out, which stays empty if none of it is
// to be heard.
func (d *Decoder) fill() error {
	f, err := d.nextFrame()
	if err != nil {
		return err
	}
	raw := d.frame * d.size
	if info, ok := readInfo(f); ok {
		d.addInfo(info, d.s.off, raw)
		d.dec.reset() // another file begins
		return d.s.skip(int64(len(f)))
	}
	if d.s.seeker == nil && d.frame == d.info.frames {
		d.info.frames = 0 // it goes on: the length is not known
	}
	if d.frame < d.warm {
		d.dec.skim(f)
	} else {
		nch := header(f).channels()
		d.dec.decode(f, d.pcm[:int(d.size)*nch])
		if lo, hi := d.heard(max(raw, d.from), raw+d.size); lo < hi {
			d.convert(nch)
			out := int64(d.format.Channels)
			d.out = d.pcm[(lo-raw)*out : (hi-raw)*out]
		}
	}
	d.frame++
	return d.s.skip(int64(len(f)))
}

// convert gives the samples of a frame the channels of the format.
func (d *Decoder) convert(nch int) {
	n := int(d.size)
	switch {
	case nch == d.format.Channels:
	case nch == 1:
		for i := n - 1; i >= 0; i-- {
			v := d.pcm[i]
			d.pcm[2*i], d.pcm[2*i+1] = v, v
		}
	default:
		for i := range n {
			d.pcm[i] = (d.pcm[2*i] + d.pcm[2*i+1]) / 2
		}
	}
}

// nextFrame goes to the next frame and returns it. What it finds depends only
// on the position, so that the index and the decoding agree.
func (d *Decoder) nextFrame() ([]byte, error) {
	s := d.s
	for {
		if !s.need(headerSize) {
			return nil, s.err
		}
		if h := s.header(0); d.lock.matches(h) {
			n := h.size(d.free)
			if !s.need(n) {
				return nil, s.err // cut: there is not enough to decode it
			}
			return s.ahead()[:n], nil
		}
		if n := s.tagSize(); n > 0 {
			if err := s.skip(n); err != nil {
				return nil, err
			}
			continue
		}
		// The tag counts the frames that this data was.
		d.trusted = false
		if err := d.resync(); err != nil {
			return nil, err
		}
	}
}

// errChanged is the error of a stream that goes on with other audio.
var errChanged = fmt.Errorf("mp3: %w: the rate or the layer changes in the stream", pcm.ErrUnsupported)

// resync goes to the next frame of the stream, over what is not one.
func (d *Decoder) resync() error {
	s := d.s
	for {
		if !s.need(headerSize) {
			return s.err
		}
		h := s.header(0)
		switch {
		case d.lock.matches(h):
			n, whole := s.chain(0, d.free, resyncMatches)
			if n == resyncMatches || whole && (n > 0 || len(s.ahead()) == h.size(d.free)) {
				return nil
			}
		case h.valid() && !h.freeFormat():
			// It takes more to believe that the audio is another.
			if n, whole := s.chain(0, 0, syncMatches); n == syncMatches || whole && n > resyncMatches {
				return errChanged
			}
		}
		s.skipToSync()
	}
}

// addInfo notes what the infoFrame at an offset says to leave out of the
// audio that follows it, at a raw position.
func (d *Decoder) addInfo(info infoFrame, off, raw int64) {
	if off < d.infoEnd {
		return // known, since the index was here
	}
	d.infoEnd = off + 1
	// What the one before said ends here, if not before.
	for n := len(d.cuts); n > 0 && d.cuts[n-1].to > raw; n-- {
		if d.cuts[n-1].from < raw {
			d.cuts[n-1].to = raw
			break
		}
		d.cuts = d.cuts[:n-1]
	}
	if d.s.seeker == nil {
		d.cuts = d.cuts[:0] // a radio may go on for days
	}
	start := raw + info.skip
	if info.skip > 0 {
		d.cuts = append(d.cuts, cut{raw, start})
	}
	if info.frames > 0 && info.pad > 0 {
		end := raw + info.frames*d.size
		if from := max(start, end-info.pad); from < end {
			d.cuts = append(d.cuts, cut{from, end})
		}
	}
}

// heard returns the part of a range within one frame that no cut takes. Cuts
// start or end where frames do, so it is one.
func (d *Decoder) heard(lo, hi int64) (int64, int64) {
	for _, c := range d.cuts {
		if c.from >= hi {
			break
		}
		if c.from <= lo {
			lo = max(lo, c.to)
		} else {
			hi = c.from
		}
	}
	return lo, hi
}

// rawAt is the raw position of a sample of the recording.
func (d *Decoder) rawAt(frame int64) int64 {
	for _, c := range d.cuts {
		if frame < c.from {
			break
		}
		frame += c.to - c.from
	}
	return frame
}

// heardBefore is how many samples of the recording are before a raw position.
func (d *Decoder) heardBefore(raw int64) int64 {
	n := raw
	for _, c := range d.cuts {
		if c.from >= raw {
			break
		}
		n -= min(c.to, raw) - c.from
	}
	return n
}

// Length implements [pcm.Decoder]. It is what LAME's tag says if it counts
// the bytes of the source right. Otherwise the first call reads the headers of
// all frames, or it is -1 if the source cannot seek. Damage found on the way,
// where frames are missing, changes what the tag says.
func (d *Decoder) Length() int64 {
	if !d.index.done && (d.trusted || d.s.seeker == nil) {
		if d.info.frames == 0 {
			return -1
		}
		return max(0, d.info.frames*d.size-d.info.skip-d.info.pad)
	}
	if !d.index.done {
		off := d.s.off
		err := d.scan(1<<63 - 1)
		if e := d.s.seek(off); e != nil {
			d.err = e
			return -1
		}
		if err != nil {
			return -1
		}
	}
	return d.heardBefore(d.index.frames * d.size)
}

// scan extends the index to a number of frames, or to the end. It leaves the
// stream anywhere.
func (d *Decoder) scan(frames int64) error {
	x := &d.index
	if x.done || x.frames >= frames {
		return nil
	}
	if err := d.s.seek(x.off); err != nil {
		return err
	}
	for x.frames < frames {
		f, err := d.nextFrame()
		if err == io.EOF || errors.Is(err, pcm.ErrUnsupported) {
			x.done = true
			return nil
		}
		if err != nil {
			return err
		}
		if info, ok := readInfo(f); ok {
			d.addInfo(info, d.s.off, x.frames*d.size)
		} else {
			if x.frames%markStep == 0 {
				x.marks = append(x.marks, mark{d.s.off, x.main})
			}
			x.main += int64(max(0, len(f)-header(f).mainData()))
			x.frames++
		}
		if err := d.s.skip(int64(len(f))); err != nil {
			return err
		}
		x.off = d.s.off
	}
	return nil
}

// SeekFrame implements [pcm.Decoder]. What a frame decodes to depends on the two
// before it (its overlap with the last granule, and the 15 slots that the
// filter bank remembers), and theirs on the last 511 bytes of main data, so
// decoding starts that far back and the samples are those of decoding from the
// start.
func (d *Decoder) SeekFrame(frame int64) error {
	if d.s.seeker == nil {
		return pcm.ErrNotSeekable
	}
	frame = min(max(0, frame), 1<<60) // no source is that long
	d.out = nil
	if !d.index.done && d.trusted && frame >= d.Length() {
		d.err = io.EOF
		return nil
	}
	var raw, target int64
	for {
		// The scan may find cuts, which move the target.
		raw = d.rawAt(frame)
		target = raw / d.size
		if d.index.done || target < d.index.frames {
			break
		}
		if d.err = d.scan(target + 1); d.err != nil {
			return d.err
		}
	}
	if target >= d.index.frames {
		d.err = io.EOF
		return nil
	}
	marks := d.index.marks
	k := max(0, target-2) / markStep
	for main := marks[k].main; k > 0 && marks[k].main > main-maxReservoir; {
		k--
	}
	d.dec.reset()
	d.frame, d.warm, d.from = k*markStep, target-2, raw
	d.err = d.s.seek(marks[k].off)
	return d.err
}
