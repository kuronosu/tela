//go:build linux

package pulse

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/watch"
)

// Await calls appeared, on a goroutine of its own, when something happens to
// the socket of a sound server that is there: one that starts makes it. Until
// then it costs nothing, a watch of the folders where the sockets go or, while
// those do not exist, of the ones that they go in. A server on another computer
// is not waited for. A server that starts before Await returns may not be told:
// look for it after.
func Await(appeared func()) (stop func()) {
	var sockets []string
	for _, a := range servers() {
		if a.network == "unix" && filepath.IsAbs(a.addr) {
			sockets = append(sockets, filepath.Clean(a.addr))
		}
	}
	if len(sockets) == 0 {
		return func() {}
	}
	w, err := watch.New(watch.Options{Flat: true, Filter: func(path string, _ bool) bool {
		return slices.ContainsFunc(sockets, func(s string) bool {
			return s == path || strings.HasPrefix(s, path+"/")
		})
	}})
	if err != nil {
		return func() {}
	}
	if !w.Native() { // it would wake the app every moment
		w.Close()
		return func() {}
	}
	follow := func() {
		for {
			roots := folders(sockets)
			_ = w.SetRoots(nil) // a folder may be another one of the same name
			if w.SetRoots(roots) != nil || slices.Equal(roots, folders(sockets)) {
				return
			}
		}
	}
	follow()
	go func() {
		for range w.Events() {
			follow()
			if slices.ContainsFunc(sockets, exists) {
				appeared()
			}
		}
	}()
	return func() { w.Close() }
}

// folders returns the folder of each socket, or the nearest one above it that
// exists.
func folders(sockets []string) []string {
	var out []string
	for _, s := range sockets {
		dir := filepath.Dir(s)
		for !exists(dir) && dir != filepath.Dir(dir) {
			dir = filepath.Dir(dir)
		}
		out = append(out, dir)
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
