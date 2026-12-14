package svg

import (
	"bufio"
	"flag"
	"fmt"
	"image"
	"image/color"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/testutil/golden"
	"github.com/kuronosu/tela/internal/text"
)

// The resvg conformance test (phase 32). resvg's test suite (Apache-2.0 OR
// MIT; crates/resvg/tests of github.com/linebender/resvg) is not vendored:
// TestResvg reads the copy in the user cache directory and skips when it is
// absent. Each case is tests/<category>/<feature>/<case>.svg with the
// reference rendering <case>.png beside it.
//
// The case is rendered the way resvg's integration test does
// (integration/main.rs, TestMode::Normal): the document's size rounded up
// to whole pixels, scaled to 300 px wide, on a transparent background; the
// reference PNG is compared as resvg stores it (non-premultiplied RGBA,
// read here premultiplied, like the pixmap it came from).
//
// Every case gets one status:
//
//	pass         the render is within the bounds below
//	fail         the render differs more, or the document did not parse
//	unsupported  it fails and the document uses a feature Tela's parse
//	             drops (unsupportedFeatures); the tag names the feature
//	excluded     out of scope for Tela for good (excludedCases)
//
// testdata/resvg-results.txt holds one line per case with its status and
// measure. The test fails when a case that passes there no longer passes;
// the other differences are progress or the results of work in progress,
// and TELA_UPDATE=1 rewrites the file (only the cases of a filtered run), so
// a diff of it shows what a change did.
//
// The measure. resvg's own test asks for equal pixels (up to one level),
// which a different rasterizer cannot give: Tela and tiny-skia cover
// anti-aliased edges differently, as Skia does (TestChromiumSVG); a 45
// degree edge under another shape differs by 36 levels in places. Two
// numbers per case, over the four premultiplied channels:
//
//   - mean: the mean absolute difference per channel (as in
//     TestChromiumSVG). Its bound, 0.6, is TestChromiumSVG's default; it
//     catches what the next number cannot, a small shift of a color over a
//     large area (a filter result a few levels off);
//   - bad: the share of pixels with no counterpart in the other image: a
//     pixel with a channel outside the range of the values of that channel
//     in the 3x3 neighborhood of the same position of the other image,
//     plus or minus resvgLevel (the 24 levels of TestChromiumSVG's edge
//     test). That ignores everything an anti-aliased edge can show (a pixel
//     moved, a different coverage, conflated edges) and nothing else: a
//     wrong color, a missing or misplaced shape or glyph, or a filter result
//     that differs is not within a pixel of a counterpart. resvgBadBound is
//     0.05% of the image, 45 pixels of 300x300: the worst case that is only
//     anti-aliasing (stroke and shape cases of the suite) measures 0.02%,
//     and the smallest real difference (a stroke that is not clamped like
//     resvg's, a missing 5x5 marker) 0.10%.
const (
	resvgCommit    = "d08bae066591076d8a77abf5b834ad19b91ea9c2"
	resvgWidth     = 300 // integration/main.rs IMAGE_SIZE
	resvgLevel     = 24
	resvgBadBound  = 0.0005
	resvgMeanBound = 0.6
	resultsFile    = "testdata/resvg-results.txt"
)

// resvgFetch is the message of the skip: how to get the test suite.
const resvgFetch = `the resvg test suite is not in the user cache. Fetch it with:

	d="${XDG_CACHE_HOME:-$HOME/.cache}/tela/resvg/` + resvgCommit + `"   # os.UserCacheDir()/tela/resvg/<commit> (macOS: ~/Library/Caches)
	git clone --filter=blob:none --sparse https://github.com/linebender/resvg /tmp/resvg-src
	git -C /tmp/resvg-src checkout ` + resvgCommit + `
	git -C /tmp/resvg-src sparse-checkout set crates/resvg/tests
	mkdir -p "$d" && cp -r /tmp/resvg-src/crates/resvg/tests/. "$d"/

(the directory must contain tests/, fonts/, resources/ and integration/)`

// excludedCases lists the cases (or, ending in "/", whole directories of
// cases) that are out of scope, with the reason. The suite holds no
// animation, script or interaction cases; these are the ones resvg itself
// does not run (IGNORE in its gen-tests.py).
var excludedCases = map[string]string{
	"filters/feMorphology/huge-radius": "resvg ignores it (times out on its CI)",
	"structure/svg/negative-size":      "resvg ignores it (invalid size)",
	"structure/svg/no-size":            "resvg ignores it (invalid size)",
	"structure/svg/zero-size":          "resvg ignores it (invalid size)",
	"structure/svg/not-UTF-8-encoding": "resvg ignores it (invalid encoding)",
}

