package web

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.ShareDesktop = (*desktop)(nil)

// Share: see platform.ShareDesktop.
func (d *desktop) Share(s platform.Share, done func(bool, error)) error {
	if done == nil {
		panic("web: Share called with a nil callback")
	}
	if err := platform.CheckShare(s); err != nil {
		return err
	}
	nav := global.Get("navigator")
	if !nav.Get("share").Truthy() {
		return platform.ErrUnsupported
	}
	if noGesture() {
		return errors.New("web: the browser shows its share sheet only right after a click or a key press of the user's: call it in the handler")
	}
	data := props()
	for _, f := range [...][2]string{{"title", s.Title}, {"text", s.Text}, {"url", s.URL}} {
		if f[1] != "" {
			data.Set(f[0], f[1])
		}
	}
	if len(s.Files) > 0 {
		files := global.Get("Array").New()
		for _, p := range s.Files {
			b, err := os.ReadFile(p)
			if err != nil {
				return fmt.Errorf("web: Share: %w", err)
			}
			parts := global.Get("Array").New()
			parts.Call("push", fromBytes(b))
			files.Call("push", global.Get("File").New(parts, filepath.Base(p), props("type", mimeOf(p))))
		}
		data.Set("files", files)
	}
	if can := nav.Get("canShare"); can.Truthy() && !nav.Call("canShare", data).Bool() || !can.Truthy() && len(s.Files) > 0 {
		return fmt.Errorf("web: this browser does not share this: %w", platform.ErrUnsupported)
	}
	var p js.Value
	if err := try(func() { p = nav.Call("share", data) }); err != nil {
		return fmt.Errorf("web: Share: %w", err)
	}
	await(p, func(_ js.Value, err error) {
		shared := err == nil
		if e, ok := err.(js.Error); ok && e.Get("name").String() == "AbortError" {
			err = nil // the user canceled, or had nothing to share it with
		}
		d.b.loop.Post(func() { done(shared, err) })
		d.b.pump()
	})
	return nil
}
