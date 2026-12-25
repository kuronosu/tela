//go:build android && cgobindings

package android

import "C"

import (
	"math"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/androidcamera"
	"github.com/kuronosu/tela/internal/androidsound"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/android/appmain"
)

// What poll tells the Activity to do. Keep in step with Shim.java.
const (
	flagFrame      = 1 << iota // call vsync at the display's next frame
	flagShowKeys               // show the keyboard
	flagHideKeys               // hide it
	flagText                   // take the text field, which is not what the keyboard has
	flagFinish                 // the program ended
	flagWriteClip              // take the text for the clipboard
	flagReadClip               // answer with the clipboard
	flagClipTypes              // answer whether it has a text
	flagBars                   // take the colors under the system's bars
	flagLeave                  // go to the background: the app has nothing to go back to
	flagFocus                  // ask for the audio focus
	flagUnfocus                // give it back
	flagMicrophone             // ask for the permission to record
	flagAwake                  // take whether the screen stays on
	flagRequest                // take the requests: a link, a sheet to share
	flagNetwork                // tell whether there is a network, from now on
	flagMenu                   // take the edit menu
	flagAccess                 // take the events for TalkBack
	flagCamera                 // ask for the permission of the camera
)

// hostState is what the Activity and the backend share. An Activity can come
// before the backend, and a second one replace it: the process, and with it
// the program, lives on.
type hostState struct {
	once   sync.Once
	fd     int           // eventfd: Go has flags for the Activity
	notify chan struct{} // the Activity has work for Go (buffer 1)

	mu     sync.Mutex
	work   []func(*Backend)
	flags  int32
	look   platform.SystemSettings
	field  int32      // see Shim.field
	update textUpdate // the last one for the copy of the text field
	taken  int32      // the number of the last one it took
	clip   []uint16   // the text for the clipboard
	awake  bool       // the screen stays on
	wants  [][]uint16 // the requests (request in desktop.go)
	menu   [5]int32   // the edit menu: its platform.EditItems, 0 for none, and its area in pixels
	bars   [2]int32   // ARGB, what is under the bars at the top and at the bottom; 0 before the first frame

	surface surfaceState
	access  accessShared

	// Android's main thread only: the text on its way to Go, and to Java, and
	// the update taken last.
	in, out []uint16
	got     textUpdate
}

var host = func() *hostState {
	fd, err := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		panic("android: eventfd: " + err.Error())
	}
	return &hostState{fd: fd, notify: make(chan struct{}, 1), field: -1}
}()

// The drivers of the audio and of the camera work without the backend, through
// the Activity (ADR-397, ADR-391).
func init() {
	androidsound.Host(func(w androidsound.Want) {
		switch w {
		case androidsound.Focus:
			host.ask(flagFocus, flagUnfocus)
		case androidsound.Unfocus:
			host.ask(flagUnfocus, flagFocus)
		case androidsound.Microphone:
			host.ask(flagMicrophone, 0)
		}
	})
	androidcamera.Host(func() { host.ask(flagCamera, 0) })
}

// Java_dev_telaui_Shim_sound has an androidsound.Event.
//
//export Java_dev_telaui_Shim_sound
func Java_dev_telaui_Shim_sound(env, class unsafe.Pointer, event int32) {
	androidsound.Tell(androidsound.Event(event))
	switch androidsound.Event(event) {
	case androidsound.Hidden:
		androidcamera.Tell(androidcamera.Hidden, 0)
	case androidsound.Shown:
		androidcamera.Tell(androidcamera.Shown, 0)
	}
}

// Java_dev_telaui_Shim_camera has an androidcamera.Event and how the screen is
// turned.
//
//export Java_dev_telaui_Shim_camera
func Java_dev_telaui_Shim_camera(env, class unsafe.Pointer, event, turn int32) {
	androidcamera.Tell(androidcamera.Event(event), int(turn))
}

// post leaves f for the UI goroutine.
func (h *hostState) post(f func(*Backend)) {
	h.mu.Lock()
	h.work = append(h.work, f)
	h.mu.Unlock()
	h.signal()
}

func (h *hostState) signal() {
	select {
	case h.notify <- struct{}{}:
	default:
	}
}

func (h *hostState) take() []func(*Backend) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.work
	h.work = nil
	return w
}

// ask sets and clears flags, and has the Activity poll them.
func (h *hostState) ask(set, clear int32) {
	h.mu.Lock()
	h.flags = h.flags&^clear | set
	h.mu.Unlock()
	one := [8]byte{1}
	_, _ = unix.Write(h.fd, one[:])
}

