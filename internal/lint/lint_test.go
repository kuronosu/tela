package lint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"testing"
)

// TestMain runs the collector half as often as the default (GOGC=200):
// each test type-checks its dependencies from source, and collecting that
// garbage took two fifths of the package's CPU.
func TestMain(m *testing.M) {
	debug.SetGCPercent(200)
	os.Exit(m.Run())
}

// The fixtures in testdata are small packages of Tela code. A line that
// ends in a comment
//
//	// want rule `part of the message` [rule `part`...]
//
// must get exactly those findings, one per pair; a line without one must get
// none. Each group of packages is linted in a run of its own, because the
// aliases and the theme colors of a run are shared by its packages.

var wantRE = regexp.MustCompile("([\\w-]+) `([^`]*)`")

type want struct {
	file string
	line int
	rule string
	part string
}

func (w want) String() string { return fmt.Sprintf("%s:%d: %s %q", w.file, w.line, w.rule, w.part) }

// wants reads the want comments of the Go files in dirs.
func wants(t *testing.T, dirs ...string) []want {
	t.Helper()
	var out []want
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join("testdata", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no fixture files in testdata/%s", dir)
		}
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(data), "\n") {
				_, comment, ok := strings.Cut(line, "// want ")
				if !ok {
					continue
				}
				for _, m := range wantRE.FindAllStringSubmatch(comment, -1) {
					out = append(out, want{filepath.ToSlash(file), i + 1, m[1], m[2]})
				}
			}
		}
	}
	return out
}

// lintDirs lints the fixture packages in dirs.
func lintDirs(t *testing.T, tests bool, dirs ...string) *Result {
	t.Helper()
	var patterns []string
	for _, d := range dirs {
		patterns = append(patterns, "./testdata/"+d)
	}
	res, err := Run(Options{Patterns: patterns, Tests: tests})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.LoadErrors) > 0 {
		t.Fatalf("load errors: %v", res.LoadErrors)
	}
	return res
}

// checkFixtures lints dirs and compares the findings with the want comments.
func checkFixtures(t *testing.T, dirs ...string) *Result {
	t.Helper()
	res := lintDirs(t, false, dirs...)
	compare(t, res.Diagnostics, wants(t, dirs...))
	return res
}

func compare(t *testing.T, got []Diagnostic, wanted []want) {
	t.Helper()
	used := make([]bool, len(got))
	for _, w := range wanted {
		found := false
		for i, d := range got {
			if !used[i] && d.File == w.file && d.Line == w.line && d.Rule == w.rule && strings.Contains(d.Message, w.part) {
				used[i], found = true, true
				break
			}
		}
		if !found {
			t.Errorf("missing finding %s", w)
		}
	}
	for i, d := range got {
		if !used[i] {
			t.Errorf("unexpected finding %s", d)
		}
	}
}

func TestClasses(t *testing.T) {
	parallelLint(t)
	needGo(t)
	checkFixtures(t, "classes")
}

func TestClassesThroughImports(t *testing.T) {
	parallelLint(t)
	needGo(t)
	checkFixtures(t, "dotimport", "renamed")
}

func TestAliasesAndThemeColors(t *testing.T) {
	parallelLint(t)
	needGo(t)
	checkFixtures(t, "aliases")
}

func TestPropsRolesAria(t *testing.T) {
	parallelLint(t)
	needGo(t)
	checkFixtures(t, "props")
}

func TestKeys(t *testing.T) {
	parallelLint(t)
	needGo(t)
	res := checkFixtures(t, "keys")
	for _, d := range res.Diagnostics {
		if d.Severity != SeverityWarning {
			t.Errorf("%s: a key finding is a warning, got %q", d, d.Severity)
		}
	}
}

func TestHooks(t *testing.T) {
	parallelLint(t)
	needGo(t)
	res := checkFixtures(t, "hooks")
	for _, d := range res.Diagnostics {
		if d.Severity != SeverityError {
			t.Errorf("%s: a hooks finding is an error, got %q", d, d.Severity)
		}
	}
}

