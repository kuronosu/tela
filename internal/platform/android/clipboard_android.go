//go:build android && cgobindings

package android

import (
	"bytes"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/platform"
)

// clipboard is the system's for text; other types stay inside the app. The
// Activity reads and writes it (Clip.java): the system gives it only to the
// app on the screen, and tells the user of a read, so nothing is read before
// the app asks.
type clipboard struct {
	b       *Backend
	own     platform.Data // what this app wrote last
	waiting []func(platform.Data)
	types   []func(platform.Data)
}

// What Shim.clip answers with. Keep in step with Shim.java.
const (
	clipNothing = iota
	clipOwn     // what this app wrote is still there
	clipText    // a text of another app follows
	clipHasText // there is one, and it was not read
)

// answer has the clipboard as the Activity found it.
func (c *clipboard) answer(kind int32, text []uint16) {
	d := platform.Data{}
	switch kind {
	case clipOwn:
		d = c.own
	case clipText, clipHasText:
		d = platform.TextData(platform.SanitizeIMEText(string(utf16.Decode(text))))
	}
	var fs []func(platform.Data)
	if kind != clipHasText {
		fs, c.waiting = c.waiting, nil
	}
	fs, c.types = append(fs, c.types...), nil
	for _, f := range fs {
		c.b.loop.Post(func() { f(d) })
	}
}

func (c *clipboard) read(f func(platform.Data)) {
	c.waiting = append(c.waiting, f)
	host.ask(flagReadClip, 0)
}

func (c *clipboard) ReadText(done func(string, error)) {
	if done == nil {
		panic("android: Clipboard.ReadText called with a nil callback")
	}
	c.read(func(d platform.Data) { s, _ := d.Text(); done(s, nil) })
}

func (c *clipboard) WriteText(s string) error { return c.Write(platform.TextData(s)) }

func (c *clipboard) ReadTypes(done func([]string, error)) error {
	if done == nil {
		panic("android: Clipboard.ReadTypes called with a nil callback")
	}
	c.types = append(c.types, func(d platform.Data) { done(d.Types(), nil) })
	host.ask(flagClipTypes, 0)
	return nil
}

func (c *clipboard) Read(mime string, done func([]byte, error)) error {
	platform.CheckClipboardRead(mime, done != nil)
	c.read(func(d platform.Data) { b, _ := d.Get(mime); done(bytes.Clone(b), nil) })
	return nil
}

func (c *clipboard) Write(d platform.Data) error {
	platform.CheckData("Clipboard.Write", d)
	c.own = d.Clone()
	s, _ := d.Text()
	host.mu.Lock()
	host.clip = utf16.Encode([]rune(s))
	host.mu.Unlock()
	host.ask(flagWriteClip, 0)
	return nil
}
