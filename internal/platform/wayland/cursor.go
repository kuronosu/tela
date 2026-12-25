//go:build linux

package wayland

import (
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"strconv"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/xcursor"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// Cursors without wp_cursor_shape_manager_v1 (Mutter before GNOME 48): the
// image comes from the user's Xcursor theme (internal/xcursor) and is shown on a
// surface of the seat with wl_pointer.set_cursor.
//
//   - A cursor is read from disk the first time it is shown at a scale, and its
//     buffers are kept until the backend ends. They never change, so they are
//     attached again without waiting for their release, as libwayland-cursor's.
//   - The buffer scale is always an integer, the scale rounded up, and the
//     compositor makes the image smaller for a fractional one. Mutter before 48,
//     the reason for all of this, ignores the viewport of a cursor (GTK 4 does
//     not use one either, gdk_wayland_device_update_surface_cursor).
//   - The scale is the cursor surface's own, not the window's, which may be on
//     two outputs.

const (
	maxCursorSize = 256
	// minCursorDelay bounds how often an animated cursor wakes the loop.
	minCursorDelay = 10 * time.Millisecond
)

// cursorKey is what a loaded cursor depends on.
type cursorKey struct {
	c     platform.Cursor
	theme string
	size  int // logical
	scale int
}

// themeCursor is a cursor of the theme as the compositor has it.
type themeCursor []cursorFrame

type cursorFrame struct {
	buf   *protocols.WlBuffer
	size  image.Point // of the buffer
	scale int32       // of the buffer
	hot   image.Point // logical
	delay time.Duration
}

// cursorSurface is the surface of a seat's cursor.
type cursorSurface struct {
	wl          *protocols.WlSurface // nil until a cursor of the theme is shown
	preferred   int32                // wl_surface.preferred_buffer_scale; 0: not received
	outputs     []*output            // it is on
	bufferScale int32

	shown themeCursor // nil when hidden
	scale int         // shown was loaded for
	frame int
	next  time.Duration // when the next frame is due
}

// applyThemeCursor is applyCursor without cursor shapes. Without a theme the
// cursor is left alone, and is not hidden: nothing could bring it back.
func (s *seat) applyThemeCursor(c platform.Cursor, hide bool) {
	k := &s.cursor
	scale := s.cursorScale()
	if hide {
		if s.b.themeCursor(platform.CursorDefault, scale) != nil {
			s.pointer.SetCursor(s.enterSerial, nil, 0, 0)
			k.shown = nil
		}
		return
	}
	tc := s.b.themeCursor(c, scale)
	if tc == nil {
		return
	}
	if k.wl == nil {
		s.createCursorSurface()
	}
	k.shown, k.scale = tc, scale
	s.pointer.SetCursor(s.enterSerial, k.wl, int32(tc[0].hot.X), int32(tc[0].hot.Y))
	k.commit(0, s.b.Now())
}

func (s *seat) createCursorSurface() {
	k := &s.cursor
	k.wl, k.bufferScale = s.b.compositor.CreateSurface(), 1
	k.wl.SetEnterHandler(func(e protocols.WlSurfaceEnterEvent) {
		if o := s.b.outputFor(e.Output); o != nil && !slices.Contains(k.outputs, o) {
			k.outputs = append(k.outputs, o)
			s.cursorRescaled()
		}
	})
	k.wl.SetLeaveHandler(func(e protocols.WlSurfaceLeaveEvent) { s.cursorLeft(s.b.outputFor(e.Output)) })
	k.wl.SetPreferredBufferScaleHandler(func(e protocols.WlSurfacePreferredBufferScaleEvent) {
		k.preferred = max(1, e.Factor)
		s.cursorRescaled()
	})
}

// cursorLeft handles the cursor leaving an output, or its removal.
func (s *seat) cursorLeft(o *output) {
	k := &s.cursor
	if i := slices.Index(k.outputs, o); i >= 0 {
		k.outputs = slices.Delete(k.outputs, i, i+1)
		if len(k.outputs) > 0 { // else it is hidden or moving
			s.cursorRescaled()
		}
	}
}

// cursorScale is the scale for the cursor's images: the surface's, until the
// compositor told it the window's.
func (s *seat) cursorScale() int {
	if s.b.compositor.Version() < 3 {
		return 1 // no set_buffer_scale
	}
	current := 1.0
	if w := s.ptr.focus; w != nil {
		current = w.scale
	}
	return int(math.Ceil(scaleFor(0, s.cursor.preferred, s.cursor.outputs, current)))
}

// cursorRescaled shows the cursor again if its scale changed.
func (s *seat) cursorRescaled() {
	if k := &s.cursor; k.shown != nil && s.ptr.focus != nil && s.cursorScale() != k.scale {
		s.applyCursor(s.cursorFor(s.ptr.focus))
	}
}

// commit shows the frame i.
func (k *cursorSurface) commit(i int, now time.Duration) {
	f := k.shown[i]
	k.frame, k.next = i, now+f.delay
	if f.scale != k.bufferScale {
		k.wl.SetBufferScale(f.scale)
		k.bufferScale = f.scale
	}
	k.wl.Attach(f.buf, 0, 0)
	if k.wl.Version() >= 4 {
		k.wl.DamageBuffer(0, 0, int32(f.size.X), int32(f.size.Y))
	} else {
		k.wl.Damage(0, 0, int32(f.size.X)/f.scale, int32(f.size.Y)/f.scale)
	}
	k.wl.Commit()
}

func (k *cursorSurface) destroy() {
	if k.wl != nil {
		k.wl.Destroy()
	}
	*k = cursorSurface{}
}

// animated reports whether the seat shows a cursor with frames.
func (s *seat) animated() bool { return s.ptr.focus != nil && len(s.cursor.shown) > 1 }

// animateCursors shows the frames that are due.
func (b *Backend) animateCursors(now time.Duration) {
	for _, s := range b.seats {
		k := &s.cursor
		if !s.animated() || now < k.next {
			continue
		}
		i := (k.frame + 1) % len(k.shown)
		if hot := k.shown[i].hot; hot != k.shown[k.frame].hot {
			s.pointer.SetCursor(s.enterSerial, k.wl, int32(hot.X), int32(hot.Y))
		}
		k.commit(i, now)
	}
}

// cursorDeadline returns when the next frame of a cursor is due.
func (b *Backend) cursorDeadline() (at time.Duration, ok bool) {
	for _, s := range b.seats {
		if s.animated() && (!ok || s.cursor.next < at) {
			at, ok = s.cursor.next, true
		}
	}
	return at, ok
}

// cursorTheme returns the user's theme and logical size: the environment's,
// else what is known of the desktop's settings, which are not read for this.
func (b *Backend) cursorTheme() (theme string, size int) {
	if b.desktop != nil {
		theme, size = b.desktop.CursorTheme()
	}
	if t := os.Getenv("XCURSOR_THEME"); t != "" {
		theme = t
	}
	if n, err := strconv.Atoi(os.Getenv("XCURSOR_SIZE")); err == nil && n > 0 {
		size = n
	}
	if theme == "" {
		theme = xcursor.DefaultTheme
	}
	if size <= 0 {
		size = xcursor.DefaultSize
	}
	return theme, min(size, maxCursorSize)
}

// themeCursor returns c at the scale, or the default cursor if the theme does
// not have it; nil if it has neither. It reads the files once.
func (b *Backend) themeCursor(c platform.Cursor, scale int) themeCursor {
	theme, size := b.cursorTheme()
	key := cursorKey{c, theme, size, scale}
	tc, ok := b.cursors[key]
	if ok {
		return tc
	}
	if images, err := xcursor.Load(theme, xcursor.Names(c), size*scale); err == nil {
		tc, _ = b.newThemeCursor(images, size, scale)
	}
	if tc == nil && c != platform.CursorDefault {
		tc = b.themeCursor(platform.CursorDefault, scale)
	}
	if b.cursors == nil {
		b.cursors = map[cursorKey]themeCursor{}
	}
	b.cursors[key] = tc
	return tc
}

// newThemeCursor puts the images in buffers of one pool.
func (b *Backend) newThemeCursor(images []xcursor.Image, size, scale int) (themeCursor, error) {
	if !slices.ContainsFunc(images, func(img xcursor.Image) bool { return img.Delay > 0 }) {
		images = images[:1]
	}
	var data []byte
	offsets := make([]int, len(images))
	tc := make(themeCursor, len(images))
	for i, img := range images {
		tc[i] = placeCursor(img, size, scale)
		offsets[i] = len(data)
		stride := 4 * tc[i].size.X
		data = append(data, make([]byte, stride*tc[i].size.Y)...)
		for y := range img.Height {
			copy(data[offsets[i]+y*stride:], img.Pix[4*img.Width*y:][:4*img.Width])
		}
	}
	fd, err := shmFile(len(data))
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	for at := 0; at < len(data); {
		n, err := unix.Pwrite(fd, data[at:], int64(at))
		if err != nil {
			return nil, fmt.Errorf("wayland: cannot write a cursor's buffer: %w", err)
		}
		at += n
	}
	pool := b.shm.CreatePool(fd, int32(len(data)))
	for i := range tc {
		s := tc[i].size
		tc[i].buf = pool.CreateBuffer(int32(offsets[i]), int32(s.X), int32(s.Y), int32(4*s.X), protocols.WlShmFormatArgb8888)
	}
	pool.Destroy()
	return tc, nil
}

// placeCursor returns the frame of an image chosen for a cursor of a logical
// size at a scale, without its buffer. The theme may lack the size: the buffer
// scale is the one that shows what it has nearest to the logical size. The
// buffer is a multiple of it, which the protocol asks, with a transparent
// margin at the right and the bottom.
func placeCursor(img xcursor.Image, size, scale int) cursorFrame {
	n := min(max(1, int(math.Round(float64(img.Nominal)/float64(size)))), scale)
	up := func(v int) int { return (v + n - 1) / n * n }
	return cursorFrame{
		size:  image.Pt(up(img.Width), up(img.Height)),
		scale: int32(n),
		hot:   image.Pt(img.HotX/n, img.HotY/n),
		delay: max(img.Delay, minCursorDelay),
	}
}

// releaseCursors destroys the buffers. Two cursors may be the same one.
func (b *Backend) releaseCursors() {
	for _, tc := range b.cursors {
		for _, f := range tc {
			if !f.buf.Destroyed() {
				f.buf.Destroy()
			}
		}
	}
	b.cursors = nil
}
