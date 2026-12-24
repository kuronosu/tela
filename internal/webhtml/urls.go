package webhtml

import (
	"cmp"
	"net/url"
	"path"
	"strings"
)

// schemes are those of a link that a page opens. Another one is left out:
// javascript: runs code, data: shows a page of anyone's under this name, and
// file: says what is on the machine that built the page.
var schemes = map[string]bool{"http": true, "https": true, "mailto": true, "tel": true, "sms": true}

// href returns the URL of a link of the page at from, and whether a page
// can have it. "/about", a page of the app, is relative to the folder of the site, the base of the page.
func (r *Renderer) href(s, from string) (string, bool) {
	// What a browser takes out of a URL before it reads its scheme.
	s = strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f {
			return -1
		}
		return c
	}, strings.Trim(s, " \t\r\n\f\v"))
	u, err := url.Parse(s)
	if err != nil {
		// A colon after a scheme's letters is the only thing that matters.
		head, _, found := strings.Cut(s, ":")
		if found && !strings.ContainsAny(head, "/?#") && !schemes[strings.ToLower(head)] {
			return "", false
		}
		return s, !strings.HasPrefix(s, "/") && !strings.HasPrefix(s, `\`)
	}
	switch {
	case u.Scheme != "":
		return s, schemes[strings.ToLower(u.Scheme)]
	case u.Host != "" || strings.HasPrefix(s, "//") || strings.ContainsRune(s, '\\'):
		return s, u.Host != "" && !strings.ContainsRune(s, '\\')
	case strings.HasPrefix(s, "#"):
		// The page may have a base element, its own or the server's.
		return r.pageURL(from) + s, true
	case !strings.HasPrefix(s, "/"):
		return s, true // "other"
	}
	p, rest := s, ""
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		p, rest = s[:i], s[i:]
	}
	return cmp.Or(r.pageURL(p), cmp.Or(r.opt.Base, "./")) + rest, true
}

// pageURL returns the URL of the page at p from the base of any other, "" for
// the first one of a site without Options.Base.
func (r *Renderer) pageURL(p string) string {
	p, query, _ := strings.Cut(strings.TrimPrefix(p, "/"), "?")
	if r.opt.Base == "" && p != "" && !strings.HasSuffix(p, "/") && path.Ext(p) == "" {
		p += "/" // the folder of its index.html
	}
	if p != "" {
		p = r.opt.Base + p
	}
	if query != "" {
		p += "?" + query
	}
	return p
}

// baseOf returns the way from the page at p, which its base element has, to
// the folder of the site, "" for the first page.
func baseOf(p string) string {
	p, _, _ = strings.Cut(p, "?")
	if p = strings.Trim(p, "/"); p == "" {
		return ""
	}
	return strings.Repeat("../", strings.Count(p, "/")+1)
}

// assetURL returns the URL of an asset.
func (r *Renderer) assetURL(name string) string {
	if strings.Contains(name, ":") || strings.HasPrefix(name, "/") {
		return name // a font of FontURL elsewhere
	}
	return r.opt.Base + name
}