// Android's main thread calls the functions below. env and class are JNI's,
// and only the surface needs them.

// What look has in Shim.start. Keep in step with Shim.java.
const (
	lookDark     = 1 << iota
	lookStill    // no animations
	lookContrast // high
)

// Java_dev_telaui_Shim_start has the settings of the system, and again when
// they change: its look and the size of its texts.
//
//export Java_dev_telaui_Shim_start
func Java_dev_telaui_Shim_start(env, class unsafe.Pointer, look int32, textScale float32) int32 {
	dark := look&lookDark != 0
	s := platform.SystemSettings{DarkMode: dark, LightMode: !dark, ReducedMotion: look&lookStill != 0,
		HighContrast: look&lookContrast != 0, Pointers: platform.PointersCoarse, TextScale: min(max(math.Round(float64(textScale)*1000)/1000, 0), platform.MaxTextScale)}
	host.mu.Lock()
	host.look = s
	host.mu.Unlock()
	host.once.Do(func() {
		go func() {
			runtime.LockOSThread()
			appmain.Main()
			host.ask(flagFinish, 0)
		}()
	})
	host.post(func(b *Backend) { b.setLook(s) })
	return int32(host.fd)
}

//export Java_dev_telaui_Shim_poll
func Java_dev_telaui_Shim_poll(env, class unsafe.Pointer) int32 {
	var n [8]byte
	_, _ = unix.Read(host.fd, n[:])
	host.mu.Lock()
	defer host.mu.Unlock()
	f := host.flags
	host.flags = 0
	return f
}

// Java_dev_telaui_Shim_barColor is the color of the window under the bar at
// the top, or the one at the bottom, 0 before the first frame.
//
//export Java_dev_telaui_Shim_barColor
func Java_dev_telaui_Shim_barColor(env, class unsafe.Pointer, bottom int32) int32 {
	host.mu.Lock()
	defer host.mu.Unlock()
	return host.bars[bottom&1]
}

// Java_dev_telaui_Shim_menu is a number of the edit menu: the commands, then
// the left, the top, the right and the bottom of what it is for.
//
//export Java_dev_telaui_Shim_menu
func Java_dev_telaui_Shim_menu(env, class unsafe.Pointer, what int32) int32 {
	host.mu.Lock()
	defer host.mu.Unlock()
	return host.menu[min(max(what, 0), 4)]
}

// Java_dev_telaui_Shim_menuChosen has a platform.EditItems, or 0 when the menu
// went away by itself.
//
//export Java_dev_telaui_Shim_menuChosen
func Java_dev_telaui_Shim_menuChosen(env, class unsafe.Pointer, item int32) {
	host.post(func(b *Backend) { b.menuChosen(platform.EditItems(item)) })
}

// Java_dev_telaui_Shim_insets has what the system's bars and the cutout
// cover of the window along its edges, and the keyboard at the bottom, in
// pixels.
//
//export Java_dev_telaui_Shim_insets
func Java_dev_telaui_Shim_insets(env, class unsafe.Pointer, left, top, right, bottom, keyboard int32) {
	host.post(func(b *Backend) {
		b.insetsChanged(covered{left: left, top: top, right: right, bottom: bottom, keyboard: keyboard})
	})
}

// Java_dev_telaui_Shim_field is the kind of the text field (inputField).
//
//export Java_dev_telaui_Shim_field
func Java_dev_telaui_Shim_field(env, class unsafe.Pointer) int32 {
	host.mu.Lock()
	defer host.mu.Unlock()
	return host.field
}

//export Java_dev_telaui_Shim_surface
func Java_dev_telaui_Shim_surface(env, class, surface unsafe.Pointer, w, h, dpi int32) {
	var win unsafe.Pointer
	if surface != nil {
		win = aWindowFromSurface(env, surface)
	}
	host.surface.set(win, w, h)
	host.post(func(b *Backend) { b.surfaceChanged(win != nil, int(w), int(h), float64(dpi)/160) })
}

//export Java_dev_telaui_Shim_vsync
func Java_dev_telaui_Shim_vsync(env, class unsafe.Pointer, periodNs int64) {
	host.post(func(b *Backend) { b.vsync(time.Duration(periodNs)) })
}

//export Java_dev_telaui_Shim_focus
func Java_dev_telaui_Shim_focus(env, class unsafe.Pointer, focused int32) {
	host.post(func(b *Backend) { b.focus(focused != 0) })
}

