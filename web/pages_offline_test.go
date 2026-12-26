//go:build !js

package web_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/internal/webdist"
	"github.com/kuronosu/tela/web"
)

// The service worker of an app with a server shows the pages that were seen again
// without a network, but only those that are the same for everyone.
func TestSeenPagesInChromium(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1 to run it in Chromium")
	}
	site := writtenSite(t, webdist.Site{Title: "Tea", Served: true, Offline: true, NoFiles: true, WasmExec: []byte("globalThis.Go = class {};\n")})
	h := web.Handler(web.Site(site), web.Pages(blog()))
	var fails atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fails.Load() {
			http.Error(w, "for a moment", http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer s.Close()
	p := chromium.Launch(t, chromium.Options{})
	p.Open(s.URL + "/")
	p.Eval(`void (async () => {
		await navigator.serviceWorker.register("`+webdist.WorkerName+`");
		await navigator.serviceWorker.ready;
		window.ready = 1;
	})()`, nil)
	p.Wait("window.ready", 20*time.Second)
	kept := func(want string) {
		t.Helper()
		p.Eval(`void (async () => {
			let urls = [];
			for (const k of await caches.keys()) {
				if (k.endsWith(" seen")) urls = (await (await caches.open(k)).keys()).map((r) => new URL(r.url).pathname);
			}
			window.kept = urls.join(" ");
		})()`, nil)
		p.Wait(`window.kept == "`+want+`"`, 5*time.Second)
	}
	const text = `document.body.innerText.includes("Posts")`
	for _, path := range []string{"/posts/tea", "/me", "/sign-in", "/"} {
		p.Open(s.URL + path)
	}
	p.Wait(text, 5*time.Second)
	time.Sleep(200 * time.Millisecond) // what comes after the answer
	kept("/")
	fails.Store(true)
	p.Call("Page.reload", nil, nil) // to open it shows the stale page of the browser's cache
	p.Wait(`document.body.innerText.includes("for a moment")`, 5*time.Second)
	time.Sleep(200 * time.Millisecond)
	kept("/")
	s.CloseClientConnections()
	s.Close()
	p.Open(s.URL + "/")
	p.Wait(text, 5*time.Second)
	p.Open(s.URL + "/posts/tea")
	p.Wait(`document.title == "Tea" && !document.body.innerText.includes("plant")`, 5*time.Second) // the program's page
}
