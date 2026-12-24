package webdist

import (
	"net/http"
	"path"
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
