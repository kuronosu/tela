// Package webdist writes the files that put a Tela program (GOOS=js) in a
// web page: the page with its loader, the manifest, the icons and the
// precompressed copies, and serves them (ADR-350). tela build, run and dev
// use it; nothing of it is linked into the program.
//
// The page is one file: gpu.js, Go's wasm_exec.js and the loader (loader.js) are
// inside it, so the download of the program starts with the first bytes of
// the page. Every URL is relative: a site works in any folder of any host.
package webdist

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/audio/device/webaudio/worklet"
	"github.com/kuronosu/tela/internal/webshell"
)

// File names of a site.
const (
	PageName     = "index.html"
	NotFoundName = "404.html" // a copy of the page, for deep links on static hosts
	ManifestName = "manifest.webmanifest"
)

// Site is what the page and the manifest say about the app.
type Site struct {
	Title, Description string
	// Light and Dark are the colors of the window behind the app in each
	// color scheme, as #rrggbb: the page shows them until the first frame.
	// Empty means unknown: the browser's own.
	Light, Dark string
	// Scheme is "light" or "dark" for an app that fixes its color scheme,
	// and empty for one that follows the system's.
	Scheme string
	Icons  []Icon
	// Fonts are the fonts beside the program (Fonts), and FirstFont the name
	// of the file that the page asks for while the program loads: that of
	// the app's first text.
	Fonts     []Font
	FirstFont string
	// PageFonts are those of Fonts that the pages of the app's server name,
	// for Served.
	PageFonts *webshell.Fonts
	// NoFiles leaves out the file system that Go's os package calls
	// (files.js, 4 KB compressed), for a program that uses no files.
	NoFiles bool
	// Audio adds the script that plays the program's sound on the browser's
	// sound thread, for a program that has some.
	Audio bool
	// Offline writes a service worker (WorkerName) that keeps the site's
	// files, so that it opens without a network (ADR-365). NoOffline writes
	// in its place the worker that removes a former one, which Write also
	// does in a folder that has one.
	Offline, NoOffline bool
	// WasmExec is Go's wasm_exec.js (WasmExec).
	WasmExec []byte
	// Screens are the app's pages rendered ahead as HTML (ADR-352): the
	// first paint of a program, or a site without one. Files are what they
	// refer to.
	Screens []Screen
	Files   []File
	// Served says that the app has a server (package web), and Routes are
	// the addresses of its router, for it: Write adds the webshell.Name file.
	Served bool
	Routes []string
	// DevKey and Local are webshell.Site's.
	DevKey string
	Local  bool
}

// Screen is a screen of the app as HTML, as internal/webhtml writes it:
// the Path is "/", "/about" or, for the addresses that the app does not
// have, "*"; Head is for the head element, before any URL; Root are the
// attributes of the element around Body.
type Screen struct {
	Path               string
	Title, Description string
	// Named says that Title is the whole title of the page.
	Named            bool
	Lang, Dir        string
	Head, Root, Body string
	// DarkRoot and DarkBody are Root and Body in a dark window, when they
	// are others.
	DarkRoot, DarkBody string
}

// File is a file that a Screen refers to. Its name changes with its
// content.
type File struct {
	Name, Type string
	Data       []byte
}

// Icon is an image of the app.
type Icon struct {
	Name string // the file's name
	Type string // image/png or image/svg+xml
	Size int    // the side in pixels; 0 for a vector
	Data []byte
}

// Program is the program a page loads.
type Program struct {
	Name string // the file's name
	Size int64
	// Copies are the extensions of the compressed copies beside it, ".br"
	// or ".gz", the one to prefer first.
	Copies []string
	// DevScript is the URL of a script that runs before the loader (tela
	// dev's); empty in a built site.
	DevScript string
}

//go:embed page.html
var pageHTML string

//go:embed page.css
var pageCSS string

//go:embed ahead.css
var aheadCSS string // of a page with a screen that a program takes over

