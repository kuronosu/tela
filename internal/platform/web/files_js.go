package web

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

// The files of the user's: the dialogs, drops and pastes give the app paths
// under /files, which the page's file system (internal/webdist's files.js)
// reads from the browser's File objects as the app reads them, and gives
// back to the user when the app writes them.

// pageFiles is the page's file system, undefined for a program whose page has
// none.
func pageFiles() js.Value { return global.Get("telaFiles") }

// errGesture: a browser shows its dialogs only for an action of the user.
var errGesture = errors.New("web: the browser shows a file dialog only right after a click or a key press of the user's: call it in the handler")

func noGesture() bool {
	a := global.Get("navigator").Get("userActivation")
	return a.Truthy() && !a.Get("isActive").Bool()
}

// askFiles shows the browser's chooser of a file input. done gets its files,
// nil when the user canceled.
func (d *desktop) askFiles(done func(files js.Value), attrs ...string) error {
	if !pageFiles().Truthy() {
		return platform.ErrUnsupported
	}
	if noGesture() {
		return errGesture
	}
	in := element("input", "display", "none")
	in.Set("type", "file")
	for i := 0; i < len(attrs); i += 2 {
		in.Call("setAttribute", attrs[i], attrs[i+1])
	}
	// In the page: Safari sends no event to one that is not.
	document.Get("body").Call("appendChild", in)
	var ls listeners
	end := func(files js.Value) {
		ls.release()
		in.Call("remove")
		d.b.loop.Post(func() { done(files) })
		d.b.pump()
	}
	ls.on(in, "change", func(js.Value) { end(in.Get("files")) })
	ls.on(in, "cancel", func(js.Value) { end(undef) })
	return try(func() { in.Call("click") })
}

// mount gives the files paths and returns their folder. path is the name of
// each in it.
func mount(files []js.Value, path func(f js.Value) string) string {
	list := global.Get("Array").New()
	for _, f := range files {
		pair := global.Get("Array").New()
		pair.Call("push", path(f), f)
		list.Call("push", pair)
	}
	return pageFiles().Call("mount", list).String()
}

func fileName(f js.Value) string { return f.Get("name").String() }

// mountAll mounts a FileList and returns the paths of its files.
func mountAll(files js.Value) []string {
	if !pageFiles().Truthy() || !files.Truthy() || files.Length() == 0 {
		return nil
	}
	paths := make([]string, files.Length())
	list := make([]js.Value, files.Length())
	seen := map[string]int{}
	names := map[int]string{}
	for i := range list {
		list[i] = files.Index(i)
		// Two files of a drop or a paste may have one name.
		name := fileName(list[i])
		if n := seen[name]; n > 0 {
			ext := filepath.Ext(name)
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n+1, ext)
		}
		seen[fileName(list[i])]++
		names[i] = name
	}
	i := -1
	dir := mount(list, func(js.Value) string { i++; return names[i] })
	for i := range paths {
		paths[i] = dir + "/" + names[i]
	}
	return paths
}

// OpenFiles: see platform.Desktop. The dialog is the browser's own, and has
// no title or folder to start in.
func (d *desktop) OpenFiles(opts platform.FileDialogOptions, done func([]string, error)) error {
	if done == nil {
		panic("web: OpenFiles called with a nil callback")
	}
	platform.CheckFileDialogOptions("OpenFiles", opts)
	var attrs []string
	if opts.Multiple {
		attrs = append(attrs, "multiple", "")
	}
	if a := acceptList(opts.Filters); a != "" {
		attrs = append(attrs, "accept", a)
	}
	return d.askFiles(func(files js.Value) { done(mountAll(files), nil) }, attrs...)
}

// PickFolder: see platform.Desktop. The app can read the folder, not write
// in it.
func (d *desktop) PickFolder(opts platform.FileDialogOptions, done func(string, error)) error {
	if done == nil {
		panic("web: PickFolder called with a nil callback")
	}
	platform.CheckFileDialogOptions("PickFolder", opts)
	if !global.Get("Reflect").Call("has", element("input"), "webkitdirectory").Bool() {
		return platform.ErrUnsupported // iOS before 18.4
	}
	return d.askFiles(func(files js.Value) {
		if !files.Truthy() || files.Length() == 0 {
			done("", nil) // canceled, or empty: the browser tells no name then
			return
		}
		list := make([]js.Value, files.Length())
		for i := range list {
			list[i] = files.Index(i)
		}
		rel := func(f js.Value) string { return f.Get("webkitRelativePath").String() }
		name, _, _ := strings.Cut(rel(list[0]), "/")
		done(mount(list, rel)+"/"+name, nil)
	}, "webkitdirectory", "")
}