// unsupportedFeature is a feature the parse drops (doc.go: "Ignored").
// A failing case whose source matches re is "unsupported:<name>" instead
// of "fail". When a feature is implemented, delete its row: the cases that
// still fail then show as fail, as bugs of the feature.
type unsupportedFeature struct {
	name string
	re   *regexp.Regexp
}

var unsupportedFeatures = []unsupportedFeature{
	{"filter", regexp.MustCompile(`<filter\b|\bfilter\s*[=:]`)},
	{"pattern", regexp.MustCompile(`<pattern\b`)},
	{"marker", regexp.MustCompile(`<marker\b|\bmarker(-start|-mid|-end)?\s*[=:]`)},
	{"foreignObject", regexp.MustCompile(`<foreignObject\b`)},
	{"blend", regexp.MustCompile(`mix-blend-mode|\bisolation\s*[=:]`)},
	{"context-paint", regexp.MustCompile(`context-(fill|stroke)`)},
}

// resvgFonts is what resvg's test renderer loads for text: the font files
// of fonts/ in sorted order and the family each generic name maps to
// (integration/main.rs GLOBAL_FONTS), registered in Collection, which
// resvgOptions passes to the renderer.
type resvgFonts struct {
	Files                                         []string
	Serif, SansSerif, Cursive, Fantasy, Monospace string
	Collection                                    *text.Collection
}

// loadResvgFonts lists root/fonts like resvg does: the .ttf, .ttc, .otf and
// .otc files (any case), sorted by path.
func loadResvgFonts(root string) (resvgFonts, error) {
	entries, err := os.ReadDir(filepath.Join(root, "fonts"))
	if err != nil {
		return resvgFonts{}, err
	}
	f := resvgFonts{
		Serif: "Noto Serif", SansSerif: "Noto Sans", Cursive: "Yellowtail",
		Fantasy: "Sedgwick Ave Display", Monospace: "Noto Mono",
	}
	for _, e := range entries {
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".ttf", ".ttc", ".otf", ".otc":
			f.Files = append(f.Files, filepath.Join(root, "fonts", e.Name()))
		}
	}
	sort.Strings(f.Files)
	c := text.NewCollection()
	for _, p := range f.Files {
		data, err := os.ReadFile(p)
		if err != nil {
			return resvgFonts{}, err
		}
		if _, err := c.Register(data, ""); err != nil {
			return resvgFonts{}, fmt.Errorf("%s: %w", p, err)
		}
	}
	c.SetGeneric("serif", f.Serif)
	c.SetGeneric("sans-serif", f.SansSerif)
	c.SetGeneric("cursive", f.Cursive)
	c.SetGeneric("fantasy", f.Fantasy)
	c.SetGeneric("monospace", f.Monospace)
	f.Collection = c
	return f, nil
}

// resvgOptions are the draw options of a case: fonts is what resvg loads
// for text.
func resvgOptions(c resvgCase, fonts resvgFonts) Options {
	_ = c
	return Options{CurrentColor: gfx.Black, Fonts: fonts.Collection}
}

// resvgParseOptions are the parse options of a case: its images resolve
// against the directory of its svg file (resvg's resources_dir), c.dir,
// percent-decoded.
func resvgParseOptions(c resvgCase) ParseOptions {
	return ParseOptions{Resolve: func(href string) ([]byte, error) {
		if hasScheme(href) {
			return nil, fmt.Errorf("%q is not a file", href)
		}
		p, err := url.PathUnescape(href)
		if err != nil {
			return nil, err
		}
		return os.ReadFile(filepath.Join(c.dir, filepath.FromSlash(p)))
	}}
}

// resvgCase is one case of the suite.
type resvgCase struct {
	name      string // category/feature/case
	svg, png  string // paths
	dir       string // the directory of the svg file (resvg's resources_dir)
	cat, feat string
	base      string
}

// resvgCases lists the cases under root/tests, sorted by name.
func resvgCases(t testing.TB, root string) []resvgCase {
	tests := filepath.Join(root, "tests")
	var cases []resvgCase
	err := filepath.WalkDir(tests, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".svg") {
			return err
		}
		png := strings.TrimSuffix(p, ".svg") + ".png"
		if _, err := os.Stat(png); err != nil {
			return nil
		}
		rel, _ := filepath.Rel(tests, p)
		name := filepath.ToSlash(strings.TrimSuffix(rel, ".svg"))
		parts := strings.Split(name, "/")
		if len(parts) != 3 {
			t.Fatalf("resvg case %s: want tests/<category>/<feature>/<case>.svg", name)
		}
		cases = append(cases, resvgCase{name: name, svg: p, png: png, dir: filepath.Dir(p), cat: parts[0], feat: parts[1], base: parts[2]})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].name < cases[j].name })
	return cases
}

