//go:build android && cgobindings

package android

import "C"

import (
	"errors"
	"fmt"
	"path/filepath"
	"unicode/utf16"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// desktop is what Android has of the desktop's services. All of it is Java's
// (Services.java and its neighbors), so Go leaves a request for the Activity.
type desktop struct {
	platform.UnsupportedDesktop
	b *Backend
}

// SetStrings: see platform.Desktop. The words are for TalkBack.
func (d desktop) SetStrings(words platform.Strings) {
	host.access.Lock()
	defer host.access.Unlock()
	host.access.words = words
}

var (
	_ platform.ShareDesktop   = desktop{}
	_ platform.AwakeDesktop   = desktop{}
	_ platform.NetworkDesktop = desktop{}
	_ platform.Locator        = desktop{}
)

// sharing is the share sheet that has not answered.
type sharing struct {
	id   int32 // of the last one; an answer may come late
	done func(shared bool, err error)
}

func (h *hostState) request(r []uint16) {
	h.mu.Lock()
	h.wants = append(h.wants, r)
	h.mu.Unlock()
	h.ask(flagRequest, 0)
}

// OpenURI: see platform.Desktop. It is an ACTION_VIEW. That no app has the
// scheme is known later, and written in the log.
func (d desktop) OpenURI(_ platform.Window, uri string) error {
	if err := platform.CheckURI(uri); err != nil {
		return err
	}
	host.request(request("open", uri))
	return nil
}

// OpenPath: see platform.Desktop. Another app gets the file, to read, through
// the ContentProvider of the shim (Files.java). There is no file manager for the
// folders of an app.
func (d desktop) OpenPath(_ platform.Window, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("android: OpenPath(%q): %w", path, err)
	}
	if err := checkFile("OpenPath", abs); err != nil {
		return err
	}
	host.request(request("view", abs))
	return nil
}

// Share: see platform.ShareDesktop. Android tells which app the user chose, and
// not what became of it there.
func (d desktop) Share(s platform.Share, done func(shared bool, err error)) error {
	if done == nil {
		panic("android: Share called with a nil callback; pass a func(shared bool, err error)")
	}
	if err := platform.CheckShare(s); err != nil {
		return err
	}
	p := &d.b.share
	r, err := shareRequest(p.id+1, s)
	if err != nil {
		return err
	}
	d.b.shareEnded(p.id, false, nil) // the new sheet takes its place
	p.id, p.done = p.id+1, done
	host.request(r)
	return nil
}

func (b *Backend) shareEnded(id int32, shared bool, err error) {
	if done := b.share.done; done != nil && id == b.share.id {
		b.share.done = nil
		b.loop.Post(func() { done(shared, err) })
	}
}

// KeepAwake: see platform.AwakeDesktop. It is a flag of the Activity's window,
// so it counts while the app is on the screen.
func (d desktop) KeepAwake(on bool, _ string, _ func(error)) error {
	host.mu.Lock()
	host.awake = on
	host.mu.Unlock()
	host.ask(flagAwake, 0)
	return nil
}

// Online: see platform.NetworkDesktop. The first question has the Activity
// follow the network, for as long as the process lives.
func (d desktop) Online() bool {
	if !d.b.follows {
		d.b.follows = true
		host.ask(flagNetwork, 0)
	}
	return d.b.network.Online()
}

// WatchNetwork: see platform.NetworkDesktop.
func (d desktop) WatchNetwork(f func(online bool)) (stop func()) {
	d.Online()
	return d.b.network.Watch(f)
}

// Java_dev_telaui_Shim_awake is whether the screen stays on.
//
//export Java_dev_telaui_Shim_awake
func Java_dev_telaui_Shim_awake(env, class unsafe.Pointer) int32 {
	host.mu.Lock()
	defer host.mu.Unlock()
	if host.awake {
		return 1
	}
	return 0
}

// Java_dev_telaui_Shim_request takes the next request and returns its length,
// or 0 when there is none.
//
//export Java_dev_telaui_Shim_request
func Java_dev_telaui_Shim_request(env, class unsafe.Pointer) int32 {
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.wants) == 0 {
		return 0
	}
	host.out, host.wants = host.wants[0], host.wants[1:]
	return int32(len(host.out))
}

// How a share sheet ended. Keep in step with Share.java.
const (
	shareCanceled = iota
	shareChosen
	shareFailed // the units before are why
)

// Java_dev_telaui_Shim_shared is the end of the share sheet id.
//
//export Java_dev_telaui_Shim_shared
func Java_dev_telaui_Shim_shared(env, class unsafe.Pointer, id, how int32) {
	why := host.taken16()
	host.post(func(b *Backend) {
		var err error
		if how == shareFailed {
			err = errors.New("android: Share: " + string(utf16.Decode(why)))
		}
		b.shareEnded(id, how == shareChosen, err)
	})
}

//export Java_dev_telaui_Shim_network
func Java_dev_telaui_Shim_network(env, class unsafe.Pointer, online int32) {
	host.post(func(b *Backend) { b.loop.Post(func() { b.network.Set(online != 0) }) })
}
