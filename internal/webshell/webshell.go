// Package webshell is what tela build -web (internal/webdist) tells the
// server of an app (package web, ADR-355): the page around a screen, which
// the server fills in for each request, and the addresses that the app has.
//
// It is a package of its own so that a server does not link what writes a
// site: html/template keeps every exported method of a program in it.
package webshell

import (
	"errors"
	"fmt"
	"strings"
)

// Name is the file of a Site in the folder of a built app. The server does
// not give it to anyone.
const Name = "tela-site.json"

// OfflinePage is the page of the program that the service worker of a built
// app keeps (tela build -web -offline, ADR-365). A server gives it as it is.
const OfflinePage = "tela-offline.html"

// Site is what the server knows of a built app, as JSON.
type Site struct {
	// Program is the page of a screen that the app's program takes over, and
	// Plain the one of a screen that needs none; both with the marks of a
	// Template. Program is "" for a site without a program.
	Program string `json:"program,omitempty"`
	Plain   string `json:"plain"`
	// Routes are the addresses of the app's router, "/notes/:id" and
	// "/files/*", when it has one.
	Routes []string `json:"routes,omitempty"`
	// DevKey is a secret for the sessions of a server that tela dev starts
	// again and again.
	DevKey string `json:"devKey,omitempty"`
	// Local says that the server is for the browsers of its own computer, as
	// that of a developer: it answers no request for another host. A page of
	// evil.example could otherwise have that name resolve to 127.0.0.1, and
	// read the app as its own origin.
	Local bool `json:"local,omitempty"`
	// Fonts are those that the program draws with when the app brings none.
	Fonts *Fonts `json:"fonts,omitempty"`
}

// Fonts describes fonts whose files are in the site, so that the server needs
// neither the files nor to read them.
type Fonts struct {
	Faces []Face `json:"faces"`
	// Generics are the families that stand for a generic name, and Last those
	// of a script, after all others.
	Generics map[string][]string `json:"generics"`
	Last     []string            `json:"last,omitempty"`
}

// Face is a font file as a stylesheet says it.
type Face struct {
	Of     string // the family of the font
	Family string // the face's own name
	Desc   string // the descriptors but the source
	Format string
	Name   string // the file's
	Type   string
	First  bool      // it has the letters that most pages begin with
	Slant  bool      // italic or oblique
	Ranges [][2]rune // the characters it is for, nil for all
}

// The marks of a page, which writes them as the attributes and the content
// of its elements.
const (
	MarkLang = "tela-lang" // the lang of the html element
	MarkHead = "<!--tela:head-->"
	MarkRoot = " data-tela-root"
	MarkBody = "<!--tela:body-->"
	MarkEnd  = "<!--tela:end-->" // after the element of the screen
)

// DarkScript shows the screen for a dark window, in a template element, in
// place of the other one.
const DarkScript = `if (matchMedia('(prefers-color-scheme: dark)').matches) document.getElementById('tela-ahead').replaceWith(document.getElementById('tela-dark').content)`

// DataID is the ID of the script element with what the program starts with.
const DataID = "tela-data"

// plain is the page of a screen for a server that was given no built app.
const plain = `<!DOCTYPE html>
<html lang="` + MarkLang + `">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="generator" content="Tela">
` + MarkHead + `
<link rel="icon" href="data:,">
</head>
<body` + MarkRoot + `>` + MarkBody + MarkEnd + `</body>
</html>
`

// Template is a page with places for a screen.
type Template struct {
	parts [6]string // around the marks, in their order
}

// Plain is the template of a server that was given no built app.
var Plain = func() *Template {
	t, err := Parse(plain)
	if err != nil {
		panic(err)
	}
	return t
}()

// Parse reads a page of a Site.
func Parse(page string) (*Template, error) {
	t := &Template{}
	rest := page
	for i, mark := range []string{` lang="` + MarkLang + `"`, MarkHead, MarkRoot, MarkBody, MarkEnd} {
		before, after, ok := strings.Cut(rest, mark)
		if !ok {
			return nil, fmt.Errorf("the page of the built app has no %q: build it again with this version of tela", mark)
		}
		t.parts[i], rest = before, after
	}
	t.parts[5] = rest
	return t, nil
}

