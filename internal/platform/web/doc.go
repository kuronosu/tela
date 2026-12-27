// Package web is Tela's backend for a browser (GOOS=js, GOARCH=wasm;
// ADR-350). The app draws on a canvas; the DOM is used only for what a
// canvas cannot do: a hidden text field, which input methods, touch
// keyboards and password managers type into, and a hidden tree of ARIA
// elements for assistive technology. The files without a js suffix hold the
// logic that needs no browser, tested on the host.
//
// # The page
//
// The app fills one element of the page: the one with the ID "tela", or one
// made in the body that covers the viewport when the page has none. A page
// sets globalThis.telaOptions before it starts the program to choose
// another ({element: an element or its ID}), which lets a page hold
// several apps, to keep the app away from the address
// ({history: false}), and to choose what draws ({renderer: "cpu"}, or
// "gpu" also for a software GPU: core.EnvRenderer). The element's size is the main window's; an element
// without a height gets the viewport's. What it holds already, such as the
// screen rendered ahead as HTML, shows until the first frame takes its place.
//
// # Loop
//
// Run blocks its goroutine on a channel, and the browser's event loop runs
// while every goroutine waits. An event listener queues its event, wakes
// Run and waits until the loop has delivered it, drawn what is due and
// blocked again: all inside the browser's callback, so that
// preventDefault can depend on what the app did, and calls that need the
// user's gesture (opening a tab, the clipboard, the touch keyboard, going
// fullscreen) are made during it. A listener that the app's own calls
// trigger (moving the focus) only queues.
//
// Frames are paced by requestAnimationFrame: one is requested only while a
// window waits for a frame that is not due yet, so an idle page has no
// animation frame, no timer and no work. A page in a hidden tab gets no
// frames: its windows report WindowState.Suspended.
//
// # Canvas
//
// A window's canvas has exactly the device pixels its element covers
// (ResizeObserver's device-pixel-content-box; rounded from CSS pixels in
// Safari), and its scale is devicePixelRatio, which the page's zoom
// changes. When the app is the page, and the page has viewport-fit=cover, the
// window's insets are env(safe-area-inset-*), read with each size
// (insets_js.go). Present copies the damaged pixels once into the program's one
// staging array in JavaScript and puts them on the canvas (canvas_js.go).
//
// The GPU renderer draws on the canvas by itself, through a context of
// WebGPU ([platform.CanvasPresenter], core's gpuwin_js.go). A canvas has one
// kind of context for its life, so the window takes a new canvas when the
// presenter changes; the pointer's listeners and the cursor are on the
// element around it (Window.pad), which stays.
//
// # Input the app does not use
//
// The browser keeps what the app has no use for. After a key press, a wheel
// event or a side button of the mouse, the listener asks the handler
// ([InputReporter]) whether the app used it, and calls preventDefault only
// then: a shortcut is the app's when a handler called PreventDefault, a
// text field took it or it had a default action, and otherwise Ctrl+R, F5,
// F12, Ctrl+L, Ctrl+F or Alt+Left do what they do in every page. Keys
// the browser reserves (Ctrl+T, Ctrl+N, Ctrl+W) never reach the page. The
// wheel scrolls the page around the app when nothing in it scrolls that way.
// With Ctrl, which is also how a browser tells of a touchpad's pinch, nothing
// in the app scrolls and the browser zooms the page, unless an OnWheel handler
// calls PreventDefault (ADR-358). Tab past the app's last tab stop, and
// Shift+Tab before the first, go on with the page and the browser's own
// controls (WCAG 2.1.2, no keyboard trap). The context menu is suppressed over
// the canvas only.
//
// A finger scrolls the page as the wheel does, when the page scrolls at all
// (Window.sharePage). The browser reads touch-action when the finger is
// pressed, before it is known where it goes, so the element lets it scroll
// and the listener of touchmove prevents that for a finger the app has a use
// for ([InputReporter]), from its first move on: a list that comes to its end
// under a finger does not go on with the page, as in the browser. In a page
// that does not scroll, one finger is always the app's.
//
// Two fingers zoom the page, and the app's touch-action (ADR-358) may keep them
// from it: the listeners of touchstart and touchmove prevent it when it was
// pressed on an element that says so. The pointerdown comes before the
// touchstart, so the first touch is right too, without telling the browser
// where such elements are. A finger pressed while the page still glides from
// the last one cannot be kept: its events are not cancelable.
//
// Without a reporter, the listener keeps the keys without Ctrl, Alt or Meta
// but the function keys and Tab, every wheel event without Ctrl and every
// finger.
//
// # Pointer lock
//
// The browser's (pointerlock_js.go, ADR-404), with the window's own element as
// its target. It takes a click or a key of the last seconds. The browser ends
// it at Escape, which gives the app no key, and Chromium refuses another one
// for about a second after that. A page in a frame of another needs
// sandbox="allow-pointer-lock" when the frame has a sandbox.
//
// The motion is asked for without acceleration, and with it where the browser
// says that the system has no other. Its unit is the browser's own and is
// passed on: browsers do not agree on it, and a page cannot tell. Chromium's
// source has the mouse's counts without acceleration and, with it, logical
// pixels of the screen, whatever the zoom of the page. Firefox and Safari were
// not looked at.
//
// # Text
//
// While a text field has focus, the DOM focus is on a hidden input (a
// textarea for several lines) placed at the caret, which mirrors the text
// around it, so that touch keyboards correct and predict. A key press that
// has text goes to the app as a KeyEvent, as on every backend, and does not
// reach the element. What an input method, a touch keyboard, dictation, a
// password manager or the browser's menu writes in the element is found by
// comparing its text before and after (ime.go), and arrives as IMEEvents.
//
// # Clipboard
//
// Ctrl+V is not prevented when the app asks for the clipboard while it
// handles the key: the browser's paste event that follows carries the data
// and answers it, without the permission prompt of
// navigator.clipboard.read, which is what a paste from the app's own menu
// uses. The browser's own Copy, Cut and Paste commands reach the app as the
// keys they stand for.
//
// # Files
//
// Go's os package works over the page's file system (internal/webdist's
// files.js), which keeps the app's files in the browser. The dialogs and
// drops give paths of it (files_js.go): a file the user chose is read as the
// app reads it, and one the app writes goes to the user's disk, or is a
// download, when the app closes it. A folder can only be read. The dialogs
// need the user's gesture.
//
// # Drags
//
// Drags are the browser's (HTML's), over the app and out of it, and carry what
// setData takes: text. The app itself gets all of its data back, whatever its
// types. Those of a finger or a pen stay in the page. See drag_js.go.
//
// # Windows
//
// The main window is the element. The others float inside it, in a frame
// with a title bar, movable and resizable; a frameless one has no frame and
// moves by its caption regions. They cannot leave the page.
//
// # Accessibility
//
// See access.go for the tree and when it starts.
//
// # What a browser lacks
//
// Trays, global shortcuts, native menus, the trash, associations and start at
// login answer platform.ErrUnsupported. So do secrets: whatever a page can
// read, a script that gets into it can too, so a key kept there would only
// look safe; an app keeps them in its server. Print shows the browser's dialog, which does not say whether the
// user printed.
package web

import "github.com/kuronosu/tela/internal/platform"

// InputReporter is implemented by a platform.Handler that shares its page
// with the browser and with what is around the app (core.Host does).
type InputReporter interface {
	// InputUsed reports whether the app used the last key press, wheel
	// event or release of a side button it was given: the browser runs its
	// own action for the ones it did not.
	InputUsed() bool
	// TouchUsed reports whether the app has a use for a finger that was
	// pressed in w and is now d away; the page scrolls with the others.
	TouchUsed(w platform.Window, id platform.PointerID, d platform.Point) bool
	// TouchZooms reports whether the page may zoom with a finger that was
	// just pressed in w and another one.
	TouchZooms(w platform.Window, id platform.PointerID) bool
	// PressDrags reports whether the app may start a drag (StartDrag) with
	// the button of the mouse that was just pressed in w: the browser is left
	// that press, to carry the drag.
	PressDrags(w platform.Window) bool
	// FocusLeft says that the keyboard focus goes from w to another element
	// of the page, before the FocusEvent. Nothing in the window keeps the
	// focus to have it back, as it does when the browser itself loses it:
	// Tab comes in at the first or the last tab stop.
	FocusLeft(w platform.Window)
}
