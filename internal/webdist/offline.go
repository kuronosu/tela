package webdist

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/kuronosu/tela/internal/webshell"
)

// Offline use (ADR-365): a service worker that keeps one build of the site.

// WorkerName is the file of the service worker of a site, the same name in
// every build: a browser looks there for a new one.
const WorkerName = "tela-sw.js"

//go:embed sw.js
var workerJS string

//go:embed sw_off.js
var workerOffJS string

// asset is a file of a site whose name has its hash, as the worker knows it:
// its name and whether it has compressed copies.
type asset [2]any

// addWorker adds to pages the service worker of the site in dir: the one
// that keeps the build for s.Offline, and for a site that had one the one
// that removes it, which s.NoOffline asks for in any folder. assets are the
// files whose name has their hash, and whether each has the compressed copies
// exts, and p the program.
func (s Site) addWorker(dir string, p Program, assets map[string]bool, exts []string, pages map[string][]byte) error {
	if !s.Offline {
		if _, err := os.Stat(filepath.Join(dir, WorkerName)); err != nil && !s.NoOffline {
			return nil
		}
		js, err := configure(workerOffJS, nil)
		pages[WorkerName] = js
		return err
	}
	// The pages of an app with a server are the server's, made for who asks:
	// the worker keeps the program's page alone, under a name that the server
	// gives as it is.
	served := s.Served && len(s.Screens) == 0 && p.Name != ""
	shell := NotFoundName
	switch {
	case served:
		shell = webshell.OfflinePage
		b, err := s.page(p, nil)
		if err != nil {
			return err
		}
		pages[shell] = b
	case pages[NotFoundName] == nil:
		shell = PageName
	}
	var kept []string
	for name := range pages {
		if name != webshell.Name && !(served && (name == PageName || name == NotFoundName)) {
			kept = append(kept, name)
		}
	}
	slices.Sort(kept)

	version := sha256.New()
	add := func(name string, b []byte) {
		sum := sha256.Sum256(b)
		version.Write([]byte(name + "\x00"))
		version.Write(sum[:])
	}
	files := []asset{}
	for _, name := range slices.Sorted(maps.Keys(assets)) {
		add(name, nil) // the name says the content
		files = append(files, asset{name, assets[name]})
	}
	for _, name := range kept {
		add(name, pages[name])
	}
	copies := [][2]string{}
	for _, ext := range exts {
		copies = append(copies, [2]string{ext, formats[ext]})
	}
	js, err := configure(workerJS, map[string]any{
		"version": hex.EncodeToString(version.Sum(nil)[:8]), "hashed": files, "z": copies,
		"pages": kept, "shell": shell, "wasm": p.Name,
	})
	pages[WorkerName] = js
	return err
}
