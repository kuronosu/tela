package web

import (
	"errors"
	"slices"
	"strings"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// clipboard is the system's clipboard as a page may use it.
//
// Reading with navigator.clipboard asks the user for permission, or shows a
// "Paste" button of the browser's; the paste event does not, and comes only
// from the browser's own command. So a read the app makes while it handles
// Ctrl+V waits for the event of that key. Reads of what the app itself
// copied need neither while the page keeps the focus: nothing else can have
// copied since.
type clipboard struct {
	b *Backend

	own     platform.Data
	ownLast bool

	// expecting: the app is handling the paste key. waiting are its reads.
	expecting bool
	waiting   []clipRead
	timer     *time.Timer
	// pasted answers the reads made while the app handles a paste command
	// of the browser's, and copying is the event of a Copy or Cut one.
	pasted  *clipSource
	copying js.Value
	wrote   bool
}

var _ platform.Clipboard = (*clipboard)(nil)

// clipRead is a read: done gets the source or an error.
type clipRead func(s *clipSource, err error)

// clipSource is what a clipboard holds: the text types, and the blobs of the
// others.
type clipSource struct {
	data  platform.Data
	blobs map[string]js.Value
	types []string
}

func ownSource(d platform.Data) *clipSource { return &clipSource{data: d, types: d.Types()} }

// pasteTimeout is how long a read waits for the paste event of its key: a
// browser without one is asked the other way.
const pasteTimeout = 250 * time.Millisecond

var errClipboard = errors.New("web: the browser gives the clipboard only to a page served over https (or from localhost), with the keyboard's focus")

func (c *clipboard) init() {
	c.b.ls.on(global, "blur", func(js.Value) { c.ownLast = false })
	forget := func(e js.Value) {
		if !c.b.page.root.Call("contains", e.Get("target")).Bool() {
			c.ownLast = false // another part of the page copied
		}
	}
	c.b.ls.on(document, "copy", forget)
	c.b.ls.on(document, "cut", forget)
	root := c.b.page.root
	c.b.ls.on(root, "paste", c.paste)
	c.b.ls.on(root, "copy", func(e js.Value) { c.copy(e, platform.CodeKeyC, "c") })
	c.b.ls.on(root, "cut", func(e js.Value) { c.copy(e, platform.CodeKeyX, "x") })
}

// expectPaste makes the reads of the key about to be delivered wait for its
// paste event.
func (c *clipboard) expectPaste() { c.expecting = true }

// pasting reports whether the app reads the clipboard for the paste key.
func (c *clipboard) pasting() bool {
	c.expecting = false
	if len(c.waiting) == 0 {
		return false
	}
	if c.timer == nil {
		c.timer = c.b.after(pasteTimeout, func() {
			c.timer = nil
			for _, r := range c.take() {
				c.ask(r)
			}
		})
	}
	return true
}

func (c *clipboard) take() []clipRead {
	rs := c.waiting
	c.waiting = nil
	return rs
}

// paste is the browser's paste event: of the key the app is waiting with, or
// of a command of the browser's menu, which reaches the app as the key.
func (c *clipboard) paste(e js.Value) {
	e.Call("preventDefault")
	w := c.b.windows.focused
	if w == nil || w.text.left && len(c.waiting) == 0 {
		return // the default of a key the app left
	}
	s := eventSource(e.Get("clipboardData"))
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if rs := c.take(); len(rs) > 0 {
		for _, r := range rs {
			c.b.loop.Post(func() { r(s, nil) })
		}
		c.b.pump()
		return
	}
	c.pasted = s
	w.command(platform.CodeKeyV, "v")
	c.b.pump()
	c.pasted = nil
}

// command sends the app Ctrl, or Command, with a letter.
func (w *Window) command(code platform.KeyCode, key platform.Key) {
	m := platform.ModCtrl
	if w.b.flavor == platform.FlavorMac {
		m = platform.ModSuper
	}
	w.press(code, key, m)
}

// copy is the browser's copy or cut event: the app writes into it, or of a
// write that needs the event (execCommand in write).
func (c *clipboard) copy(e js.Value, code platform.KeyCode, key platform.Key) {
	data := e.Get("clipboardData")
	if c.copying.Truthy() { // execCommand
		c.writeEvent(data, c.own)
		e.Call("preventDefault")
		return
	}
	w := c.b.windows.focused
	if w == nil || w.text.left {
		return
	}
	c.copying, c.wrote = data, false
	w.command(code, key)
	c.b.pump()
	c.copying = undef
	if c.wrote {
		e.Call("preventDefault")
	}
}

// domType maps a MIME type to the browser's.
func domType(t string) string {
	if t == platform.MIMEText {
		return "text/plain"
	}
	return t
}

// eventSource copies the data of a paste event, which is gone when the event
// ends; files keep their blobs.
func eventSource(dt js.Value) *clipSource {
	s := &clipSource{blobs: map[string]js.Value{}}
	if !dt.Truthy() {
		return s
	}
	types := dt.Get("types")
	for i := range types.Length() {
		t := types.Index(i).String()
		if t == "Files" {
			continue
		}
		s.types = append(s.types, telaType(t))
		s.data = append(s.data, platform.DataEntry{Type: telaType(t), Bytes: []byte(dt.Call("getData", t).String())})
	}
	files := dt.Get("files")
	for i := range files.Length() {
		f := files.Index(i)
		if t := f.Get("type").String(); t != "" && s.blobs[t].IsUndefined() {
			s.blobs[t] = f
			s.types = append(s.types, t)
		}
	}
	// Copied files have paths; a copied picture comes as one file too, which
	// the browser names.
	if n := files.Length(); n > 1 || n == 1 && fileName(files.Index(0)) != "image.png" {
		if d, err := platform.FileData(mountAll(files)...); err == nil && !s.data.Has(platform.MIMEURIList) {
			s.types = append(s.types, platform.MIMEURIList)
			s.data = append(s.data, d...)
		}
	}
	return s
}

// text returns the source's text without a carriage return, which the text
// of Windows has.
func (s *clipSource) text() string {
	t, _ := s.data.Text()
	return strings.ReplaceAll(platform.SanitizeIMEText(t), "\r\n", "\n")
}

// request answers r, later, from what the clipboard is known to hold, or
// asks the browser.
func (c *clipboard) request(r clipRead) {
	switch {
	case c.pasted != nil:
		s := c.pasted
		c.b.loop.Post(func() { r(s, nil) })
	case c.ownLast:
		// Not from the paste event: the copy may still be on its way to
		// the system.
		s := ownSource(c.own)
		c.b.loop.Post(func() { r(s, nil) })
	case c.expecting:
		c.waiting = append(c.waiting, r)
		return
	default:
		c.ask(r)
		return
	}
	c.b.signal()
}

// ask reads with navigator.clipboard, which may ask the user.
func (c *clipboard) ask(r clipRead) {
	answer := func(s *clipSource, err error) {
		c.b.loop.Post(func() { r(s, err) })
		c.b.pump()
	}
	nc := global.Get("navigator").Get("clipboard")
	if !nc.Truthy() {
		answer(nil, errClipboard)
		return
	}
	if !nc.Get("read").Truthy() { // Firefox before 127
		if !nc.Get("readText").Truthy() {
			answer(nil, errClipboard)
			return
		}
		await(nc.Call("readText"), func(v js.Value, err error) {
			if err != nil {
				answer(nil, err)
				return
			}
			answer(ownSource(platform.TextData(v.String())), nil)
		})
		return
	}
	await(nc.Call("read"), func(items js.Value, err error) {
		if err != nil {
			answer(nil, err)
			return
		}
		s := &clipSource{blobs: map[string]js.Value{}}
		type part struct {
			item js.Value
			t    string
		}
		var parts []part
		for i := range items.Length() {
			ts := items.Index(i).Get("types")
			for j := range ts.Length() {
				t := ts.Index(j).String()
				if tt := telaType(t); !slices.Contains(s.types, tt) {
					s.types = append(s.types, tt)
					parts = append(parts, part{items.Index(i), t})
				}
			}
		}
		left := len(parts)
		if left == 0 {
			answer(s, nil)
			return
		}
		for _, p := range parts {
			await(p.item.Call("getType", p.t), func(blob js.Value, err error) {
				if err == nil {
					s.blobs[telaType(p.t)] = blob
				}
				if left--; left == 0 {
					answer(s, nil)
				}
			})
		}
	})
}

// load gives done the bytes of a type, nil when the source has none.
func (c *clipboard) load(s *clipSource, mime string, done func([]byte, error)) {
	if b, ok := s.data.Get(mime); ok {
		done(append([]byte{}, b...), nil)
		return
	}
	blob, ok := s.blobs[mime]
	if !ok {
		done(nil, nil)
		return
	}
	await(blob.Call("arrayBuffer"), func(v js.Value, err error) {
		var b []byte
		if err == nil {
			b = toBytes(v)
		}
		c.b.loop.Post(func() { done(b, err) })
		c.b.pump()
	})
}

// ReadText: see platform.Clipboard.
func (c *clipboard) ReadText(done func(string, error)) {
	if done == nil {
		panic("web: Clipboard.ReadText called with a nil callback")
	}
	c.request(func(s *clipSource, err error) {
		if err != nil {
			done("", err)
			return
		}
		if _, ok := s.data.Text(); ok {
			done(s.text(), nil)
			return
		}
		c.load(s, platform.MIMEText, func(b []byte, err error) {
			done((&clipSource{data: platform.TextData(string(b))}).text(), err)
		})
	})
}

// ReadTypes: see platform.Clipboard.
func (c *clipboard) ReadTypes(done func([]string, error)) error {
	if done == nil {
		panic("web: Clipboard.ReadTypes called with a nil callback")
	}
	c.request(func(s *clipSource, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		done(s.types, nil)
	})
	return nil
}

// Read: see platform.Clipboard.
func (c *clipboard) Read(mime string, done func([]byte, error)) error {
	platform.CheckClipboardRead(mime, done != nil)
	c.request(func(s *clipSource, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		c.load(s, mime, done)
	})
	return nil
}

// WriteText: see platform.Clipboard.
func (c *clipboard) WriteText(text string) error {
	return c.Write(platform.TextData(platform.SanitizeIMEText(text)))
}

// Write: see platform.Clipboard.
func (c *clipboard) Write(data platform.Data) error {
	platform.CheckData("Clipboard.Write", data)
	c.own, c.ownLast = data.Clone(), true
	if c.copying.Truthy() {
		c.writeEvent(c.copying, c.own)
		c.wrote = true
		return nil
	}
	nc := global.Get("navigator").Get("clipboard")
	fallback := func() {
		// A page over http: the old command, which fires the copy event.
		c.copying = js.ValueOf(true)
		_ = try(func() { document.Call("execCommand", "copy") })
		c.copying = undef
	}
	if !nc.Truthy() {
		fallback()
		return nil
	}
	// A refusal (no gesture, no focus) leaves the app's own copy.
	quiet := func(js.Value, error) {}
	text, isText := c.own.Text()
	if err := try(func() {
		if len(c.own) == 0 || len(c.own) == 1 && isText {
			await(nc.Call("writeText", text), quiet)
			return
		}
		ci := global.Get("ClipboardItem")
		items := props()
		for _, e := range c.own {
			t := domType(e.Type)
			if t != "text/plain" && t != "text/html" && t != "image/png" {
				t = "web " + t
			}
			if s := ci.Get("supports"); s.Truthy() && !ci.Call("supports", t).Bool() {
				continue
			}
			parts := global.Get("Array").New()
			parts.Call("push", fromBytes(e.Bytes))
			items.Set(t, global.Get("Blob").New(parts, props("type", t)))
		}
		list := global.Get("Array").New()
		list.Call("push", ci.New(items))
		await(nc.Call("write", list), quiet)
	}); err != nil {
		fallback()
	}
	return nil
}

// writeEvent puts the text types of data into a copy event.
func (c *clipboard) writeEvent(dt js.Value, data platform.Data) {
	for _, e := range data {
		if strings.HasPrefix(e.Type, "text/") {
			dt.Call("setData", domType(e.Type), string(e.Bytes))
		}
	}
}
