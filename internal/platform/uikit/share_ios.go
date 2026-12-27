//go:build cgobindings

package uikit

import (
	"fmt"

	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
)

// The share sheet: UIActivityViewController over the app, or on an iPad a
// popover, which has to point at something or UIKit ends the program.

// shareSheet is a share sheet that has not answered.
type shareSheet struct {
	sheet  objc.ID // UIActivityViewController (+1)
	first  objc.ID // the first of the items (+1), for its TelaShareItem
	source objc.ID // the TelaShareItem (+1), or 0 without a title
	title  string
	shared bool
	err    error
	done   func(shared bool, err error)
}

// shareItemClass is the class of the first item of a sheet with a title: only an item
// that answers for itself has a subject (UIActivityItemSource).
func shareItemClass() (objc.ID, error) {
	item := func(self objc.ID) objc.ID {
		if s := app.share; s != nil && s.source == self {
			return s.first
		}
		return 0
	}
	return lateClass("TelaShareItem", "UIActivityItemSource", []objc.MethodDef{
		{Cmd: sel("activityViewControllerPlaceholderItem:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) objc.ID {
			return item(self)
		}},
		{Cmd: sel("activityViewController:itemForActivityType:"), Fn: func(self objc.ID, _ objc.SEL, _, _ objc.ID) objc.ID {
			return item(self)
		}},
		{Cmd: sel("activityViewController:subjectForActivityType:"), Fn: func(self objc.ID, _ objc.SEL, _, _ objc.ID) objc.ID {
			if s := app.share; s != nil && s.source == self {
				return nsString(s.title)
			}
			return nsString("")
		}},
	})
}

// Share: see platform.ShareDesktop.
func (d desktop) Share(s platform.Share, done func(shared bool, err error)) error {
	if done == nil {
		panic("uikit: Share called with a nil callback; pass a func(shared bool, err error)")
	}
	if err := platform.CheckShare(s); err != nil {
		return err
	}
	items, err := shareItems(s)
	if err != nil {
		return err
	}
	b := d.b
	if err := b.canPresent("Share"); err != nil {
		return err
	}
	var source objc.ID
	if s.Title != "" {
		if source, err = shareItemClass(); err != nil {
			return fmt.Errorf("uikit: Share: %w", err)
		}
	}
	b.endShare() // one that went away without a word

	r := &shareSheet{title: s.Title, done: done}
	array := send(class("NSMutableArray"), "array")
	for i, item := range items {
		if i == 0 && source != 0 {
			r.first = send(item, "retain")
			r.source = send(source, "new")
			item = r.source
		}
		send(array, "addObject:", item)
	}
	b.share = r // the sheet may ask the first item from here on
	r.sheet = send(send(class("UIActivityViewController"), "alloc"), "initWithActivityItems:applicationActivities:", array, objc.ID(0))
	if r.sheet == 0 {
		r.done = nil
		b.endShare()
		return fmt.Errorf("uikit: Share: no UIActivityViewController: %w", platform.ErrUnsupported)
	}
	handler := objc.NewBlock(func(_ objc.Block, _ objc.ID, completed bool, _, nserr objc.ID) { b.shareTold(r, completed, nserr) })
	send(r.sheet, "setCompletionWithItemsHandler:", handler)
	handler.Release() // the property is a copy
	if p := send(r.sheet, "popoverPresentationController"); p != 0 {
		at, known := b.pointer()
		send(p, "setSourceView:", b.view)
		send(p, "setSourceRect:", at)
		if !known {
			send(p, "setPermittedArrowDirections:", uint(0))
		}
	}
	send(b.controller, "presentViewController:animated:completion:", r.sheet, true, objc.ID(0))
	return nil
}

// shareItems returns the items of s, autoreleased: NSString for a text, NSURL
// for the address and the files. The Title is the subject, and shared by itself
// only when there is nothing else.
func shareItems(s platform.Share) ([]objc.ID, error) {
	var items []objc.ID
	switch {
	case s.Text != "":
		items = append(items, nsString(s.Text))
	case s.URL == "" && len(s.Files) == 0:
		items = append(items, nsString(s.Title))
	}
	if s.URL != "" {
		u := send(class("NSURL"), "URLWithString:", nsString(s.URL))
		if u == 0 {
			return nil, fmt.Errorf("uikit: Share: NSURL does not accept the URL %q (percent-encode spaces and other characters outside RFC 3986)", s.URL)
		}
		items = append(items, u)
	}
	for _, path := range s.Files {
		if err := checkFile("Share", path); err != nil {
			return nil, err
		}
		items = append(items, fileURL(path))
	}
	return items, nil
}

// shareTold hears of an activity that ended, or of the sheet that closed. The
// user may come back from an activity to the sheet, which then tells again: it
// is over when the sheet is not there any more (WebKit's WKShareSheet does so).
func (b *Backend) shareTold(r *shareSheet, completed bool, nserr objc.ID) {
	if b.share != r {
		return
	}
	r.shared = r.shared || completed
	r.err = nil
	if nserr != 0 && !completed {
		r.err = shareError(goString(send(nserr, "domain")), objc.Send[int](nserr, sel("code")), goString(send(nserr, "localizedDescription")))
	}
	if send(r.sheet, "presentingViewController") == 0 || objc.Send[bool](r.sheet, sel("isBeingDismissed")) {
		b.endShare()
	}
}

// endShare lets the sheet go, from a later pass since the answer comes from
// inside it, and answers the app.
func (b *Backend) endShare() {
	r := b.share
	if r == nil {
		return
	}
	b.share = nil
	b.loop.Post(func() {
		for _, id := range []objc.ID{r.sheet, r.source, r.first} {
			send(id, "release")
		}
		if r.done == nil {
			return
		}
		if r.shared {
			r.err = nil
		}
		r.done(r.shared, r.err)
	})
	b.signal()
}
