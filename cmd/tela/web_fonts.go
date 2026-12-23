package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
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

// fontCalls reads the files of p: whether it makes fonts of its own, and the
// files beside it that its calls of tela.FontURL name.
func fontCalls(p listedPackage) (own bool, files []webdist.Font, err error) {
	for _, name := range p.GoFiles {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return false, nil, fmt.Errorf("reading %s: %v", name, err)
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
			switch fun {
			case "FontData", "FontFS":
				own = true
			case "FontURL":
				own = true
				for _, arg := range call.Args[min(1, len(call.Args)):] {
					lit, ok := arg.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					url, _ := strconv.Unquote(lit.Value)
					if url == "" || strings.Contains(url, ":") || path.Clean(url) != url || !filepath.IsLocal(url) {
						continue // of another host, or outside the site
					}
					// A file that is not there is the app's to put in the site.
					if data, err := os.ReadFile(filepath.Join(p.Dir, filepath.FromSlash(url))); err == nil {
						files = append(files, webdist.Font{Name: url, Data: data})
					}
				}
			}
			return true
		})
	}
	return own, files, nil
}
