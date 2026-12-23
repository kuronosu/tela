// Command files is the program files_live_test.go drives in a browser: its
// rows are 40 pixels high, and it writes what happens in the page's `state`.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall/js"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
)

func state(name, v string) { js.Global().Get("state").Set(name, v) }

func text(v any, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprintf("%s", v)
}

// tree lists a file or a folder: each file with its first bytes.
func tree(path string) string {
	var out []string
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		// The first and the last bytes: a large file is not read whole.
		head := make([]byte, min(st.Size(), 6))
		if _, err := io.ReadFull(f, head); err != nil {
			return err
		}
		tail := make([]byte, len(head))
		if _, err := f.ReadAt(tail, st.Size()-int64(len(tail))); err != nil {
			return err
		}
		rel, _ := filepath.Rel(filepath.Dir(path), p)
		out = append(out, fmt.Sprintf("%s %d %q %q", rel, st.Size(), head, tail))
		return nil
	})
	return text(strings.Join(out, " | "), err)
}

var opened, saved string

func app() tela.Node {
	theme, setTheme := desktop.UseSetting("theme", "light")
	state("theme", theme)
	row := func(name string, f func()) tela.Node {
		return Button(Key(name), Class("h-10 border border-slate-400"), OnClick(f), Text(name))
	}
	return Div(Class("flex h-full flex-col bg-white"),
		row("open", func() {
			state("open", "")
			err := desktop.OpenFiles(func(paths []string, err error) {
				var out []string
				for _, p := range paths {
					opened = p
					out = append(out, tree(p))
				}
				state("open", "got "+text(strings.Join(out, " | "), err))
			}, desktop.Filter("Text", "*.txt", "*.md"))
			if err != nil {
				state("open", text("", err))
			}
		}),
		row("folder", func() {
			_ = desktop.PickFolder(func(path string, err error) {
				state("folder", "got "+tree(path))
				state("inFolder", text("", os.WriteFile(filepath.Join(path, "new.txt"), nil, 0o600)))
			})
		}),
		row("save", func() {
			err := desktop.SaveFile(func(path string, err error) {
				saved = path
				state("save", text(filepath.Base(path), err))
			}, desktop.DefaultName("note.md"), desktop.Filter("Notes", "*.md"))
			if err != nil {
				state("save", text("", err))
			}
		}),
		row("write", func() {
			// As a careful editor does: another file, put in its place.
			tmp := saved + ".tmp"
			state("write", text("ok", errors.Join(os.WriteFile(tmp, []byte("# Saved"), 0o600), os.Rename(tmp, saved))))
		}),
		row("overwrite", func() { state("overwrite", text("ok", os.WriteFile(opened, []byte("changed"), 0o600))) }),
		row("theme", func() { setTheme.Set(map[string]string{"light": "dark", "dark": "light"}[theme]) }),
		row("fill", func() {
			dir, _ := desktop.DataDir()
			err := os.WriteFile(filepath.Join(dir, "big"), make([]byte, 3<<20), 0o600)
			state("fill", fmt.Sprint(errors.Is(err, fs.ErrExist), " ", text("ok", err)))
		}),
		row("crash", func() { panic("boom") }),
		Div(Class("flex-1 bg-sky-100"), Text("drop"),
			OnDragOver(func(e tela.DragEvent) {
				if e.DataTransfer.Has("Files") {
					e.PreventDefault()
				}
			}),
			OnDrop(func(e tela.DragEvent) {
				var out []string
				for _, p := range e.DataTransfer.Files() {
					out = append(out, tree(p))
				}
				state("drop", strings.Join(out, " | "))
			})),
	)
}

func main() {
	js.Global().Set("state", js.Global().Get("Object").New())
	desktop.SetAppID("dev.telaui.files")
	// Files of the app's own, before Tela starts.
	dir, err := desktop.DataDir()
	state("dir", text(dir, err))
	n := 0
	path := filepath.Join(dir, "visits")
	if b, err := os.ReadFile(path); err == nil {
		fmt.Sscan(string(b), &n)
	}
	state("visits", fmt.Sprint(n))
	state("wrote", text("ok", os.WriteFile(path, []byte(fmt.Sprint(n+1)), 0o600)))
	state("tmp", tree(os.TempDir()))
	_ = os.WriteFile(filepath.Join(os.TempDir(), "x"), []byte("x"), 0o600)
	log, err := desktop.LogDir()
	b, rerr := os.ReadFile(filepath.Join(log, "dev.telaui.files.log"))
	state("log", text(fmt.Sprint(strings.Count(string(b), "visited")), errors.Join(err, rerr)))
	desktop.Logger().Info("visited")
	desktop.OnCrash(func(c desktop.Crash) { state("crash", c.Report) })
	tela.Main(tela.App{Title: "Files", AppID: "dev.telaui.files", Root: tela.C(app)})
}
