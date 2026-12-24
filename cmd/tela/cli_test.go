package main

import (
	"bytes"
	"encoding/json"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/testutil/golden"
)

// The integration tests of the Preview and Previews contracts run `go test`
// in child processes, on the packages of testdata.

func skipShort(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs go test on a package")
	}
	if _, err := exec.LookPath("go"); err != nil {
		// Under Wine there is no Windows Go toolchain to run.
		t.Skip("the go command is not in PATH")
	}
}

// snap runs `tela snapshot` and returns the image, stdout and stderr; it
// fails the test on a nonzero exit code.
func snap(t *testing.T, args ...string) (img *image.NRGBA, stdout, stderr string) {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "out.png")
	var out, errOut bytes.Buffer
	args = append([]string{"snapshot", "-o", outPath}, args...)
	if code := run(args, &out, &errOut); code != 0 {
		t.Fatalf("tela %v: exit code %d\nstdout: %s\nstderr: %s", args, code, out.String(), errOut.String())
	}
	return readPNG(t, outPath), out.String(), errOut.String()
}

// snapFails runs `tela snapshot` expecting exit code 1 and returns stderr.
func snapFails(t *testing.T, args ...string) string {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "out.png")
	var out, errOut bytes.Buffer
	args = append([]string{"snapshot", "-o", outPath}, args...)
	if code := run(args, &out, &errOut); code != 1 {
		t.Fatalf("tela %v: exit code %d, want 1\nstdout: %s\nstderr: %s", args, code, out.String(), errOut.String())
	}
	if _, err := os.Stat(outPath); err == nil {
		t.Errorf("%s was written for a failed snapshot", outPath)
	}
	return errOut.String()
}

func pixel(img *image.NRGBA, x, y int) [3]uint8 {
	c := img.NRGBAAt(x, y)
	return [3]uint8{c.R, c.G, c.B}
}

func TestSnapshotPreview(t *testing.T) {
	skipShort(t)
	t.Parallel()
	for _, scale := range []string{"1", "2"} {
		img, stdout, _ := snap(t, "--size", "300x160", "--scale", scale, "./testdata/preview")
		golden.Image(t, "preview_x"+scale, img)
		if !strings.HasPrefix(stdout, "wrote ") || strings.Contains(stdout, "preview \"") {
			t.Errorf("stdout %q: want a plain \"wrote\" line for a package with Preview()", stdout)
		}
	}
	// slate-100 background by default; --dark selects dark:bg-slate-900.
	light, _, _ := snap(t, "--size", "300x160", "./testdata/preview")
	dark, _, _ := snap(t, "--size", "300x160", "--dark", "./testdata/preview")
	if got := pixel(light, 2, 2); got != [3]uint8{0xf1, 0xf5, 0xf9} {
		t.Errorf("light background %v, want slate-100 (#f1f5f9)", got)
	}
	if got := pixel(dark, 2, 2); got != [3]uint8{0x0f, 0x17, 0x2b} {
		t.Errorf("dark background %v, want slate-900 (#0f172b)", got)
	}
}