// Page returns the template as it is, without its marks: its scripts are
// those of every page made with it.
func (t *Template) Page() []byte { return []byte(strings.Join(t.parts[:], "")) }

// Screen is a screen in a page. All of it is HTML, but for Lang and Dir and
// for Data.
type Screen struct {
	Lang, Dir          string // of the text, without anything to escape
	Head               string
	Root, Body         string
	DarkRoot, DarkBody string
	// Data is the JSON that the program starts with.
	Data []byte
}

// Fill returns the page of a screen.
func (t *Template) Fill(s Screen) ([]byte, error) {
	if strings.ContainsAny(s.Lang+s.Dir, `"<>& `) {
		return nil, errors.New("the language of the page is not one")
	}
	var b []byte
	put := func(parts ...string) {
		for _, p := range parts {
			b = append(b, p...)
		}
	}
	b = make([]byte, 0, len(t.parts[0])+len(t.parts[1])+len(t.parts[2])+len(t.parts[3])+len(t.parts[4])+len(t.parts[5])+
		len(s.Head)+len(s.Root)+len(s.Body)+len(s.DarkRoot)+len(s.DarkBody)+len(s.Data)+len(DarkScript)+512)
	put(t.parts[0])
	if s.Lang != "" {
		put(` lang="`, s.Lang, `"`)
	}
	if s.Dir != "" {
		put(` dir="`, s.Dir, `"`)
	}
	put(t.parts[1], s.Head, t.parts[2], s.Root, t.parts[3], s.Body, t.parts[4])
	if s.DarkBody != "" {
		put(`<template id="tela-dark"><div id="tela-ahead"`, s.DarkRoot, `>`, s.DarkBody, `</div></template><script>`, DarkScript, `</script>`)
	}
	if len(s.Data) > 0 {
		put(`<script type="application/json" id="`, DataID, `">`)
		b = Escape(b, s.Data)
		put(`</script>`)
	}
	put(t.parts[5])
	return b, nil
}

// Escape appends JSON to b so that it can go in a script element and in a
// program: '<', which could end the element or open a comment, and the two
// line breaks of Unicode that JavaScript has and JSON has not. They are only
// in strings, where the escapes mean the same.
func Escape(b, json []byte) []byte {
	from := 0
	for i := 0; i < len(json); i++ {
		n, esc := 1, ""
		switch c := json[i]; {
		case c == '<':
			esc = `\u003c`
		case c == 0xe2 && i+2 < len(json) && json[i+1] == 0x80 && json[i+2]&^1 == 0xa8:
			n, esc = 3, `\u2028`
			if json[i+2] == 0xa9 {
				esc = `\u2029`
			}
		default:
			continue
		}
		b = append(append(b, json[from:i]...), esc...)
		i += n - 1
		from = i + 1
	}
	return append(b, json[from:]...)
}

// Matches reports whether an address of the app is one of its routes, as
// package router matches them: a parameter takes one part of any text, a
// splat the rest, and neither case nor a slash at the end counts.
func Matches(routes []string, path string) bool {
	parts := split(path)
	for _, r := range routes {
		if match(split(r), parts) {
			return true
		}
	}
	return false
}

func match(route, parts []string) bool {
	for i, r := range route {
		switch {
		case r == "*":
			return true
		case i >= len(parts), !strings.HasPrefix(r, ":") && !strings.EqualFold(r, parts[i]):
			return false
		}
	}
	return len(route) == len(parts)
}

func split(path string) []string {
	return strings.FieldsFunc(path, func(c rune) bool { return c == '/' })
}

// NotesKey is where the context of a request may have a *Notes, which a test
// reads after the answer.
type NotesKey struct{}

// Notes is what the server knows of a page that it made.
type Notes struct {
	// Needs says what in the page needs the app's program, and Data is what
	// that would start with (Screen.Data).
	Needs []string
	Data  []byte
}
