//go:build cgobindings

package uikit

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/userfiles"
)

// The dialogs are the controllers of the Files app over the app
// (UIDocumentPickerViewController), and the photos when only images are asked
// for (PHPickerViewController, which needs no permission):
//
//   - What the user opens is a copy in a private folder (userfiles), with the
//     name of the document. An iPhone keeps its photos in HEIC, which become
//     JPEG unless the app asks for HEIC.
//   - SaveFile gives the path of the document itself. The app moves an empty
//     file to where the user says, since iOS exports files that exist, and iOS
//     lets it write there from then on, until the program ends. So an error of
//     the app's write is the true one. It may not write beside it, as programs
//     do that save to another file and rename it.
//
// The dialog stays there while the app is in the background.

// fileDialog is the one that has not answered.
type fileDialog struct {
	what   string
	picker objc.ID // the controller (+1)
	done   func(paths []string, err error)
}

func dialogClass() (objc.ID, error) {
	return lateClass("TelaDialog", "UIDocumentPickerDelegate", []objc.MethodDef{
		{Cmd: sel("documentPicker:didPickDocumentsAtURLs:"), Fn: func(_ objc.ID, _ objc.SEL, picker, urls objc.ID) {
			app.pickedDocuments(picker, array(urls))
		}},
		{Cmd: sel("documentPickerWasCancelled:"), Fn: func(_ objc.ID, _ objc.SEL, picker objc.ID) {
			app.endDialog(picker, nil, nil)
		}},
		{Cmd: sel("picker:didFinishPicking:"), Fn: func(_ objc.ID, _ objc.SEL, picker, results objc.ID) {
			send(picker, "dismissViewControllerAnimated:completion:", true, objc.ID(0))
			app.pickedPhotos(picker, array(results))
		}},
		// The user swiped the sheet away, which the photos do not tell.
		{Cmd: sel("presentationControllerDidDismiss:"), Fn: func(_ objc.ID, _ objc.SEL, presentation objc.ID) {
			app.endDialog(send(presentation, "presentedViewController"), nil, nil)
		}},
	})
}

// array returns the objects of an NSArray.
func array(a objc.ID) []objc.ID {
	out := make([]objc.ID, objc.Send[int](a, selCount))
	for i := range out {
		out[i] = a.Send(selObjectAtIndex, i)
	}
	return out
}

func nsArray(ids ...objc.ID) objc.ID {
	a := send(class("NSMutableArray"), "array")
	for _, id := range ids {
		send(a, "addObject:", id)
	}
	return a
}

// showDialog presents the controller that picker makes, with a reference.
func (b *Backend) showDialog(what string, done func([]string, error), picker func() (objc.ID, error)) error {
	if err := b.canPresent(what); err != nil {
		return err
	}
	if b.dialogs == 0 {
		c, err := dialogClass()
		if err != nil {
			return fmt.Errorf("uikit: %s: %w", what, err)
		}
		b.dialogs = send(c, "new")
	}
	p, err := picker()
	if err != nil {
		return fmt.Errorf("uikit: %s: %w", what, err)
	}
	if p == 0 {
		return fmt.Errorf("uikit: %s: iOS has no controller for it: %w", what, platform.ErrUnsupported)
	}
	b.endDialog(b.dialog.picker, nil, nil) // one that went away without a word
	b.dialog = fileDialog{what: what, picker: p, done: done}
	send(p, "setDelegate:", b.dialogs)
	send(send(p, "presentationController"), "setDelegate:", b.dialogs)
	send(b.controller, "presentViewController:animated:completion:", p, true, objc.ID(0))
	return nil
}

// endDialog answers the app, once the controller is gone: until then iOS shows
// no other, such as one that the answer asks for.
func (b *Backend) endDialog(picker objc.ID, paths []string, err error) {
	d := b.dialog
	if d.picker == 0 || d.picker != picker {
		return
	}
	b.dialog = fileDialog{}
	if err != nil {
		paths, err = nil, fmt.Errorf("uikit: %s: %w", d.what, err)
	}
	since := time.Now()
	var gone func()
	gone = func() {
		if send(b.controller, "presentedViewController") == picker && time.Since(since) < 2*time.Second {
			time.AfterFunc(50*time.Millisecond, func() { b.onMain(gone) })
			return
		}
		b.loop.Post(func() {
			send(picker, "release")
			d.done(paths, err)
		})
		b.signal()
	}
	b.onMain(gone)
}

