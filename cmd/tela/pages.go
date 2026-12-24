package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/kuronosu/tela/internal/webdist"
)

// The pages of tela build -web (ADR-352): the package's App rendered as HTML
// by telatest.SiteJSON, in a generated test as tela snapshot renders its
// picture (driver.go). An app that needs no program is only its pages.

// envKind carries the telatest.SiteKind to the generated test.
const envKind = "TELA_RUN_KIND"

// siteKind is telatest.SiteKind.
type siteKind int

const (
	siteAuto siteKind = iota
	siteStatic
	siteProgram
)

// optBool is the value of a flag that may be absent: -static, -static=false.
type optBool struct{ set, on bool }

func (b *optBool) String() string   { return strconv.FormatBool(b.on) }
func (b *optBool) IsBoolFlag() bool { return true }
func (b *optBool) Set(s string) (err error) {
	b.on, err = strconv.ParseBool(s)
	b.set = true
	return err
}

func (b optBool) kind() siteKind {
	switch {
	case !b.set:
		return siteAuto
	case b.on:
		return siteStatic
	}
	return siteProgram
}

// sitePages is what telatest.SiteJSON returns (webhtml.Site).
type sitePages struct {
	Static      bool
	Light, Dark string
	Routes      []string
	Pages       []struct {
		webdist.Screen
		Needs, Warnings []string
	}
	Assets []webdist.File
}

// errNoAppVar is of a package whose App cannot be read from outside its main.
var errNoAppVar = errors.New("the package has no var App = tela.App{...} that tela could render: declare the App of tela.Main as a package variable")

// renderPages renders the App of the package.
func renderPages(opts buildOptions, kind siteKind, stderr io.Writer) (*sitePages, error) {
	res, err := runInPackage(modeSite, renderOptions{Pkg: opts.Pkg, Tags: opts.Tags, Kind: kind}, "json", stderr)
	if err != nil {
		return nil, err
	}
	var s sitePages
	if err := json.Unmarshal(res.Output, &s); err != nil {
		return nil, fmt.Errorf("unreadable pages: %v", err)
	}
	return &s, nil
}

// addPages renders the App and puts its pages in site. It reports whether
// they are the whole app, without a program. A package that cannot be
// rendered is still a web app, unless -static asks for its pages. served is
// for an app with a server, which makes the pages at each request.
func addPages(site *webdist.Site, opts buildOptions, served bool, stderr io.Writer) (static bool, err error) {
	kind := opts.Static.kind()
	s, err := renderPages(opts, kind, stderr)
	if err != nil {
		if kind == siteStatic {
			return false, fmt.Errorf("-static: %w", err)
		}
		fmt.Fprintf(stderr, "tela build: the page is empty until the program starts, for its visitors and for search engines: %v\n", err)
		return false, nil
	}
	for _, p := range s.Pages {
		site.Screens = append(site.Screens, p.Screen)
	}
	site.Files, site.Routes = s.Assets, s.Routes
	if site.Light == "" { // a theme of its own, which the source does not say
		site.Light, site.Dark = s.Light, s.Dark
	}
	static = kind == siteStatic || kind == siteAuto && s.Static
	if served && !static {
		fmt.Fprint(stderr, serverReport(s, opts.Verbose))
	} else {
		fmt.Fprint(stderr, pagesReport(s, static, kind, opts.Verbose))
	}
	return static, nil
}

// pagesReport says what the pages have, and why the app needs its program.
func pagesReport(s *sitePages, static bool, kind siteKind, verbose bool) string {
	type note struct {
		text  string
		pages []string
	}
	collect := func(of func(i int) []string) (out []note) {
		for i, p := range s.Pages {
			for _, text := range of(i) {
				at := slices.IndexFunc(out, func(n note) bool { return n.text == text })
				if at < 0 {
					at = len(out)
					out = append(out, note{text: text})
				}
				out[at].pages = append(out[at].pages, p.Path)
			}
		}
		return out
	}
	var b strings.Builder
	list := func(notes []note, most int) {
		for i, n := range notes {
			if i == most && !verbose {
				fmt.Fprintf(&b, "\tand %d more (-v lists them)\n", len(notes)-most)
				return
			}
			where := n.pages[0]
			if len(s.Pages) == 1 {
				where = ""
			} else if len(n.pages) > 1 {
				where = fmt.Sprintf(" on %s and %d more", where, len(n.pages)-1)
			} else {
				where = " on " + where
			}
			fmt.Fprintf(&b, "\t%s%s\n", n.text, where)
		}
	}
	needs := collect(func(i int) []string { return s.Pages[i].Needs })
	switch {
	case static && len(needs) == 0:
		b.WriteString("nothing in the app needs its program: the site is HTML and CSS (-static=false adds the program)\n")
	case static:
		b.WriteString("the site has no program (-static), which these need to work:\n")
		list(needs, 10)
	case kind == siteAuto:
		b.WriteString("the app needs its program (-static makes a site without it):\n")
		list(needs, 3)
	}
	if warnings := collect(func(i int) []string { return s.Pages[i].Warnings }); len(warnings) > 0 {
		if static {
			b.WriteString("the pages show these otherwise than a window:\n")
			list(warnings, 10)
		} else if verbose {
			b.WriteString("until the program starts, the pages show these otherwise:\n")
			list(warnings, 10)
		}
	}
	return b.String()
}

