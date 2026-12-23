package text

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"unicode"
)

// Files that arrive later: the fonts of a page (ADR-353), which are fetched
// when text first needs them. Until a file arrives its family is waiting:
// text the other families can draw uses them, and the rest takes about the
// space it will and draws nothing, never a missing-glyph box. When the file
// arrives, every collection of its family drops what it resolved and calls
// its handler (OnFontsArrived), and internal/core lays the text out again.

// RemoteFile is a font file of a FontSource that is not at hand: Fetch gets
// it when text first needs it. It holds the state of the file, so sources
// that share a file (other roles of one family) share the pointer.
type RemoteFile struct {
	// Fetch starts to get the file and calls done, once, from any
	// goroutine but not before Fetch returns: text layout may hold its
	// locks around the call.
	Fetch func(done func(data []byte, err error))
	// Italic says that the file is the family's italic, which only italic
	// text asks for.
	Italic bool
	// Slice is a smaller file with part of the font's characters, which is
	// fetched first; Fetch gets the whole file once text has another one,
	// and it then replaces the slice. nil for a font without one. Text of
	// the slice's characters must be laid out with it as with the whole.
	Slice *RemoteSlice

	mu    sync.Mutex
	whole remotePart
	slice remotePart
	colls []*Collection
}

// RemoteSlice is a file with the characters of a font that Covers reports.
type RemoteSlice struct {
	Fetch  func(done func(data []byte, err error))
	Covers func(r rune) bool
}

// remotePart is the state of a file that is fetched.
type remotePart struct {
	state remoteState
	files *fontFiles // once it arrived
	err   error
}

type remoteState uint8

const (
	remoteIdle remoteState = iota
	remoteAsked
	remoteDone // it arrived, or failed
)

// ask starts to get the file, when nothing did yet, or its slice when it has
// one, and returns what is at hand and whether something is on its way.
func (r *RemoteFile) ask(family string, log Logger) (files *fontFiles, waiting bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Slice != nil && r.whole.state == remoteIdle && r.slice.err == nil {
		r.start(&r.slice, r.Slice.Fetch, family, log)
	} else {
		r.start(&r.whole, r.Fetch, family, log)
	}
	return r.files(), r.asked()
}

// askWhole starts to get the whole file when only the slice is asked for
// and it lacks a character of cluster, and reports whether it is on its way.
func (r *RemoteFile) askWhole(cluster []rune, family string, log Logger) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Slice == nil || r.whole.state == remoteDone || !slices.ContainsFunc(cluster, func(c rune) bool { return !isIgnorable(c) && !r.Slice.Covers(c) }) {
		return false
	}
	r.start(&r.whole, r.Fetch, family, log)
	return true
}

// start begins a download. r.mu must be held, like for files and asked.
func (r *RemoteFile) start(p *remotePart, fetch func(func([]byte, error)), family string, log Logger) {
	if p.state == remoteIdle {
		p.state = remoteAsked
		fetch(func(data []byte, err error) { r.arrive(p, family, data, err, log) })
	}
}

// files is the whole font or else its slice, nil when neither is here.
func (r *RemoteFile) files() *fontFiles {
	if r.whole.files != nil {
		return r.whole.files
	}
	return r.slice.files
}

func (r *RemoteFile) asked() bool {
	return r.whole.state == remoteAsked || r.slice.state == remoteAsked && r.whole.files == nil
}

func (r *RemoteFile) arrive(p *remotePart, family string, data []byte, err error, log Logger) {
	r.mu.Lock()
	if p.state == remoteDone {
		r.mu.Unlock()
		return
	}
	p.state = remoteDone
	if err != nil {
		p.err = fmt.Errorf("text: font family %q: %w", family, err)
		report(log, p.err)
	} else {
		p.files = filesFor(family, [][]byte{data})
	}
	colls := slices.Clone(r.colls)
	r.mu.Unlock()
	for _, c := range colls {
		c.fontsArrived()
	}
}

// current returns what ask does, without asking, and the errors so far; idle
// says that nothing was asked for.
func (r *RemoteFile) current() (files *fontFiles, waiting, idle bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.files(), r.asked(), r.whole.state == remoteIdle && r.slice.state == remoteIdle, errors.Join(r.whole.err, r.slice.err)
}

// watch makes the file tell c when it arrives.
func (r *RemoteFile) watch(c *Collection) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(r.colls, c) {
		r.colls = append(r.colls, c)
	}
}

