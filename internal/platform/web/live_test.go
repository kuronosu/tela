//go:build !js

package web

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// The live tests run programs in a headless Chromium, with TELA_LIVE=1 and a
// chromium in PATH. Run them with -count=1: the go command does not know that
// they depend on the files built for the browser.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -run Live ./internal/platform/web

func live(t *testing.T) {
	t.Helper()
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
}

// buildWasm runs the go command with args for the browser and returns the
// program it wrote.
func buildWasm(t *testing.T, args ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "app.wasm")
	args = append(args[:1:1], append([]string{"-o", out}, args[1:]...)...)
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// site returns the files of a page with the program, whose <head> gets head
// and whose program gets the arguments argv, a JavaScript array.
func sitePage(t *testing.T, wasm []byte, head, body, argv string) (map[string][]byte, []byte) {
	t.Helper()
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	support, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		t.Fatal(err)
	}
	// The font of testdata/app, as the page of "tela build -web" has it.
	inter, err := os.ReadFile(filepath.Join("..", "..", "assets", "fonts", "inter", "InterVariable.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	index := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>test</title>` + head + `
<style>html,body{margin:0;height:100%}</style></head><body>` + body + `
<script src="/wasm_exec.js"></script><script>
window.telaFonts = { files: { Inter: [{ url: "/inter.ttf" }] }, get: path => fetch(path).then(r => r.arrayBuffer()) }
window.rafs = 0; window.timers = 0
const raf = window.requestAnimationFrame, st = window.setTimeout
window.requestAnimationFrame = f => { rafs++; return raf.call(window, f) }
window.setTimeout = (f, ms, ...a) => { timers++; return st.call(window, f, ms, ...a) }
const go = new Go(); go.argv = ` + argv + `
go.exit = code => { window.exitCode = code }
WebAssembly.instantiateStreaming(fetch("/app.wasm"), go.importObject).then(r => { window.started = performance.now(); return go.run(r.instance) })
</script></body></html>`
	return map[string][]byte{"app.wasm": wasm, "wasm_exec.js": support, "inter.ttf": inter}, []byte(index)
}

// pageTests are the tests of the files *_js_test.go, which run in a page.
var pageTests = []string{"TestConformance", "TestReleases", "TestSlowFrames", "TestMediaSession", "TestShare", "TestKeepAwake", "TestNetwork", "TestBadge", "TestPointerLock"}

func TestLiveConformance(t *testing.T) {
	live(t)
	files, index := sitePage(t, buildWasm(t, "test", "-c", "."), "", "", `["test", "-test.v", "-test.run=`+strings.Join(pageTests, "$|")+`$"]`)
	p := chromium.Launch(t, chromium.Options{})
	p.Open(chromium.Serve(t, files, index))
	p.Wait("window.exitCode !== undefined", 90*time.Second)
	out := strings.Join(p.Console(), "\n")
	var code int
	p.Eval("window.exitCode", &code)
	if code != 0 || slices.ContainsFunc(pageTests, func(name string) bool { return !strings.Contains(out, "--- PASS: "+name+" ") }) {
		t.Errorf("exit code %d\n%s\n%q", code, out, p.Errors())
	}
	t.Log(out)
}

var appWasm []byte

// testApp builds testdata/app, once.
func testApp(t *testing.T) []byte {
	t.Helper()
	live(t)
	if appWasm == nil {
		appWasm = buildWasm(t, "build", "./testdata/app")
	}
	return appWasm
}

// ready waits for the app's elements.
func (a app) ready() {
	a.t.Helper()
	a.Wait(`window.exitCode !== undefined || document.querySelector("[aria-label=pad]")`, 20*time.Second)
	if a.Eval("window.exitCode ?? -1", &a.code); a.code != -1 {
		a.t.Fatalf("the app ended with code %d\n%s", a.code, strings.Join(a.Console(), "\n"))
	}
}

// app is a page that runs testdata/app.
type app struct {
	*chromium.Page
	t    *testing.T
	code int
}

func launchApp(t *testing.T, o chromium.Options, path string) app {
	t.Helper()
	files, index := sitePage(t, testApp(t), "", "", `["app"]`)
	if o.Scale > 1 {
		o.Flags = append(o.Flags, fmt.Sprintf("--force-device-scale-factor=%g", o.Scale))
	}
	p := chromium.Launch(t, o)
	p.Open(chromium.Serve(t, files, index) + path)
	a := app{Page: p, t: t}
	a.ready()
	t.Cleanup(func() {
		if es := p.Errors(); len(es) > 0 {
			t.Errorf("the page threw %q", es)
		}
	})
	return a
}

// accessDelayForTests is more than the time the elements may be behind the
// app (accessDelay in access_js.go).
const accessDelayForTests = 130 * time.Millisecond

// at returns the middle of the element with an accessible name.
func (a app) at(name string) (x, y float64) {
	a.t.Helper()
	time.Sleep(accessDelayForTests)
	var r struct{ X, Y float64 }
	a.Eval(`(() => { const e = [...document.querySelectorAll("#tela-root [id]")].findLast(e => e.getAttribute("aria-label") === `+quote(name)+` || e.textContent === `+quote(name)+`)
		if (!e) throw new Error("no element " + `+quote(name)+`)
		const r = e.getBoundingClientRect(); return {X: r.x + r.width/2, Y: r.y + r.height/2} })()`, &r)
	return r.X, r.Y
}

func quote(s string) string { return strconv.Quote(s) }

func (a app) click(name string) { a.t.Helper(); a.Click(a.at(name)) }

func (a app) wait(cond string) { a.t.Helper(); a.Wait(cond, 5*time.Second) }

// log returns what the app wrote since the last call.
func (a app) log() []string {
	a.t.Helper()
	var l []string
	a.Eval("log.splice(0)", &l)
	return l
}

func (a app) expect(js, want string) {
	a.t.Helper()
	var got string
	deadline := time.Now().Add(3 * time.Second)
	for {
		if a.Eval("String("+js+")", &got); got == want {
			return
		}
		if time.Now().After(deadline) {
			a.t.Errorf("%s = %q, want %q (log %q)", js, got, want, a.log())
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLivePointer(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	x, y := a.at("pad")
	a.log()
	a.Move(x, y)
	a.Down(x, y, "left")
	a.Move(x+5, y+5)
	a.Up(x+5, y+5, "left")
	got := strings.Join(a.log(), " | ")
	if want := "down mouse 1 120,48 | move mouse 125,53 | up mouse 1 125,53"; got != want {
		t.Errorf("a drag gave\n%s, want\n%s", got, want)
	}
	// A second button while one is held is a move, as in the DOM.
	a.Down(x, y, "right")
	a.Down(x, y, "left")
	a.Up(x, y, "right")
	a.Up(x, y, "left")
	if got, want := strings.Join(a.log(), " | "), "down mouse 2 120,48 | move mouse 120,48 | move mouse 120,48 | up mouse 1 120,48"; got != want {
		t.Errorf("two buttons gave\n%s, want\n%s", got, want)
	}
	a.click("Count 0")
	a.expect("state.count", "1")
	// A drag goes on outside the element.
	x, y = a.at("volume")
	a.Move(x, y)
	a.Down(x, y, "left")
	a.Move(x+100, y+300)
	a.expect("state.volume", "100")
	a.Move(5, y+300)
	a.expect("state.volume", "0")
	a.Up(5, y+300, "left")
	a.Move(300, y)
	a.expect("state.volume", "0")
	// The cursor, and no menu of the browser's over the canvas.
	a.expect(`document.querySelector("#tela-root canvas").dispatchEvent(new MouseEvent("contextmenu", {bubbles: true, cancelable: true}))`, "false")
	a.expect(`document.body.dispatchEvent(new MouseEvent("contextmenu", {bubbles: true, cancelable: true}))`, "true")

	// The wheel.
	x, y = a.at("rows")
	a.Eval(`window.wheels = []; addEventListener("wheel", e => wheels.push(e.defaultPrevented))`, nil)
	a.Wheel(x, y, 0, 60, 0)
	a.wait("state.scroll > 50")
	a.wait("wheels.length == 1")
	a.expect("wheels.join()", "true")
	x, y = a.at("pad")
	a.Eval("wheels.length = 0", nil)
	a.Move(x, y)            // ends the list's hold on the wheel
	a.Wheel(x, y, 0, 60, 0) // nothing scrolls here: the page's
	a.wait("wheels.length == 1")
	a.expect("wheels.join()", "false")
	x, y = a.at("rows")
	a.Eval("wheels.length = 0", nil)
	a.Wheel(x, y, 0, 60, chromium.Ctrl) // the browser's zoom
	a.wait("wheels.length == 1")
	a.expect("wheels.join()", "false")
	x, y = a.at("map")
	a.Eval("wheels.length = 0", nil)
	a.log()
	a.Wheel(x, y, 0, 60, chromium.Ctrl)
	a.wait("wheels.length == 1")
	a.expect("wheels.join()", "true")
	if got := strings.Join(a.log(), " | "); got != "map true 53" { // a notch
		t.Errorf("Ctrl and the wheel gave %s", got)
	}
}

// pageScale is how large two fingers, or a touchpad's, have made the page.
func (a app) pageScale() float64 {
	a.t.Helper()
	time.Sleep(200 * time.Millisecond)
	var s float64
	a.Eval("visualViewport.scale", &s)
	return s
}

// A touchpad's pinch comes as the wheel with Ctrl, and zooms the page where
// the app does nothing with it.
func TestLivePinch(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.Eval(`window.wheels = []; addEventListener("wheel", e => wheels.push(e.ctrlKey + " " + e.defaultPrevented))`, nil)
	pinch := func(name string) float64 {
		t.Helper()
		x, y := a.at(name)
		a.Eval("wheels.length = 0", nil)
		a.log()
		a.Call("Input.synthesizePinchGesture", map[string]any{"x": x, "y": y, "scaleFactor": 2, "gestureSourceType": "mouse"}, nil)
		return a.pageScale()
	}
	if s := pinch("map"); s != 1 {
		t.Errorf("a pinch that the app prevents zoomed the page to %g", s)
	}
	sum := 0.0
	for _, l := range a.log() {
		var d float64
		if n, err := fmt.Sscanf(l, "map true %g", &d); n != 1 {
			t.Errorf("a pinch gave %q: %v", l, err)
		}
		sum += d
	}
	if sum > -60 || sum < -80 { // -100*ln(2), each rounded
		t.Errorf("a pinch to twice the size gave %g", sum)
	}
	a.expect("[...new Set(wheels)].join()", "true true")
	if s := pinch("rows"); s < 1.5 {
		t.Errorf("a pinch over a list zoomed the page to %g", s)
	}
	a.expect("[...new Set(wheels)].join()", "true false")
	a.expect("state.scroll ?? 0", "0")
}

// Safari has events of its own for a touchpad's pinch.
func TestLiveSafariPinch(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	gesture := func(name, kind string, scale float64) string {
		x, y := a.at(name)
		return fmt.Sprintf(`document.querySelector("#tela-root canvas").parentElement.dispatchEvent(Object.assign(new Event(%q, {bubbles: true, cancelable: true}),
			{scale: %g, clientX: %g, clientY: %g, shiftKey: false, ctrlKey: false, altKey: false, metaKey: false}))`, kind, scale, x, y)
	}
	a.log()
	a.expect(gesture("map", "gesturestart", 1), "true")
	a.expect(gesture("map", "gesturechange", 2), "false")
	a.expect(gesture("map", "gesturechange", 1), "false")
	if got := strings.Join(a.log(), " | "); got != "map true -69 | map true 69" {
		t.Errorf("Safari's pinch gave %s", got)
	}
	a.expect(gesture("rows", "gesturestart", 1), "true")
	a.expect(gesture("rows", "gesturechange", 2), "true")
}

// spread puts a finger above a point and one below, takes them apart and
// returns how many times larger the page is. Chromium zooms once they are 125
// pixels apart.
func (a app) spread(x, y float64) float64 {
	a.t.Helper()
	from := a.pageScale()
	at := func(d float64) [][2]float64 { return [][2]float64{{x, y - d}, {x, y + d}} }
	a.Touch("touchStart", at(20)[0])
	a.Touch("touchStart", at(20)...)
	for d := 30.0; d <= 150; d += 10 {
		a.Touch("touchMove", at(d)...)
		time.Sleep(16 * time.Millisecond)
	}
	a.Touch("touchEnd")
	return a.pageScale() / from
}

// Two fingers zoom the page from its first touch, but where touch-action keeps
// them for the app.
func TestLiveTouchZoom(t *testing.T) {
	a := launchApp(t, chromium.Options{Width: 800, Height: 700, Scale: 2, Mobile: true}, "/")
	if s := a.spread(a.at("map")); s != 1 {
		t.Errorf("two fingers on touch-none zoomed the page %g times", s)
	}
	x, y := a.at("map") // one of them on it
	from := a.pageScale()
	a.Touch("touchStart", [2]float64{x, y})
	a.Touch("touchStart", [2]float64{x, y}, [2]float64{x, y + 200})
	for i := 1.0; i < 12; i++ {
		a.Touch("touchMove", [2]float64{x, y - i*4}, [2]float64{x, y + 200 + i*8})
		time.Sleep(16 * time.Millisecond)
	}
	a.Touch("touchEnd")
	if s := a.pageScale(); s != from {
		t.Errorf("two fingers, one on touch-none, zoomed the page to %g", s)
	}
	if s := a.spread(a.at("rows")); s < 1.5 {
		t.Errorf("two fingers on a list zoomed the page %g times", s)
	}
}

// launchEmbedded opens the app in a page with other content above it.
func launchEmbedded(t *testing.T, o chromium.Options, head string, height int) app {
	t.Helper()
	files, index := sitePage(t, testApp(t), head, fmt.Sprintf(`<p style="height:60px;margin:0">text of the page around the app</p><div id="tela" style="height:%dpx"></div><p style="height:2000px">more</p>`, height), `["app"]`)
	p := chromium.Launch(t, o)
	p.Open(chromium.Serve(t, files, index))
	a := app{Page: p, t: t}
	a.ready()
	return a
}

// A press in the app's own title bar is over wherever its button goes up,
// also outside the app, and also when the page never hears of it.
func TestLiveCaptionReleasedOutside(t *testing.T) {
	for name, head := range map[string]string{
		"captured": "",
		"unknown":  "<script>Element.prototype.setPointerCapture = () => { throw new Error('no') }</script>",
	} {
		t.Run(name, func(t *testing.T) {
			a := launchEmbedded(t, chromium.Options{}, head, 500)
			x, y := a.at("caption")
			px, py := a.at("pad")
			a.Move(x, y)
			a.Down(x, y, "left")
			a.Move(x, 40)
			a.Move(x, 20)
			a.Up(x, 20, "left")
			a.log()
			a.Click(px, py)
			if got := a.log(); len(got) != 2 || !strings.HasPrefix(got[0], "down mouse 1") || !strings.HasPrefix(got[1], "up mouse 1") {
				t.Errorf("a click after it is %q", got)
			}
			a.click("Count 0")
			a.expect("state.count", "1")
		})
	}
}

// A button pressed on the page around the app is not the app's: it selects
// the page's text over it, and its release activates nothing.
func TestLivePressOutside(t *testing.T) {
	a := launchEmbedded(t, chromium.Options{}, "", 500)
	px, py := a.at("pad")
	bx, by := a.at("Count 0")
	a.log()
	drag := func(x, y float64) {
		a.Move(50, 20)
		a.Down(50, 20, "left")
		a.Move(150, 40)
		a.Move(x-5, y)
		a.Move(x, y)
	}
	drag(px, py)
	a.Down(px, py, "right") // with another button too
	a.Up(px, py, "right")
	a.Up(px, py, "left")
	drag(bx, by)
	a.Up(bx, by, "left")
	time.Sleep(accessDelayForTests)
	if got := a.log(); len(got) > 0 {
		t.Errorf("the app got %q", got)
	}
	a.expect("state.count", "0")
	a.Click(bx, by) // from here on they are its own
	a.expect("state.count", "1")
}

func TestLiveKeysAndText(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.click("name")
	a.wait("document.activeElement.tagName == 'INPUT'")
	a.Type("hello")
	a.expect("state.name", "hello")
	a.Press(chromium.Backspace, 0)
	a.expect("state.name", "hell")
	a.expect("document.activeElement.value", "hell")

	// An input method composes in place, and commits once.
	a.log()
	a.Compose("に")
	a.Compose("にほ")
	a.Compose("日本")
	a.wait("state.name == 'hell日本' || state.name == 'hell'")
	a.Commit("日本")
	a.expect("state.name", "hell日本")
	a.expect("log.join()", "composed 日本")
	a.Type("x")
	a.expect("state.name", "hell日本x")
	// A composition the user cancels leaves nothing.
	a.Compose("か")
	a.Compose("")
	a.expect("state.name", "hell日本x")
	// Text without keys, an emoji.
	a.Commit("🎉")
	a.expect("state.name", "hell日本x🎉")
	a.Press(chromium.Backspace, 0)
	a.expect("state.name", "hell日本x")
	// Autocorrect replaces a word it reads in the field.
	a.Eval(`(() => { const e = document.activeElement; e.setSelectionRange(0, 4); document.execCommand("insertText", false, "Hello") })()`, nil)
	a.expect("state.name", "Hello日本x")
	// A keyboard without keys deletes (Android).
	a.Press(chromium.End, 0)
	a.Eval(`document.execCommand("delete")`, nil)
	a.expect("state.name", "Hello日本")

	// Fields say what they hold.
	a.click("email")
	a.Type("me")
	a.expect("state.email", "me")
	a.expect("document.activeElement.inputMode", "email")
	a.click("secret")
	a.Type("abc")
	a.expect("state.secret", "abc")
	a.expect("document.activeElement.type", "password")
	a.Press(chromium.Backspace, 0)
	a.expect("state.secret", "ab")
	a.Commit("cd")
	a.expect("state.secret", "abcd")
	a.click("note")
	a.wait("document.activeElement.tagName == 'TEXTAREA'")
	a.Type("a")
	a.Press(chromium.Enter, 0)
	a.Type("b")
	a.expect("JSON.stringify(state.note)", `"a\nb"`)
	a.Eval(`document.execCommand("insertLineBreak")`, nil) // Return on a touch keyboard
	a.expect("JSON.stringify(state.note)", `"a\nb\n"`)

	// Keys the app does not use are the browser's.
	a.Eval(`window.keys = {}; addEventListener("keydown", e => { keys[e.key] = e.defaultPrevented; e.preventDefault() })`, nil)
	a.Press(chromium.Letter('e'), chromium.Ctrl)
	a.Press(chromium.F5, 0)
	a.Press(chromium.Letter('a'), chromium.Ctrl)
	a.Press(chromium.Letter('z'), 0)
	a.expect("[keys.e, keys.F5, keys.a, keys.z].join()", "false,false,true,true")
}

func TestLiveTabLeavesThePage(t *testing.T) {
	files, index := sitePage(t, testApp(t), "",
		`<button id="before">before</button><div id="tela" style="height:80vh"><p id="ahead">Rendered ahead</p></div><button id="after">after</button>`, `["app"]`)
	p := chromium.Launch(t, chromium.Options{})
	p.Open(chromium.Serve(t, files, index))
	a := app{Page: p, t: t}
	a.ready()
	a.expect("document.activeElement.tagName", "BODY") // a part of a page does not take the focus
	a.expect(`document.getElementById("ahead")`, "null")
	// A drag goes on outside the canvas.
	x, y := a.at("volume")
	a.Move(x, y)
	a.Down(x, y, "left")
	a.Move(x+100, 690)
	a.expect("state.volume", "100")
	a.Up(x+100, 690, "left")
	a.Eval("before.focus()", nil)
	a.Press(chromium.Tab, 0)
	a.expect("document.activeElement.textContent", "Count 0")
	a.Press(chromium.Tab, 0)
	a.expect("document.activeElement.textContent", "Copy")
	a.Press(chromium.Tab, chromium.Shift)
	a.Press(chromium.Tab, chromium.Shift)
	a.expect("document.activeElement.id", "before")
	a.Eval("after.focus()", nil)
	a.Press(chromium.Tab, chromium.Shift)
	a.expect("document.activeElement.getAttribute('aria-label')", "corner")
	a.Press(chromium.Tab, 0)
	a.expect("document.activeElement.id", "after")
}

func TestLiveClipboard(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	const ctrl = chromium.Ctrl
	a.click("name")
	a.Type("copy me")
	a.Press(chromium.Letter('a'), ctrl)
	a.Press(chromium.Letter('c'), ctrl, "copy")
	a.click("email")
	a.Press(chromium.Letter('v'), ctrl, "paste") // the app's own copy
	a.expect("state.email", "copy me")
	// Another program's: through the paste event, with no permission.
	a.Eval(`dispatchEvent(new Event("blur"))`, nil)
	a.click("note")
	a.Press(chromium.Letter('v'), ctrl, "paste")
	a.expect("state.note", "copy me")
	// The browser's own commands, as its menu runs them.
	a.click("name")
	a.Press(chromium.Letter('a'), ctrl)
	a.Eval(`document.execCommand("cut")`, nil)
	a.expect("state.name", "")
	a.Eval(`dispatchEvent(new Event("blur")); (() => { const d = new DataTransfer(); d.setData("text/plain", "from outside\r\n!")
		document.activeElement.dispatchEvent(new ClipboardEvent("paste", {clipboardData: d, bubbles: true, cancelable: true})) })()`, nil)
	a.wait("state.name.startsWith('from outside')")
	// A copy from a button reaches the system.
	a.click("Copy")
	a.expect("log.at(-1)", "copied <nil>")
	a.Call("Browser.grantPermissions", map[string]any{"permissions": []string{"clipboardReadWrite"}}, nil)
	a.Eval("navigator.clipboard.readText().then(s => { window.system = s })", nil)
	a.expect("window.system", "from the app")
}

func TestLiveSize(t *testing.T) {
	for _, scale := range []float64{1, 2, 1.5} {
		t.Run(strconv.FormatFloat(scale, 'g', -1, 64), func(t *testing.T) {
			a := launchApp(t, chromium.Options{Width: 801, Height: 601, Scale: scale}, "/")
			check := func(w, h int, scale float64) {
				t.Helper()
				// The browser says which device pixels the canvas covers.
				a.expect(`(() => { const c = document.querySelector("#tela-root canvas"); return c.width + "x" + c.height })()`,
					fmt.Sprintf("%.0fx%.0f", math.Round(float64(w)*scale), math.Round(float64(h)*scale)))
				a.wait(fmt.Sprintf(`(r => Math.abs(r.right - %d) < 1 && r.bottom <= %d)(document.querySelector("[aria-label=corner]").getBoundingClientRect())`, w-12, h))
			}
			check(801, 601, scale)
			a.Resize(640, 480, scale, false)
			check(640, 480, scale)
			a.Resize(700, 500, scale+1, false) // another monitor, or a zoom
			check(700, 500, scale+1)
			img, err := png.Decode(bytes.NewReader(a.Screenshot()))
			if err != nil {
				t.Fatal(err)
			}
			// The corner button is where its element is, in its color.
			x, y := a.at("corner")
			r, g, b, _ := img.At(int(x*(scale+1)), int(y*(scale+1))).RGBA()
			if r>>8 < 0xf0 || g>>8 > 0xb0 || b>>8 > 0xc0 {
				t.Errorf("the pixel at the corner button is %x %x %x", r>>8, g>>8, b>>8)
			}
		})
	}
}

// TestLiveInsets: the page of a phone goes under the cutouts and the home
// indicator (viewport-fit=cover), and the app's content stays between them.
func TestLiveInsets(t *testing.T) {
	a := launchApp(t, chromium.Options{Width: 700, Height: 500}, "/")
	corner := `(r => Math.round(innerWidth - r.right) + " " + Math.round(innerHeight - r.bottom))(document.querySelector("[aria-label=corner]").getBoundingClientRect())`
	a.wait(corner + ` == "12 12"`)
	a.Call("Emulation.setSafeAreaInsetsOverride", map[string]any{"insets": map[string]any{"top": 0, "right": 47, "bottom": 21, "left": 47}}, nil)
	a.Resize(800, 500, 1, false)
	a.wait(corner + ` == "59 33"`)
	img, err := png.Decode(bytes.NewReader(a.Screenshot()))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := img.At(800-59-12, 500-33-12).RGBA(); r>>8 < 0xf0 || g>>8 > 0xb0 || b>>8 > 0xc0 {
		t.Errorf("the pixel at the corner button is %x %x %x", r>>8, g>>8, b>>8)
	}
	// A click arrives where it is seen.
	a.tap("Count 0")
	a.expect("state.count", "1")
	a.Call("Emulation.setSafeAreaInsetsOverride", map[string]any{"insets": map[string]any{}}, nil)
	a.Resize(700, 500, 1, false)
	a.wait(corner + ` == "12 12"`)
}

// TestLiveRatio moves the browser's window between monitors of other scales.
// The protocol's emulation of a ratio does not do: Chromium tells the page of
// it only with a new size.
func TestLiveRatio(t *testing.T) {
	a := launchApp(t, chromium.Options{Width: 800, Height: 600, Flags: []string{"--screen-info={1600x1200}{3600x3200 devicePixelRatio=2}"}}, "/")
	a.Call("Emulation.clearDeviceMetricsOverride", nil, nil)
	var win struct{ WindowID int }
	a.Call("Browser.getWindowForTarget", nil, &win)
	// First the window keeps its device pixels, then the page's CSS pixels.
	for _, grow := range []int{1, 2} {
		for _, c := range []struct{ scale, left int }{{2, 1700}, {1, 10}} {
			bounds := map[string]any{"left": c.left, "top": 10}
			if grow > 1 {
				bounds["width"], bounds["height"] = 800*c.scale, 700*c.scale
			}
			a.Call("Browser.setWindowBounds", map[string]any{"windowId": win.WindowID, "bounds": bounds}, nil)
			a.expect(`(() => { const c = document.querySelector("#tela-root canvas"); return [devicePixelRatio, c.width / innerWidth, c.height / innerHeight, parseFloat(c.style.width) / innerWidth].join(" ") })()`,
				fmt.Sprintf("%d %d %d 1", c.scale, c.scale, c.scale))
		}
	}
}

func TestLiveTouch(t *testing.T) {
	a := launchApp(t, chromium.Options{Width: 800, Height: 700, Scale: 2, Mobile: true}, "/")
	x, y := a.at("rows")
	// The events tell when they were: a pause of 40 ms between two, which a
	// busy machine makes, is a finger that stopped before it went up.
	const step, moves, distance = 8 * time.Millisecond, 12, 96
	at := time.Now().Add(-(moves + 1) * step)
	a.TouchAt(at, "touchStart", [2]float64{x, y + 60})
	for i := 1; i <= moves; i++ {
		at = at.Add(step)
		a.TouchAt(at, "touchMove", [2]float64{x, y + 60 - float64(i)*distance/moves})
	}
	a.wait("state.scroll >= 40")
	a.TouchAt(at.Add(step), "touchEnd")
	// The finger by itself scrolls no more than it moved.
	a.wait(fmt.Sprintf("state.scroll >= %d", distance+20))
	// Two fingers on the pad, each its own pointer; then the system takes
	// them.
	x, y = a.at("pad")
	a.log()
	a.Touch("touchStart", [2]float64{x, y})
	a.Touch("touchStart", [2]float64{x, y}, [2]float64{x + 20, y})
	a.Touch("touchCancel")
	a.expect(`log.slice(0, 3).join(" | ")`, "down touch 1 120,48 | down touch 1 140,48 | cancel")
	a.tap("Count 0")
	a.expect("state.count", "1")
	a.tap("name")
	a.expect("document.activeElement.tagName", "INPUT")
	a.Commit("typed")
	a.expect("state.name", "typed")
}

func (a app) tap(name string) {
	a.t.Helper()
	x, y := a.at(name)
	a.Touch("touchStart", [2]float64{x, y})
	a.Touch("touchEnd")
}

// In a page with more than the app, a finger scrolls the page where nothing
// in the app scrolls or follows it.
func TestLiveTouchEmbedded(t *testing.T) {
	a := launchEmbedded(t, chromium.Options{Width: 800, Height: 700, Scale: 2, Mobile: true}, "", 500)
	const start = 50 // of the page, so that it can scroll both ways
	swipe := func(name string, dx, dy float64) (page, list float64) {
		t.Helper()
		a.Eval(fmt.Sprintf("scrollTo(0, %d)", start), nil)
		time.Sleep(100 * time.Millisecond)
		x, y := a.at(name)
		var before, after float64
		a.Eval("state.scroll ?? 0", &before)
		a.log()
		a.Touch("touchStart", [2]float64{x, y})
		for i := 1.0; i <= 12; i++ {
			a.Touch("touchMove", [2]float64{x + i*dx, y + i*dy})
			time.Sleep(8 * time.Millisecond)
		}
		a.Touch("touchEnd")
		time.Sleep(600 * time.Millisecond)
		a.Eval("scrollY", &page)
		a.Eval("state.scroll ?? 0", &after)
		return page - start, after - before
	}
	if page, _ := swipe("caption", 0, -8); page < 40 {
		t.Errorf("a finger on the app's title bar scrolled the page by %.0f", page)
	}
	if page, _ := swipe("Count 0", 0, -8); page < 40 {
		t.Errorf("a finger on a button scrolled the page by %.0f", page)
	}
	a.expect("state.count", "0")
	if page, list := swipe("rows", 0, 8); page != -start || list != 0 {
		t.Errorf("a finger that goes down on a list at its start scrolled the page by %.0f, the list by %.0f", page, list)
	}
	if page, list := swipe("rows", 0, -8); page != 0 || list < 40 {
		t.Errorf("a finger on a list scrolled the page by %.0f, the list by %.0f", page, list)
	}
	page, _ := swipe("pad", 0, -8)
	if got := a.log(); page != 0 || len(got) < 5 || !strings.HasPrefix(got[len(got)-1], "up touch") {
		t.Errorf("a finger on what follows it scrolled the page by %.0f and gave %q", page, got)
	}
	// The touch-action of an element.
	if page, _ := swipe("map", 0, -8); page != 0 {
		t.Errorf("a finger on touch-none scrolled the page by %.0f", page)
	}
	if page, _ := swipe("hatch", 0, -8); page < 40 || strings.Join(a.log(), " | ") != "hatch cancel" {
		t.Errorf("a finger that goes up on touch-pan-y scrolled the page by %.0f", page)
	}
	if page, _ := swipe("hatch", 8, -2); page != 0 || len(a.log()) != 0 {
		t.Errorf("a finger that goes across on touch-pan-y scrolled the page by %.0f", page)
	}
	a.Eval("scrollTo(0, 50)", nil)
	if s := a.spread(a.at("map")); s != 1 {
		t.Errorf("two fingers on touch-none zoomed the page %g times", s)
	}
	a.expect("scrollY", "50")
	// Once the page has nothing to scroll, the finger is the app's.
	a.Eval("document.body.style.overflow = 'hidden'", nil)
	x, y := a.at("caption")
	a.Touch("touchStart", [2]float64{x, y})
	a.Touch("touchEnd")
	a.expect(`document.querySelector("#tela-root canvas").parentElement.style.touchAction`, "pinch-zoom")
	if es := a.Errors(); len(es) > 0 {
		t.Errorf("the page threw %q", es)
	}
}

func TestLiveAccessibility(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	find := func(role, name string) chromium.AXNode {
		t.Helper()
		var tree []chromium.AXNode
		for range 100 {
			tree = a.AXTree()
			for _, n := range tree {
				if n.Role == role && n.Name == name {
					return n
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Errorf("no %s %q in %+v", role, name, tree)
		return chromium.AXNode{Props: map[string]string{}}
	}
	find("button", "Count 0")
	find("link", "About")
	find("textbox", "name")
	find("StaticText", "Row 0")
	if n := find("checkbox", "news"); n.Props["checked"] != "false" {
		t.Errorf("the checkbox is %+v", n)
	}
	if n := find("slider", "volume"); n.Value != "50" || n.Props["valuemax"] != "100" {
		t.Errorf("the slider is %+v", n)
	}
	// What a reader does: DOM clicks, focus, and the arrows on a slider.
	a.Eval(`[...document.querySelectorAll("#tela-root [role=button], #tela-root button")].find(b => b.textContent == "Count 0").click()`, nil)
	a.expect("state.count", "1")
	find("button", "Count 1")
	a.Eval(`document.querySelector("#tela-root [role=checkbox], #tela-root [aria-checked]").click()`, nil)
	a.wait(`document.querySelector("#tela-root [aria-checked=true]")`)
	a.Eval(`(() => { const s = document.querySelector("#tela-root input[type=range]"); s.value = 51; s.dispatchEvent(new Event("input", {bubbles: true})) })()`, nil)
	a.wait("state.volume > 50")
	a.Eval(`document.querySelector("#tela-root [aria-label=email]").focus()`, nil)
	a.wait("document.activeElement.tagName == 'INPUT' && document.activeElement.getAttribute('aria-label') == 'email'")
	a.Type("x")
	a.expect("state.email", "x")
	// The live region spoke.
	a.wait(`[...document.querySelectorAll("#tela-root [aria-live]")].some(e => e.textContent.includes("1 so far"))`)
}

// fieldEl is the element the ARIA tree has for the field with this name, not the
// hidden input that stands for it.
func fieldEl(name string) string {
	return `[...document.querySelectorAll("#tela-root [aria-label=` + name + `]")].find(e => !e.id.endsWith("input"))`
}

// TestLiveAccessibilityFields writes and selects in the elements of the fields,
// as a browser does for a reader, and as the tools that drive a page do.
func TestLiveAccessibilityFields(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.wait(fieldEl("name"))
	hidden := `document.activeElement.id.endsWith("input") && document.activeElement`
	write := func(el, text string) {
		t.Helper()
		a.Eval(`(e => { e.value = `+quote(text)+`; e.dispatchEvent(new Event("input", {bubbles: true})) })(`+el+`)`, nil)
	}
	// Without the focus.
	a.Eval("window.nameEl = "+fieldEl("name"), nil)
	write("nameEl", "año 😀 b")
	a.expect("state.name", "año 😀 b")
	a.wait(hidden + `.getAttribute("aria-label") == "name"`)
	a.expect("nameEl.isConnected && nameEl.getAttribute('aria-hidden')", "true")
	// A reader finds one: not that element, nor the empty one for several lines.
	var fields []string
	for _, n := range a.AXTree() {
		if n.Role == "textbox" {
			fields = append(fields, n.Name+": "+n.Value)
		}
	}
	if want := []string{"name: año 😀 b", "email: ", "secret: ", "note: "}; !slices.Equal(fields, want) {
		t.Errorf("the fields are %q, want %q", fields, want)
	}
	// With it, in the same element: what a tool does after focus().
	write("nameEl", "again")
	a.expect("state.name", "again")
	a.expect("nameEl.value", "again")
	a.Eval("nameEl.select()", nil)
	a.wait(hidden + `.selectionStart == 0 && document.activeElement.selectionEnd == 5`)
	a.Type("x")
	a.expect("state.name", "x")
	// In the hidden input, which has the focus: the text and the caret.
	write("document.activeElement", "año 😀 bcd")
	a.expect("state.name", "año 😀 bcd")
	a.Eval("document.activeElement.setSelectionRange(4, 6)", nil)
	time.Sleep(accessDelayForTests)
	a.expect("[document.activeElement.selectionStart, document.activeElement.selectionEnd].join()", "4,6")
	a.Type("z")
	a.expect("state.name", "año z bcd")
	// The caret alone.
	a.Eval(`document.activeElement.setSelectionRange(1, 1)`, nil)
	time.Sleep(accessDelayForTests)
	a.Type("-")
	a.expect("state.name", "a-ño z bcd")
	// The browser's commands, in what a reader selected.
	a.Eval("document.activeElement.setSelectionRange(0, 2)", nil)
	time.Sleep(accessDelayForTests)
	a.Eval(`document.execCommand("cut")`, nil)
	a.expect("state.name", "ño z bcd")
	// The caret just after an edit, which no frame has shown yet.
	a.Eval(`(e => { e.value = "caña 😀 fin"; e.dispatchEvent(new Event("input", {bubbles: true})); e.setSelectionRange(5, 7) })(document.activeElement)`, nil)
	a.expect("state.name", "caña 😀 fin")
	time.Sleep(accessDelayForTests)
	a.expect("[document.activeElement.selectionStart, document.activeElement.selectionEnd].join()", "5,7")
	a.Type("z")
	a.expect("state.name", "caña z fin")
	// A password that a manager, or a reader, writes; and one with the focus.
	write(fieldEl("secret"), "hunter2")
	a.expect("state.secret", "hunter2")
	a.expect(fieldEl("secret")+".value", "•••••••")
	a.wait(`document.activeElement.type == "password"`)
	write("document.activeElement", "other")
	a.expect("state.secret", "other")
	write(fieldEl("note"), "one\ntwo")
	a.expect("JSON.stringify(state.note)", `"one\ntwo"`)
	a.expect(fieldEl("note")+".tagName", "TEXTAREA")
}

// TestLiveAccessibilityScroll scrolls the list through its elements, and the
// elements through the list.
func TestLiveAccessibilityScroll(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	list := `document.querySelector("#tela-root [aria-label=rows]")`
	a.wait(list + ".scrollHeight > 2000")
	x, y := a.at("rows")
	a.Wheel(x, y, 0, 300, 0)
	a.wait("state.scroll > 20")
	a.wait(`Math.abs(` + list + `.scrollTop - state.scroll) < 1`)
	// The rows are where they were in it, and on the screen where the app has
	// them.
	a.Eval(`window.row = n => [...document.querySelectorAll("#tela-root [role=listitem]")].find(e => e.textContent == "Row " + n).getBoundingClientRect()`, nil)
	a.expect(`Math.round(row(20).top - row(0).top)`, "480")
	a.expect(`Math.round(row(0).top - `+list+`.getBoundingClientRect().top + state.scroll)`, "1")
	a.Eval(`[...document.querySelectorAll("#tela-root [role=listitem]")].find(e => e.textContent == "Row 80").scrollIntoView({block: "start"})`, nil)
	a.expect("Math.round(state.scroll)", "1921") // to the edge of the list, not of its border
	a.Eval(list+".scrollTop = 1e6", nil)
	a.wait(`state.scroll > 2200 && Math.abs(` + list + `.scrollTop - state.scroll) < 1`)
	a.Eval(list+".scrollBy(0, -100)", nil)
	a.wait(`state.scroll < 2150`)
	// Tab does not stop at what scrolls.
	a.expect(list+".tabIndex", "-1")
}

// TestLiveAccessibilitySelection selects text in the page.
func TestLiveAccessibilitySelection(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/about")
	var r struct{ X, Y, W float64 }
	time.Sleep(accessDelayForTests)
	a.Eval(`(() => { const r = [...document.querySelectorAll("#tela-root span")].find(e => e.textContent == "/about").getBoundingClientRect()
		return {X: r.x, Y: r.y + r.height/2, W: r.width} })()`, &r)
	a.Move(r.X+1, r.Y)
	a.Down(r.X+1, r.Y, "left")
	a.Move(r.X+r.W-1, r.Y)
	a.Up(r.X+r.W-1, r.Y, "left")
	a.expect("getSelection().toString()", "/about")
	a.expect("document.querySelector('#tela-root [aria-owns]')", "null")
	a.click("name") // a field takes it away
	a.expect("getSelection().toString()", "")
	a.Type("typed")
	a.expect("state.name", "typed")
}

// The keyboard stays in the app when the element that has it goes: the DOM's
// focus leaves the page with it, which must not count as leaving the window.
func TestLiveFocusedElementGoes(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	time.Sleep(accessDelayForTests)
	a.Eval(`[...document.querySelectorAll("#tela-root [role=button], #tela-root button")].find(b => b.textContent == "Once").focus()`, nil)
	a.expect("document.activeElement.textContent", "Once")
	a.log()
	a.Press(chromium.Enter, 0)
	a.wait(`![...document.querySelectorAll("#tela-root [role=button], #tela-root button")].some(b => b.textContent == "Once")`)
	a.expect("document.getElementById('tela-root').contains(document.activeElement)", "true")
	a.log()
	a.Press(chromium.Letter('q'), 0)
	a.wait(`log.includes("key q")`)
}

func TestLiveHistory(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/about?x=1")
	a.expect("state.location", "/about?x=1")
	a.expect(`[...document.querySelectorAll("#tela-root a")][0].getAttribute("href")`, "/notes/3?edit=1#top")
	a.click("Third note")
	a.expect("location.pathname + location.search + location.hash", "/notes/3?edit=1#top")
	a.click("About")
	a.expect("location.pathname", "/about")
	a.Eval("history.back()", nil)
	a.expect("state.location", "/notes/3?edit=1#top")
	a.Eval("history.back()", nil)
	a.expect("state.location", "/about?x=1")
	a.Eval("history.forward()", nil)
	a.expect("state.location", "/notes/3?edit=1#top")
	a.Eval("location.hash = 'other'", nil)
	a.expect("state.location", "/notes/3?edit=1#other")
	// Loaded again, the page knows where it was.
	a.Call("Page.reload", nil, nil)
	time.Sleep(200 * time.Millisecond)
	a.Wait(`window.state && document.querySelector("[aria-label=pad]")`, 20*time.Second)
	a.expect("state.location", "/notes/3?edit=1#other")
	// The router's own key goes back in the browser's history.
	left := chromium.KeyInfo{Key: "ArrowLeft", Code: "ArrowLeft", VK: 37}
	a.Press(left, chromium.Alt)
	a.expect("location.hash", "#top")
	a.Press(left, chromium.Alt)
	a.expect("location.pathname + location.search", "/about?x=1")
}

// TestLiveLinkInAnotherTab clicks a link as for another tab or window: the
// browser opens it there, and this page stays.
func TestLiveLinkInAnotherTab(t *testing.T) {
	files, index := sitePage(t, testApp(t), `<base href="/demo/">`, "", `["app"]`)
	p := chromium.Launch(t, chromium.Options{})
	url := chromium.Serve(t, files, index)
	p.Open(url + "/demo/about")
	a := app{Page: p, t: t}
	a.ready()
	x, y := a.at("Third note")
	a.Move(x, y)
	click := func(button string, buttons, mods int) {
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			a.Call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": x, "y": y, "button": button,
				"buttons": buttons, "modifiers": mods, "clickCount": 1}, nil)
			buttons = 0
		}
	}
	for i, c := range []struct {
		name          string
		button        string
		buttons, mods int
	}{{"ctrl", "left", 1, chromium.Ctrl}, {"shift", "left", 1, chromium.Shift}, {"middle", "middle", 4, 0}} {
		click(c.button, c.buttons, c.mods)
		var opened int
		for end := time.Now().Add(5 * time.Second); opened != i+1 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			var got struct {
				TargetInfos []struct{ Type, URL string }
			}
			a.Call("Target.getTargets", nil, &got)
			opened = 0
			for _, info := range got.TargetInfos {
				if info.Type == "page" && info.URL == url+"/demo/notes/3?edit=1#top" {
					opened++
				}
			}
		}
		if opened != i+1 {
			t.Errorf("%s: %d pages of the link, want %d", c.name, opened, i+1)
		}
		a.expect("state.location", "/about")
		a.expect("location.pathname", "/demo/about")
	}
}

// TestLiveHistoryUnderAFolder: a site at /demo/, which the page's <base> says.
func TestLiveHistoryUnderAFolder(t *testing.T) {
	files, index := sitePage(t, testApp(t), `<base href="/demo/">`, "", `["app"]`)
	p := chromium.Launch(t, chromium.Options{})
	p.Open(chromium.Serve(t, files, index) + "/demo/about")
	a := app{Page: p, t: t}
	a.ready()
	a.expect("state.location", "/about")
	a.expect(`document.querySelector("#tela-root a").getAttribute("href")`, "/demo/notes/3?edit=1#top")
	a.click("Third note")
	a.expect("location.pathname", "/demo/notes/3")
	a.Eval("history.back()", nil)
	a.expect("state.location", "/about")
}

func TestLiveWindows(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.click("Open")
	a.wait(`[...document.querySelectorAll("#tela-root [role=button], #tela-root button")].some(b => b.textContent == "In the window 0")`)
	a.click("In the window 0")
	a.expect("state.second", "1")
	x, y := a.at("In the window 1")
	// Its title bar moves it.
	a.Move(x, y-60)
	var r struct{ X, Y float64 }
	const title = `(() => { const e = [...document.querySelectorAll("#tela-root *")].filter(e => e.textContent == "Second").at(-1).getBoundingClientRect(); return {X: e.x + 5, Y: e.y + e.height/2} })()`
	a.Eval(title, &r)
	a.Move(r.X, r.Y)
	a.Down(r.X, r.Y, "left")
	a.Move(r.X+60, r.Y+40)
	a.Up(r.X+60, r.Y+40, "left")
	if x2, y2 := a.at("In the window 1"); math.Abs(x2-x-60) > 1 || math.Abs(y2-y-40) > 1 {
		t.Errorf("the window moved from %.0f,%.0f to %.0f,%.0f, want 60,40 more", x, y, x2, y2)
	}
	a.click("In the window 1")
	a.expect("state.second", "2")
	a.Eval(`[...document.querySelectorAll("#tela-root [role=button], #tela-root button")].find(b => /close/i.test(b.getAttribute("aria-label") || b.title)).click()`, nil)
	a.wait(`document.querySelectorAll("#tela-root canvas").length == 1`)
}

func TestLiveIdle(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.click("Count 0")
	a.expect("state.count", "1")
	time.Sleep(700 * time.Millisecond) // transitions and the elements' update
	a.Eval("rafs = 0; timers = 0", nil)
	before := a.Metrics()
	time.Sleep(3 * time.Second)
	after := a.Metrics()
	a.expect("rafs + ' frames ' + timers + ' timers'", "0 frames 0 timers")
	t.Logf("in 3 s without input: %.1f ms of script, %.1f ms of tasks", (after["ScriptDuration"]-before["ScriptDuration"])*1000, (after["TaskDuration"]-before["TaskDuration"])*1000)
	if d := after["ScriptDuration"] - before["ScriptDuration"]; d > 0.005 {
		t.Errorf("an idle page ran %.1f ms of script in 3 s", d*1000)
	}
}

func TestLiveHiddenTabPauses(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.click("Animate")
	a.Eval("rafs = 0", nil)
	a.wait("rafs > 5")
	show := func(state string) {
		a.Eval(`Object.defineProperty(document, "visibilityState", {value: "`+state+`", configurable: true}); document.dispatchEvent(new Event("visibilitychange"))`, nil)
	}
	show("hidden")
	time.Sleep(100 * time.Millisecond)
	a.Eval("rafs = 0; timers = 0", nil)
	time.Sleep(500 * time.Millisecond)
	a.expect("rafs + timers", "0")
	a.expect("state.suspended", "true")
	show("visible")
	a.expect("state.suspended", "false")
	a.wait("rafs > 5")
}

func TestLiveSettings(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.expect("state.scheme", "Light")
	a.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{
		{"name": "prefers-color-scheme", "value": "dark"}, {"name": "prefers-reduced-motion", "value": "reduce"}}}, nil)
	a.expect("state.scheme", "Dark")
	a.expect("state.reduced", "true")
}

// TestLiveUnsaved leaves a page with changes that were not saved.
func TestLiveUnsaved(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.Eval(`{ window.leaving = []; const add = window.addEventListener, drop = window.removeEventListener
		window.addEventListener = (n, ...r) => { if (n == "beforeunload") leaving.push("on"); add.call(window, n, ...r) }
		window.removeEventListener = (n, ...r) => { if (n == "beforeunload") leaving.push("off"); drop.call(window, n, ...r) } }`, nil)
	// asks reports whether the browser asks when js runs, and stays.
	asks := func(js string) bool {
		t.Helper()
		_ = a.Try("Runtime.evaluate", map[string]any{"expression": "window.stayed = 1; setTimeout(() => { " + js + " })"}, nil)
		for range 40 {
			if a.Try("Page.handleJavaScriptDialog", map[string]any{"accept": false}, nil) == nil {
				return true
			}
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}
	typed := func(text string) {
		t.Helper()
		a.Click(a.at("name"))
		a.Eval(`document.activeElement.select?.()`, nil)
		a.Press(chromium.Letter('a'), 2, "selectAll")
		a.Type(text)
		a.Wait(`state.name == "`+text+`"`, 5*time.Second)
	}
	typed("unsaved")
	a.Wait(`leaving.join() == "on"`, 5*time.Second)
	if !asks("location.reload()") {
		t.Error("a reload does not ask")
	}
	if asks(`history.pushState(null, "", "/elsewhere")`) {
		t.Error("a page of the app's asks")
	}
	// The app opens a letter with F9, and the page stays.
	a.Press(chromium.KeyInfo{Key: "F9", Code: "F9", VK: 120}, 0)
	if asks("") {
		t.Error("the link of another program asks")
	}
	a.Wait(`log.includes("mail <nil>")`, 5*time.Second)
	for end := time.Now().Add(10 * time.Second); !strings.Contains(a.Opened(), "mailto:ana@example.com"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the desktop was asked to open %q, want the letter", a.Opened())
		}
	}
	typed("saved")
	a.Wait(`leaving.join() == "on,off"`, 5*time.Second)
	if asks("location.reload()") {
		t.Error("asks with nothing unsaved")
	}
	a.ready()
}

// TestLiveServices has the browser's own network and wake lock.
func TestLiveServices(t *testing.T) {
	a := launchApp(t, chromium.Options{}, "/")
	a.expect("state.online", "true")
	network := func(offline bool) {
		a.Call("Network.emulateNetworkConditions", map[string]any{"offline": offline, "latency": 0, "downloadThroughput": -1, "uploadThroughput": -1}, nil)
	}
	network(true)
	a.expect("state.online", "false")
	network(false)
	a.expect("state.online", "true")

	a.Eval(`{ window.locks = []; const ask = navigator.wakeLock.request; navigator.wakeLock.request = async function(k) { const l = await ask.call(this, k); locks.push(l); return l } }`, nil)
	a.click("news")
	a.expect(`locks.map(l => l.type + " " + l.released)`, "screen false")
	a.expect("state.awake", "<nil>")
	a.click("news")
	a.expect(`locks.map(l => l.type + " " + l.released)`, "screen true")
}

// Chromium's own lock, which needs a gesture and has the user's Escape.
func TestLivePointerLock(t *testing.T) {
	live(t)
	files, index := sitePage(t, buildWasm(t, "build", "./testdata/lock"), "", "", `["lock"]`)
	p := chromium.Launch(t, chromium.Options{})
	p.Open(chromium.Serve(t, files, index))
	// Page.Eval is a gesture.
	eval := func(js string) string {
		t.Helper()
		var r struct{ Result struct{ Value string } }
		p.Call("Runtime.evaluate", map[string]any{"expression": "String(" + js + ")", "returnByValue": true}, &r)
		return r.Result.Value
	}
	expect := func(what, want string) {
		t.Helper()
		got := ""
		for end := time.Now().Add(3 * time.Second); got != want && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			got = eval(`window.log?.join(" | ")`)
		}
		if got != want {
			t.Errorf("%s gave\n%s, want\n%s", what, got, want)
		}
		eval("log.length = 0")
	}
	expect("the start", "focus true")
	p.Move(100, 80)
	expect("a move", "enter 100,80 by 0,0 | move 100,80 by 0,0")
	eval("ask()")
	expect("asking without a gesture", "lock false")
	p.Down(100, 80, "left")
	expect("a press", "down 100,80 by 0,0 | lock true")
	p.Move(110, 95)
	p.Up(110, 95, "left")
	p.Move(90, 95)
	p.Wheel(90, 95, 0, 120, 0)
	p.Press(chromium.Letter('a'), 0)
	expect("the lock", "move 100,80 by 10,15 | up 100,80 by 0,0 | move 100,80 by -20,0 | wheel 100,80 by 1 | key a")
	p.Press(chromium.Escape, 0)
	expect("Escape", "lock false")
	eval("ask()")
	expect("asking right after Escape", "lock false")
	time.Sleep(1300 * time.Millisecond) // Chromium's wait
	eval("ask()")
	expect("asking later", "lock true")
	p.Press(chromium.Letter('u'), 0)
	expect("giving it back", "key u")
	if el := eval("document.pointerLockElement"); el != "null" {
		t.Errorf("given back, %s has the lock", el)
	}
	eval("ask()")
	expect("asking again", "lock true")
	eval("document.activeElement.blur()")
	expect("losing the focus", "lock false | focus false")
	if es := p.Errors(); len(es) > 0 {
		t.Errorf("the page threw %q", es)
	}
}
