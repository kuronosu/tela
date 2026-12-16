package ogg

import (
	"errors"
	"io"
	"sort"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// This file is the part of a Decoder that needs a source that can seek: the
// table of the links of a chain, and seeking.

// scan finds the links of the chain, and leaves the decoder at the start
// of the first, which is open.
func (d *Decoder) scan() error {
	lastPage, _, err := d.p.last(0, d.p.size, func(*page) bool { return true })
	if err != nil {
		return err
	}
	d.tailErr = io.EOF
	var length, off int64
	for openErr := error(nil); ; {
		limit := d.p.size
		if !d.inGroup(&lastPage) {
			if limit, err = d.groupEnd(off, lastPage.off); err != nil {
				return err
			}
		}
		if openErr == nil {
			l := link{off: off, data: d.data, limit: limit, first: length}
			if err := d.bounds(&l); err != nil {
				return err
			}
			length += l.end - l.zero
			d.links = append(d.links, l)
		}
		if limit == d.p.size {
			break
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

// bounds finds where a link that was just opened starts and ends.
func (d *Decoder) bounds(l *link) error {
	last, ok, err := d.p.last(l.data, l.limit, d.isOurs)
	if err != nil || !ok {
		return err
	}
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