// SaveFile: see platform.Desktop. Where the browser has a dialog for it
// (Chromium), what the app writes at the path goes to the file the user
// chose, at every write; elsewhere each write is a download with the
// suggested name.
func (d *desktop) SaveFile(opts platform.FileDialogOptions, done func(string, error)) error {
	if done == nil {
		panic("web: SaveFile called with a nil callback")
	}
	platform.CheckFileDialogOptions("SaveFile", opts)
	fs := pageFiles()
	if !fs.Truthy() {
		return platform.ErrUnsupported
	}
	name := saveName(opts)
	answer := func(to any) {
		path := fs.Call("save", to).String()
		d.b.loop.Post(func() { done(path, nil) })
		d.b.pump()
	}
	if !global.Get("showSaveFilePicker").Truthy() {
		answer(name)
		return nil
	}
	if noGesture() {
		return errGesture
	}
	types := global.Get("Array").New()
	for _, f := range opts.Filters {
		if exts := extensions(f.Patterns); exts != nil {
			list := global.Get("Array").New()
			for _, e := range exts {
				list.Call("push", e)
			}
			types.Call("push", props("description", f.Name, "accept", props("application/octet-stream", list)))
		}
	}
	var p js.Value
	if err := try(func() { p = global.Call("showSaveFilePicker", props("suggestedName", name, "types", types)) }); err != nil {
		return fmt.Errorf("web: %w", err)
	}
	await(p, func(h js.Value, err error) {
		var e js.Error
		switch {
		case err == nil:
			answer(h)
		case errors.As(err, &e) && e.Value.Get("name").String() == "AbortError":
			d.b.loop.Post(func() { done("", nil) })
			d.b.pump()
		default:
			answer(name) // not here (a frame of another site): a download
		}
	})
	return nil
}

// OpenPath gives the user the file, as a download: the browser, or the
// system, opens it from there.
func (d *desktop) OpenPath(_ platform.Window, path string) error {
	fs := pageFiles()
	if !fs.Truthy() {
		return platform.ErrUnsupported
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if st, serr := os.Stat(path); serr == nil && st.IsDir() {
			return platform.ErrUnsupported
		}
		return err
	}
	fs.Call("send", filepath.Base(path), fromBytes(b))
	return nil
}

// dropState is a drag of the browser's over a window.
type dropState struct {
	on     bool
	effect platform.DropEffect
	want   []string
}

// SetDropEffect: see platform.Window.
func (w *Window) SetDropEffect(effect platform.DropEffect, types ...string) {
	platform.CheckSetDropEffect(effect, types)
	if w.drop.on {
		w.drop.effect, w.drop.want = effect, types
	}
}

// StartDrag: see platform.Window. The layers above drag inside the app.
func (w *Window) StartDrag(opts platform.DragOptions) error {
	platform.CheckDragOptions(opts)
	return platform.ErrUnsupported
}

