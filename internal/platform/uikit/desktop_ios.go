//go:build cgobindings

package uikit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/network"
)

// desktop is what iOS has of the desktop's services. The UI thread is the main
// one, so they call UIKit themselves. The selectors and the signatures are those
// of the headers of iOS 14.5 to 18.0.
type desktop struct {
	platform.UnsupportedDesktop
	b *Backend
}

// SetStrings: see platform.Desktop. The words are for VoiceOver.
func (d desktop) SetStrings(words platform.Strings) { d.b.words = words }

var (
	_ platform.ShareDesktop   = desktop{}
	_ platform.AwakeDesktop   = desktop{}
	_ platform.NetworkDesktop = desktop{}
)

func application() objc.ID { return send(class("UIApplication"), "sharedApplication") }

// OpenURI: see platform.Desktop.
func (d desktop) OpenURI(_ platform.Window, uri string) error {
	if err := platform.CheckURI(uri); err != nil {
		return err
	}
	u := send(class("NSURL"), "URLWithString:", nsString(uri))
	if u == 0 {
		return fmt.Errorf("uikit: OpenURI: NSURL does not accept %q (percent-encode spaces and other characters outside RFC 3986)", uri)
	}
	send(application(), "openURL:options:completionHandler:", u, send(class("NSDictionary"), "dictionary"), objc.ID(0))
	return nil
}

// ---- Files ----

// document is the file that OpenPath shows, or the last one:
// UIDocumentInteractionController does not keep itself.
type document struct{ controller, delegate objc.ID }

func documentClass() (objc.ID, error) {
	return lateClass("TelaDocument", "UIDocumentInteractionControllerDelegate", []objc.MethodDef{
		{Cmd: sel("documentInteractionControllerViewControllerForPreview:"), Fn: func(objc.ID, objc.SEL, objc.ID) objc.ID {
			return app.controller
		}},
	})
}

// OpenPath: see platform.Desktop. iOS has no application for a kind of file: it
// shows the file over the app (Quick Look), whose button gives it to others, or
// for a kind it cannot show, the menu of those that take it.
func (d desktop) OpenPath(_ platform.Window, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("uikit: OpenPath(%q): %w", path, err)
	}
	if err := checkFile("OpenPath", abs); err != nil {
		return err
	}
	b := d.b
	if err := b.canPresent("OpenPath"); err != nil {
		return err
	}
	doc := &b.document
	if doc.delegate == 0 {
		c, err := documentClass()
		if err != nil {
			return fmt.Errorf("uikit: OpenPath: %w", err)
		}
		doc.delegate = send(c, "new")
	}
	send(doc.controller, "release")
	doc.controller = send(send(class("UIDocumentInteractionController"), "interactionControllerWithURL:", fileURL(abs)), "retain")
	send(doc.controller, "setDelegate:", doc.delegate)
	if objc.Send[bool](doc.controller, sel("presentPreviewAnimated:"), true) {
		return nil
	}
	at, _ := b.pointer()
	if objc.Send[bool](doc.controller, sel("presentOptionsMenuFromRect:inView:animated:"), at, b.view, true) {
		return nil
	}
	return fmt.Errorf("uikit: OpenPath(%q): iOS cannot show it, and no app takes it: %w", abs, platform.ErrUnsupported)
}

func fileURL(path string) objc.ID {
	return send(class("NSURL"), "fileURLWithPath:", nsString(path))
}

// checkFile returns an error unless path is a file.
func checkFile(what, path string) error {
	fi, err := os.Stat(path)
	switch {
	case err != nil:
		return fmt.Errorf("uikit: %s: %w", what, err)
	case !fi.Mode().IsRegular():
		return fmt.Errorf("uikit: %s: %q is not a file, and iOS opens and shares nothing else: %w", what, path, platform.ErrUnsupported)
	}
	return nil
}

// canPresent returns an error when the controller cannot show another one over
// the app: UIKit only writes so in the log.
func (b *Backend) canPresent(what string) error {
	if b.controller == 0 || !b.shown {
		return errors.New("uikit: " + what + ": the app is not on the screen")
	}
	if send(b.controller, "presentedViewController") != 0 {
		return errors.New("uikit: " + what + ": iOS is showing something else over the app")
	}
	return nil
}

// pointer is where the finger was last, as the rectangle a popover of an iPad
// points at, or the middle of the view, at which nothing should point.
func (b *Backend) pointer() (at cgRect, known bool) {
	if b.lastTouch != (cgPoint{}) {
		return cgRect{X: b.lastTouch.X, Y: b.lastTouch.Y, W: 1, H: 1}, true
	}
	r := objc.Send[cgRect](b.view, sel("bounds"))
	return cgRect{X: r.W / 2, Y: r.H / 2, W: 1, H: 1}, false
}

// ---- The screen ----

// KeepAwake: see platform.AwakeDesktop. iOS turns the screen off by itself only
// for an app that is in front, and keeps it on for one that says so.
func (d desktop) KeepAwake(on bool, _ string, _ func(error)) error {
	send(application(), "setIdleTimerDisabled:", on)
	return nil
}

// ---- The network ----

// networkWatch follows the network with nw_path_monitor (Network.framework), for
// as long as the program runs. It knows of the switch that takes the cellular
// data from an app, unlike SCNetworkReachability.
type networkWatch struct {
	network.State
	started bool
}

// Online: see platform.NetworkDesktop. The first question starts it, and is
// answered soon after, in the main queue.
func (d desktop) Online() bool {
	n := &d.b.network
	if !n.started {
		n.started = true
		if err := d.b.followNetwork(); err != nil {
			fmt.Println("uikit: the network is not followed:", err)
		}
	}
	return n.State.Online()
}

// WatchNetwork: see platform.NetworkDesktop.
func (d desktop) WatchNetwork(f func(online bool)) (stop func()) {
	d.Online()
	return d.b.network.Watch(f)
}

func (b *Backend) followNetwork() error {
	lib, err := purego.Dlopen(frameworks+"Network.framework/Network", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	var (
		create     func() uintptr
		setQueue   func(monitor, queue uintptr)
		setHandler func(monitor uintptr, handler objc.Block)
		start      func(monitor uintptr)
		status     func(path objc.ID) int32
	)
	for _, f := range []struct {
		name string
		fn   any
	}{
		{"nw_path_monitor_create", &create},
		{"nw_path_monitor_set_queue", &setQueue},
		{"nw_path_monitor_set_update_handler", &setHandler},
		{"nw_path_monitor_start", &start},
		{"nw_path_get_status", &status},
	} {
		p, err := purego.Dlsym(lib, f.name)
		if err != nil {
			return err
		}
		purego.RegisterFunc(f.fn, p)
	}
	monitor := create()
	if monitor == 0 {
		return errors.New("nw_path_monitor_create failed")
	}
	const unsatisfied = 2 // nw_path_status_t; 3 is a network that connects on demand
	handler := objc.NewBlock(func(_ objc.Block, path objc.ID) {
		online := status(path) != unsatisfied
		b.loop.Post(func() { b.network.Set(online) })
		b.signal()
	})
	setQueue(monitor, mainQueue)
	setHandler(monitor, handler)
	handler.Release()
	start(monitor)
	return nil
}