// TestOlderTelaRendersWithTheFormOfBefore runs snapshot and inspect with the
// form generated for a module whose tela predates the settled mount (ADR-059:
// the commands work on any module that requires tela): it compiles against
// the telatest functions of before and renders the same screen.
func TestOlderTelaRendersWithTheFormOfBefore(t *testing.T) { // not parallel: it replaces runFeatures
	skipShort(t)
	settled, _, _ := snap(t, "--size", "300x160", "./testdata/preview")
	var layout, aria bytes.Buffer
	if code := run([]string{"inspect", "--layout", "--size", "300x160", "./testdata/preview"}, &layout, io.Discard); code != 0 {
		t.Fatalf("inspect --layout: %d", code)
	}
	if code := run([]string{"inspect", "--size", "300x160", "./testdata/preview"}, &aria, io.Discard); code != 0 {
		t.Fatalf("inspect: %d", code)
	}
	old := runFeatures
	runFeatures = func(string, string) genFeatures { return genFeatures{} }
	t.Cleanup(func() { runFeatures = old })
	legacy, _, stderr := snap(t, "--size", "300x160", "./testdata/preview")
	if !bytes.Equal(settled.Pix, legacy.Pix) {
		t.Errorf("the form for an older tela renders another picture:\n%s", stderr)
	}
	var layout2, aria2 bytes.Buffer
	if code := run([]string{"inspect", "--layout", "--size", "300x160", "./testdata/preview"}, &layout2, io.Discard); code != 0 {
		t.Fatalf("inspect --layout of an older tela: %d", code)
	}
	if code := run([]string{"inspect", "--size", "300x160", "./testdata/preview"}, &aria2, io.Discard); code != 0 {
		t.Fatalf("inspect of an older tela: %d", code)
	}
	// The element numbers and source lines are what an instrumented (settled) form adds.
	noSrc := func(js string) string {
		var keep []string
		for _, l := range strings.Split(js, "\n") {
			if !strings.Contains(l, `"src":`) && !strings.Contains(l, `"element":`) {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	if noSrc(layout.String()) != noSrc(layout2.String()) || plainSnapshot(aria.String()) != plainSnapshot(aria2.String()) {
		t.Errorf("inspect differs for an older tela:\n%s\n%s\n---\n%s\n%s", layout.String(), aria.String(), layout2.String(), aria2.String())
	}
}

func TestSnapshotPreviews(t *testing.T) {
	skipShort(t)
	t.Parallel()
	// Without --preview, the first name in byte order: Alert (amber).
	img, stdout, _ := snap(t, "--size", "240x120", "./testdata/previews")
	if got := pixel(img, 2, 2); got != [3]uint8{0xfe, 0xf3, 0xc6} {
		t.Errorf("default preview background %v, want amber-100 (Alert)", got)
	}
	if !strings.Contains(stdout, `(preview "Alert"; others: Counter)`) {
		t.Errorf("stdout %q does not name the rendered preview and the others", stdout)
	}
	golden.Image(t, "previews_alert", img)

	// The stateful preview builds as a component, so its hook works.
	img, stdout, _ = snap(t, "--size", "240x120", "--preview", "Counter", "./testdata/previews")
	if got := pixel(img, 2, 2); got != [3]uint8{0xe0, 0xe7, 0xff} {
		t.Errorf("Counter background %v, want indigo-100", got)
	}
	if !strings.Contains(stdout, `(preview "Counter"; others: Alert)`) {
		t.Errorf("stdout %q", stdout)
	}
	golden.Image(t, "previews_counter", img)
}

func TestSnapshotUnknownPreview(t *testing.T) {
	skipShort(t)
	t.Parallel()
	msg := snapFails(t, "--preview", "Nope", "./testdata/previews")
	for _, want := range []string{`unknown preview "Nope"`, "Alert, Counter"} {
		if !strings.Contains(msg, want) {
			t.Errorf("stderr lacks %q:\n%s", want, msg)
		}
	}
	// Case matters, like Go identifiers.
	if msg := snapFails(t, "--preview", "alert", "./testdata/previews"); !strings.Contains(msg, `unknown preview "alert"`) {
		t.Errorf("stderr:\n%s", msg)
	}
}

func TestSnapshotPreviewFlagOnSingleScreen(t *testing.T) {
	skipShort(t)
	msg := snapFails(t, "--preview", "X", "./testdata/preview")
	if !strings.Contains(msg, "defines Preview(), a single screen") || !strings.Contains(msg, "tela.Previews") {
		t.Errorf("stderr:\n%s", msg)
	}
}

func TestSnapshotContractErrors(t *testing.T) {
	skipShort(t)
	msg := snapFails(t, "./testdata/empty")
	for _, want := range []string{"cannot be rendered", "func Preview() tela.Node", "tela.Previews"} {
		if !strings.Contains(msg, want) {
			t.Errorf("empty package: stderr lacks %q:\n%s", want, msg)
		}
	}
	msg = snapFails(t, "./testdata/wrongtype")
	if !strings.Contains(msg, "its Preview has the wrong type") || !strings.Contains(msg, "func Preview() tela.Node") {
		t.Errorf("mistyped Preview: stderr:\n%s", msg)
	}
}

// inspectLayout runs `tela inspect` and returns stdout and stderr.
func inspectRun(t *testing.T, code int, args ...string) (stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	if got := run(append([]string{"inspect"}, args...), &out, &errOut); got != code {
		t.Fatalf("tela inspect %v: exit code %d, want %d\nstdout: %s\nstderr: %s", args, got, code, out.String(), errOut.String())
	}
	return out.String(), errOut.String()
}

// box is the part of an inspect node the tests check.
type box struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Rect struct {
		X, Y, Width, Height float32
	} `json:"rect"`
	Text     string `json:"text"`
	Lines    int    `json:"lines"`
	Children []box  `json:"children"`
}

func (b *box) find(key string) *box {
	if b.Key == key {
		return b
	}
	for i := range b.Children {
		if f := b.Children[i].find(key); f != nil {
			return f
		}
	}
	return nil
}

func TestInspectLayout(t *testing.T) {
	skipShort(t)
	t.Parallel()
	stdout, stderr := inspectRun(t, 0, "--layout", "--size", "400x300", "./testdata/preview")
	if stderr != "" {
		t.Errorf("stderr %q, want none for a single screen", stderr)
	}
	goldenText(t, "inspect_preview.json", stdout)

	var root box
	if err := json.Unmarshal([]byte(stdout), &root); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout)
	}
	// By hand: the page is 400x300 (min-h-screen) with p-4 and gap-2. The
	// title is 24px text with a 32px line (text-2xl), so it is 368x32 at
	// (16, 16); the row follows after the 8px gap, at y = 16 + 32 + 8 = 56,
	// with two 80x40 boxes 8px apart.
	for key, want := range map[string][4]float32{
		"title": {16, 16, 368, 32},
		"row":   {16, 56, 368, 40},
		"a":     {16, 56, 80, 40},
		"b":     {104, 56, 80, 40},
	} {
		n := root.find(key)
		if n == nil {
			t.Fatalf("no box with key %q in\n%s", key, stdout)
		}
		if got := [4]float32{n.Rect.X, n.Rect.Y, n.Rect.Width, n.Rect.Height}; got != want {
			t.Errorf("%s: rect %v, want %v (x, y, width, height)", key, got, want)
		}
	}
	if title := root.find("title"); title.Text != "Hello & welcome" {
		t.Errorf("text %q: HTML characters must not be escaped", title.Text)
	}
	if !strings.Contains(stdout, "\n  \"kind\": \"root\"") {
		t.Errorf("output is not indented with two spaces:\n%.200s", stdout)
	}
}

