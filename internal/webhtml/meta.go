package webhtml

import (
	"cmp"
	"net/url"
	"strings"

	"github.com/kuronosu/tela/internal/core"
)

// App says what a page is part of, for its Meta.
type App struct {
	// Title and Description are the app's.
	Title, Description string
	// Origin is the scheme and the host that the pages are at, without a
	// slash at the end: what others read of a page (a preview, a canonical
	// address) has whole addresses. "" is unknown.
	Origin string
}

// Meta returns the title of the page, and the elements of the head that say
// what it is to whoever does not open it: a search engine, the preview of a
// link. What the screen says with a web.Head goes first, then its own first
// heading and paragraph, then what is said of the app.
func (r *Renderer) Meta(p *Page, app App) (title, head string) {
	a := p.About
	title = a.Title
	if title == "" {
		title = app.Title
		if first := strings.Trim(p.Path, "/") == ""; !first && p.Heading != "" && p.Heading != app.Title {
			title = strings.TrimSuffix(p.Heading+" · "+app.Title, " · ")
		}
	}
	about := cmp.Or(a.Description, p.Summary, app.Description)
	if strings.Trim(p.Path, "/") == "" {
		about = cmp.Or(a.Description, app.Description, p.Summary)
	}

	var b strings.Builder
	tag := func(element, key, name, value, to string) {
		if value != "" {
			b.WriteString("<" + element + " " + key + `="` + name + `" ` + to + `="` + attrEscaper.Replace(strings.ToValidUTF8(value, "\uFFFD")) + `">`)
		}
	}
	tag("meta", "name", "description", about, "content")
	if a.NoIndex {
		tag("meta", "name", "robots", "noindex", "content")
	}
	if a.Canonical != "" {
		if u := r.absolute(p, a.Canonical, app.Origin); u != "" {
			tag("link", "rel", "canonical", u, "href")
			tag("meta", "property", "og:url", u, "content")
		} else {
			p.Warnings = append(p.Warnings, "the Canonical of web.Head is left out: it is not https://...")
		}
	}
	if a != (core.PageHead{}) { // a page that says something of itself
		tag("meta", "property", "og:title", cmp.Or(a.Title, p.Heading, app.Title), "content")
		tag("meta", "property", "og:description", about, "content")
		if app.Title != cmp.Or(a.Title, p.Heading, app.Title) {
			tag("meta", "property", "og:site_name", app.Title, "content")
		}
		tag("meta", "property", "og:type", "website", "content")
	}
	if a.Image != "" {
		if u := r.image(p, a.Image, app.Origin); u != "" {
			tag("meta", "property", "og:image", u, "content")
			tag("meta", "name", "twitter:card", "summary_large_image", "content")
		}
	}
	return title, b.String()
}

// absolute returns the whole address of to, one of the web or a path of the
// app, "" when it is none.
func (r *Renderer) absolute(p *Page, to, origin string) string {
	if u, err := url.Parse(to); err != nil {
		return ""
	} else if u.Scheme != "" {
		if u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
			return ""
		}
		return to
	}
	if origin == "" || !strings.HasPrefix(to, "/") {
		return ""
	}
	return origin + r.base() + strings.TrimLeft(to, `/\`)
}

func (r *Renderer) base() string { return cmp.Or(r.opt.Base, "/") }

// image returns the address of the picture of a preview: one of the web, a
// path of the app's site, or a file of the registered assets.
func (r *Renderer) image(p *Page, name, origin string) string {
	if strings.HasPrefix(name, "/") || strings.Contains(name, "://") {
		if u := r.absolute(p, name, origin); u != "" {
			return u
		}
	} else if data, err := bytesOf(&core.MarkupImage{Path: name}); err != nil {
		p.Warnings = append(p.Warnings, "the Image of web.Head is left out: "+err.Error())
		return ""
	} else if mime, ext := imageType(data); mime != "" && origin != "" {
		a := newAsset(data, mime, ext)
		p.asset(a)
		return origin + r.base() + a.Name
	}
	p.Warnings = append(p.Warnings, "the Image of web.Head is left out: a page needs its whole address, https://...")
	return ""
}