//go:embed ahead.js
var aheadJS string // of the same

//go:embed loader.js
var loaderJS string

//go:embed files.js
var filesJS []byte

//go:embed notify.js
var notifyJS []byte

//go:embed gpu.js
var gpuJS string

//go:embed lost.js
var lostJS string

//go:embed dev.js
var devJS string

// DevScript returns the script of the page of a tela dev build.
func DevScript(c DevConfig) ([]byte, error) { return configure(devJS, c) }

// DevConfig is what DevScript knows.
type DevConfig struct {
	Session string `json:"session"` // the tela dev that serves the page
	Gen     int    `json:"gen"`     // the build the page holds, 0 for none
	State   bool   `json:"state"`   // whether reloads keep the app's state
}

// configure gives the script js, a function called with CONFIG, its
// argument.
func configure(js string, config any) ([]byte, error) {
	b, err := json.Marshal(config) // which escapes <, so no </script>
	if err != nil {
		return nil, err
	}
	body, ok := strings.CutSuffix(strings.TrimSpace(js), "(CONFIG);")
	if !ok {
		panic("webdist: a script without its CONFIG")
	}
	return stripJS([]byte(body + "(" + string(b) + ");")), nil
}

var pageTemplate = template.Must(template.New("page").Parse(pageHTML))

// formats are the DecompressionStream formats of the copies.
var formats = map[string]string{".br": "brotli", ".gz": "gzip"}

type themeColor struct{ Color, Media string }

type link struct {
	Rel         string
	Href        template.URL
	Type, Sizes string
}

// Page returns the page that runs p; without a name, it runs only the
// DevScript (no build is good yet).
func (s Site) Page(p Program) ([]byte, error) { return s.page(p, nil) }

// page returns the page of a screen, or without one the page of p that any
// address may have. Without a program it is the screen alone.
func (s Site) page(p Program, ahead *Screen) ([]byte, error) { return s.write(p, ahead, false) }

// Shell returns the webshell.Name file: the pages around the screens that the
// app's server makes.
func (s Site) Shell(p Program) ([]byte, error) {
	marks := &Screen{Lang: webshell.MarkLang, Head: webshell.MarkHead, Root: webshell.MarkRoot, Body: webshell.MarkBody}
	out := webshell.Site{Routes: s.Routes, DevKey: s.DevKey, Local: s.Local, Fonts: s.PageFonts}
	plain, err := s.write(Program{DevScript: p.DevScript}, marks, true)
	if err != nil {
		return nil, err
	}
	out.Plain = string(plain)
	if p.Name != "" {
		page, err := s.write(p, marks, true)
		if err != nil {
			return nil, err
		}
		out.Program = string(page)
	}
	return json.Marshal(out)
}

