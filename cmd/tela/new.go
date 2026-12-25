package main

import (
	"bytes"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"text/template"
	"unicode"
)

const newUsage = `Usage:

	tela new [flags] <dir>

Creates a Tela app in <dir>: a go.mod, a main.go with the window, a counter
to show in it, a test that runs without a window, a README and a .gitignore,
and for coding agents an AGENTS.md (CLAUDE.md imports it) and an .mcp.json
that starts "tela mcp" on the app. <dir> is created when it does not exist;
it may be an existing empty directory, or "." for the current one. Then it
adds the tela module to go.mod and runs go mod tidy, so the app is ready to
run:

	tela new my-app
	cd my-app
	tela dev

Flags:

	-module path     module path of the app (default: the name of <dir>, for
	                 example github.com/you/my-app)
	-template name   what to start from (default counter):
	                   counter    a window with a counter and its test
	                   notes      a notes app: Markdown notes in SQLite, sign-in
	                              and sync, a router, desktop integration
	                              (requires modernc.org/sqlite)
	                   settings   a preferences window: a form of sections with
	                              validation, a save bar and dialogs
	                   dashboard  an analytics dashboard: panes of glass, a
	                              task board, dialogs and a command palette
	                   web        an app for the browser with its server: a
	                              guest book whose pages the server makes
	               notes, settings and dashboard are copies of examples/notes,
	               examples/settings and examples/dashboard with their tests
	               (no pixel goldens: see the README they come with)
	-skip-deps       do not run go get and go mod tidy (no network, no go command)

The tela module is required at the version of this binary (a release, or the
commit of a clean checkout), and at the latest release when it has none.
`

//go:generate go run ../../internal/gen/apptemplates

// templates holds templates/app (the counter, and the go.mod, README and
// .gitignore every template shares) and one directory per example template,
// which "go generate" makes from the examples (internal/gen/apptemplates);
// templates/web is written by hand.
//
//go:embed templates
var templates embed.FS

// templateModule stands for the module path of the new app in the files
// generated from the examples (internal/gen/apptemplates has the same
// constant, and a test checks they agree).
const templateModule = "example.invalid/app"

// templateDescriptions has the valid -template names, each with the line the
// README says about it (empty for the counter).
var templateDescriptions = map[string]string{
	"counter":   "",
	"notes":     "a notes app: Markdown notes kept in SQLite, sign-in and sync, a router and desktop integration.",
	"settings":  "a preferences window: a form of sections with validation, a save bar and dialogs.",
	"dashboard": "an analytics dashboard: panes of glass, a task board, dialogs and a command palette.",
	"web":       "a guest book for the browser, with its server in the same package (server.go).",
}

// templateNames are the valid -template values, counter (the default) first.
var templateNames = []string{"counter", "notes", "settings", "dashboard", "web"}

// telaModule is the module the generated app requires.
const telaModule = "github.com/kuronosu/tela"

// templateGoVersion is the go directive of a generated go.mod: the one tela's
// own go.mod has (a test checks it).
const templateGoVersion = "1.27"

// templateFiles maps the files of templates/app to the names they are
// written under (a leading dot, or a name the go command would read, cannot
// be embedded as is).
var templateFiles = map[string]string{
	"go.mod.tmpl":          "go.mod",
	"main.go.tmpl":         "main.go",
	"counter.go.tmpl":      "counter.go",
	"counter_test.go.tmpl": "counter_test.go",
	"README.md.tmpl":       "README.md",
	"gitignore.tmpl":       ".gitignore",
	"AGENTS.md.tmpl":       "AGENTS.md",
	"CLAUDE.md.tmpl":       "CLAUDE.md",
	"mcp.json.tmpl":        ".mcp.json",
}

// newData is what the templates see.
type newData struct {
	Module    string // module path
	Binary    string // name of the executable: the last element of Module
	Title     string // window title and README heading
	GoVersion string

	Template    string // the -template name
	Description string // what the template is, for the README; empty for counter
}

