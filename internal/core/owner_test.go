package core

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// An Owner knows its app, which window it is in or not, and posts to it.
func TestOwner(t *testing.T) {
	var o Owner
	b := headless.New(headless.Options{Size: platform.Size{W: 100, H: 100}})
	key := new(byte)
	h, err := NewHost(b, Options{
		AppID: "dev.telaui.test", Window: WindowSpec{Title: "Test"},
		Services: map[any]any{key: 42},
		Root:     Component(func() Node { o = CurrentOwner(); return nil }),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Tree().Unmount()
	if !o.Windowed() || o.Service(key) != 42 || o.Service("another") != nil {
		t.Errorf("windowed %v, services %v and %v", o.Windowed(), o.Service(key), o.Service("another"))
	}
	if name, id := o.App(); name != "Test" || id != "dev.telaui.test" {
		t.Errorf("App %q, %q", name, id)
	}
	stop := h.Tree().ReceivePosts()
	defer stop()
	if r, ok := RunningOwner(); !ok || r != o {
		t.Error("RunningOwner is another")
	}

	ran := false
	o.Post(func() { ran = true })
	done := o.Load("a file")
	if !h.Tree().AsyncInFlight() || !strings.Contains(strings.Join(h.Tree().AsyncRuns(), " "), "a file") {
		t.Errorf("the runs are %v", h.Tree().AsyncRuns())
	}
	done()
	if h.Tree().AsyncInFlight() {
		t.Error("the load did not end")
	}
	b.Drain(h)
	if !ran {
		t.Error("Post did not run")
	}
}

func TestOwnerWithoutAWindow(t *testing.T) {
	var o Owner
	tr := NewTree(Config{})
	tr.Mount(Component(func() Node { o = CurrentOwner(); return nil }))
	defer tr.Unmount()
	if name, id := o.App(); o.Windowed() || o.Service("x") != nil || name != "" || id != "" {
		t.Errorf("windowed %v, App %q %q", o.Windowed(), name, id)
	}
}

func TestOpenAsset(t *testing.T) {
	old := assets.fss
	defer func() { assets.fss = old }()
	assets.fss = nil
	if _, err := OpenAsset("a.ogg"); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "tela.Assets") {
		t.Errorf("without a file system: %v", err)
	}
	assets.fss = []fs.FS{fstest.MapFS{"b.ogg": {Data: []byte("1")}}, fstest.MapFS{"b.ogg": {Data: []byte("2")}, "c/d.ogg": {Data: []byte("3")}}}
	for name, want := range map[string]string{"b.ogg": "1", "c/d.ogg": "3", "/c/d.ogg": "3"} {
		f, err := OpenAsset(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if b, _ := io.ReadAll(f); string(b) != want {
			t.Errorf("%s is %q, want %q", name, b, want)
		}
		f.Close()
	}
	for name, want := range map[string]string{"a.ogg": "not in the registered", "../b.ogg": "relative"} {
		if f, err := OpenAsset(name); err == nil || f != nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, %v", name, f, err)
		}
	}
}

// The goroutines of an app's hooks, and Owner.Go's, carry the app in their
// context, and what is Shared in one app is not in another.
func TestOwnerInContext(t *testing.T) {
	if _, ok := OwnerOf(context.Background()); ok {
		t.Error("a plain context has an app")
	}
	key := new(byte)
	n := 0
	mount := func() (*Tree, Owner, chan Owner) {
		var o Owner
		got := make(chan Owner, 3)
		send := func(ctx context.Context) {
			c, _ := OwnerOf(ctx)
			got <- c
		}
		tr := NewTree(Config{})
		tr.Mount(Component(func() Node {
			o = CurrentOwner()
			UseGo(send, Once)
			UseAsync(func(ctx context.Context) (int, error) { send(ctx); return 0, nil }, Once)
			return nil
		}))
		t.Cleanup(tr.Unmount)
		tr.Frame()
		tr.FlushEffects()
		o.Go("a load", send)
		return tr, o, got
	}
	_, a, gotA := mount()
	_, b, gotB := mount()
	for range 3 {
		if o := <-gotA; o != a {
			t.Error("a context has another app than its own")
		}
		if o := <-gotB; o != b {
			t.Error("a context has another app than its own")
		}
	}
	make := func() any { n++; return n }
	if first, again := a.Shared(key, make), a.Shared(key, make); first != 1 || again != 1 || b.Shared(key, make) != 2 || a.Main() != a {
		t.Error("Shared is not one value per app")
	}
}

// Canceling Owner.Go ends its load at once, even when the function does not
// look at its context.
func TestOwnerGoCancel(t *testing.T) {
	var o Owner
	tr := NewTree(Config{})
	tr.Mount(Component(func() Node { o = CurrentOwner(); return nil }))
	defer tr.Unmount()
	hold, ended := make(chan struct{}), make(chan error, 1)
	cancel := o.Go("a load", func(ctx context.Context) { <-hold; ended <- ctx.Err() })
	if !tr.AsyncInFlight() {
		t.Error("no load in flight")
	}
	cancel()
	if tr.AsyncInFlight() {
		t.Error("the load goes on after cancel")
	}
	close(hold)
	if err := <-ended; err != context.Canceled {
		t.Errorf("the context ended with %v", err)
	}
	cancel() // again: nothing
}

// OnWindowState tells of the focus without a build.
func TestOwnerOnWindowState(t *testing.T) {
	var o Owner
	builds := 0
	b := headless.New(headless.Options{Size: platform.Size{W: 100, H: 100}})
	h, err := NewHost(b, Options{Root: Component(func() Node { builds++; o = CurrentOwner(); return nil })})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Tree().Unmount()
	b.Drain(h)
	win := b.Windows()[0]
	var got []bool
	stop := o.OnWindowState(func(s WindowState) {
		if len(got) == 0 || got[len(got)-1] != s.Focused {
			got = append(got, s.Focused)
		}
	})
	n := builds
	for _, on := range []bool{true, false, true} {
		win.SetFocused(on)
		b.Drain(h)
	}
	stop()
	win.SetFocused(false)
	b.Drain(h)
	if !slices.Equal(got, []bool{true, false, true}) || builds != n {
		t.Errorf("the focus was %v, with %d builds", got, builds-n)
	}
}