func (s Site) write(p Program, ahead *Screen, shell bool) ([]byte, error) {
	copies := [][2]string{}
	for _, ext := range p.Copies {
		copies = append(copies, [2]string{ext, formats[ext]})
	}
	var exec, first, loader []byte
	if p.Name != "" {
		var err error
		config := map[string]any{"wasm": p.Name, "z": copies, "size": p.Size, "title": s.Title}
		if len(s.Fonts) > 0 {
			config["fonts"], config["font"] = s.fontFiles(), s.FirstFont
		}
		if s.Offline {
			config["sw"] = WorkerName
		}
		if loader, err = configure(loaderJS, config); err != nil {
			return nil, err
		}
		if ahead != nil {
			var at any = strings.Trim(ahead.Path, "/")
			if shell {
				at = nil // the server knows the address
			}
			if first, err = configure(string(tightJS([]byte(aheadJS))), at); err != nil {
				return nil, err
			}
		}
		exec = slices.Concat(stripJS([]byte(gpuJS)), []byte("\n"), stripJS(s.WasmExec))
		if !s.NoFiles {
			loader = slices.Concat(tightJS(filesJS), []byte("\n"), loader)
		}
		if s.Offline {
			loader = slices.Concat(tightJS(notifyJS), []byte("\n"), loader)
		}
		if s.Audio {
			loader = fmt.Appendf(nil, "%s=%q;\n%s", worklet.Global, workletScript().Name, loader)
		}
	}
	if p.Name == "" && ahead != nil && strings.Contains(ahead.Head, `<base href="/">`) {
		sum := sha256.Sum256([]byte(s.Title + ahead.Head + ahead.Body))
		var err error
		if first, err = configure(lostJS, hex.EncodeToString(sum[:8])); err != nil {
			return nil, err
		}
	}
	scheme := s.Scheme
	if scheme == "" {
		scheme = "light dark"
	}
	style := strings.TrimSpace(pageCSS)
	if ahead != nil {
		style += "\n" + strings.TrimSpace(aheadCSS)
	}
	var themes []themeColor
	switch {
	case s.Light != "" && s.Light == s.Dark, s.Scheme == "light" && s.Light != "":
		style = "html { background: " + s.Light + " }\n" + style
		themes = []themeColor{{s.Light, ""}}
	case s.Scheme == "dark" && s.Dark != "":
		style = "html { background: " + s.Dark + " }\n" + style
		themes = []themeColor{{s.Dark, ""}}
	case s.Scheme == "" && s.Light != "" && s.Dark != "":
		style = "html { background: " + s.Light + " }\n@media (prefers-color-scheme: dark) { html { background: " + s.Dark + " } }\n" + style
		themes = []themeColor{{s.Light, "(prefers-color-scheme: light)"}, {s.Dark, "(prefers-color-scheme: dark)"}}
	}
	var screen struct {
		Path, Lang, Dir           string
		Head, Body, End, DarkBody template.HTML
		Root, DarkRoot            template.HTMLAttr
	}
	if shell {
		screen.End, ahead.Path = webshell.MarkEnd, "/"
	}
	if a := ahead; a != nil {
		screen.Path, screen.Lang, screen.Dir = a.Path, a.Lang, a.Dir
		screen.Head, screen.Body, screen.Root = template.HTML(a.Head), template.HTML(a.Body), template.HTMLAttr(a.Root)
		screen.DarkBody, screen.DarkRoot = template.HTML(a.DarkBody), template.HTMLAttr(a.DarkRoot)
		if a.Named {
			s.Title, s.Description = a.Title, cmp.Or(a.Description, s.Description)
		} else if a.Path != "/" {
			s.Description = cmp.Or(a.Description, s.Description)
			if a.Title != "" && a.Title != s.Title {
				s.Title = a.Title + " · " + s.Title
			}
		}
		s.Description = cmp.Or(s.Description, a.Description)
	}
	static := p.Name == "" && ahead != nil && (p.DevScript == "" || shell)
	register := ""
	if static && !shell && s.Offline {
		register = WorkerName
	}
	var buf bytes.Buffer
	err := pageTemplate.Execute(&buf, struct {
		Site
		Static         bool   // no program: the screen is the page
		Register       string // the worker that a page without a program registers
		Shell          bool   // for a server, with marks in place of a screen
		Screen         any
		Scheme         string
		Themes         []themeColor
		Links          []link
		Style          template.CSS
		Ahead          template.JS
		Script, Loader template.JS
		DarkScript     template.JS
		DevScript      string
		ManifestName   string
	}{
		Site: s, Static: static, Register: register, Shell: shell, DarkScript: template.JS(webshell.DarkScript), Screen: screen, Scheme: scheme, Themes: themes, Links: s.links(), Style: template.CSS(style),
		Ahead: template.JS(first), Script: template.JS(exec), Loader: template.JS(loader),
		DevScript: p.DevScript, ManifestName: ManifestName,
	})
	return buf.Bytes(), err
}

