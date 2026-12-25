//go:build linux

package x11

import (
	"bytes"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

// clipboard is the CLIPBOARD selection (selection.go). Writes own it with
// the backend's selection window and serve every entry from the event
// loop; reads convert it (TARGETS, then the best target of the type),
// answering through the loop. While the backend owns the selection,
// reads answer from its own data without a round trip through the
// server, still through the loop. The PRIMARY selection
// (platform.PrimarySelection) is read and written the same way.
type clipboard struct{ b *Backend }

var _ platform.PrimarySelection = clipboard{}

// post runs fn on the UI thread during a later delivery pass.
func (c clipboard) post(fn func()) {
	c.b.loop.Post(fn)
	c.b.signal()
}

// local returns the data the backend serves on sel, if it owns it.
func (c clipboard) local(sel xproto.Atom) (platform.Data, bool) {
	if o := c.b.integ.owned[sel]; o != nil {
		return o.data, true
	}
	return nil, false
}

func (c clipboard) ReadText(done func(text string, err error)) {
	if done == nil {
		panic("x11: Clipboard.ReadText called with a nil callback")
	}
	c.read(c.b.atoms.clipboard, platform.MIMEText, func(data []byte, err error) { done(string(data), err) })
}

// ReadPrimary reads the text of PRIMARY.
func (c clipboard) ReadPrimary(done func(text string, err error)) {
	c.read(xproto.AtomPrimary, platform.MIMEText, func(data []byte, err error) { done(string(data), err) })
}

// WritePrimary owns PRIMARY with text.
func (c clipboard) WritePrimary(text string) error {
	return c.b.own(xproto.AtomPrimary, c.b.selectionWindow(), platform.TextData(text))
}

func (c clipboard) WriteText(text string) error { return c.Write(platform.TextData(text)) }

func (c clipboard) ReadTypes(done func(types []string, err error)) error {
	if done == nil {
		panic("x11: Clipboard.ReadTypes called with a nil callback")
	}
	if d, ok := c.local(c.b.atoms.clipboard); ok {
		types := d.Types()
		c.post(func() { done(types, nil) })
		return nil
	}
	b := c.b
	b.readTargets(b.atoms.clipboard, xproto.TimeCurrentTime, func(names []string, err error) {
		types := normalizeTargets(names)
		b.loop.Post(func() { done(types, err) })
	})
	return nil
}

func (c clipboard) Read(mime string, done func(data []byte, err error)) error {
	platform.CheckClipboardRead(mime, done != nil)
	c.read(c.b.atoms.clipboard, mime, done)
	return nil
}

// read reads one Data type of sel: nil data and a nil error when it is not
// offered.
func (c clipboard) read(sel xproto.Atom, mime string, done func([]byte, error)) {
	if d, ok := c.local(sel); ok {
		data, ok := d.Get(mime)
		data = bytes.Clone(data)
		if ok && data == nil {
			data = []byte{} // an empty entry is present (Data.Clone keeps it nil)
		}
		c.post(func() { done(data, nil) })
		return
	}
	b := c.b
	b.readTargets(sel, xproto.TimeCurrentTime, func(names []string, err error) {
		if err != nil || len(names) == 0 {
			b.loop.Post(func() { done(nil, err) })
			return
		}
		b.readType(sel, xproto.TimeCurrentTime, names, mime, func(data []byte, _ bool, err error) {
			b.loop.Post(func() { done(data, err) })
		})
	})
}

// Write owns CLIPBOARD with a copy of data. Empty data is owned too, so
// the clipboard reads as empty (TARGETS lists only the meta targets).
func (c clipboard) Write(data platform.Data) error {
	platform.CheckData("Clipboard.Write", data)
	b := c.b
	return b.own(b.atoms.clipboard, b.selectionWindow(), data.Clone())
}
