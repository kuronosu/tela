package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/webdist"
	"github.com/kuronosu/tela/internal/webhtml"
	"github.com/kuronosu/tela/internal/webshell"
)

// The fonts of a site (ADR-353): Tela's, which the text of an app draws with
// when it brings none, and the files that the app gives to tela.FontURL with
// a path beside its package.

// webFonts sets the font files of s. The page fetches the default font while
// the program loads, unless the app has fonts of its own: then the program
// says which one it needs.
func webFonts(s *webdist.Site, t *buildTarget) error {
	s.Fonts = webdist.Fonts()
	s.FirstFont = s.Fonts[0].First()
	if s.Served {
		fonts, err := pageFonts()
		if err != nil {
			return err
		}
		s.PageFonts = fonts
	}
	for _, p := range append([]listedPackage{t.pkg}, ownPackages(t)...) {
		if !importsPath(p, telaImportPath) {
			continue
		}
		own, files, err := fontCalls(p)
		if err != nil {
			return err
		}
		if own {
			s.FirstFont = ""
		}
		s.Fonts = append(s.Fonts, files...)
	}
	return nil
}

// pageFonts describes Tela's fonts for the pages of an app's server, which
// does not have the files.
var pageFonts = sync.OnceValues(func() (*webshell.Fonts, error) {
	return webhtml.PageFonts(core.WebFonts(func(family string) (files [][]byte) {
		for _, f := range webdist.Fonts() {
			if f.Family == family {
				files = append(files, f.Data)
			}
		}
		return files
	}))
})

// ownPackages are the dependencies of t that are neither Tela's nor the
// standard library's.
func ownPackages(t *buildTarget) []listedPackage {
	var out []listedPackage
	for name, p := range t.deps {
		if !p.Standard && name != telaModule && (!strings.HasPrefix(name, telaModule+"/") || strings.HasPrefix(name, telaModule+"/examples/")) {
			out = append(out, p)
		}
	}
	return out
}

func importsPath(p listedPackage, path string) bool {
	for _, i := range p.Imports {
		if i == path {
			return true
		}
	}
	return len(p.Imports) == 0 // listed without its imports: look at the files
}

// fontCall is a call that makes a font of an app.
type fontCall struct {
	*ast.CallExpr
	name string // "FontURL"
	at   token.Position
}

// family returns the family that the call names, "" when it is no literal.
func (c fontCall) family() string {
	i := 0
	if c.name == "FontFS" {
		i = 1
	}
	if i >= len(c.Args) {
		return ""
	}
	return literal(c.Args[i])
}

// literal returns the text of a string literal, "" for anything else.
func literal(x ast.Expr) string {
	if lit, ok := x.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		s, _ := strconv.Unquote(lit.Value)
		return s
	}
	return ""
}

// readFontCalls returns the calls of tela.FontData, FontFS and FontURL in the
// files of the folder dir.
func readFontCalls(dir string, files []string) (calls []fontCall, err error) {
	for _, name := range files {
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %v", name, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fun := ""
			switch f := call.Fun.(type) {
			case *ast.SelectorExpr:
				fun = f.Sel.Name
			case *ast.Ident:
				fun = f.Name // import . "tela"
			}
			if fun == "FontData" || fun == "FontFS" || fun == "FontURL" {
				calls = append(calls, fontCall{call, fun, set.Position(call.Pos())})
			}
			return true
		})
	}
	return calls, nil
}

// fontCalls reads the files of p: whether it makes fonts of its own, and the
// files beside it that its calls of tela.FontURL name.
func fontCalls(p listedPackage) (own bool, files []webdist.Font, err error) {
	calls, err := readFontCalls(p.Dir, p.GoFiles)
	for _, c := range calls {
		if c.name != "FontURL" {
			continue
		}
		for _, arg := range c.Args[min(1, len(c.Args)):] {
			url := literal(arg)
			if url == "" || strings.Contains(url, ":") || path.Clean(url) != url || !filepath.IsLocal(url) {
				continue // of another host, or outside the site
			}
			// A file that is not there is the app's to put in the site.
			if data, err := os.ReadFile(filepath.Join(p.Dir, filepath.FromSlash(url))); err == nil {
				files = append(files, webdist.Font{Name: url, Data: data})
			}
		}
	}
	return len(calls) > 0, files, err
}

// fontsOnlyInProgram says which fonts of tela.FontURL the pages of t do not
// have: the app as built for this system makes them, and has no file with a
// //go:build js. tags are those of the build. It is silent about a font whose
// name either build does not write as a literal.
func fontsOnlyInProgram(t *buildTarget, tags []string) ([]string, error) {
	here := build.Default
	here.GOOS, here.GOARCH, here.CgoEnabled, here.BuildTags = runtime.GOOS, runtime.GOARCH, false, tags
	var only []fontCall
	have := map[string]bool{} // the families of the build for this system
	for _, p := range append([]listedPackage{t.pkg}, ownPackages(t)...) {
		if !importsPath(p, telaImportPath) {
			continue
		}
		all, err := filepath.Glob(filepath.Join(p.Dir, "*.go"))
		if err != nil {
			return nil, err
		}
		var both []string
		for _, f := range all {
			name := filepath.Base(f)
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			if ok, err := here.MatchFile(p.Dir, name); err != nil {
				return nil, err
			} else if ok {
				both = append(both, name)
			}
		}
		calls, err := readFontCalls(p.Dir, both)
		if err != nil {
			return nil, err
		}
		for _, c := range calls {
			have[strings.ToLower(c.family())] = true
		}
		calls, err = readFontCalls(p.Dir, slices.DeleteFunc(slices.Clone(p.GoFiles), func(f string) bool { return slices.Contains(both, f) }))
		if err != nil {
			return nil, err
		}
		only = append(only, calls...)
	}
	var out []string
	for _, c := range only {
		if f := c.family(); c.name == "FontURL" && f != "" && !have[strings.ToLower(f)] && !have[""] {
			out = append(out, fmt.Sprintf("%s:%d: the pages that visitors get before the program, or without it, do not have the font %q: the app as built for %s makes them, and this file is not in it. "+
				"In an app for the web only, call tela.FontURL in a file without the build tag; else give that build the font with tela.FontData", filepath.Base(c.at.Filename), c.at.Line, f, runtime.GOOS))
		}
	}
	return out, nil
}
