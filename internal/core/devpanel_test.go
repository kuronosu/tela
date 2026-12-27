//go:build teladev

package core

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/devloop"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// A crash is shown in place of the app until the user opens it, and a build
// that failed over the app, which stays as it was.
func TestDevPanels(t *testing.T) {
	builds := 0
	app := func() Node {
		builds++
		n, set := UseState(0)
		return div(Class("size-full bg-white text-black"), On("click", func(MouseEvent) { set.Set(n + 1) }), Textf("count %d", n))
	}
	devPending.crash = "panic: no more\n\ngoroutine 7 [running]:\n" +
		"example.com/app/internal/board.(*Board).Move(...)\n\texample.com/app/internal/board/board.go:41 +0x1c\n" +
		"github.com/kuronosu/tela/internal/core.(*Host).handle(0x1)\n\tgithub.com/kuronosu/tela/internal/core/host.go:410 +0x20"
	b := headless.New(headless.Options{Size: platform.Size{W: 390, H: 700}})
	// A class that the panels misspell is reported to Log.
	cfg := Config{Fonts: testFonts, Flavor: testFlavor, Dev: true, Log: func(msg string) { t.Error(msg) }}
	host, err := NewHost(b, Options{Config: cfg, Root: Component(app)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.stopTimer)
	b.Drain(host)
	x := &inputHarness{t: t, b: b, h: host, w: host.Window().(*headless.Window)}
	x.frame()
	shows := func(want bool, words ...string) {
		t.Helper()
		root := x.tree().Inspect()
		for _, w := range words {
			if got := strings.Contains(dump(&root), w); got != want {
				t.Errorf("%q shown: %v\n%s", w, got, dump(&root))
			}
		}
	}
	tap := func(px, py float32) {
		x.touch(platform.PointerDown, px, py)
		x.touch(platform.PointerUp, px, py)
		x.frame()
	}
	shows(true, "The app crashed", "panic: no more", "board.go:41")
	shows(false, "count")
	if builds != 0 || !x.tree().devCrashed() {
		t.Fatalf("the app was built %d times under its crash", builds)
	}

	problem := func(p devloop.Problem) {
		x.tree().setDevPanels(func(d *devPanels) { d.problem = p })
		x.frame()
	}
	problem(devloop.Problem{Title: "Build failed", Note: "The previous build stays on the phone.", Text: "# example.com/app\n./main.go:12:3: undefined: Move"})
	shows(true, "The app crashed", "Build failed", "undefined: Move")
	problem(devloop.Problem{})
	tap(195, 660)
	shows(true, "count 0")
	shows(false, "The app crashed", "Build failed")

	tap(195, 300)
	problem(devloop.Problem{Title: "Build failed", Note: "The previous build stays on the phone.", Text: "# example.com/app\n./main.go:12:3: undefined: Move\n./internal/a/long/way/to/the/file/board.go:120:17: cannot use x (variable of type int) as string value in argument to Move"})
	shows(true, "count 1", "Build failed")
	tap(195, 100)
	shows(true, "count 2")
	was := builds
	root := x.tree().Inspect()
	at := findKind(&root, "button").Rect // over the app
	tap((at.X0+at.X1)/2, (at.Y0+at.Y1)/2)
	shows(false, "Build failed")
	shows(true, "count 2")
	if builds != was {
		t.Errorf("the panel built the app %d times", builds-was)
	}
}
