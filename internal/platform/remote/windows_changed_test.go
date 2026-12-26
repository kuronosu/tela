package remote

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// TestOnWindowsResize: OnWindows tells the new size of a window that was
// resized, which DevTools shows, once for each size.
func TestOnWindowsResize(t *testing.T) {
	sizes := make(chan platform.Size, 100)
	var host *Host // the host's UI thread
	p := newPair(t, HostOptions{OnWindows: func() {
		if host == nil {
			return
		}
		for _, w := range host.WindowInfos() {
			sizes <- w.Metrics.Size
		}
	}}, headless.Options{})
	p.ui(func() { host = p.host })
	a := p.dial("a").start()
	a.newWindow(platform.WindowOptions{Title: "sizes", Size: platform.Size{W: 300, H: 200}})
	a.configured()
	want := platform.Size{W: 640, H: 480}
	p.ui(func() {
		w := p.hb.Windows()[0]
		w.Resize(want)
		w.Resize(want)
	})
	for deadline := time.After(waitTimeout); ; {
		select {
		case got := <-sizes:
			if got != want {
				continue
			}
		case <-deadline:
			t.Fatal("OnWindows did not tell the new size")
		}
		break
	}
	p.settled(a)
	for len(sizes) > 0 {
		if got := <-sizes; got == want {
			t.Error("OnWindows was called again for the same size")
		}
	}
}