// resvgResult is the outcome of a case.
type resvgResult struct {
	status string  // pass, fail, unsupported:<feature>, excluded
	mean   float64 // mean absolute difference per channel
	bad    float64 // share of unmatched pixels
	note   string  // why, for a fail without a measure
}

func (r resvgResult) passes() bool { return r.status == "pass" }

func (r resvgResult) line(name string) string {
	s := fmt.Sprintf("%s\t%s", name, r.status)
	if r.note != "" {
		return s + "\t" + r.note
	}
	return s + fmt.Sprintf("\tmean=%.3f bad=%.3f%%", r.mean, r.bad*100)
}

func excludedReason(name string) (string, bool) {
	for k, why := range excludedCases {
		if k == name || (strings.HasSuffix(k, "/") && strings.HasPrefix(name, k)) {
			return why, true
		}
	}
	return "", false
}

// resvgSize is the size of the image resvg renders for a document of the
// given size: whole pixels (rounded up), scaled to 300 px wide.
func resvgSize(w, h float32) (iw, ih int) {
	iw, ih = int(ceil32(w)), int(ceil32(h))
	if iw < 1 || ih < 1 {
		return 0, 0
	}
	return resvgWidth, max(1, int(float64(ih)*resvgWidth/float64(iw)+0.5))
}

func ceil32(v float32) float32 {
	i := float32(int(v))
	if i < v {
		i++
	}
	return i
}

// renderResvg renders the case into a transparent image of the size of its
// reference.
func renderResvg(c resvgCase, data []byte, fonts resvgFonts) (*image.RGBA, error) {
	doc, err := ParseWith(data, resvgParseOptions(c))
	if err != nil {
		return nil, err
	}
	sz := doc.Size()
	w, h := resvgSize(sz.W, sz.H)
	if w == 0 {
		return nil, fmt.Errorf("document size %vx%v", sz.W, sz.H)
	}
	b := gfx.NewBuilder()
	doc.Draw(b, gfx.RectXYWH(0, 0, sz.W, sz.H), resvgOptions(c, fonts))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	raster.Render(img, b.Finish(), raster.Options{Scale: float32(w) / sz.W})
	return img, nil
}

// px is the premultiplied RGBA of a pixel.
func px(img *image.RGBA, x, y int) [4]uint8 {
	i := img.PixOffset(x, y)
	p := img.Pix[i : i+4 : i+4]
	return [4]uint8{p[0], p[1], p[2], p[3]}
}

func pxDiff(a, b [4]uint8) int {
	m := 0
	for i := range a {
		d := int(a[i]) - int(b[i])
		m = max(m, d, -d)
	}
	return m
}

// matched reports whether the pixel of a at (x, y) has a counterpart in b:
// in every channel its value lies within resvgLevel of the range of the
// values of b's 3x3 neighborhood of the position.
func matched(a, b *image.RGBA, x, y int) bool {
	pa := px(a, x, y)
	lo, hi := [4]uint8{255, 255, 255, 255}, [4]uint8{}
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if !(image.Point{x + dx, y + dy}).In(b.Rect) {
				continue
			}
			pb := px(b, x+dx, y+dy)
			for i := range pb {
				lo[i], hi[i] = min(lo[i], pb[i]), max(hi[i], pb[i])
			}
		}
	}
	for i := range pa {
		if int(pa[i]) < int(lo[i])-resvgLevel || int(pa[i]) > int(hi[i])+resvgLevel {
			return false
		}
	}
	return true
}

// compareResvg measures got against ref (same size) and returns the diff
// image: the unmatched pixels in red, the rest black.
func compareResvg(got, ref *image.RGBA) (mean, bad float64, diff *image.RGBA) {
	r := got.Rect
	diff = image.NewRGBA(r)
	var sum float64
	nbad := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			pg, pr := px(got, x, y), px(ref, x, y)
			for i := range pg {
				d := int(pg[i]) - int(pr[i])
				sum += float64(max(d, -d))
			}
			col := color.RGBA{A: 255}
			if pxDiff(pg, pr) > resvgLevel && !(matched(got, ref, x, y) && matched(ref, got, x, y)) {
				nbad++
				col = color.RGBA{R: 255, A: 255}
			}
			diff.SetRGBA(x, y, col)
		}
	}
	n := float64(r.Dx() * r.Dy())
	return sum / (4 * n), float64(nbad) / n, diff
}