// Java_dev_telaui_Shim_touch has the position in pixels and the age of the
// event in milliseconds.
//
//export Java_dev_telaui_Shim_touch
func Java_dev_telaui_Shim_touch(env, class unsafe.Pointer, action, id int32, x, y float32, ageMs int32) {
	at := time.Now().Add(-time.Duration(ageMs) * time.Millisecond)
	host.post(func(b *Backend) { b.touch(platform.PointerAction(action), id, x, y, at) })
}

//export Java_dev_telaui_Shim_key
func Java_dev_telaui_Shim_key(env, class unsafe.Pointer, code, char, down, repeat, meta int32) int32 {
	ev, ok := keyEvent(code, char, down != 0, repeat != 0, meta)
	if ok {
		host.post(func(b *Backend) { b.key(ev) })
		return 1
	}
	return 0
}

//export Java_dev_telaui_Shim_back
func Java_dev_telaui_Shim_back(env, class unsafe.Pointer) {
	host.post((*Backend).goBack)
}

// Text comes and goes a few characters at a time: a string would need calls
// back into Java.

// Java_dev_telaui_Shim_units adds n units, at most 4, to the text of the
// function called next.
//
//export Java_dev_telaui_Shim_units
func Java_dev_telaui_Shim_units(env, class unsafe.Pointer, v int64, n int32) {
	host.in = unpack(host.in, uint64(v), n)
}

// Java_dev_telaui_Shim_unitsAt is the 4 units at i of the text of the
// function called last.
//
//export Java_dev_telaui_Shim_unitsAt
func Java_dev_telaui_Shim_unitsAt(env, class unsafe.Pointer, i int32) int64 {
	if i < 0 || int(i) >= len(host.out) {
		return 0
	}
	return int64(pack(host.out[i:]))
}

func (h *hostState) taken16() []uint16 {
	u := h.in
	h.in = nil
	return u
}

// Java_dev_telaui_Shim_edit is an edit of the keyboard (textEdit), after the
// units of what changed.
//
//export Java_dev_telaui_Shim_edit
func Java_dev_telaui_Shim_edit(env, class unsafe.Pointer, seq, taken, head, tail, anchor, cursor, markStart, markEnd int32) {
	e := textEdit{seq: seq, taken: taken, head: head, tail: tail, middle: host.taken16(),
		anchor: anchor, cursor: cursor, markStart: markStart, markEnd: markEnd}
	host.post(func(b *Backend) { b.editText(e) })
}

// What Shim.update tells of the update it took. Keep in step with Shim.java.
const (
	updateLength = iota
	updateAnchor
	updateCursor
	updateMarkStart
	updateMarkEnd
	updateRestart
)

// Java_dev_telaui_Shim_take takes the update of the text field for a copy
// whose last edit was seq, and returns its number, or 0 when Go does not know
// that edit yet: it will send another.
//
//export Java_dev_telaui_Shim_take
func Java_dev_telaui_Shim_take(env, class unsafe.Pointer, seq int32) int32 {
	host.mu.Lock()
	defer host.mu.Unlock()
	if host.update.seq != seq || host.update.id == host.taken {
		return 0
	}
	host.got = host.update
	host.taken, host.out = host.got.id, host.got.units
	return host.taken
}

// Java_dev_telaui_Shim_update is a number of the update taken last.
//
//export Java_dev_telaui_Shim_update
func Java_dev_telaui_Shim_update(env, class unsafe.Pointer, what int32) int32 {
	d := &host.got.doc
	at := func(o int) int32 { return int32(d.Unit(o)) }
	switch what {
	case updateLength:
		return int32(len(host.got.units))
	case updateAnchor:
		return at(d.Anchor)
	case updateCursor:
		return at(d.Cursor)
	case updateMarkStart:
		return at(d.MarkStart)
	case updateMarkEnd:
		return at(d.MarkEnd)
	case updateRestart:
		if host.got.restart {
			return 1
		}
	}
	return 0
}

// Java_dev_telaui_Shim_copied returns the length of the text for the
// clipboard.
//
//export Java_dev_telaui_Shim_copied
func Java_dev_telaui_Shim_copied(env, class unsafe.Pointer) int32 {
	host.mu.Lock()
	defer host.mu.Unlock()
	host.out = host.clip
	return int32(len(host.out))
}

// Java_dev_telaui_Shim_clip has what the clipboard holds (clipNothing and the
// others), after the units of its text.
//
//export Java_dev_telaui_Shim_clip
func Java_dev_telaui_Shim_clip(env, class unsafe.Pointer, kind int32) {
	text := host.taken16()
	host.post(func(b *Backend) { b.clip.answer(kind, text) })
}
