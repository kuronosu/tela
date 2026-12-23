// Package webdist writes the files that put a Tela program (GOOS=js) in a
// web page: the page with its loader, the manifest, the icons and the
// precompressed copies, and serves them (ADR-350). tela build, run and dev
// use it; nothing of it is linked into the program.
//
// The page is one file: Go's wasm_exec.js and the loader (loader.js) are
// inside it, so the download of the program starts with the first bytes of
// the page. Every URL is relative: a site works in any folder of any host.
package webdist

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
	// Fonts are the font files beside the program (Fonts), and FirstFont
	// the name of the one that the page asks for while the program loads:
	// that of the app's first text.
	Fonts     []Font
	FirstFont string
	// NoFiles leaves out the file system that Go's os package calls
	// (files.js, 3 KB compressed), for a program that uses no files.
	NoFiles bool
	// WasmExec is Go's wasm_exec.js (WasmExec).
	WasmExec []byte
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

//go:embed loader.js
var loaderJS string

//go:embed files.js
var filesJS []byte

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
func (s Site) Page(p Program) ([]byte, error) {
	copies := [][2]string{}
	for _, ext := range p.Copies {
		copies = append(copies, [2]string{ext, formats[ext]})
	}
	var exec, loader []byte
	if p.Name != "" {
		var err error
		config := map[string]any{"wasm": p.Name, "z": copies, "size": p.Size, "title": s.Title}
		if len(s.Fonts) > 0 {
			config["fonts"], config["font"] = s.fontNames(), s.FirstFont
		}
		if loader, err = configure(loaderJS, config); err != nil {
			return nil, err
		}
		exec = stripJS(s.WasmExec)
		if !s.NoFiles {
			loader = slices.Concat(stripJS(filesJS), []byte("\n"), loader)
		}
	}
	scheme := s.Scheme
	if scheme == "" {
		scheme = "light dark"
	}
	style := strings.TrimSpace(pageCSS)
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
	var buf bytes.Buffer
	err := pageTemplate.Execute(&buf, struct {
		Site
		Scheme         string
		Themes         []themeColor
		Links          []link
		Style          template.CSS
		Script, Loader template.JS
		DevScript      string
		ManifestName   string
	}{
		Site: s, Scheme: scheme, Themes: themes, Links: s.links(), Style: template.CSS(style),
		Script: template.JS(exec), Loader: template.JS(loader),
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
