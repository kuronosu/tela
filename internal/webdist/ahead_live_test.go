package webdist

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// TestLiveAhead uses a page rendered ahead while its program comes, and while
// the first frame waits for a font: the app has all of it. The form is one that
// the browser sends by itself where no script runs (web.SubmitTo).
func TestLiveAhead(t *testing.T) {
	fonts := Fonts()
	site := Site{Title: "Ahead", NoFiles: true, FirstFont: fonts[0].First(), Fonts: fonts, Screens: []Screen{{Path: "/", Title: "Ahead",
		Head: `<style id="tela-css">h1,input,button{display:block;box-sizing:border-box;width:320px;height:40px;margin:0}</style>`,
		Body: `<h1>Write 🎈</h1><form method="post" novalidate><input type="hidden" name="_tela" value="add:0:0"><input aria-label="Message" name="text"><button type="submit">Add</button></form>`}}}
	files := Files(liveSite(t, "ahead", site))
	for name, press := range map[string]bool{"typing goes on": false, "a press on the app": true} {
		t.Run(name, func(t *testing.T) {
			hold, asked := make(chan struct{}), make(chan struct{}, 1)
			url := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if f := path.Base(r.URL.Path); f == fonts[5].Name {
					asked <- struct{}{}
					<-hold
				}
				files.ServeHTTP(w, r)
			}))
			p := filesPage{chromium.Launch(t, chromium.Options{}), t}
			p.Call("Page.navigate", map[string]any{"url": url}, nil)
			p.Wait(`document.querySelector("#tela-ahead button")`, 5*time.Second)
			p.row(2)
			p.row(1)
			p.Type("ab")
			select {
			case <-asked: // by the text of the first frame
			case <-time.After(20 * time.Second):
				t.Fatal("the program did not ask for its font")
			}
			time.Sleep(100 * time.Millisecond) // the first frame's turn
			if press {
				p.row(1)
			}
			p.Type("cd")
			close(hold)
			p.Wait(`!document.getElementById("tela-ahead")`, 5*time.Second)
			p.Type("ef")
			p.expect("state.text", "abcdef")
			p.expect("state.sent", "1")
			if es := p.Errors(); len(es) > 0 {
				t.Errorf("errors %q", es)
			}
		})
	}
}

// TestLiveAheadHeld presses the button of a page before its program starts, and
// lets go of it after, over the app: on the button it counts, once, and outside
// it does not.
func TestLiveAheadHeld(t *testing.T) {
	fonts := Fonts()
	files := Files(liveSite(t, "ahead", Site{Title: "Ahead", NoFiles: true, FirstFont: fonts[0].First(), Fonts: fonts, Screens: []Screen{{Path: "/", Title: "Ahead",
		Head: `<style id="tela-css">h1,input,button{display:block;box-sizing:border-box;width:320px;height:40px;margin:0}</style>`,
		Body: `<h1>Write 🎈</h1><form method="post" novalidate><input type="hidden" name="_tela" value="add:0:0"><input aria-label="Message" name="text"><button type="submit">Add</button></form>`}}}))
	for name, to := range map[string]struct {
		y    float64
		sent string
	}{"on the button": {105, "1"}, "outside": {300, "0"}} {
		t.Run(name, func(t *testing.T) {
			program, font := make(chan struct{}), make(chan struct{})
			run, draw := sync.OnceFunc(func() { close(program) }), sync.OnceFunc(func() { close(font) })
			url := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch f := path.Base(r.URL.Path); {
				case strings.Contains(f, ".wasm"):
					<-program
				case f == fonts[5].Name:
					<-font
				}
				files.ServeHTTP(w, r)
			}))
			defer run()
			defer draw()
			p := filesPage{chromium.Launch(t, chromium.Options{}), t}
			p.Call("Page.navigate", map[string]any{"url": url}, nil)
			p.Wait(`document.querySelector("#tela-ahead button")`, 5*time.Second)
			p.Move(100, 100)
			p.Down(100, 100, "left")
			run()
			p.Wait(`document.getElementById("tela-ahead").parentNode.id != "tela"`, 20*time.Second)
			p.Move(100, to.y)
			p.Up(100, to.y, "left")
			draw()
			p.Wait(`!document.getElementById("tela-ahead")`, 5*time.Second)
			p.row(1)
			p.Type("a") // after the press
			p.expect("state.text", "a")
			p.expect("state.sent", to.sent)
			if es := p.Errors(); len(es) > 0 {
				t.Errorf("errors %q", es)
			}
		})
	}
}

