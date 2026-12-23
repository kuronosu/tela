package webhtml

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/style"
)

// Site is an app as pages, for tela build -web: the first screen of each
// address that its router has, in the files of the folder that a host
// serves. Its JSON is what the build, a program of its own, reads.
type Site struct {
	// Static reports that the pages are the whole app: none needs a program.
	Static bool
	// Light and Dark are the colors of the window behind the app, as
	// #rrggbb, "" when its root has no opaque background.
	Light, Dark string
	// Fonts reports that the app brings fonts: a browser gives a program
	// none of its own.
	Fonts  bool
	Pages  []SitePage
	Assets []*Asset
	// Routes are the addresses of its router: "/notes/:id".
	Routes []string
}

// SitePage is a page of a Site.
type SitePage struct {
	// Path is its address in the site: "/", "/about", or "*" for the page
	// of the addresses that the app does not have.
	Path string
	// Title and Description are the texts for them that it has, "" for none.
	Title, Description string
	Lang, Dir          string
	// Head, Root and Body are HTML: what goes into the head element, the
	// attributes of the element around the body, and the body.
	Head, Root, Body string
	// DarkRoot and DarkBody are Root and Body in a dark window, when the
	// screen of a program is another one there.
	DarkRoot, DarkBody string
	// Named reports that Title and Description are the screen's own words for
	// them (web.Head), Title without the name of the app.
	Named bool
	// Needs says what in it only works with a program, and Warnings what it
	// shows otherwise than the app.
	Needs, Warnings []string
}

// SiteKind says what the pages of a Site are for.
type SiteKind int

const (
	// SiteAuto is for a site without a program if the app needs none, and
	// for the first paint of the program otherwise.
	SiteAuto SiteKind = iota
	// SiteStatic is for a site without a program: a page waits for what its
	// components load, which is then a part of it.
	SiteStatic
	// SiteProgram is for the first paint of a program.
	SiteProgram
)

// RenderSite renders the pages of an app. opt.Wait is how long a page of
// SiteStatic waits; the others show what loads as loading, since what the
// machine that builds a site has is not for its visitors to see unless one
// asks for it.
func RenderSite(root core.Node, opt Options, kind SiteKind) (*Site, error) {
	if kind != SiteStatic {
		opt.Wait = 0
	}
	opt.Still = kind == SiteProgram
	s, err := renderSite(root, opt)
	if err == nil && kind == SiteAuto && !s.Static {
		opt.Still = true
		s, err = renderSite(root, opt)
	}
	return s, err
}

func renderSite(root core.Node, opt Options) (*Site, error) {
	r := New(opt)
	s := &Site{Static: true, Light: r.window(false), Dark: r.window(true), Fonts: len(opt.Fonts) > 0}
	if s.Light == "" || s.Dark == "" {
		s.Light, s.Dark = "", ""
	}
	add := func(path, at string) (*Page, error) {
		p, err := r.Render(root, at)
		if err != nil {
			return nil, err
		}
		if path == "*" && opt.Base == "" {
			// It is shown at an address of any depth, so its links are
			// from the root of the host.
			p.base = `<base href="/">`
		}
		s.Static = s.Static && p.Static()
		about := p.About
		_, meta := r.Meta(p, App{})
		if p.Redirect != "" {
			to, _ := r.href(p.Redirect, at)
			meta += `<meta http-equiv="refresh" content="0;url=` + attrEscaper.Replace(to) + `">`
		}
		s.Pages = append(s.Pages, SitePage{Path: path, Title: cmp.Or(about.Title, p.Heading), Description: cmp.Or(about.Description, p.Summary), Lang: p.Lang, Dir: p.Dir,
			Named: about.Title != "", Head: p.Head() + withoutDescription(meta), Root: p.Root, Body: p.Body, DarkRoot: p.DarkRoot, DarkBody: p.DarkBody, Needs: p.Needs, Warnings: p.Warnings})
		for _, a := range p.Assets {
			if !slices.ContainsFunc(s.Assets, func(b *Asset) bool { return a.Name == b.Name }) {
				s.Assets = append(s.Assets, a)
			}
		}
		return p, nil
	}
	// The first page is where the app starts by itself.
	first, err := add("/", "")
	if err != nil {
		return nil, err
	}
	s.Routes = first.Patterns
	for _, path := range first.Paths {
		at := path
		if path == "*" {
			// Any address: the page is served for all of them.
			at = "/404.html"
		}
		if path == "/" {
			continue
		}
		if _, err := add(path, at); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// withoutDescription leaves out of a Meta what SitePage has a field for.
func withoutDescription(meta string) string {
	if rest, ok := strings.CutPrefix(meta, `<meta name="description"`); ok {
		return rest[strings.IndexByte(rest, '>')+1:]
	}
	return meta
}

// window returns the color behind the app in a color scheme.
func (r *Renderer) window(dark bool) string {
	cs := style.Compute(&style.Context{Viewport: r.opt.Size, Dark: dark, Theme: r.parser.Theme()},
		style.Input{Kind: style.KindRoot, Classes: []*style.Classes{r.parser.Compile(r.opt.Config.RootClass)}})
	c := cs.BackgroundColor.Clamp()
	if c.A < 1 {
		return ""
	}
	b := func(v float32) int { return int(v*255 + 0.5) }
	return fmt.Sprintf("#%02x%02x%02x", b(c.R), b(c.G), b(c.B))
}