// links are the icons of the page.
func (s Site) links() []link {
	if len(s.Icons) == 0 {
		return []link{{Rel: "icon", Href: "data:,"}} // no request for a favicon.ico
	}
	var out []link
	for _, i := range s.Icons {
		if i.Size > 192 {
			continue // the manifest's
		}
		out = append(out, link{"icon", template.URL(i.Name), i.Type, i.sizes()})
		if i.Size == 192 {
			out = append(out, link{"apple-touch-icon", template.URL(i.Name), "", ""})
		}
	}
	return out
}

func (i Icon) sizes() string {
	if i.Size == 0 {
		return "any"
	}
	return fmt.Sprintf("%dx%d", i.Size, i.Size)
}

// Manifest returns the web app manifest, which lets a browser install the
// app. Its URLs are relative to itself.
func (s Site) Manifest() []byte {
	type icon struct {
		Src   string `json:"src"`
		Sizes string `json:"sizes"`
		Type  string `json:"type"`
	}
	m := struct {
		Name        string `json:"name"`
		ShortName   string `json:"short_name"`
		Description string `json:"description,omitempty"`
		StartURL    string `json:"start_url"`
		Scope       string `json:"scope"`
		Display     string `json:"display"`
		Background  string `json:"background_color,omitempty"`
		Theme       string `json:"theme_color,omitempty"`
		Icons       []icon `json:"icons,omitempty"`
	}{Name: s.Title, ShortName: s.Title, Description: s.Description, StartURL: ".", Scope: ".", Display: "standalone"}
	m.Background = s.Light
	if s.Scheme == "dark" {
		m.Background = s.Dark
	}
	m.Theme = m.Background
	for _, i := range s.Icons {
		m.Icons = append(m.Icons, icon{i.Name, i.sizes(), i.Type})
	}
	b, _ := json.MarshalIndent(m, "", "\t") // strings and numbers: no error
	return append(b, '\n')
}

// WasmExec returns the wasm_exec.js of the Go toolchain at goroot, the one
// that must build the program too.
func WasmExec(goroot string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(goroot, "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return nil, fmt.Errorf("the Go toolchain has no wasm_exec.js, which runs Go programs in a browser (%v); install Go from https://go.dev/dl", err)
	}
	return b, nil
}

var (
	jsNoise  = regexp.MustCompile(`(?m)^[ \t]*(//.*)?(\n|$)|^[ \t]+|[ \t]+$`)
	jsNotice = regexp.MustCompile(`^// Copyright .*\n(//.*\n)*`)
)

// stripJS removes the indentation, the blank lines and the lines that are
// only a comment, but for a copyright notice at the start, which its license
// asks to keep. Compression does the rest, and no line changes its meaning,
// whatever a later wasm_exec.js holds.
func stripJS(src []byte) []byte {
	notice := jsNotice.Find(src)
	return slices.Concat(notice, bytes.TrimSpace(jsNoise.ReplaceAll(src[len(notice):], nil)))
}

// jsSpaces is a string, which stays, or punctuation with the spaces beside it.
var jsSpaces = regexp.MustCompile("('[^'\n]*'|\"[^\"\n]*\"|`[^`]*`)| ?([=(){}\\[\\],;:!?|&<>*]+) ?")

// jsBreaks is a line break that ends no statement, and jsSemicolon the one
// before a closing brace, which says nothing.
var (
	jsBreaks    = regexp.MustCompile("([;{,(\\[])\n")
	jsSemicolon = regexp.MustCompile(";\n?}")
)

// tightJS is stripJS without the spaces beside punctuation too, nor the line
// breaks and semicolons that say nothing. It is for a script of Tela's that is
// written for it: comments on lines of their own, no quotes or such spaces in a
// regular expression, no string of several lines or with ";}", and no empty
// statement before a brace.
func tightJS(src []byte) []byte {
	b := jsSpaces.ReplaceAll(stripJS(src), []byte("$1$2"))
	return jsSemicolon.ReplaceAll(jsBreaks.ReplaceAll(b, []byte("$1")), []byte("}"))
}
