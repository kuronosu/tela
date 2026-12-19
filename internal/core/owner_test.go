package core

import (
	"errors"
	"io"
	"io/fs"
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
