//go:build !js

package web

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// launchDrags opens testdata/drag under an element of the page that takes
// drops, #out, whose events go to the array out.
func launchDrags(t *testing.T, o chromium.Options) app {
	t.Helper()
	live(t)
	files, err := os.ReadFile("../../webdist/files.js")
	if err != nil {
		t.Fatal(err)
	}
	body := `<div id="out" style="height:60px;background:#dfd">the page</div><div id="tela" style="height:500px"></div>
<script>
window.out = []; window.dragged = null
const sink = document.getElementById("out")
sink.ondragover = e => { e.preventDefault(); e.dataTransfer.dropEffect = "copy" }
sink.ondrop = e => { e.preventDefault(); const dt = e.dataTransfer; for (const t of dt.types) out.push(t + "=" + dt.getData(t)) }
const pic = DataTransfer.prototype.setDragImage
DataTransfer.prototype.setDragImage = function(el, x, y) {
	const c = el.getContext("2d").getImageData(0, 0, 1, 1).data
	window.image = [el.width, el.height, el.style.width, el.style.height, x, y, [...c].join(), el.isConnected].join(" ")
	return pic.call(this, el, x, y)
}
addEventListener("dragstart", e => dragged = { prevented: e.defaultPrevented, allowed: e.dataTransfer.effectAllowed, file: e.dataTransfer.getData("DownloadURL"),
	items: [...e.dataTransfer.types].filter(t => t != "downloadurl").map(t => ({ mimeType: t, data: e.dataTransfer.getData(t) })) })
</script>`
	page, index := sitePage(t, buildWasm(t, "build", "./testdata/drag"), "", body, `["drag"]`)
	// Go's support first, which it is over.
	page["wasm_exec.js"] = append(append(page["wasm_exec.js"], '\n'), files...)
	if o.Scale > 1 {
		o.Flags = append(o.Flags, fmt.Sprintf("--force-device-scale-factor=%g", o.Scale))
	}
	p := chromium.Launch(t, o)
	p.Open(chromium.Serve(t, page, index))
	a := app{Page: p, t: t}
	a.Wait(`window.exitCode !== undefined || document.querySelector("[aria-label=tray]")`, 20*time.Second)
	a.log()
	t.Cleanup(func() {
		if es := p.Errors(); len(es) > 0 {
			t.Errorf("the page threw %q", es)
		}
	})
	return a
}

// drag presses the mouse on the element from and takes it to x, y, a pixel at
// a time first, as a hand does.
func (a app) drag(from string, x, y float64) {
	a.t.Helper()
	fx, fy := a.at(from)
	a.Move(fx, fy)
	a.Down(fx, fy, "left")
	for i := 1.0; i <= 8; i++ {
		a.Move(fx, fy+i)
	}
	a.Move((fx+x)/2, (fy+y)/2)
	a.Move(x-1, y) // over the element and, for one of the page, on it
	a.Move(x, y)
}

// said waits for the lines that the app wrote since the last call, without
// those of drag.
func (a app) said(what string, want ...string) {
	a.t.Helper()
	var got []string
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got = append(got, a.log()...); len(got) >= len(want) {
			time.Sleep(100 * time.Millisecond) // nothing more comes
			got = append(got, a.log()...)
			break
		}
	}
	if g, w := strings.Join(got, "\n\t"), strings.Join(want, "\n\t"); g != w {
		a.t.Errorf("%s gave\n\t%s\nwant\n\t%s", what, g, w)
	}
}

const cardDropped = `drop "7" "a card" ff00 `

func TestLiveDrag(t *testing.T) {
	a := launchDrags(t, chromium.Options{Scale: 2})
	bx, by := a.at("bin")
	tx, ty := a.at("tray")

	a.click("card")
	a.said("a click", "card click")

	a.drag("card", bx, by)
	a.said("a drag over the bin", "card start", "card cancel", "bin enter")
	// The element as it is on the screen, 96x40 at 2x, held by its middle.
	a.expect("image", "192 80 96px 40px 48 20 0,166,244,255 true")
	a.expect("document.querySelectorAll('#tela > canvas').length", "0")
	a.expect("[dragged.prevented, dragged.allowed]", "false,copyMove")
	a.Up(bx, by, "left")
	a.said("the drop", "bin "+cardDropped, "card end move")

	a.click("card")
	a.said("a click after a drag", "card click")

	// Where the app takes nothing.
	a.drag("card", bx, by)
	a.Move(bx+400, by)
	a.Up(bx+400, by, "left")
	a.said("a drag to nothing", "card start", "card cancel", "bin enter", "bin leave", "card end none")

	// The other window of the app, over which the drag to it passes.
	a.drag("card", bx, by)
	a.Move(tx, ty)
	a.Up(tx, ty, "left")
	a.said("a drag to the other window", "card start", "card cancel", "bin enter", "bin leave", "tray enter", "tray "+cardDropped, "card end move")

	// Another part of the page.
	a.drag("card", 300, 30)
	a.Up(300, 30, "left")
	a.said("a drag out", "card start", "card cancel", "card end copy")
	a.expect(`out.splice(0).sort().join(" | ")`, "application/x-bin= | application/x-card=7 | text/plain=a card | text/uri-list=https://telaui.dev/")

	// The app refuses the file once it has it.
	a.drag("file", bx, by)
	a.Up(bx, by, "left")
	a.said("a file", "file start", "file cancel", "bin enter", `bin drop "" ""  /tmp/a b.txt hi <nil>`, "file end none")
	a.drag("file", 300, 30)
	a.Up(300, 30, "left")
	a.said("a file out", "file start", "file cancel", "file end copy")
	a.expect(`dragged.file.replace(/blob:.*/, "")`, "text/plain:a b.txt:")
	a.Eval(`fetch(dragged.file.replace(/.*?blob:/, "blob:")).then(r => r.text()).then(s => window.content = s)`, nil)
	a.expect("content", "hi")

	// Escape, which the browser has.
	a.drag("card", bx, by)
	a.Call("Input.cancelDragging", nil, nil)
	a.Up(bx, by, "left")
	a.said("a canceled drag", "card start", "card cancel", "bin enter", "bin leave", "card end none")

	// The page keeps the browser from it.
	a.Eval(`addEventListener("dragstart", e => { e.preventDefault(); e.stopPropagation() }, { capture: true, once: true })`, nil)
	a.drag("card", bx, by)
	a.Up(bx, by, "left")
	a.said("a drag that does not start", "card start", "card cancel", "card end none")

	// Without data the drag is the app's own gesture, and the press goes on.
	x, y := a.at("slider")
	a.Move(x, y)
	a.Down(x, y, "left")
	a.Move(x+10, y)
	a.Move(x+40, y+200)
	a.Up(x+40, y+200, "left")
	a.said("a drag without data", "slider start", "slider drag", "slider end")

	// The text of a field, which keeps the keyboard.
	x, y = a.at("field")
	a.Click(x, y)
	a.Type("ab")
	a.Press(chromium.Letter('a'), chromium.Ctrl)
	x -= 72 // on the text
	a.Move(x, y)
	a.Down(x, y, "left")
	a.expect("document.activeElement.tagName", "INPUT")
	a.Move(x, y+10)
	a.Move(300, 30)
	a.Move(301, 30)
	a.Up(301, 30, "left")
	a.expect(`out.splice(0).join(" | ")`, "text/plain=ab")
	a.Type("c")
	a.expect("field", "c") // in the place of the selection
	a.said("the field's text")
}

