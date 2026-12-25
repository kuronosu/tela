package audio

import "github.com/kuronosu/tela/internal/audio/pcm"

// ring holds the decoded frames around the one that plays: those ahead, which
// the decoder writes, and some behind, to go back to what is heard when the
// device had taken more. The frames are counted from the first one written.
// The lock of the track guards it.
type ring struct {
	format      pcm.Format
	buf         []float32
	size        int64 // frames of buf
	ahead, need int64 // how many to have, and how many are enough to start

	base   int64 // the frame of the sound that frame 0 is
	around int64 // the length of the sound once a loop went around it, else 0
	lo, hi int64 // the frames it holds
	rd     int64 // the next one to play
	eof    bool  // nothing comes after hi

	tags []ringTags // in order
}

// ringTags are the tags of the frames from one on.
type ringTags struct {
	from int64
	tags *Tags
}

func newRing(f pcm.Format, ahead, back int64) *ring {
	return &ring{format: f, size: ahead + back, ahead: ahead, need: ahead / 3,
		buf: make([]float32, (ahead+back)*int64(f.Channels))}
}

// reset empties it, for the frames of the sound from base on.
func (r *ring) reset(base int64) {
	r.base, r.around, r.lo, r.hi, r.rd, r.eof = base, 0, 0, 0, 0, false
	r.tags = nil
}

// tag says the tags of the frames that are written next.
func (r *ring) tag(tags *Tags) {
	if n := len(r.tags); n > 0 && r.tags[n-1].tags == tags {
		return
	}
	for len(r.tags) > 1 && r.tags[1].from <= r.lo {
		r.tags = r.tags[1:]
	}
	r.tags = append(r.tags, ringTags{r.hi, tags})
}

// tagsAt returns the tags of a frame, nil if they are not known.
func (r *ring) tagsAt(frame int64) (tags *Tags) {
	if r == nil {
		return nil
	}
	for _, t := range r.tags {
		if t.from > frame {
			break
		}
		tags = t.tags
	}
	return tags
}

// room is how many frames to write.
func (r *ring) room() int64 {
	if r.eof {
		return 0
	}
	return max(r.ahead-(r.hi-r.rd), 0)
}

func (r *ring) low() bool   { return !r.eof && r.hi-r.rd < r.ahead*3/4 }
func (r *ring) ready() bool { return r.eof || r.hi-r.rd >= r.need }

// over reports whether all of it was played, and nothing comes after it.
func (r *ring) over() bool { return r.eof && r.rd == r.hi }

// write adds frames, at most room.
func (r *ring) write(s []float32) {
	ch := int64(r.format.Channels)
	for len(s) > 0 {
		n := copy(r.buf[r.hi%r.size*ch:], s)
		s = s[n:]
		r.hi += int64(n) / ch
	}
	r.lo = max(r.lo, r.hi-r.size)
}

// read copies the next frames into dst and returns how many.
func (r *ring) read(dst []float32) int {
	ch := int64(r.format.Channels)
	done := 0
	for done < len(dst) && r.rd < r.hi {
		at := r.rd % r.size
		n := min(r.hi-r.rd, r.size-at, int64(len(dst)-done)/ch)
		copy(dst[done:], r.buf[at*ch:(at+n)*ch])
		done += int(n * ch)
		r.rd += n
	}
	return done / int(ch)
}

// back goes to a frame that was read, or to the oldest one there is.
func (r *ring) back(to int64) { r.rd = min(max(to, r.lo), r.hi) }

// source is the frame of the sound to write next.
func (r *ring) source() int64 {
	if r.around > 0 {
		return (r.base + r.hi) % r.around
	}
	return r.base + r.hi
}

// media is the frame of the sound that the frame i is.
func (r *ring) media(i int64) int64 {
	m := r.base + i
	if r.around > 0 && m > r.around {
		return (m-1)%r.around + 1
	}
	return m
}

// cutLoop drops what a loop wrote after the end of the sound that comes next. If
// the device was given what is after it, a latency before it is heard, the end is
// that of another time around.
func (r *ring) cutLoop() {
	if r.around == 0 {
		return
	}
	at := max(r.base+r.rd, 1) // at the start, the end is the next one
	if end := (at+r.around-1)/r.around*r.around - r.base; end <= r.hi {
		r.hi, r.eof = end, true
	}
}