// evalResvg renders and classifies one case. got is the render and diff its
// diff with the reference (both nil when the case could not be rendered);
// ref is the reference.
func evalResvg(t testing.TB, c resvgCase, fonts resvgFonts) (res resvgResult, got, ref, diff *image.RGBA) {
	if why, ok := excludedReason(c.name); ok {
		return resvgResult{status: "excluded", note: why}, nil, nil, nil
	}
	data, err := os.ReadFile(c.svg)
	if err != nil {
		t.Fatal(err)
	}
	ref = golden.ReadRGBA(t, c.png)
	fail := func(note string) resvgResult {
		r := resvgResult{status: "fail", note: note}
		if tag := unsupportedTag(data); tag != "" {
			r.status = "unsupported:" + tag
		}
		return r
	}
	got, err = renderResvg(c, data, fonts)
	if err != nil {
		return fail("error: " + oneLine(err.Error())), nil, ref, nil
	}
	if got.Rect != ref.Rect {
		return fail(fmt.Sprintf("size %dx%d, reference %dx%d", got.Rect.Dx(), got.Rect.Dy(), ref.Rect.Dx(), ref.Rect.Dy())), got, ref, nil
	}
	mean, bad, diff := compareResvg(got, ref)
	res = resvgResult{status: "pass", mean: mean, bad: bad}
	if mean > resvgMeanBound || bad > resvgBadBound {
		tag := fail("")
		res.status = tag.status
	}
	return res, got, ref, diff
}

func unsupportedTag(src []byte) string {
	for _, f := range unsupportedFeatures {
		if f.re.Match(src) {
			return f.name
		}
	}
	return ""
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// resvgRoot finds the test suite or skips the test.
func resvgRoot(t *testing.T) string {
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skipf("no user cache directory (%v); %s", err, resvgFetch)
	}
	root := filepath.Join(cache, "tela", "resvg", resvgCommit)
	if st, err := os.Stat(filepath.Join(root, "tests")); err != nil || !st.IsDir() {
		t.Skip(resvgFetch)
	}
	return root
}

// filtered reports whether -run selects below the top-level test (as in
// -run 'TestResvg/shapes/path'), which is when the diff images of the
// failing cases are written.
func filtered() bool {
	f := flag.Lookup("test.run")
	return f != nil && strings.Contains(f.Value.String(), "/")
}

// writeDiff writes testdata/resvg-diffs/<case>_diff.png: the reference, the
// unmatched pixels and the render side by side, like resvg's own
// tests/diffs (the name ends in _diff.png, which .gitignore covers).
func writeDiff(t testing.TB, c resvgCase, ref, got, diff *image.RGBA) {
	if ref == nil {
		return
	}
	dir := filepath.Join("testdata", "resvg-diffs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Log(err)
		return
	}
	w, h := ref.Rect.Dx(), ref.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, 3*w+2*4, h))
	for i := range out.Pix {
		out.Pix[i] = 0x80 // a gray gutter, and gray behind the transparent
	}
	paste := func(img *image.RGBA, x0 int) {
		if img == nil {
			return
		}
		for y := 0; y < min(h, img.Rect.Dy()); y++ {
			for x := 0; x < min(w, img.Rect.Dx()); x++ {
				// over white
				p := px(img, x, y)
				inv := 255 - int(p[3])
				out.SetRGBA(x0+x, y, color.RGBA{uint8(int(p[0]) + inv), uint8(int(p[1]) + inv), uint8(int(p[2]) + inv), 255})
			}
		}
	}
	paste(ref, 0)
	paste(diff, w+4)
	paste(got, 2*w+8)
	golden.WritePNG(t, filepath.Join(dir, strings.ReplaceAll(c.name, "/", "_")+"_diff.png"), out)
}