// OpenFiles: see platform.Desktop. A dialog here has no title, and shows the
// types of all the filters together.
func (d desktop) OpenFiles(opts platform.FileDialogOptions, done func([]string, error)) error {
	_ = d.UnsupportedDesktop.OpenFiles(opts, done) // checks
	exts := userfiles.Types(opts.Filters)
	return d.b.showDialog("OpenFiles", done, func() (objc.ID, error) {
		if userfiles.Photos(exts) {
			if p := photoPicker(exts, opts.Multiple); p != 0 {
				return p, nil
			}
		}
		types := contentTypes(exts)
		if types == 0 {
			return 0, nil
		}
		p := send(send(class("UIDocumentPickerViewController"), "alloc"), "initForOpeningContentTypes:asCopy:", types, true)
		send(p, "setAllowsMultipleSelection:", opts.Multiple)
		send(p, "setShouldShowFileExtensions:", true)
		return p, nil
	})
}

// contentTypes returns the UTTypes of the extensions, or that of every file. An
// extension that no app declares has a type too, made for it.
func contentTypes(exts []string) objc.ID {
	_, _ = purego.Dlopen(frameworks+"UniformTypeIdentifiers.framework/UniformTypeIdentifiers", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	c := class("UTType")
	if c == 0 {
		return 0
	}
	var types []objc.ID
	for _, e := range exts {
		if t := send(c, "typeWithFilenameExtension:", nsString(e[1:])); t != 0 {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		types = append(types, send(c, "typeWithIdentifier:", nsString("public.data")))
	}
	return nsArray(types...)
}

// pickedDocuments has the copies that iOS made of what the user opens, or the
// place of what the user saves.
func (b *Backend) pickedDocuments(picker objc.ID, urls []objc.ID) {
	if b.dialog.picker != picker || picker == 0 {
		return
	}
	var paths []string
	var err error
	switch {
	case len(urls) == 0:
	case b.dialog.what == "SaveFile":
		var path string
		if path, err = b.follow(urls[0]); err == nil {
			paths = []string{path}
		}
	default:
		names := make([]string, len(urls))
		var dir string
		dir, err = b.copies.Folder()
		for i, u := range urls {
			path := goString(send(u, "path"))
			names[i] = filepath.Base(path)
			if err == nil {
				err = take(path, filepath.Join(dir, strconv.Itoa(i)))
			}
		}
		if err == nil {
			paths, err = userfiles.Rename(dir, names)
		}
	}
	b.endDialog(picker, paths, err)
}

// take moves a file that iOS gave the app.
func take(from, to string) error {
	if os.Rename(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// ---- Photos ----

// photoPicker returns the controller of the photos (+1), 0 without one.
func photoPicker(exts []string, multiple bool) objc.ID {
	_, _ = purego.Dlopen(frameworks+"PhotosUI.framework/PhotosUI", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	config := send(send(send(class("PHPickerConfiguration"), "alloc"), "init"), "autorelease")
	if config == 0 {
		return 0
	}
	const current, compatible = 1, 2 // PHPickerConfigurationAssetRepresentationMode
	mode := compatible
	if slices.Contains(exts, ".heic") {
		mode = current
	}
	send(config, "setPreferredAssetRepresentationMode:", mode)
	send(config, "setFilter:", send(class("PHPickerFilter"), "imagesFilter"))
	limit := 1
	if multiple {
		limit = 0 // none
	}
	send(config, "setSelectionLimit:", limit)
	return send(send(class("PHPickerViewController"), "alloc"), "initWithConfiguration:", config)
}

// pickedPhotos has a PHPickerResult for each photo, and waits for their files,
// which may come from iCloud.
func (b *Backend) pickedPhotos(picker objc.ID, results []objc.ID) {
	if b.dialog.picker != picker || picker == 0 {
		return
	}
	if len(results) == 0 {
		b.endDialog(picker, nil, nil)
		return
	}
	dir, err := b.copies.Folder()
	if err != nil {
		b.endDialog(picker, nil, err)
		return
	}
	names, left := make([]string, len(results)), len(results)
	came := func(i int, name string, cerr error) {
		names[i] = name
		err = errors.Join(err, cerr)
		if left--; left > 0 {
			return
		}
		var paths []string
		if err == nil {
			paths, err = userfiles.Rename(dir, names)
		}
		b.endDialog(picker, paths, err)
	}
	image := send(class("UTType"), "typeWithIdentifier:", nsString("public.image"))
	for i, r := range results {
		provider := send(r, "itemProvider")
		var kind objc.ID
		for _, id := range array(send(provider, "registeredTypeIdentifiers")) {
			if t := send(class("UTType"), "typeWithIdentifier:", id); t != 0 && objc.Send[bool](t, sel("conformsToType:"), image) {
				kind = id
				break
			}
		}
		if kind == 0 {
			came(i, "", errors.New("a photo is not an image"))
			continue
		}
		// It runs in another thread, and the file is gone after it.
		loaded := objc.NewBlock(func(_ objc.Block, url, nserr objc.ID) {
			var name string
			var err error
			if url == 0 {
				err = fmt.Errorf("a photo did not come: %s", goString(send(nserr, "localizedDescription")))
			} else {
				path := goString(send(url, "path"))
				name, err = filepath.Base(path), take(path, filepath.Join(dir, strconv.Itoa(i)))
			}
			b.onMain(func() { came(i, name, err) })
		})
		send(provider, "loadFileRepresentationForTypeIdentifier:completionHandler:", kind, loaded)
		loaded.Release() // the provider has its copy
	}
}

// ---- Saving ----

// SaveFile: see platform.Desktop, and above.
func (d desktop) SaveFile(opts platform.FileDialogOptions, done func(string, error)) error {
	_ = d.UnsupportedDesktop.SaveFile(opts, done) // checks
	return d.b.showDialog("SaveFile", func(paths []string, err error) {
		if len(paths) == 0 {
			done("", err)
			return
		}
		done(paths[0], err)
	}, func() (objc.ID, error) {
		dir, err := d.b.copies.Folder()
		if err != nil {
			return 0, err
		}
		path := filepath.Join(dir, userfiles.Name(userfiles.SaveName(opts)))
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			return 0, err
		}
		p := send(send(class("UIDocumentPickerViewController"), "alloc"), "initForExportingURLs:asCopy:", nsArray(fileURL(path)), false)
		send(p, "setShouldShowFileExtensions:", true)
		return p, nil
	})
}

// PickFolder: see platform.Desktop. As on Android, whose folders have no path.
func (d desktop) PickFolder(opts platform.FileDialogOptions, done func(string, error)) error {
	_ = d.UnsupportedDesktop.PickFolder(opts, done) // checks
	return fmt.Errorf("uikit: PickFolder: phones keep the folders of the user from the apps; use OpenFiles or SaveFile: %w", platform.ErrUnsupported)
}

// savedFiles are the documents of SaveFile. A cloud's app sends one that
// changed when it hears so from NSFileCoordinator, which the app's writes do
// not use: a kqueue tells of them, and then an empty coordinated write does.
type savedFiles struct {
	mu   sync.Mutex
	kq   int
	urls map[uint64]objc.ID // by descriptor, until the program ends
}

// writeRest is how long after the last change of a file it is taken as
// written: kqueue does not tell that it was closed.
const writeRest = 500 * time.Millisecond

// follow takes the document that the user made, and returns its path.
func (b *Backend) follow(url objc.ID) (string, error) {
	// false for one that needs no permission, in the app's own folder.
	scoped := objc.Send[bool](url, sel("startAccessingSecurityScopedResource"))
	path := goString(send(url, "path"))
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		if scoped {
			send(url, "stopAccessingSecurityScopedResource")
		}
		return "", err
	}
	f.Close()
	send(url, "retain") // for as long as the program may write
	if err := b.saved.add(path, url); err != nil {
		fmt.Println("uikit: SaveFile: the cloud of the document may not hear of the changes:", err)
	}
	return path, nil
}

func (s *savedFiles) add(path string, url objc.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.urls == nil {
		kq, err := unix.Kqueue()
		if err != nil {
			return err
		}
		unix.CloseOnExec(kq)
		s.kq, s.urls = kq, map[uint64]objc.ID{}
		go s.read()
	}
	const eventOnly = 0x8000 // O_EVTONLY
	fd, err := unix.Open(path, eventOnly|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	change := []unix.Kevent_t{{Ident: uint64(fd), Filter: unix.EVFILT_VNODE, Flags: unix.EV_ADD | unix.EV_CLEAR, Fflags: unix.NOTE_WRITE | unix.NOTE_EXTEND}}
	if _, err := unix.Kevent(s.kq, change, nil, nil); err != nil {
		unix.Close(fd)
		return err
	}
	s.urls[uint64(fd)] = url
	return nil
}

func (s *savedFiles) read() {
	changed := map[uint64]time.Time{}
	events := make([]unix.Kevent_t, 8)
	for {
		var wait *unix.Timespec
		if len(changed) > 0 {
			t := unix.NsecToTimespec(int64(writeRest))
			wait = &t
		}
		n, err := unix.Kevent(s.kq, nil, events, wait)
		if err != nil && err != unix.EINTR {
			fmt.Println("uikit: the documents of SaveFile are not followed:", err)
			return
		}
		for _, e := range events[:max(n, 0)] {
			changed[e.Ident] = time.Now()
		}
		for fd, at := range changed {
			if time.Since(at) >= writeRest {
				delete(changed, fd)
				s.mu.Lock()
				url := s.urls[fd]
				s.mu.Unlock()
				tellWritten(url)
			}
		}
	}
}

// wrote is the write of tellWritten: the app did it.
var wrote = sync.OnceValue(func() objc.Block { return objc.NewBlock(func(objc.Block, objc.ID) {}) })

func tellWritten(url objc.ID) {
	pooled(func() {
		c := send(send(send(class("NSFileCoordinator"), "alloc"), "initWithFilePresenter:", objc.ID(0)), "autorelease")
		send(c, "coordinateWritingItemAtURL:options:error:byAccessor:", url, uint(0), objc.ID(0), wrote())
	})
}