func TestFragment(t *testing.T) {
	parallelLint(t)
	needGo(t)
	res := checkFixtures(t, "fragment")
	for _, d := range res.Diagnostics {
		if !d.Fixable || d.Severity != SeverityWarning {
			t.Errorf("%s: a fragment finding is a fixable warning, got fixable=%v severity=%q", d, d.Fixable, d.Severity)
		}
	}
}

func TestPropNode(t *testing.T) {
	parallelLint(t)
	needGo(t)
	res := checkFixtures(t, "propnode")
	for _, d := range res.Diagnostics {
		if d.Severity != SeverityError || d.Fixable {
			t.Errorf("%s: a prop-node finding is an error without a fix, got fixable=%v severity=%q", d, d.Fixable, d.Severity)
		}
	}
}

func TestStaleSet(t *testing.T) {
	parallelLint(t)
	needGo(t)
	res := checkFixtures(t, "staleset")
	for _, d := range res.Diagnostics {
		if d.Severity != SeverityError {
			t.Errorf("%s: a stale-set finding is an error, got %q", d, d.Severity)
		}
	}
}

func TestIfEager(t *testing.T) {
	parallelLint(t)
	needGo(t)
	res := checkFixtures(t, "ifeager")
	for _, d := range res.Diagnostics {
		if d.Severity != SeverityError || d.Fixable {
			t.Errorf("%s: an if-eager finding is an error without a fix, got fixable=%v severity=%q", d, d.Fixable, d.Severity)
		}
	}
}

// fixFixture copies the fixture package dir into a directory of its own
// inside testdata (it must be inside the module to import tela), lints it
// with Fix and returns the fixed source and the result of the run.
func fixFixture(t *testing.T, dir string) (string, *Result) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", dir, dir+".go"))
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp("testdata", "fix-"+dir+"-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	file := filepath.Join(tmp, dir+".go")
	if err := os.WriteFile(file, src, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(Options{Patterns: []string{"./" + filepath.ToSlash(tmp)}, Fix: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.LoadErrors) > 0 || res.FixError != nil {
		t.Fatalf("load errors %v, fix error %v", res.LoadErrors, res.FixError)
	}
	out, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), res
}

// checkFixGolden compares the fixture dir, fixed, with testdata/<dir>.fixed,
// and returns the findings that are left when the fixed text is linted.
func checkFixGolden(t *testing.T, dir string) (left []Diagnostic, res *Result) {
	t.Helper()
	got, res := fixFixture(t, dir)
	if res.FixedFiles != 1 {
		t.Errorf("wrote %d files, want 1", res.FixedFiles)
	}
	golden := filepath.Join("testdata", dir+".fixed")
	if os.Getenv("TELA_UPDATE") != "" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("fixed source differs from %s (TELA_UPDATE=1 regenerates it):\n%s", golden, got)
	}

	tmp, err := os.MkdirTemp("testdata", "fixed-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	if err := os.WriteFile(filepath.Join(tmp, "f.go"), []byte(got), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := Run(Options{Patterns: []string{"./" + filepath.ToSlash(tmp)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.LoadErrors) > 0 {
		t.Fatalf("the fixed file does not type-check: %v", again.LoadErrors)
	}
	return again.Diagnostics, res
}

// -fix removes exactly the wrappers the rule reports and formats the
// result (the golden is the fixture fixed), which type-checks and has
// nothing left to fix.
func TestFragmentFix(t *testing.T) {
	parallelLint(t)
	needGo(t)
	left, res := checkFixGolden(t, "fragment")
	if want := len(wants(t, "fragment")); len(res.Fixed) != want {
		t.Errorf("fixed %d findings, want %d", len(res.Fixed), want)
	}
	for _, d := range left {
		t.Errorf("left after the fix: %s", d)
	}
}

// -fix writes an Update where the argument can move into it; the fixture's
// section "Reported without a fix" is what is left.
func TestStaleSetFix(t *testing.T) {
	parallelLint(t)
	needGo(t)
	left, res := checkFixGolden(t, "staleset")
	if len(res.Fixed) == 0 || len(left) != len(res.Diagnostics) {
		t.Errorf("fixed %d findings and left %d, but the fixed file has %d", len(res.Fixed), len(res.Diagnostics), len(left))
	}
	for _, d := range left {
		if d.Fixable {
			t.Errorf("left after the fix: %s", d)
		}
	}
}