// TestInspectLayoutGrid runs `tela inspect --layout` on a grid page: the
// boxes are the grid's and the style summaries describe the grid.
func TestInspectLayoutGrid(t *testing.T) {
	skipShort(t)
	t.Parallel()
	stdout, _ := inspectRun(t, 0, "--layout", "--size", "400x300", "./testdata/gridpreview")
	var root box
	if err := json.Unmarshal([]byte(stdout), &root); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout)
	}
	// By hand: p-4 leaves 368x268 from (16, 16). Columns 120px and 1fr
	// (368 - 120 - 8 = 240); rows 48px and 1fr (min-h-screen: 268 - 48 -
	// 8 = 212). The main area fits two minmax(80px, 1fr) columns of
	// (240 - 8) / 2 = 116.
	for key, want := range map[string][4]float32{
		"header": {16, 16, 368, 48},
		"side":   {16, 72, 120, 212},
		"main":   {144, 72, 240, 212},
		"c0":     {144, 72, 116, 40},
		"c1":     {268, 72, 116, 40},
		"c4":     {144, 168, 116, 40},
	} {
		n := root.find(key)
		if n == nil {
			t.Fatalf("no box with key %q in\n%s", key, stdout)
		}
		if got := [4]float32{n.Rect.X, n.Rect.Y, n.Rect.Width, n.Rect.Height}; got != want {
			t.Errorf("%s: rect %v, want %v (x, y, width, height)", key, got, want)
		}
	}
	for _, want := range []string{
		`"display": "grid"`,
		`"grid": "cols [side] 120px [main] 1fr rows 48px 1fr gap 8px/8px"`,
		`"gridItem": "col span 2 / span 2 row auto / auto"`,
		`"gridItem": "col side / side row auto / auto"`,
		`"grid": "cols repeat(auto-fill, minmax(80px, 1fr)) rows none gap 8px/8px content flex-start"`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output has no %s:\n%s", want, stdout)
		}
	}
}