// runNew implements `tela new`.
func runNew(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tela new", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	module := fs.String("module", "", "")
	skipDeps := fs.Bool("skip-deps", false, "")
	tmplName := fs.String("template", "counter", "")

	// Flags and the directory may come in any order, as in the other commands.
	dirs, err := parsePositionals("new", fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, newUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "tela new: %v\n", err)
		return 2
	}
	if len(dirs) != 1 {
		if len(dirs) == 0 {
			fmt.Fprintf(stderr, "tela new: missing <dir>: say where to create the app, for example \"tela new my-app\"\n")
		} else {
			fmt.Fprintf(stderr, "tela new: expected one <dir>, got %d (%s)\n", len(dirs), strings.Join(dirs, ", "))
		}
		return 2
	}

	if _, ok := templateDescriptions[*tmplName]; !ok {
		fmt.Fprintf(stderr, "tela new: unknown template %q: choose one of %s\n", *tmplName, strings.Join(templateNames, ", "))
		return 2
	}

	dir, err := filepath.Abs(dirs[0])
	if err != nil {
		fmt.Fprintf(stderr, "tela new: %v\n", err)
		return 1
	}
	name := filepath.Base(dir)
	mod := *module
	if mod == "" {
		mod = moduleFromName(name)
	}
	if err := checkModulePath(mod); err != nil {
		fmt.Fprintf(stderr, "tela new: %v\n", err)
		if *module == "" {
			fmt.Fprintf(stderr, "the directory name %q does not make a module path; pass one with -module\n", name)
		}
		return 2
	}
	if err := checkTargetDir(dir); err != nil {
		fmt.Fprintf(stderr, "tela new: %v\n", err)
		return 1
	}

	binary := mod[strings.LastIndex(mod, "/")+1:]
	data := newData{
		Module: mod, Binary: binary, Title: titleFromName(binary), GoVersion: templateGoVersion,
		Template: *tmplName, Description: templateDescriptions[*tmplName],
	}
	written, err := writeApp(dir, data)
	if err != nil {
		fmt.Fprintf(stderr, "tela new: %v\n", err)
		return 1
	}

	shown := dirs[0]
	fmt.Fprintf(stdout, "created %s (module %s):\n", shown, mod)
	// An example template has dozens of files: name the ones to open first.
	if len(written) > 12 {
		var shown []string
		for _, f := range written {
			if f == "go.mod" || f == "main.go" || f == "README.md" || f == ".gitignore" || f == "AGENTS.md" {
				shown = append(shown, f)
			}
		}
		fmt.Fprintf(stdout, "\t%s, and %d more files and directories\n", strings.Join(shown, ", "), len(written)-len(shown))
	} else {
		for _, f := range written {
			fmt.Fprintf(stdout, "\t%s\n", f)
		}
	}

	if !*skipDeps {
		if err := fetchDeps(dir, stderr); err != nil {
			fmt.Fprintf(stderr, "tela new: the app was created, but its dependencies were not added: %v\n"+
				"run these in %s once the problem is fixed:\n\n\tgo get %s\n\tgo mod tidy\n", err, shown, telaQuery())
			return 1
		}
	}

	var steps []string
	if shown != "." {
		steps = append(steps, "cd "+shown)
	}
	intro := "\ngo to the app and start it with live reload:\n\n"
	if *skipDeps {
		intro = "\nadd the dependencies, then start it with live reload:\n\n"
		steps = append(steps, "go get "+telaQuery(), "go mod tidy")
	}
	if *tmplName == "web" {
		steps = append(steps, "tela dev -web")
	} else {
		steps = append(steps, "tela dev")
	}
	next := intro + "\t" + strings.Join(steps, "\n\t") + "\n"
	fmt.Fprint(stdout, next)
	return 0
}

// writeApp renders the template data.Template into dir, creating it, and
// returns the names of what it wrote at the top of dir (a directory has a
// trailing slash) in a fixed order.
func writeApp(dir string, data newData) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	// The files every template has, then the template's own: the counter
	// is templates/app alone, the others add what was generated from the
	// examples.
	entries, err := fs.ReadDir(templates, "templates/app")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		out, ok := templateFiles[e.Name()]
		if !ok {
			return nil, fmt.Errorf("internal error: template %s has no output name", e.Name())
		}
		if data.Template != "counter" && counterOnly[out] {
			continue
		}
		src, err := fs.ReadFile(templates, "templates/app/"+e.Name())
		if err != nil {
			return nil, err
		}
		tmpl, err := template.New(e.Name()).Parse(string(src))
		if err != nil {
			return nil, fmt.Errorf("internal error: template %s: %v", e.Name(), err)
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			return nil, fmt.Errorf("internal error: template %s: %v", e.Name(), err)
		}
		if out == "go.mod" && data.Template != "counter" {
			reqs, err := extraRequires(data.Template)
			if err != nil {
				return nil, err
			}
			buf.WriteString(reqs)
		}
		if err := os.WriteFile(filepath.Join(dir, out), buf.Bytes(), 0o644); err != nil {
			return nil, err
		}
		names[out] = true
	}
	if data.Template != "counter" {
		if err := writeExample(dir, "templates/"+data.Template, data.Module, names); err != nil {
			return nil, err
		}
	}
	written := make([]string, 0, len(names))
	for n := range names {
		written = append(written, n)
	}
	sort.Strings(written)
	return written, nil
}

