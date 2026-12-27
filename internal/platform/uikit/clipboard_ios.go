//go:build cgobindings

package uikit

import (
	"bytes"

	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
)

// clipboard is the system's for text; other types stay inside the app.
type clipboard struct {
	b     *Backend
	own   platform.Data
	count int // the pasteboard's changeCount after own was written
}

func board() objc.ID { return send(class("UIPasteboard"), "generalPasteboard") }

func (c *clipboard) data() platform.Data {
	p := board()
	if c.count != 0 && objc.Send[int](p, sel("changeCount")) == c.count {
		return c.own
	}
	if !objc.Send[bool](p, sel("hasStrings")) {
		return platform.Data{}
	}
	return platform.TextData(goString(send(p, "string")))
}

func (c *clipboard) ReadText(done func(string, error)) {
	if done == nil {
		panic("uikit: Clipboard.ReadText called with a nil callback")
	}
	c.b.loop.Post(func() { s, _ := c.data().Text(); done(s, nil) })
}

func (c *clipboard) WriteText(s string) error { return c.Write(platform.TextData(s)) }

func (c *clipboard) ReadTypes(done func([]string, error)) error {
	if done == nil {
		panic("uikit: Clipboard.ReadTypes called with a nil callback")
	}
	c.b.loop.Post(func() { done(c.data().Types(), nil) })
	return nil
}

func (c *clipboard) Read(mime string, done func([]byte, error)) error {
	platform.CheckClipboardRead(mime, done != nil)
	c.b.loop.Post(func() { d, _ := c.data().Get(mime); done(bytes.Clone(d), nil) })
	return nil
}

func (c *clipboard) Write(d platform.Data) error {
	platform.CheckData("Clipboard.Write", d)
	c.own = d.Clone()
	p := board()
	s, _ := d.Text()
	send(p, "setString:", nsString(s))
	c.count = objc.Send[int](p, sel("changeCount"))
	return nil
}