// Another tab of the app gets what is text, of the app's own types too.
func TestLiveDragToATab(t *testing.T) {
	a := launchDrags(t, chromium.Options{})
	x, y := a.at("bin")
	a.drag("card", x, y)
	a.Call("Input.cancelDragging", nil, nil)
	a.Up(x, y, "left")
	var items []map[string]string
	a.Eval("dragged.items", &items)
	var url string
	a.Eval("location.href", &url)
	b := app{Page: a.NewTab(), t: t}
	b.Open(url)
	b.Wait(`document.querySelector("[aria-label=tray]")`, 20*time.Second)
	b.log()
	b.Eval(`addEventListener("drop", e => window.effect = e.dataTransfer.dropEffect)`, nil)
	for _, kind := range []string{"dragEnter", "dragOver", "drop"} {
		b.Call("Input.dispatchDragEvent", map[string]any{"type": kind, "x": x, "y": y,
			"data": map[string]any{"items": items, "files": []string{}, "dragOperationsMask": 17}}, nil)
	}
	b.said("the drag from the other tab", "bin enter", `bin drop "7" "a card"  `)
	b.expect("effect", "move")
}

// What the browser is not left, or does not drag with: a pen, and the second
// click of two.
func TestLiveDragByTheApp(t *testing.T) {
	a := launchDrags(t, chromium.Options{})
	bx, by := a.at("bin")
	x, y := a.at("card")
	for _, tc := range []struct {
		pointer string
		clicks  int
	}{{"mouse", 2}, {"pen", 1}} {
		mouse := func(kind string, x, y float64, held int) {
			t.Helper()
			a.Call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": x, "y": y, "button": "left", "buttons": held,
				"pointerType": tc.pointer, "clickCount": tc.clicks}, nil)
		}
		mouse("mousePressed", x, y, 1)
		mouse("mouseMoved", x, y+19, 1) // still on it, and enough for a pen
		mouse("mouseMoved", bx, by, 1)
		mouse("mouseReleased", bx, by, 0)
		a.said(tc.pointer, "card start", "card cancel", "bin enter", "bin "+cardDropped, "card end move")
	}
	a.expect("dragged", "null")
}

// The browser drags nothing with a finger, and the app does.
func TestLiveDragTouch(t *testing.T) {
	a := launchDrags(t, chromium.Options{Scale: 2, Mobile: true, Width: 800, Height: 600})
	bx, by := a.at("bin")
	x, y := a.at("card")
	touch := func(kind string, x, y float64) {
		t.Helper()
		a.Touch(kind, [2]float64{x, y})
		time.Sleep(20 * time.Millisecond)
	}
	from := func(name string) {
		x, y := a.at(name)
		touch("touchStart", x, y)
		touch("touchMove", x, y+25)
		touch("touchMove", bx, by)
	}
	from("card")
	a.said("a finger's drag", "card start", "card cancel", "bin enter")
	a.expect(`(c => [c.style.width, c.style.height, c.style.left, c.style.top])(document.querySelector("#tela > canvas"))`,
		fmt.Sprintf("96px,40px,%gpx,%gpx", bx-48, by-20))
	a.Touch("touchEnd")
	a.said("its drop", "bin "+cardDropped, "card end move")
	a.expect("document.querySelectorAll('#tela > canvas').length + ' ' + scrollY + ' ' + dragged", "0 0 null")

	from("card")
	a.Press(chromium.Escape, 0)
	a.Touch("touchEnd")
	a.said("Escape", "card start", "card cancel", "bin enter", "bin leave", "card end none")

	from("card")
	touch("touchMove", bx+300, by)
	a.Touch("touchEnd")
	a.said("a finger's drag to nothing", "card start", "card cancel", "bin enter", "bin leave", "card end none")

	from("card")
	a.Touch("touchCancel")
	a.said("a finger that is lost", "card start", "card cancel", "bin enter", "bin leave", "card end none")

	touch("touchStart", x, y)
	a.Touch("touchEnd")
	a.said("a tap", "card click")
}
