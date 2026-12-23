package core

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/text"
)

const webFonts = true

// addWebFonts registers the families the page has beside the program, after
// the app's.
func addWebFonts(c *text.Collection) {
	for _, f := range webFamilies {
		if files := webFiles(f.name, nil); files != nil {
			_ = c.AddSource(&text.FontSource{Family: f.name, Generics: f.generics, Scripts: f.scripts, Covers: f.covers, Remote: files})
		}
	}
}

// The files of the process, by URL: every role of a font shares them.
var webFilesMu sync.Mutex
var webFilesByURL = map[string]*text.RemoteFile{}

// webFiles returns the files at urls, or without any those the page has of
// family (window.telaFonts, internal/webdist's loader): nil when it has
// none.
func webFiles(family string, urls []string) []*text.RemoteFile {
	if len(urls) == 0 {
		fonts := js.Global().Get("telaFonts")
		if !fonts.Truthy() {
			return nil
		}
		list := fonts.Get("files").Get(family)
		if !list.Truthy() {
			return nil
		}
		for i := range list.Length() {
			urls = append(urls, list.Index(i).String())
		}
	}
	webFilesMu.Lock()
	defer webFilesMu.Unlock()
	var out []*text.RemoteFile
	for _, url := range urls {
		f := webFilesByURL[url]
		if f == nil {
			name := strings.ToLower(url[strings.LastIndexByte(url, '/')+1:])
			f = &text.RemoteFile{
				Italic: strings.Contains(name, "italic") || strings.Contains(name, "oblique"),
				Fetch:  func(done func([]byte, error)) { go func() { done(fetchFont(url)) }() },
			}
			webFilesByURL[url] = f
		}
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// fetchFont gets the file at url, trying again a few times: a font that is
// missing changes how the whole app looks.
func fetchFont(url string) (data []byte, err error) {
	for _, wait := range []time.Duration{0, time.Second, 5 * time.Second} {
		time.Sleep(wait)
		if data, err = fetchBytes(url); err == nil {
			return data, nil
		}
	}
	return nil, err
}

func fetchBytes(url string) ([]byte, error) {
	type answer struct {
		data []byte
		err  error
	}
	ch := make(chan answer, 1)
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			ch <- answer{err: errors.New("the host has no " + url)}
			return nil
		}
		b := js.Global().Get("Uint8Array").New(args[0])
		data := make([]byte, b.Length())
		js.CopyBytesToGo(data, b)
		ch <- answer{data: data}
		return nil
	})
	failed := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- answer{err: errors.New(url + ": " + js.Global().Get("String").Invoke(args[0]).String())}
		return nil
	})
	defer ok.Release()
	defer failed.Release()
	get := js.Global().Get("telaFonts")
	if !get.Truthy() {
		return nil, errors.New("the page has no loader of fonts")
	}
	get.Call("get", url).Call("then", ok, failed)
	a := <-ch
	return a.data, a.err
}
