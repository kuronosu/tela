package web

import (
	"slices"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
)

// Head says what a screen is, wherever it is among what the screen shows: it
// shows nothing itself.
//
//	func (p PostScreen) Build() tela.Node {
//	    post := web.UseQuery(GetPost, p.Slug)
//	    return h.Div(
//	        web.Head{Title: post.Data.Title, Description: post.Data.Summary},
//	        h.H1(h.Text(post.Data.Title)),
//	        ...
//
// In a running app the Title is that of the window or of the browser's tab
// while the screen is there. The rest is for a page that a server makes
// ([Pages]) or that "tela build -web" writes: for search engines, the preview of
// a link, and the caches between the server and its visitors.
//
// Every field is optional, and of several Heads the last one on the screen that
// has a field says it: one in the layout has what most screens share, and each
// screen its own.
type Head struct {
	// Title of the page, whole: "Prices · Example". Without one a page is
	// called as its first h.H1 and the app.
	Title string
	// Description is a sentence or two about the page. Without one it is its
	// first paragraph.
	Description string
	// Image is the picture of a preview: a URL, a file of the app's site
	// ("/preview.png"), or one of its assets ("posts/tea.jpg", see
	// tela.Assets).
	Image string
	// Canonical is the address of the page when it has others too: "/prices",
	// or a URL.
	Canonical string
	// Status is the one of the server's answer, 200 by default. It is 404
	// without being told for an address that no route has, and when a
	// [UseQuery] of the screen answers [NotFound].
	Status int
	// NoIndex asks search engines to leave the page out.
	NoIndex bool
	// MaxAge says that the page is the same for everyone and may be this old:
	// the server makes it once in that time and not for each visitor, and
	// caches on the way keep it too. A page whose functions look at who asks
	// ([Request], [Sessions]) is not kept whatever this says, and one with a
	// form of [SubmitTo] is kept by the server alone.
	MaxAge time.Duration
}

// Build shows nothing.
func (hd Head) Build() tela.Node {
	o := core.CurrentOwner()
	all := core.TreeLocal(&titlesKey, func() *titles { return &titles{o: o} })
	mine := tela.UseOnce(func() *string { return new(string) })
	core.QuietHooks(true)
	tela.UseMount(func() func() {
		all.of = append(all.of, mine)
		return func() {
			all.of = slices.DeleteFunc(all.of, func(t *string) bool { return t == mine })
			all.show()
		}
	})
	tela.UseEffect(func() func() {
		*mine = hd.Title
		all.show()
		return nil
	}, hd.Title)
	core.QuietHooks(false)
	if _, ok := o.Markup(); ok {
		return core.PageNote{Has: true, Head: core.PageHead(hd)}
	}
	return nil
}

var titlesKey byte

// titles are those of the Heads of a window, in the order they came.
type titles struct {
	o  core.Owner
	of []*string
}

func (t *titles) show() {
	for _, s := range slices.Backward(t.of) {
		if *s != "" {
			t.o.SetTitle(*s)
			return
		}
	}
	t.o.SetTitle("")
}