// TestInspectAria runs `tela inspect --aria` on the §1 Counter: its output
// is the committed aria snapshot of examples/counter, and the default mode.
func TestInspectAria(t *testing.T) {
	skipShort(t)
	t.Parallel()
	stdout, stderr := inspectRun(t, 0, "--aria", "--size", "800x600", "../../examples/counter")
	if stderr != "" {
		t.Errorf("stderr %q", stderr)
	}
	want, err := os.ReadFile("../../examples/counter/testdata/counter.aria.yml")
	if err != nil {
		t.Fatal(err)
	}
	// Each element line ends with the line that made it ([src=main.go:31]).
	if got := stripSrc(stdout); got != string(want) {
		t.Errorf("tela inspect --aria ./examples/counter:\n%s\nwant (examples/counter/testdata/counter.aria.yml):\n%s", stdout, want)
	}
	if !regexp.MustCompile(`(?m)^- button "Increment" \[src=main\.go:\d+\]$`).MatchString(stdout) {
		t.Errorf("the button line has no source:\n%s", stdout)
	}
	if def, _ := inspectRun(t, 0, "--size", "800x600", "../../examples/counter"); def != stdout {
		t.Errorf("inspect without a mode flag differs from inspect --aria:\n%s", def)
	}
	// A screen without semantics content prints nothing.
	if out, _ := inspectRun(t, 0, "--size", "400x300", "./testdata/preview"); stripSrc(out) != "- heading \"Hello & welcome\" [level=1]\n" {
		t.Errorf("inspect ./testdata/preview: %q", out)
	}
}

func TestInspectDark(t *testing.T) {
	skipShort(t)
	t.Parallel()
	light, _ := inspectRun(t, 0, "--layout", "--size", "400x300", "./testdata/preview")
	dark, _ := inspectRun(t, 0, "--layout", "--size", "400x300", "--dark", "./testdata/preview")
	if !strings.Contains(light, `"background": "#f1f5f9"`) || !strings.Contains(dark, `"background": "#0f172b"`) {
		t.Errorf("--dark must switch dark: variants; light has slate-100: %v, dark has slate-900: %v",
			strings.Contains(light, "#f1f5f9"), strings.Contains(dark, "#0f172b"))
	}
}

func TestInspectPreviews(t *testing.T) {
	skipShort(t)
	t.Parallel()
	stdout, stderr := inspectRun(t, 0, "--layout", "--size", "300x200", "./testdata/previews")
	if !strings.Contains(stdout, `"key": "box"`) || !strings.Contains(stderr, `preview "Alert"`) || !strings.Contains(stderr, "Counter") {
		t.Errorf("default preview: stdout\n%s\nstderr %q", stdout, stderr)
	}
	stdout, stderr = inspectRun(t, 0, "--layout", "--size", "300x200", "--preview", "Counter", "./testdata/previews")
	var root box
	if err := json.Unmarshal([]byte(stdout), &root); err != nil {
		t.Fatal(err)
	}
	if b := root.find("inc"); b == nil || b.Rect.X != 16 || b.Rect.Y != 16 {
		t.Errorf("inc button: %+v in\n%s", b, stdout)
	}
	if stderr != "" {
		t.Errorf("stderr %q, want none when --preview is given", stderr)
	}
	if msg := func() string { _, e := inspectRun(t, 1, "--preview", "x", "./testdata/previews"); return e }(); !strings.Contains(msg, "Alert, Counter") {
		t.Errorf("unknown preview: stderr %q", msg)
	}
}

// goldenText compares got with testdata/<name>; TELA_UPDATE=1 rewrites it.
func goldenText(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv(golden.UpdateEnv) == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; create it with %s=1 go test and review it", err, golden.UpdateEnv)
	}
	if string(want) != got {
		_ = os.WriteFile(strings.TrimSuffix(path, ".json")+"_actual.json", []byte(got), 0o644)
		t.Errorf("output differs from %s (actual in %s_actual.json); if the change is intended, regenerate with %s=1", path, strings.TrimSuffix(name, ".json"), golden.UpdateEnv)
	}
}

