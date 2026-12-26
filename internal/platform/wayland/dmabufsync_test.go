//go:build linux

package wayland

import (
	"errors"
	"image"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
)

// fakeSync is a kernel without a GPU: its timelines move when the test says.
type fakeSync struct {
	timelines []*fakeTimeline
	closed    bool
}

type fakeTimeline struct {
	at     uint64
	closed bool
}

func (s *fakeSync) newTimeline() (syncTimeline, int, error) {
	fd, err := unix.MemfdCreate("fake-timeline", unix.MFD_CLOEXEC)
	tl := &fakeTimeline{at: 1}
	s.timelines = append(s.timelines, tl)
	return tl, fd, err
}

func (s *fakeSync) close() { s.closed = true }

func (t *fakeTimeline) reached(point uint64) bool { return t.at >= point }
func (t *fakeTimeline) close()                    { t.closed = true }

// setSyncDevice makes openSyncDevice answer dev, or err.
func setSyncDevice(t *testing.T, dev syncDevice, err error) {
	old := openSyncDevice
	openSyncDevice = func(major, minor uint32) (syncDevice, error) {
		if major != 226 || minor != 128 {
			t.Errorf("the timelines are asked of the device %d:%d, want the compositor's, 226:128", major, minor)
		}
		return dev, err
	}
	t.Cleanup(func() { openSyncDevice = old })
}

var syncGlobal = fakeGlobal{iface: "wp_linux_drm_syncobj_manager_v1", version: 1}

// TestDmabufExplicitSync: each buffer has a timeline, each commit of one its
// points, and the release point, not wl_buffer.release, frees it.
func TestDmabufExplicitSync(t *testing.T) {
	dev := &fakeSync{}
	setSyncDevice(t, dev, nil)
	d := newFakeDmabuf(t)
	h := dmabufHarness(t, d, append(standardGlobals(1), syncGlobal))
	w := openWindow(t, h, platform.WindowOptions{}, 300, 200, 1)
	waitFor[platform.ConfigureEvent](h)
	if _, ok := feedback(h, w); !ok {
		t.Fatal("no feedback")
	}
	h.fc.quiet(30*time.Millisecond, "wp_linux_drm_syncobj_manager_v1.import_timeline")
	a, aID := register(t, h, d, w, xrgbTiled)
	b, _ := register(t, h, d, w, xrgbTiled)

	// present shows buf and returns what was sent, to the commit.
	present := func(buf platform.DmabufBuffer) []freq {
		t.Helper()
		h.ui(func() {
			if err := w.PresentDmabuf(buf, nil); err != nil {
				t.Errorf("PresentDmabuf: %v", err)
			}
		})
		return h.fc.until("wl_surface.commit")
	}
	// points checks the acquire and release points of a commit.
	points := func(reqs []freq, release uint32) (timeline uint32) {
		t.Helper()
		acq, i := find(reqs, "wp_linux_drm_syncobj_surface_v1.set_acquire_point")
		rel, j := find(reqs, "wp_linux_drm_syncobj_surface_v1.set_release_point")
		if i < 0 || j < 0 {
			t.Fatalf("a commit without its points: %v", names(reqs))
		}
		if acq.u(0) != rel.u(0) || acq.u(1) != 0 || acq.u(2) != 1 || rel.u(1) != 0 || rel.u(2) != release {
			t.Errorf("points = %v and %v, want 1 and %d of one timeline", acq, rel, release)
		}
		return rel.u(0)
	}
	busy := func(buf platform.DmabufBuffer) (busy bool) {
		h.ui(func() { busy = buf.Busy() })
		return busy
	}

	reqs := present(a)
	if get, i := find(reqs, "wp_linux_drm_syncobj_manager_v1.get_surface"); i < 0 || get.u(1) != h.fc.id("wl_surface") {
		t.Errorf("the first present sent %v, want get_surface of the window's", names(reqs))
	}
	first := points(reqs, 2)
	reqs = present(b)
	if _, i := find(reqs, "wp_linux_drm_syncobj_manager_v1.get_surface"); i >= 0 {
		t.Error("the second present asked for the surface's object again")
	}
	if second := points(reqs, 2); second == first {
		t.Error("two buffers share a timeline")
	}

	// The compositor lets a go before its GPU has finished with it.
	h.fc.send(aID, 0) // wl_buffer.release
	h.sync()
	if !busy(a) {
		t.Error("wl_buffer.release freed a buffer whose release point is not reached")
	}
	dev.timelines[0].at = 2
	if busy(a) || !busy(b) {
		t.Errorf("after a's release point: a busy %v, b busy %v", busy(a), busy(b))
	}
	points(present(a), 3)

	// A wl_shm buffer has no points: the surface's object goes before it.
	h.ui(func() {
		if err := w.Present(solid(w, 1, 2, 3), nil); err != nil {
			t.Errorf("Present: %v", err)
		}
	})
	reqs = h.fc.until("wl_surface.commit")
	if _, i := find(reqs, "wp_linux_drm_syncobj_surface_v1.destroy"); i < 0 {
		t.Errorf("a Present after a PresentDmabuf sent %v, want the surface's object destroyed", names(reqs))
	}
	dev.timelines[1].at = 2
	reqs = present(b)
	if _, i := find(reqs, "wp_linux_drm_syncobj_manager_v1.get_surface"); i < 0 {
		t.Errorf("a PresentDmabuf after a Present sent %v, want get_surface", names(reqs))
	}
	points(reqs, 3)

	h.ui(func() { b.Destroy() })
	h.fc.until("wp_linux_drm_syncobj_timeline_v1.destroy")
	if !dev.timelines[1].closed || dev.timelines[0].closed {
		t.Error("destroying a buffer must close its timeline, and no other")
	}
	h.ui(func() { w.Close() })
	got := names(h.fc.until("wl_surface.destroy"))
	if !slices.Contains(got, "wp_linux_drm_syncobj_surface_v1.destroy") {
		t.Errorf("close sent %v, want the surface's object destroyed before it", got)
	}
	h.fc.until("wp_linux_drm_syncobj_timeline_v1.destroy")
	h.ui(func() { h.b.release() })
	if !dev.timelines[0].closed || !dev.closed {
		t.Error("the end left a timeline or the device open")
	}
}

// TestDmabufWithoutTimelines: a device without timelines leaves the buffers
// to wl_buffer.release, and the global unbound.
func TestDmabufWithoutTimelines(t *testing.T) {
	setSyncDevice(t, nil, errors.New("no timelines"))
	d := newFakeDmabuf(t)
	h := dmabufHarness(t, d, append(standardGlobals(1), syncGlobal))
	w := openWindow(t, h, platform.WindowOptions{}, 300, 200, 1)
	waitFor[platform.ConfigureEvent](h)
	if _, ok := feedback(h, w); !ok {
		t.Fatal("no feedback")
	}
	a, id := register(t, h, d, w, xrgbTiled)
	h.ui(func() {
		if err := w.PresentDmabuf(a, []image.Rectangle{}); err != nil {
			t.Errorf("PresentDmabuf: %v", err)
		}
	})
	for _, r := range h.fc.until("wl_surface.commit") {
		if r.iface == "wp_linux_drm_syncobj_surface_v1" || r.iface == "wp_linux_drm_syncobj_manager_v1" {
			t.Errorf("the backend sent %v", r)
		}
	}
	h.fc.send(id, 0) // wl_buffer.release
	h.sync()
	h.ui(func() {
		if a.Busy() {
			t.Error("the buffer is busy after its release")
		}
	})
}