// filesOf returns the files of the source at hand for text of style,
// getting them on first need, and whether one that would serve it better is
// still to come.
func (s *FontSource) filesOf(style Style, log Logger) (files []*fontFiles, waiting bool) {
	if s.Remote == nil {
		s.fontsOf(log)
		if f := s.files.Load(); f != nil {
			files = append(files, f)
		}
		return files, false
	}
	italic := s.italicFor(style)
	for _, r := range s.Remote {
		if r.Italic != italic {
			if f, _, _, _ := r.current(); f != nil {
				files = append(files, f) // it stands in for the other until that arrives
			}
			continue
		}
		f, asked := r.ask(s.Family, log)
		if f != nil {
			files = append(files, f)
		}
		waiting = waiting || asked
	}
	return files, waiting
}

// italicFor reports whether text of style is drawn with the italic files.
func (s *FontSource) italicFor(style Style) bool {
	italic := style != StyleNormal
	if !slices.ContainsFunc(s.Remote, func(r *RemoteFile) bool { return r.Italic == italic }) {
		return !italic // the family has one of the two only
	}
	return italic
}

// lacks reports that the source cannot draw cluster as far as it is known
// before its files are here, so nothing needs to fetch them for it.
func (s *FontSource) lacks(cluster []rune) bool {
	if s.Remote == nil || s.Covers == nil {
		return false
	}
	for _, r := range s.Remote {
		r.mu.Lock()
		here := r.whole.files != nil
		r.mu.Unlock()
		if here {
			return false // the font itself says
		}
	}
	for _, r := range cluster {
		if !isIgnorable(r) && !s.Covers(r) {
			return true
		}
	}
	return false
}

// idle reports that the files of the source are neither here nor asked for.
func (s *FontSource) idle() bool {
	return s.Remote != nil && !slices.ContainsFunc(s.Remote, func(r *RemoteFile) bool {
		_, _, idle, _ := r.current()
		return !idle
	})
}

// lacks and idle of a slot: those of every source of its families.
func (s *famSlot) lacks(cluster []rune) bool {
	return s.remote(func(src *FontSource) bool { return src.lacks(cluster) })
}

func (s *famSlot) idle() bool { return s.remote((*FontSource).idle) }

// needsWhole asks for the whole files of a slot whose face, a slice of the
// font (RemoteFile.Slice), lacks cluster, and reports whether one is on its
// way.
func (s *famSlot) needsWhole(cluster []rune, style Style, log Logger) (waiting bool) {
	for i := range s.alts {
		for _, src := range s.alts[i].srcs {
			for _, r := range src.Remote {
				if r.Slice != nil && r.Italic == src.italicFor(style) && !src.lacks(cluster) && r.askWhole(cluster, src.Family, log) {
					waiting = true
				}
			}
		}
	}
	return waiting
}

func (s *famSlot) remote(ok func(*FontSource) bool) bool {
	for i := range s.alts {
		a := &s.alts[i]
		if a.sys != nil || len(a.faces) > 0 || len(a.srcs) == 0 {
			return false
		}
		for _, src := range a.srcs {
			if !ok(src) {
				return false
			}
		}
	}
	return true
}

// OnFontsArrived sets the function that runs when a font file that text of
// the collection asked for arrived or failed (FontSource.Remote): what was
// resolved is dropped, and the text laid out before must be laid out again.
// It runs on the goroutine that got the file. nil removes it.
func (c *Collection) OnFontsArrived(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.arrived = f
}

func (c *Collection) fontsArrived() {
	c.mu.Lock()
	clear(c.cache)
	f := c.arrived
	c.mu.Unlock()
	if f != nil {
		f()
	}
}

// HasRemoteFonts reports whether a family of the collection has files that
// are fetched (FontSource.Remote).
func (c *Collection) HasRemoteFonts() bool {
	return c.anyRemote(func(*RemoteFile) bool { return true })
}

// WaitingForFonts reports whether text asked for font files that did not
// arrive yet.
func (c *Collection) WaitingForFonts() bool {
	return c.anyRemote(func(r *RemoteFile) bool {
		_, waiting, _, _ := r.current()
		return waiting
	})
}

func (c *Collection) anyRemote(ok func(*RemoteFile) bool) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, f := range c.order {
		for _, s := range f.srcs {
			if slices.ContainsFunc(s.Remote, ok) {
				return true
			}
		}
	}
	return false
}

// waitingAdvance is the width, in em, that a grapheme cluster whose font is
// still to come takes: about what the font will give it.
func waitingAdvance(cluster []rune) float32 {
	r := cluster[0]
	switch {
	case clusterPresentation(cluster) == presEmoji:
		return 1.25
	case unicode.IsSpace(r):
		return 0.28
	case clusterFlags(cluster)&cfCJK != 0:
		return 1
	}
	return 0.55
}

// IsEmoji reports whether r has the Emoji property: a character an emoji
// font draws, alone or in a sequence (digits are, for the keycaps).
func IsEmoji(r rune) bool { return unicode.Is(emojiProperty, r) }
