//go:build linux

package wayland

import (
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
	"github.com/kuronosu/tela/internal/platform/wayland/wire"
)

// Explicit synchronization of the dmabuf frames, over
// wp_linux_drm_syncobj_v1 (ADR-447).
//
// wl_buffer.release says that the compositor will use a buffer no more, not
// that its GPU has finished the work it already has: without the implicit
// synchronization of a dmabuf's reservation object, which NVIDIA's driver
// lacks, drawing into the buffer then may show on screen half made. With
// this protocol a commit names a point of a timeline that the compositor
// moves when its GPU has finished with the buffer, and Busy reads that
// timeline instead of waiting for a release.
//
// Each buffer has a timeline, since a compositor may let buffers go in
// another order than they came. Point 1 is reached from the start and is
// the acquire point of every commit: what is presented is already drawn
// (platform.DmabufPresenter). The commits' release points follow it.
//
// While the surface has its wp_linux_drm_syncobj_surface_v1, every buffer
// attached needs its points, and a wl_shm one is not always taken, so the
// object is destroyed before such a commit (endSync) and made again at the
// next dmabuf.
//
// Where the compositor, the kernel's driver or the process' permissions
// lack something of it, buffers are released by wl_buffer.release.

// dmabufSync is the backend's side.
type dmabufSync struct {
	// name is the global's, 0 when the compositor has none, and wl it
	// bound, at the first buffer registered (ensureSync).
	name  uint32
	wl    *protocols.WpLinuxDrmSyncobjManagerV1
	dev   syncDevice
	tried bool
}

// bufferSync is a buffer's side: its timeline, the compositor's object of
// it, and the release point of the buffer's latest commit.
type bufferSync struct {
	timeline syncTimeline
	wl       *protocols.WpLinuxDrmSyncobjTimelineV1
	point    uint64
}

// ensureSync binds the global and opens the compositor's device, once. It
// reports whether buffers get timelines.
func (b *Backend) ensureSync(info *dmabufInfo) bool {
	s := &b.dmabuf.sync
	if !s.tried && s.name != 0 && info.hasDevice {
		s.tried = true
		if dev, err := openSyncDevice(info.major, info.minor); err == nil {
			s.dev = dev
			s.wl = protocols.WlRegistryBind[protocols.WpLinuxDrmSyncobjManagerV1](b.registry, s.name, 1)
		}
	}
	return s.wl != nil
}

// newBufferSync returns the timeline of a new buffer, nil without explicit
// synchronization.
func (b *Backend) newBufferSync(info *dmabufInfo) *bufferSync {
	if !b.ensureSync(info) {
		return nil
	}
	t, fd, err := b.dmabuf.sync.dev.newTimeline()
	if err != nil {
		return nil
	}
	defer wire.CloseFd(fd)
	return &bufferSync{timeline: t, wl: b.dmabuf.sync.wl.ImportTimeline(fd), point: 1}
}

func (s *bufferSync) destroy(connected bool) {
	if connected {
		s.wl.Destroy() // the points set stay the compositor's to signal
	}
	s.timeline.close()
}

// syncCommit gives the commit that follows, of buf, its points.
func (w *Window) syncCommit(buf *dmabufBuffer) {
	s := buf.sync
	if s == nil {
		w.endSync()
		return
	}
	if w.dmabuf.sync == nil {
		w.dmabuf.sync = w.b.dmabuf.sync.wl.GetSurface(w.surface)
	}
	s.point++
	w.dmabuf.sync.SetAcquirePoint(s.wl, 0, 1)
	w.dmabuf.sync.SetReleasePoint(s.wl, uint32(s.point>>32), uint32(s.point))
}

// endSync takes the surface back to implicit synchronization, before a
// commit of a buffer without points and before the surface goes.
func (w *Window) endSync() {
	if w.dmabuf.sync != nil {
		w.dmabuf.sync.Destroy()
		w.dmabuf.sync = nil
	}
}

// releaseSync closes the device, after the windows are closed.
func (b *Backend) releaseSync() {
	s := &b.dmabuf.sync
	if s.wl != nil && b.conn.Err() == nil {
		s.wl.Destroy()
	}
	s.wl = nil
	if s.dev != nil {
		s.dev.close()
		s.dev = nil
	}
}