// TestLiveAheadChoices checks and chooses in a page before its program comes, in
// the fields that internal/webhtml writes: the app has all of it, and sends it.
func TestLiveAheadChoices(t *testing.T) {
	fonts := Fonts()
	field := func(attrs string) string {
		return `<label class="tela-pick"><input ` + attrs + `></label>`
	}
	files := Files(liveSite(t, "ahead", Site{Title: "Ahead", FirstFont: fonts[0].First(), Fonts: fonts, Screens: []Screen{{Path: "/", Title: "Ahead",
		Head: `<style id="tela-css">h1,input,select,button{display:block;box-sizing:border-box;width:320px;height:40px;margin:0}</style>`,
		Body: `<h1>Write 🎈</h1><form method="post" novalidate><input type="hidden" name="_tela" value="add:0:0">` + field(`type="checkbox" name="terms"`) +
			field(`type="checkbox" checked name="news" role="switch"`) + field(`type="radio" value="1" name="plan"`) + field(`type="radio" value="2" name="plan"`) +
			`<span class="tela-pick"><select name="fruit" aria-label="Fruit"><option value="" selected disabled hidden></option><option value="fig">Fig</option><option value="kiwi">Kiwi</option></select></span>` +
			`<span class="tela-pick"><input type="file" name="photo" aria-label="Photo"></span>` +
			`<button type="submit">Send</button></form>`}}}))
	run := make(chan struct{})
	start := sync.OnceFunc(func() { close(run) })
	defer start()
	url := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, ".wasm") {
			<-run
		}
		files.ServeHTTP(w, r)
	}))
	p := filesPage{chromium.Launch(t, chromium.Options{}), t}
	p.Call("Page.navigate", map[string]any{"url": url + "/?choices"}, nil)
	p.Wait(`document.querySelector("#tela-ahead button")`, 5*time.Second)
	for _, i := range []int{1, 2, 3, 4} {
		p.row(i)
	}
	p.Press(chromium.Tab, 0)
	p.Type("k")
	p.expect(`[...document.querySelectorAll("form :checked")].map(el => (el.name || "") + el.value)`, "termson,plan2,kiwi")
	photo := filepath.Join(t.TempDir(), "a b.png")
	if err := os.WriteFile(photo, []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	var input struct{ Result struct{ ObjectID string } }
	p.Call("Runtime.evaluate", map[string]any{"expression": `document.querySelector("[name=photo]")`}, &input)
	p.Call("DOM.setFileInputFiles", map[string]any{"files": []string{photo}, "objectId": input.Result.ObjectID}, nil)
	p.row(7)
	start()
	p.Wait(`!document.getElementById("tela-ahead")`, 20*time.Second)
	p.expect("window.sent", "terms on, plan 2, fruit kiwi, photo a b.png PNG")
	if es := p.Errors(); len(es) > 0 {
		t.Errorf("errors %q", es)
	}
}

// TestLiveAheadScrolled scrolls a page and a list in it before the program
// comes: neither jumps when it starts, and the app opens where they are.
func TestLiveAheadScrolled(t *testing.T) {
	fonts := Fonts()
	for name, css := range map[string]string{"the page grows": "min-height:100svh", "the page has the window's height": "height:100svh"} {
		for _, moves := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, moveBefore %v", name, moves), func(t *testing.T) {
				script := ""
				if !moves {
					script = `<script>delete Element.prototype.moveBefore</script>`
				}
				site := Site{Title: "Ahead", NoFiles: true, FirstFont: fonts[0].First(), Fonts: fonts, Screens: []Screen{{Path: "/", Title: "Ahead",
					Head: `<style id="tela-css">h1{height:40px;margin:0}#tela-ahead{position:relative;` + css + `}</style>` + script,
					Body: `<h1>Write 🎈</h1><div id="list" aria-label="List" style="height:80px;overflow-y:auto"><div style="height:500px"></div></div><div style="height:3000px"></div>`}}}
				files := Files(liveSite(t, "ahead", site))
				program, font, asked := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
				run, draw := sync.OnceFunc(func() { close(program) }), sync.OnceFunc(func() { close(font) })
				defer run()
				defer draw()
				url := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch f := path.Base(r.URL.Path); {
					case strings.Contains(f, ".wasm"):
						<-program
					case f == fonts[5].Name:
						asked <- struct{}{}
						<-font
					}
					files.ServeHTTP(w, r)
				}))
				p := filesPage{chromium.Launch(t, chromium.Options{}), t}
				p.Call("Page.navigate", map[string]any{"url": url + "/?long"}, nil)
				p.Wait(`document.querySelector("#list")`, 5*time.Second)
				at := `[40 - document.querySelector("#list").getBoundingClientRect().top, document.querySelector("#list").scrollTop].join(" ")`
				p.Wheel(300, 100, 0, 50, 0) // the list
				p.expect(at, "0 50")
				p.Wheel(300, 400, 0, 30, 0) // the page
				p.expect(at, "30 50")
				run()
				select {
				case <-asked: // by the text of the first frame
				case <-time.After(20 * time.Second):
					t.Fatal("the program did not ask for its font")
				}
				// The page, or the app when its first frame did not wait longer.
				p.expect(`document.querySelector("#list") ? `+at+` : where()`, "30 50")
				draw()
				p.Wait(`!document.getElementById("tela-ahead")`, 5*time.Second)
				p.expect("where()", "30 50")
				if es := p.Errors(); len(es) > 0 {
					t.Errorf("errors %q", es)
				}
			})
		}
	}
}
