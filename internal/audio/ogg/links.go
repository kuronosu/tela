package ogg

import (
	"errors"
	"io"
	"sort"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// This file is the part of a Decoder that needs a source that can seek: the
// table of the links of a chain, and seeking.

// mark is a place where a link starts, with a page of the link before it.
type mark struct {
	before page
	limit  int64
}

// scan finds the links of the chain, and leaves the decoder at the start
// of the first, which is open.
func (d *Decoder) scan() error {
	lastPage, _, err := d.p.last(0, d.p.size, func(*page) bool { return true })
	if err != nil {
		return err
	}
	d.tailErr = io.EOF
	var length, off int64
	ahead := []mark{{lastPage, d.p.size}} // the nearest one last
	for openErr := error(nil); ; {
		next := ahead[len(ahead)-1]
		limit := next.limit
		if !d.inGroup(&next.before) {
			if limit, err = d.groupEnd(off, next.before.off); err != nil {
				return err
			}
		}
		if openErr == nil {
			l := link{off: off, data: d.data, first: length}
			var last page
			for {
				var ok bool
				if last, ok, err = d.p.last(l.data, limit, d.isOurs); err != nil {
					return err
				}
				if !ok {
					break
				}
				m, ok, err := d.repeated(off, &last)
				if err != nil {
					return err
				}
				if !ok {
					break
				}
				ahead = append(ahead, m)
				limit = m.limit
			}
			l.limit = limit
			if err := d.bounds(&l, &last); err != nil {
				return err
			}
			length += l.end - l.zero
			d.links = append(d.links, l)
		}
		if limit == d.p.size {
			break
		}
		if limit == ahead[len(ahead)-1].limit {
			ahead = ahead[:len(ahead)-1]
		}
		off = limit
		if err := d.p.to(off); err != nil {
			return err
		}
		if openErr = d.open(); openErr != nil && openErr != errNoAudio {
			// The chain goes on with something that cannot be played. If
			// it cannot be read either, that is an error now.
			if openErr != io.EOF && !errors.Is(openErr, pcm.ErrFormat) && !errors.Is(openErr, pcm.ErrUnsupported) {
				return openErr
			}
			d.tailErr = openErr
			break
		}
	}
	d.length = length
	if len(d.links) > 1 || d.tailErr != io.EOF {
		return d.enter(0)
	}
	d.link = 0
	return d.rewind(d.data)
}

// repeated looks for a link that starts between the one that was just opened,
// at off, and a page of the same serial. RFC 3533 does not allow it, and
// files that were joined have it. Reading all of the file would tell; the
// numbers of the pages tell it from a few: they start over in each link, so
// a part of the file with one inside seems to have too few pages. A link that
// is short beside those after it (less than about an eighth) is not noticed.
func (d *Decoder) repeated(off int64, last *page) (m mark, ok bool, err error) {
	m.before = page{off: off, serial: d.serial}
	lo, loSeq := d.data, int64(d.seq)
	hi, hiSeq := last.off, int64(last.seq)
	sure := hiSeq < loSeq
	for hi-lo > chunk {
		mid := lo + (hi-lo)/2
		pg, err := d.p.find(mid, hi, func(pg *page) bool {
			return pg.serial == d.serial || pg.flags&flagBOS != 0 || !d.inGroup(pg)
		})
		if err != nil {
			return m, false, err
		}
		if pg == nil {
			hi = mid
			continue
		}
		if pg.serial != d.serial || pg.flags&flagBOS != 0 {
			hi, hiSeq, sure = pg.off, 0, true
			continue
		}
		seq := int64(pg.seq)
		left := float64(seq-loSeq) / float64(pg.off-lo)
		right := float64(hiSeq-seq) / float64(hi-pg.off)
		if sure = sure || left < 0 || right < 0; !sure && min(left, right) > 0.75*max(left, right) {
			return m, false, nil
		}
		if left < right {
			hi, hiSeq = pg.off, seq
		} else {
			lo, loSeq = pg.off+pg.size, seq
			m.before = page{off: pg.off, serial: pg.serial}
		}
	}
	pg, err := d.p.find(lo, last.off, func(pg *page) bool { return pg.flags&flagBOS != 0 })
	if err != nil || pg == nil {
		return m, false, err
	}
	m.limit = pg.off
	return m, true, nil
}

// bounds finds where a link that was just opened starts and ends. last is its
// last page, the zero one if it has none.
func (d *Decoder) bounds(l *link, last *page) error {
	if last.size == 0 {
		return nil
	}
	var err error
	if _, err = d.p.find(l.data, l.limit, func(pg *page) bool {
		if pg.serial != d.serial {
			return false
		}
		if _, err = d.take(pg); err != nil {
			return true
		}
		if len(d.packets) == 0 {
			return false
		}
		l.zero = d.begin(pg.granule, d.measure(0), pg.flags&flagEOS != 0)
		return true
	}); err != nil {
		return err
	}
	l.end = max(last.granule, l.zero)
	return nil
}

// groupEnd returns where the next link starts: the offset of the first page
// that is of no stream of the current group, which starts at lo. The page
// at hi is such a page.
func (d *Decoder) groupEnd(lo, hi int64) (int64, error) {
	other := func(pg *page) bool { return !d.inGroup(pg) }
	for step := int64(chunk); hi-lo > chunk; step *= 2 {
		// From the start on and not from the middle: the links of a file with
		// many are short.
		mid := lo + min(step, (hi-lo)/2)
		pg, err := d.p.find(mid, hi, func(*page) bool { return true })
		if err != nil {
			return 0, err
		}
		if pg == nil {
			return d.firstPage(lo, mid, hi, other)
		}
		if other(pg) {
			hi = pg.off
		} else {
			lo = pg.off + pg.size
		}
	}
	return d.firstPage(lo, hi, hi, other)
}

// firstPage returns the offset of the first page that match accepts from lo
// to hi, or otherwise if there is none.
func (d *Decoder) firstPage(lo, hi, otherwise int64, match func(*page) bool) (int64, error) {
	pg, err := d.p.find(lo, hi, match)
	if err != nil || pg == nil {
		return otherwise, err
	}
	return pg.off, nil
}

// enter opens the link i and is ready to decode it from its start.
func (d *Decoder) enter(i int) error {
	l := &d.links[i]
	d.p.limit = l.limit
	if err := d.p.to(l.off); err != nil {
		return err
	}
	if err := d.open(); err != nil {
		return err
	}
	d.link, d.end = i, l.end
	return nil
}

// rewind goes to a page of the link being decoded, its first one of audio or
// another.
func (d *Decoder) rewind(off int64) error {
	l := &d.links[d.link]
	d.restart()
	d.p.limit = l.limit
	d.end = l.end
	d.starting = off == l.data
	d.synced = d.starting
	return d.p.to(off)
}

// SeekFrame implements pcm.Decoder.
func (d *Decoder) SeekFrame(frame int64) error {
	if d.links == nil {
		return pcm.ErrNotSeekable
	}
	d.out = nil
	if frame >= d.length {
		d.err = io.EOF
		return nil
	}
	d.err = d.seek(max(frame, 0))
	return d.err
}

func (d *Decoder) seek(frame int64) error {
	i := sort.Search(len(d.links), func(i int) bool { return d.links[i].first > frame }) - 1
	if i != d.link {
		if err := d.enter(i); err != nil {
			return err
		}
	}
	l := &d.links[i]
	target := l.zero + frame - l.first
	off, err := d.before(l, target-int64(d.info.Warmup))
	if err != nil {
		return err
	}
	if err := d.rewind(off); err != nil {
		return err
	}
	d.from = target
	return nil
}

// before returns the page to start decoding from so that a whole packet is
// decoded before a granule position, which is all that the next one needs:
// the last page that ends there or before. If the last packet that ends on
// it began on another page, that one is where to start.
func (d *Decoder) before(l *link, granule int64) (int64, error) {
	off := l.data
	for range 2 {
		lo, hi := l.data, l.limit
		var found page
		for hi > lo {
			mid := lo
			if hi-lo > chunk {
				mid += (hi - lo) / 2
			}
			pg, err := d.p.find(mid, hi, d.isOurs)
			switch {
			case err != nil:
				return 0, err
			case pg != nil && pg.granule <= granule:
				lo = pg.off + pg.size
				found = *pg
			case mid == lo:
				hi = lo // nothing is left before the page
			default:
				hi = mid
			}
		}
		if found.size == 0 {
			return l.data, nil
		}
		off = found.off
		// The slices of found are gone.
		pg, err := d.p.find(off, l.limit, d.isOurs)
		if err != nil || pg == nil || pg.begins() {
			return off, err
		}
		granule = pg.granule - 1
	}
	return off, nil
}