// counterOnly are the files of templates/app that the example templates
// bring their own of.
var counterOnly = map[string]bool{"main.go": true, "counter.go": true, "counter_test.go": true}

// extraRequires is the require block for the modules an example template
// needs besides tela (its requires.txt, one "path version" per line).
func extraRequires(name string) (string, error) {
	b, err := fs.ReadFile(templates, "templates/"+name+"/requires.txt")
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString("\nrequire (\n")
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		out.WriteString("\t" + line + "\n")
	}
	out.WriteString(")\n")
	return out.String(), nil
}

// writeExample copies the files of an example template (see
// internal/gen/apptemplates) into dir: it drops the .tmpl suffix and puts
// the module path in place of templateModule. It adds the top-level names it
// wrote to names.
func writeExample(dir, root, module string, names map[string]bool) error {
	return fs.WalkDir(templates, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, root+"/")
		if rel == "requires.txt" {
			return nil
		}
		b, err := fs.ReadFile(templates, p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(rel, ".tmpl") {
			rel = strings.TrimSuffix(rel, ".tmpl")
			b = bytes.ReplaceAll(b, []byte(templateModule), []byte(module))
		}
		out := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return err
		}
		top, _, nested := strings.Cut(rel, "/")
		if nested {
			top += "/"
		}
		names[top] = true
		return nil
	})
}

// checkTargetDir accepts a directory that does not exist or is empty.
func checkTargetDir(dir string) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case len(entries) > 0:
		return fmt.Errorf("%s is not empty (it has %s); choose a new or empty directory", dir, entries[0].Name())
	}
	return nil
}

// fetchDeps adds the tela module to the go.mod of dir and tidies it. It
// runs without cgo like everything else in the project.
func fetchDeps(dir string, stderr io.Writer) error {
	if _, err := exec.LookPath("go"); err != nil {
		return errors.New("the go command is not in PATH")
	}
	for _, args := range [][]string{
		{"get", telaQuery()},
		{"mod", "tidy"},
	} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprint(stderr, string(out))
			return fmt.Errorf("go %s: %v", strings.Join(args, " "), err)
		}
	}
	return nil
}

// telaQuery is the tela module at the version that the app requires, for go get.
func telaQuery() string { return telaModule + "@" + telaVersion(debug.ReadBuildInfo()) }

// telaVersion is the version of the tela module to require: the one this
// binary was built from when it is a release or a pseudo-version, "latest"
// when it was built from a checkout.
func telaVersion(info *debug.BuildInfo, ok bool) string {
	if ok && info.Main.Path == telaModule {
		if v := info.Main.Version; strings.HasPrefix(v, "v") && !strings.HasSuffix(v, "+dirty") {
			return v
		}
	}
	return "latest"
}

// moduleFromName makes a module path out of a directory name: lowercase
// letters, digits and "-", "_" or "." between them.
func moduleFromName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)), r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_.")
}

// checkModulePath reports why path cannot be a module path, using a subset
// of golang.org/x/mod/module's rules (the same characters, no empty or dotted
// elements) so the go command accepts what tela new writes.
func checkModulePath(path string) error {
	if path == "" {
		return errors.New("empty module path")
	}
	for _, elem := range strings.Split(path, "/") {
		if elem == "" || strings.HasPrefix(elem, ".") || strings.HasSuffix(elem, ".") {
			return fmt.Errorf("invalid module path %q: elements cannot be empty or start or end with a dot", path)
		}
		for _, r := range elem {
			if !(r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) || strings.ContainsRune("-._~", r)) {
				return fmt.Errorf("invalid module path %q: %q is not allowed", path, r)
			}
		}
	}
	return nil
}

// titleFromName turns "my-app" into "My App" for the window title.
func titleFromName(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	if len(words) == 0 {
		return "Tela App"
	}
	return strings.Join(words, " ")
}