func TestResvg(t *testing.T) {
	if testing.Short() {
		t.Skip("the resvg conformance test renders about 1850 cases; run it without -short")
	}
	root := resvgRoot(t)
	fonts, err := loadResvgFonts(root)
	if err != nil {
		t.Fatal(err)
	}
	committed := readResults(t)
	cases := resvgCases(t, root)
	update := os.Getenv(golden.UpdateEnv) == "1"
	debug := filtered()

	results := map[string]resvgResult{}
	counts := map[string]*[4]int{} // category: pass, fail, unsupported, excluded
	run := func(t *testing.T, c resvgCase) {
		res, got, ref, diff := evalResvg(t, c, fonts)
		results[c.name] = res
		cnt := counts[c.cat]
		if cnt == nil {
			cnt = new([4]int)
			counts[c.cat] = cnt
		}
		switch {
		case res.passes():
			cnt[0]++
		case strings.HasPrefix(res.status, "unsupported:"):
			cnt[2]++
		case res.status == "fail":
			cnt[1]++
		default:
			cnt[3]++
		}
		if !res.passes() && debug && res.status != "excluded" {
			writeDiff(t, c, ref, got, diff)
			t.Logf("%s", res.line(c.name))
		}
		if old, ok := committed[c.name]; ok && old.passes() && !res.passes() && !update {
			t.Errorf("%s passed in %s and now is %s (%s)", c.name, resultsFile, res.status, strings.TrimSpace(res.line("")))
		}
	}
	// Subtests per category and feature, so that -run TestResvg/filters/feGaussianBlur works.
	for i := 0; i < len(cases); {
		cat := cases[i].cat
		j := i
		for j < len(cases) && cases[j].cat == cat {
			j++
		}
		t.Run(cat, func(t *testing.T) {
			for k := i; k < j; {
				feat := cases[k].feat
				l := k
				for l < j && cases[l].feat == feat {
					l++
				}
				t.Run(feat, func(t *testing.T) {
					for _, c := range cases[k:l] {
						t.Run(c.base, func(t *testing.T) { run(t, c) })
					}
				})
				k = l
			}
		})
		i = j
	}

	var sb strings.Builder
	var cats []string
	for c := range counts {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	fmt.Fprintf(&sb, "%-14s %5s %5s %5s %5s\n", "category", "pass", "fail", "unsup", "excl")
	var tot [4]int
	for _, c := range cats {
		n := counts[c]
		fmt.Fprintf(&sb, "%-14s %5d %5d %5d %5d\n", c, n[0], n[1], n[2], n[3])
		for i := range tot {
			tot[i] += n[i]
		}
	}
	fmt.Fprintf(&sb, "%-14s %5d %5d %5d %5d\n", "total", tot[0], tot[1], tot[2], tot[3])
	t.Log("\n" + sb.String())

	if update {
		for name, res := range results {
			committed[name] = res
		}
		if len(results) == len(cases) {
			// A full run drops the cases the suite no longer has.
			committed = results
		}
		writeResults(t, committed)
		return
	}
	var better []string
	for name, res := range results {
		if old, ok := committed[name]; !ok || (res.passes() && !old.passes()) {
			better = append(better, name)
		}
	}
	if len(better) > 0 {
		sort.Strings(better)
		if len(better) > 5 {
			better = append(better[:5], "...")
		}
		t.Logf("results not in %s or better than it: %s; rewrite the file with %s=1", resultsFile, strings.Join(better, ", "), golden.UpdateEnv)
	}
}

var resultLine = regexp.MustCompile(`^(\S+)\t(\S+)\t(.*)$`)

// readResults parses resvg-results.txt; a missing file is empty.
func readResults(t testing.TB) map[string]resvgResult {
	m := map[string]resvgResult{}
	f, err := os.Open(resultsFile)
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		g := resultLine.FindStringSubmatch(line)
		if g == nil {
			t.Fatalf("%s: bad line %q", resultsFile, line)
		}
		r := resvgResult{status: g[2], note: g[3]}
		if strings.HasPrefix(g[3], "mean=") {
			var bad float64
			var mean float64
			if _, err := fmt.Sscanf(g[3], "mean=%f bad=%f%%", &mean, &bad); err == nil {
				r.mean, r.bad, r.note = mean, bad/100, ""
			}
		}
		m[g[1]] = r
	}
	return m
}

func writeResults(t testing.TB, m map[string]resvgResult) {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	var sb strings.Builder
	sb.WriteString("# The results of TestResvg (resvg_test.go) at resvg " + resvgCommit[:8] + ": case, status, measure.\n")
	sb.WriteString("# Rewritten by TELA_UPDATE=1 go test -run TestResvg ./internal/svg; a case that passes here must keep passing.\n")
	for _, n := range names {
		sb.WriteString(m[n].line(n))
		sb.WriteByte('\n')
	}
	if err := os.WriteFile(resultsFile, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%d cases)", resultsFile, len(m))
}