// With an overlay, the fixes are made on the buffer the findings were found
// in (their offsets are its), not on the disk's text.
func TestFixOverlay(t *testing.T) {
	parallelLint(t)
	needGo(t)
	disk, err := os.ReadFile(filepath.Join("testdata", "fragment", "fragment.go"))
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp("testdata", "fix-overlay-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	file, err := filepath.Abs(filepath.Join(tmp, "fragment.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, disk, 0o644); err != nil {
		t.Fatal(err)
	}
	const extra = "// A line only the buffer has, which moves every offset below it.\n"
	buffer := strings.Replace(string(disk), "import (", extra+"import (", 1)
	res, err := Run(Options{Patterns: []string{"./" + filepath.ToSlash(tmp)}, Fix: true, Overlay: map[string][]byte{file: []byte(buffer)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.LoadErrors) > 0 || res.FixError != nil {
		t.Fatalf("load errors %v, fix error %v", res.LoadErrors, res.FixError)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), extra) {
		t.Errorf("the fix was made on the disk's text, not the buffer's:\n%s", got)
	}
	if want, _ := fixFixture(t, "fragment"); strings.Replace(string(got), extra, "", 1) != want {
		t.Errorf("the buffer was not fixed like the fixture:\n%s", got)
	}
}

func TestFixEdits(t *testing.T) {
	parallelLint(t)
	src := []byte("abcdefghij")
	got, ok := applyEdits(src, []edit{{file: "f", start: 6, end: 8}, {file: "f", start: 1, end: 3}, {file: "f", start: 1, end: 3}})
	if !ok || string(got) != "adefij" {
		t.Errorf("got %q, %v", got, ok)
	}
	if _, ok := applyEdits(src, []edit{{file: "f", start: 1, end: 5}, {file: "f", start: 3, end: 7}}); ok {
		t.Error("overlapping edits should fail")
	}
	if _, ok := applyEdits(src, []edit{{file: "f", start: 8, end: 20}}); ok {
		t.Error("an edit outside the file should fail")
	}
}

// Test files are linted only when asked for: the in-package ones and the
// external ones.
func TestTestFiles(t *testing.T) {
	parallelLint(t)
	needGo(t)
	if res := lintDirs(t, false, "withtests"); len(res.Diagnostics) != 0 {
		t.Errorf("without Tests: %v", res.Diagnostics)
	}
	res := lintDirs(t, true, "withtests")
	compare(t, res.Diagnostics, wants(t, "withtests"))
}

// Functions with the names of Tela's, from other packages, are not Tela's.
func TestLookalikesAreNotReported(t *testing.T) {
	parallelLint(t)
	needGo(t)
	res := lintDirs(t, false, "lookalike")
	for _, d := range res.Diagnostics {
		t.Errorf("unexpected finding %s", d)
	}
}

// A class error points at the class inside the literal.
func TestClassPosition(t *testing.T) {
	parallelLint(t)
	needGo(t)
	const file = "testdata/classes/classes.go"
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	line, col := 0, 0
	for i, l := range strings.Split(string(data), "\n") {
		if j := strings.Index(l, `"flex rounded-xxl"`); j >= 0 {
			line, col = i+1, strings.Index(l, "rounded-xxl")+1
			break
		}
	}
	if line == 0 {
		t.Fatal("the fixture changed")
	}
	res := lintDirs(t, false, "classes")
	for _, d := range res.Diagnostics {
		if d.File == file && d.Line == line {
			if d.Col != col {
				t.Errorf("column %d, want %d (the class)", d.Col, col)
			}
			if d.Suggestion != "rounded-2xl" {
				t.Errorf("suggestion %q", d.Suggestion)
			}
			return
		}
	}
	t.Errorf("no finding at %s:%d", file, line)
}

func TestOutputOrderAndFormat(t *testing.T) {
	parallelLint(t)
	needGo(t)
	res := lintDirs(t, false, "classes", "props")
	sorted := sort.SliceIsSorted(res.Diagnostics, func(i, j int) bool {
		a, b := res.Diagnostics[i], res.Diagnostics[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	if !sorted {
		t.Error("diagnostics are not sorted by position")
	}
	var text bytes.Buffer
	WriteText(&text, res.Diagnostics)
	first := strings.SplitN(text.String(), "\n", 2)[0]
	if !regexp.MustCompile(`^testdata/classes/classes\.go:\d+:\d+: class: unknown class`).MatchString(first) {
		t.Errorf("first line %q", first)
	}

	var js bytes.Buffer
	if err := WriteJSON(&js, res.Diagnostics); err != nil {
		t.Fatal(err)
	}
	var back []map[string]any
	if err := json.Unmarshal(js.Bytes(), &back); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, js.String())
	}
	if len(back) != len(res.Diagnostics) {
		t.Fatalf("%d objects for %d findings", len(back), len(res.Diagnostics))
	}
	for _, k := range []string{"file", "line", "col", "rule", "severity", "message"} {
		if _, ok := back[0][k]; !ok {
			t.Errorf("JSON object lacks %q: %v", k, back[0])
		}
	}
	js.Reset()
	if err := WriteJSON(&js, nil); err != nil || strings.TrimSpace(js.String()) != "[]" {
		t.Errorf("no findings: %q, %v", js.String(), err)
	}
}

func TestIgnoreDirective(t *testing.T) {
	parallelLint(t)
	for _, tc := range []struct {
		text  string
		rules []string
		ok    bool
	}{
		{"//tela:ignore class", []string{"class"}, true},
		{"// tela:ignore class", []string{"class"}, true},
		{"//tela:ignore class,role", []string{"class", "role"}, true},
		{"//tela:ignore class, role", []string{"class", "role"}, true},
		{"//tela:ignore class , role -- why", []string{"class", "role"}, true},
		{"//tela:ignore class, key -- legacy", []string{"class", "key"}, true},
		{"//tela:ignore class,role,", []string{"class", "role"}, true},
		{"//tela:ignore class -- why", []string{"class"}, true},
		{"//tela:ignore class why, not role", []string{"class"}, true}, // the rest is a reason
		{"//tela:ignore", []string{"all"}, true},
		{"//tela:ignore   ", []string{"all"}, true},
		{"//tela:ignore -- generated code", []string{"all"}, true},
		{"//tela:ignore --", []string{"all"}, true},
		{"//tela:ignored class", nil, false},
		{"// something else", nil, false},
		{"/* tela:ignore class */", nil, false},
	} {
		rules, ok := parseIgnore(tc.text)
		if ok != tc.ok || strings.Join(rules, ",") != strings.Join(tc.rules, ",") {
			t.Errorf("%q: got %v, %v; want %v, %v", tc.text, rules, ok, tc.rules, tc.ok)
		}
	}
}

// A package that does not type-check is reported and skipped.
func TestBrokenPackageIsSkipped(t *testing.T) {
	parallelLint(t)
	needGo(t)
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/broken\n\ngo 1.22\n")
	write("main.go", "package main\n\nfunc main() { undefined() }\n")
	res, err := Run(Options{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.LoadErrors) != 1 || !strings.Contains(res.LoadErrors[0], "undefined") {
		t.Errorf("load errors: %v", res.LoadErrors)
	}
	if len(res.Diagnostics) != 0 {
		t.Errorf("findings: %v", res.Diagnostics)
	}
}

// A pattern that matches no package is a load error.
func TestNoPackages(t *testing.T) {
	parallelLint(t)
	needGo(t)
	dir := writeModule(t, map[string]string{})
	res, err := Run(Options{Dir: dir, Patterns: []string{"./nothing"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.LoadErrors) == 0 {
		t.Error("a pattern without packages should be reported")
	}
}

func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/m\n\ngo 1.22\n"
	for name, src := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// An import cycle is a load error, not a deadlock.
func TestImportCycle(t *testing.T) {
	parallelLint(t)
	needGo(t)
	dir := writeModule(t, map[string]string{
		"a/a.go":  "package a\n\nimport _ \"example.com/m/b\"\n",
		"b/b.go":  "package b\n\nimport _ \"example.com/m/a\"\n",
		"main.go": "package main\n\nimport _ \"example.com/m/a\"\n\nfunc main() {}\n",
	})
	res, err := Run(Options{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.LoadErrors) == 0 || !strings.Contains(strings.Join(res.LoadErrors, "\n"), "import cycle") {
		t.Errorf("load errors: %v", res.LoadErrors)
	}
}

// A directory with only test files is nothing to lint, not an error.
func TestPackageWithOnlyTests(t *testing.T) {
	parallelLint(t)
	needGo(t)
	dir := writeModule(t, map[string]string{
		"x_test.go": "package m\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n",
	})
	for _, tests := range []bool{false, true} {
		res, err := Run(Options{Dir: dir, Patterns: []string{"./..."}, Tests: tests})
		if err != nil || len(res.LoadErrors) != 0 || len(res.Diagnostics) != 0 {
			t.Errorf("tests=%v: %v, %v, %v", tests, err, res.LoadErrors, res.Diagnostics)
		}
	}
}

// The repository follows its own rules (CI runs tela lint ./...). It reads
// every Go file of the repository, so any edit would run the tests of the
// package again: under -short the gate's lint step, which lints ./...
// itself, stands for it.
func TestRepositoryLintsClean(t *testing.T) {
	if testing.Short() {
		t.Skip("the gate's lint step lints ./...; the full suite runs this test")
	}
	parallelLint(t)
	needGo(t)
	res, err := Run(Options{Dir: "../..", Patterns: []string{"./..."}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.LoadErrors {
		t.Errorf("load error: %s", e)
	}
	for _, d := range res.Diagnostics {
		t.Errorf("%s", d)
	}
	if res.Packages < 50 {
		t.Errorf("only %d packages were linted", res.Packages)
	}
}

// lintSlots bounds the tests that run at once (parallelLint): each run
// type-checks its fixtures and their dependencies from source, a few
// hundred MB of syntax and types.
var lintSlots = make(chan struct{}, 4)

// parallelLint runs the test in parallel with the others of the package
// (they share no state: the fixed copies go to directories of their own,
// which ./... skips), at most cap(lintSlots) at a time.
func parallelLint(t *testing.T) {
	t.Parallel()
	lintSlots <- struct{}{}
	t.Cleanup(func() { <-lintSlots })
}

// needGo skips a test that runs the go command when there is none: under
// Wine, and on a Windows machine without Go, the test binary runs alone.
func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not in PATH")
	}
}

// An import that the fix left without a use is removed; one that still has
// a use, a dot or blank import, and one that was unused before stay.
func TestDropUnusedImports(t *testing.T) {
	parallelLint(t)
	const old = `package p

import (
	"fmt"
	"example.com/x/h"
	k "example.com/x/kit"
	. "example.com/x/dot"
	_ "example.com/x/blank"
	"example.com/x/unusedbefore"
)

func f() { h.Fragment(k.A); fmt.Println(); k.B() }
`
	const updated = `package p

import (
	"fmt"
	"example.com/x/h"
	k "example.com/x/kit"
	. "example.com/x/dot"
	_ "example.com/x/blank"
	"example.com/x/unusedbefore"
)

func f() { k.A; fmt.Println(); k.B() }
`
	const want = `package p

import (
	"fmt"
	k "example.com/x/kit"
	. "example.com/x/dot"
	_ "example.com/x/blank"
	"example.com/x/unusedbefore"
)

func f() { k.A; fmt.Println(); k.B() }
`
	if got := string(dropUnusedImports([]byte(old), []byte(updated))); got != want {
		t.Errorf("got:\n%s", got)
	}
	const single = "package p\n\nimport \"example.com/x/h\"\n\nvar _ = h.Fragment\n"
	const singleFixed = "package p\n\nimport \"example.com/x/h\"\n\nvar _ = 1\n"
	if got := string(dropUnusedImports([]byte(single), []byte(singleFixed))); strings.Contains(got, "import") {
		t.Errorf("a single import should go: %q", got)
	}
}