// A Preview declared in a _test.go file is found: the runner is compiled
// by go test, which sees it.
func TestSnapshotPreviewInTestFile(t *testing.T) {
	skipShort(t)
	t.Parallel()
	pkg, err := listPackage("go", "./testdata/testpreview")
	if err != nil {
		t.Fatal(err)
	}
	if d, err := scanPackage(pkg.Dir, pkg.GoFiles); err != nil || d.contract != contractPreview {
		t.Fatalf("scanPackage(%v).contract = %v, %v; want Preview", pkg.GoFiles, d.contract, err)
	}
	img, _, _ := snap(t, "--size", "40x30", "./testdata/testpreview")
	if got := pixel(img, 20, 15); got != [3]uint8{0x00, 0xbc, 0x7d} {
		t.Errorf("pixel = %v, want emerald-500", got)
	}
}

// writeFileAtomic replaces the file and leaves no temporary file behind.
func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "out.png")
	for _, data := range []string{"first", "second"} {
		if err := writeFileAtomic(path, []byte(data)); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Fatalf("read %q, %v; want %q", got, err, data)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("%d files in the directory, want only out.png", len(entries))
	}
	if err := writeFileAtomic(filepath.Join(path, "x"), []byte("y")); err == nil {
		t.Error("writing under a file succeeded")
	}
}

// A screen whose passive effect sets state and shows a toast is rendered as
// it is at rest, once the effect has run: snapshot and inspect settle the
// app as a test does instead of rendering one frame.
func TestSettlesPassiveEffects(t *testing.T) {
	skipShort(t)
	t.Parallel()
	img, _, stderr := snap(t, "--size", "400x200", "./testdata/effectstate")
	if stderr != "" {
		t.Errorf("stderr %q", stderr)
	}
	// The toast is a white card over the amber background, bottom right.
	if got := pixel(img, 200, 135); got[0] < 0xfa || got[1] < 0xfa || got[2] < 0xfa {
		t.Errorf("pixel in the toast's card %v: want white (the effect's toast is missing from the PNG)", got)
	}
	if got := pixel(img, 5, 135); got == [3]uint8{0xff, 0xff, 0xff} {
		t.Errorf("pixel outside the toast %v: want the amber background", got)
	}
	for _, args := range [][]string{{}, {"--aria"}} {
		out, _ := inspectRun(t, 0, append(args, "--size", "400x200", "./testdata/effectstate")...)
		for _, want := range []string{"Status: ready", "Saved from an effect"} {
			if !strings.Contains(out, want) {
				t.Errorf("tela inspect %v lacks %q:\n%s", args, want, out)
			}
		}
	}
	out, _ := inspectRun(t, 0, "--layout", "--size", "400x200", "./testdata/effectstate")
	for _, want := range []string{"Status: ready", "Saved from an effect"} {
		if !strings.Contains(out, want) {
			t.Errorf("tela inspect --layout lacks %q", want)
		}
	}
}

// A finite animation that an effect starts is finished in the PNG; an
// endless one is shown at its current frame without holding the command; a
// screen that never stops asking for frames is rendered, with a note.
func TestSettlesAnimations(t *testing.T) {
	skipShort(t)
	t.Parallel()
	img, _, stderr := snap(t, "--size", "400x200", "./testdata/effectanim")
	if stderr != "" {
		t.Errorf("stderr %q", stderr)
	}
	// w-64 plus the padding: the bar ends at x=272; w-8 would end at 48.
	if got := pixel(img, 200, 30); got != [3]uint8{0, 0, 0} {
		t.Errorf("pixel at the end of the transition %v, want black (the transition did not finish)", got)
	}
	_, _, stderr = snap(t, "--size", "400x200", "./testdata/effectloop")
	if !strings.Contains(stderr, "never goes quiet") {
		t.Errorf("stderr %q lacks the note about a screen that never goes quiet", stderr)
	}
	out, _ := inspectRun(t, 0, "--size", "400x200", "./testdata/effectloop")
	if stripSrc(out) != "- heading \"Spinning\" [level=1]\n" {
		t.Errorf("inspect of the busy screen: %q", out)
	}
}