// queryLoad is the need of a page whose web.UseQuery had no answer, which at
// the time of the build is every one: the server asks when it makes the page.
const queryLoad = "a load of web.UseQuery "

// serverReport says, for an app with a server, which of the pages that the
// build rendered the server sends with the program, and why.
func serverReport(s *sitePages, verbose bool) string {
	most, reasons := 10, 3
	if verbose {
		most, reasons = len(s.Pages), 1<<30
	}
	var rows, without []string
	asks := false
	for _, p := range s.Pages {
		var why []string
		for _, n := range p.Needs {
			if strings.HasPrefix(n, queryLoad) {
				asks = true
				continue
			}
			why = append(why, n)
		}
		if len(why) == 0 {
			without = append(without, p.Path)
			continue
		}
		if more := len(why) - reasons; more > 0 {
			why = append(why[:reasons], fmt.Sprintf("and %d more (-v lists them)", more))
		}
		rows = append(rows, fmt.Sprintf("\t%s: %s", p.Path, strings.Join(why, "; ")))
	}
	var b strings.Builder
	if len(rows) == 0 {
		b.WriteString("none of the pages rendered here needs the program: the server sends them without it\n")
	} else {
		b.WriteString("these pages need the program, which the server sends with them:\n")
		if more := len(rows) - most; more > 0 {
			rows = append(rows[:most], fmt.Sprintf("\tand %d pages more (-v lists them)", more))
		}
		b.WriteString(strings.Join(rows, "\n") + "\n")
		if len(without) > 0 {
			fmt.Fprintf(&b, "sent without it: %s\n", strings.Join(without, ", "))
		}
	}
	if asks {
		b.WriteString("(the server answers web.UseQuery when it makes a page; one that takes over 3 s also needs the program)\n")
	}
	var params []string
	for _, r := range s.Routes {
		if strings.Contains(r, ":") || r != "*" && strings.HasSuffix(r, "*") {
			params = append(params, r)
		}
	}
	if len(params) > 0 {
		fmt.Fprintf(&b, "not rendered here, since the server makes them for each address: %s\n", strings.Join(params, ", "))
	}
	return b.String()
}

// generateSiteSource returns the source of the generated test that renders
// the pages of the package's App.
func generateSiteSource(pkgName string) []byte {
	var buf bytes.Buffer
	err := siteGenTemplate.Execute(&buf, struct {
		Package, Kind string
		HasApp        bool
		Env           map[string]string
	}{pkgName, "App", true, map[string]string{"Kind": envKind, "Out": envOut, "Err": envErr, "Log": envLog}})
	if err != nil {
		panic(err) // the template is a constant
	}
	return buf.Bytes()
}

var siteGenTemplate = template.Must(template.New("site").Parse(`// Code generated by "tela"; DO NOT EDIT.

package {{.Package}}

import (
	telafmt "fmt"
	telaos "os"
	telastrconv "strconv"
	telatesting "testing"

	telatela "github.com/kuronosu/tela"
	telatest "github.com/kuronosu/tela/telatest"
)

{{template "contract" .}}
func TestTelaRun(t *telatesting.T) {
	if f, err := telaos.Create(telaos.Getenv({{printf "%q" .Env.Log}})); err == nil {
		stderr := telaos.Stderr
		telaos.Stderr = f
		defer func() { telaos.Stderr = stderr; f.Close() }()
	}
	fail := func(err error) {
		telaos.WriteFile(telaos.Getenv({{printf "%q" .Env.Err}}), []byte(err.Error()), 0o644)
		t.Fatal(err)
	}
	root, _, _, err := telaBuild("")
	if err != nil {
		fail(err)
	}
	kind, err := telastrconv.Atoi(telaos.Getenv({{printf "%q" .Env.Kind}}))
	if err != nil {
		fail(err)
	}
	js, err := telatest.SiteJSON(root, telatest.SiteKind(kind), telatest.FromApp(telaApp))
	if err != nil {
		fail(err)
	}
	if err := telaos.WriteFile(telaos.Getenv({{printf "%q" .Env.Out}}), js, 0o644); err != nil {
		t.Fatal(err)
	}
}
` + contractTemplate))

// hostEnv is the environment for running the package on this machine, for a
// command whose target may come from GOOS=js.
func hostEnv() []string {
	env := os.Environ()
	if os.Getenv("GOOS") == "js" {
		env = append(env, "GOOS=", "GOARCH=")
	}
	return append(env, "CGO_ENABLED=0")
}
