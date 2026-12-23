package text

import (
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

	mu    sync.Mutex
	state remoteState
	files *fontFiles // once it arrived
	err   error
	colls []*Collection
}

type remoteState uint8

const (
	remoteIdle remoteState = iota
	remoteAsked
	remoteDone // it arrived, or failed
)

// ask starts to get the file, when nothing did yet, and returns its state.
func (r *RemoteFile) ask(family string, log Logger) (state remoteState, files *fontFiles) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == remoteIdle {
		r.state = remoteAsked
		r.Fetch(func(data []byte, err error) { r.arrive(family, data, err, log) })
	}
	return r.state, r.files
}

func (r *RemoteFile) arrive(family string, data []byte, err error, log Logger) {
	r.mu.Lock()
	if r.state == remoteDone {
		r.mu.Unlock()
		return
	}
	r.state = remoteDone
	if err != nil {
		r.err = fmt.Errorf("text: font family %q: %w", family, err)
		report(log, r.err)
	} else {
		r.files = filesFor(family, [][]byte{data})
	}
	colls := slices.Clone(r.colls)
	r.mu.Unlock()
	for _, c := range colls {
		c.fontsArrived()
	}
}

func (r *RemoteFile) current() (remoteState, *fontFiles, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state, r.files, r.err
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
	italic := style != StyleNormal
	if !slices.ContainsFunc(s.Remote, func(r *RemoteFile) bool { return r.Italic == italic }) {
		italic = !italic // the family has one of the two only
	}
	for _, r := range s.Remote {
		if r.Italic != italic {
			if _, f, _ := r.current(); f != nil {
				files = append(files, f) // it stands in for the other until that arrives
			}
			continue
		}
		state, f := r.ask(s.Family, log)
		if f != nil {
			files = append(files, f)
		}
		waiting = waiting || state == remoteAsked
	}
	return files, waiting
}

// lacks reports that the source cannot draw cluster as far as it is known
// before its files are here, so nothing needs to fetch them for it.
func (s *FontSource) lacks(cluster []rune) bool {
	if s.Remote == nil || s.Covers == nil {
		return false
	}
	for _, r := range s.Remote {
		if _, f, _ := r.current(); f != nil {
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
		state, _, _ := r.current()
		return state != remoteIdle
	})
}

// lacks and idle of a slot: those of every source of its families.
func (s *famSlot) lacks(cluster []rune) bool {
	return s.remote(func(src *FontSource) bool { return src.lacks(cluster) })
}

func (s *famSlot) idle() bool { return s.remote((*FontSource).idle) }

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
		state, _, _ := r.current()
		return state == remoteAsked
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
