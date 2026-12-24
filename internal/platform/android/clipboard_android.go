//go:build android && cgobindings

package android

import (
	"bytes"

	"github.com/kuronosu/tela/internal/platform"
)

// clipboard holds what this app copied. The system's needs the Activity.
type clipboard struct {
	b    *Backend
	data platform.Data
}

func (c *clipboard) ReadText(done func(string, error)) {
	if done == nil {
		panic("android: Clipboard.ReadText called with a nil callback")
	}
	c.b.loop.Post(func() { s, _ := c.data.Text(); done(s, nil) })
}

func (c *clipboard) WriteText(s string) error { c.data = platform.TextData(s); return nil }

func (c *clipboard) ReadTypes(done func([]string, error)) error {
	if done == nil {
		panic("android: Clipboard.ReadTypes called with a nil callback")
	}
	c.b.loop.Post(func() { done(c.data.Types(), nil) })
	return nil
}

func (c *clipboard) Read(mime string, done func([]byte, error)) error {
	platform.CheckClipboardRead(mime, done != nil)
	c.b.loop.Post(func() { d, _ := c.data.Get(mime); done(bytes.Clone(d), nil) })
	return nil
}

func (c *clipboard) Write(d platform.Data) error {
	platform.CheckData("Clipboard.Write", d)
	c.data = d.Clone()
	return nil
}