// listenDrops follows what is dragged over the canvas ls listens to. A drag
// the app refuses is refused, and not left to the browser, which would open
// a dropped file in the place of the app.
func (w *Window) listenDrops(ls *listeners, canvas js.Value) {
	event := func(e js.Value, a platform.DragAction) platform.DragEvent {
		dt := e.Get("dataTransfer")
		types := dt.Get("types")
		dom := make([]string, types.Length())
		for i := range dom {
			dom[i] = types.Index(i).String()
		}
		return platform.DragEvent{Action: a, Pos: eventPoint(e, "offsetX", "offsetY"), Types: dragTypes(dom),
			Allowed: dropAllowed(dt.Get("effectAllowed").String()), Mods: eventMods(e), Time: w.b.eventTime(e)}
	}
	// answer pumps ev and tells the browser what the app says to it.
	answer := func(e js.Value, ev platform.DragEvent) {
		e.Call("preventDefault")
		w.b.loop.QueueDrag(w, ev)
		w.b.pump()
		effect := platform.DropNone
		if ev.Allowed.Has(w.drop.effect) {
			effect = w.drop.effect
		}
		e.Get("dataTransfer").Set("dropEffect", effect.String())
	}
	ls.on(canvas, "dragenter", func(e js.Value) {
		w.drop = dropState{on: true}
		answer(e, event(e, platform.DragEnter))
	})
	ls.on(canvas, "dragover", func(e js.Value) { answer(e, event(e, platform.DragOver)) })
	ls.on(canvas, "dragleave", func(e js.Value) {
		if w.drop.on {
			w.b.loop.QueueDrag(w, event(e, platform.DragLeave))
			w.b.loop.Post(func() { w.drop = dropState{} })
			w.b.pump()
		}
	})
	ls.on(canvas, "drop", func(e js.Value) {
		e.Call("preventDefault")
		ev := event(e, platform.DragDrop)
		want := platform.DropTypes(ev.Types, w.drop.want)
		dt := e.Get("dataTransfer")
		deliver := func(paths []string) {
			for _, t := range want {
				if t == platform.MIMEURIList && len(paths) > 0 {
					if d, err := platform.FileData(paths...); err == nil {
						ev.Data = append(ev.Data, d...)
					}
				}
			}
			w.b.loop.QueueDrag(w, ev)
			w.b.loop.Post(func() { w.drop = dropState{} })
			w.b.pump()
		}
		// The text is gone when this handler returns.
		for _, t := range want {
			if s := dt.Call("getData", domType(t)).String(); s != "" {
				ev.Data = append(ev.Data, platform.DataEntry{Type: t, Bytes: []byte(s)})
			}
		}
		files := dt.Get("files")
		if files.Length() == 0 || !pageFiles().Truthy() {
			deliver(nil)
			return
		}
		if !w.dropFolders(dt.Get("items"), deliver) {
			deliver(mountAll(files))
		}
	})
}

// dropFolders reads the folders of a drop, which takes a while, and gives
// done the paths; false without a folder.
func (w *Window) dropFolders(items js.Value, done func(paths []string)) bool {
	var entries []js.Value
	folder := false
	for i := range items.Length() {
		if it := items.Index(i); it.Get("kind").String() == "file" && it.Get("webkitGetAsEntry").Truthy() {
			if e := it.Call("webkitGetAsEntry"); e.Truthy() {
				entries = append(entries, e)
				folder = folder || e.Get("isDirectory").Bool()
			}
		}
	}
	if !folder {
		return false
	}
	var files []js.Value
	var paths []string // of the files, from the drop
	left := 1
	end := func() {
		if left--; left > 0 {
			return
		}
		i := -1
		dir := mount(files, func(js.Value) string { i++; return paths[i] })
		var top []string
		for _, e := range entries {
			top = append(top, dir+e.Get("fullPath").String())
		}
		done(top)
	}
	var walk func(e js.Value)
	// call runs a method that answers with one of two callbacks.
	call := func(o js.Value, method string, ok func(js.Value)) {
		left++
		var yes, no js.Func
		free := func() { yes.Release(); no.Release() }
		yes = js.FuncOf(func(_ js.Value, a []js.Value) any { free(); ok(a[0]); end(); return nil })
		no = js.FuncOf(func(js.Value, []js.Value) any { free(); end(); return nil })
		o.Call(method, yes, no)
	}
	walk = func(e js.Value) {
		if !e.Get("isDirectory").Bool() {
			call(e, "file", func(f js.Value) {
				files = append(files, f)
				paths = append(paths, strings.TrimPrefix(e.Get("fullPath").String(), "/"))
			})
			return
		}
		r := e.Call("createReader")
		var more func()
		more = func() { // it gives a hundred at a time
			call(r, "readEntries", func(list js.Value) {
				for i := range list.Length() {
					walk(list.Index(i))
				}
				if list.Length() > 0 {
					more()
				}
			})
		}
		more()
	}
	for _, e := range entries {
		walk(e)
	}
	end()
	return true
}
