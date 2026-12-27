package platform

import "time"

// Event is the sealed set of events a backend delivers to the [Handler].
// Only this package defines event types; new kinds (text input, IME
// composition, touch gestures) are added here as new types, so adding one
// never changes the Backend or Window interfaces.
//
// The window-scoped events are delivered with the Window they belong to.
// App-scoped events ([WakeEvent], [SettingsEvent], [NotificationEvent],
// [TrayEvent], [ShortcutEvent], [ShortcutStatusEvent], [LaunchEvent],
// [QuitRequestedEvent], [AppMenuEvent], [MediaSessionEvent]) are delivered with a nil Window.
type Event interface {
	isEvent()
}

// ConfigureEvent reports the window's logical size and scale. It is the
// first event every window receives, and it is delivered again whenever the
// size, the scale, or both change (a DPI change usually changes both at
// once, which is why there is no separate scale event).
//
// [Window.Metrics] changes only when a ConfigureEvent is delivered (its
// insets also with an [InsetsEvent]), so the handler always sees a consistent
// pair. After a ConfigureEvent the backend
// behaves as if [Window.RequestFrame] had been called: a [FrameEvent]
// follows (once the physical size is non-empty), and the next Present must
// be a full frame of size Metrics.Physical().
//
// An empty physical size means the window is not visible (for example
// minimized on Win32). No FrameEvents are delivered until it grows again;
// frame requests made meanwhile stay pending.
type ConfigureEvent struct {
	Metrics
}

// FrameEvent tells the app that now is a good time to draw the window: a
// requested frame is due (paced by the display's vsync / frame callbacks), or
// the OS needs new content after a ConfigureEvent.
//
// The app renders and calls [Window.Present], usually before returning. If
// nothing changed it may skip Present. Each FrameEvent consumes all frame
// requests made before it; to animate, call RequestFrame again while
// handling it (requestAnimationFrame style).
type FrameEvent struct {
	// Time is the frame clock: monotonic, never decreasing across the
	// FrameEvents of one backend, in the time base of [Backend.Now].
	// Animations advance with it. It is the best available estimate of
	// when the frame will be shown (vsync target where known, otherwise the
	// time the frame was dispatched).
	Time time.Duration

	// Refresh is the refresh interval of the output the window is on
	// (contract v18, ADR-317), so that an app that renders its own frames
	// can render at the display's pace: the next presentation after the
	// one Time estimates is at Time+Refresh. 0 means unknown: the OS does
	// not say, or the window is on no output (not shown yet, or off every
	// output). It is never negative, and a known one is from 100
	// microseconds to one second ([CheckFrameEvent]).
	//
	// On an output with a variable refresh rate it is the interval at the
	// rate of its mode, the highest it refreshes at: frames may be shown
	// farther apart. For a window on several outputs it is that of the
	// output showing most of the window; on Wayland, where a window does
	// not know how much of it each output shows, and between X11 outputs
	// that show as much (mirrored ones), that of the fastest.
	//
	// It may change from one FrameEvent to the next: the window moved to
	// another output, or the output's mode changed. No event announces
	// the change, and no frame is delivered for it. It describes the
	// display and promises no frames: FrameEvents follow RequestFrame,
	// and a backend's pacing may be slower or faster than the window's
	// output (X11's is a timer at this rate, 60 Hz when it is unknown;
	// Win32's the compositor's).
	Refresh time.Duration
}

// CloseRequestedEvent reports that the user asked to close the window (close
// button, Alt+F4, Cmd+W via the window menu, WM_DELETE_WINDOW). The window
// stays open until the app calls [Window.Close].
type CloseRequestedEvent struct{}

// FocusEvent reports that the window gained or lost keyboard focus
// (activation). A window receives KeyEvents only between a FocusEvent with
// Focused true and the next one with Focused false; see the package
// documentation ("Keyboard") for what happens to held keys.
type FocusEvent struct {
	Focused bool
}

// WakeEvent is delivered, with a nil Window, after [Backend.Wake]. Wakes
// coalesce: many Wake calls may yield a single WakeEvent, but every Wake
// call is followed by at least one WakeEvent delivered after that call
// started. Apps use it to drain queues filled by other goroutines (state
// setters, tela.Post).
type WakeEvent struct{}

// SettingsEvent is delivered, with a nil Window, when [SystemSettings]
// change (for example the user toggles dark mode).
type SettingsEvent struct {
	Settings SystemSettings
}

// PointerAction is what happened to a pointer in a [PointerEvent].
type PointerAction uint8

const (
	// PointerMove: the pointer moved. While any button is held the window
	// keeps receiving moves even outside its bounds (implicit capture).
	PointerMove PointerAction = iota
	// PointerEnter: the pointer entered the content area.
	PointerEnter
	// PointerLeave: the pointer left the content area. Pos is the last
	// known position.
	PointerLeave
	// PointerDown: Button was pressed.
	PointerDown
	// PointerUp: Button was released.
	PointerUp
	// PointerCancel: the OS took the pointer sequence away (touch cancel,
	// lost capture). Treat as an aborted press, not as a release.
	PointerCancel
)

var pointerActionNames = [...]string{"move", "enter", "leave", "down", "up", "cancel"}

func (a PointerAction) String() string {
	if int(a) < len(pointerActionNames) {
		return pointerActionNames[a]
	}
	return "PointerAction(invalid)"
}

// PointerKind is the device behind a pointer.
type PointerKind uint8

const (
	PointerMouse PointerKind = iota // mouse or touchpad cursor
	PointerTouch                    // finger on a touchscreen
	PointerPen                      // stylus
)

var pointerKindNames = [...]string{"mouse", "touch", "pen"}

func (k PointerKind) String() string {
	if int(k) < len(pointerKindNames) {
		return pointerKindNames[k]
	}
	return "PointerKind(invalid)"
}

// PointerID distinguishes simultaneous pointers (touch points). The mouse is
// always 0.
type PointerID uint32

// PointerButton is a pointer button. Backends report the logical button:
// primary is whatever the OS treats as primary (left-handed setups swap it).
type PointerButton uint8

const (
	ButtonNone      PointerButton = iota
	ButtonPrimary                 // left mouse button, touch contact, pen tip
	ButtonSecondary               // right mouse button, pen barrel button
	ButtonMiddle                  // middle (wheel) button
	ButtonBack                    // X1 / back
	ButtonForward                 // X2 / forward
)

// Buttons is the set of held pointer buttons, one bit per PointerButton.
type Buttons uint8

// Has reports whether b is held.
func (s Buttons) Has(b PointerButton) bool { return b != ButtonNone && s&b.Mask() != 0 }

// Mask returns the Buttons bit of b (0 for ButtonNone).
func (b PointerButton) Mask() Buttons {
	if b == ButtonNone {
		return 0
	}
	return 1 << (b - 1)
}

// Modifiers is the set of held keyboard modifiers at the time of an input
// event (for a [KeyEvent], after the event).
//
// Only the four shortcut modifiers are reported, like winit's
// ModifiersState. AltGr (ISO_Level3_Shift on Linux, the right Alt key that
// Windows reports as Ctrl+Alt) is not one of them: it selects characters,
// which KeyEvent.Key and Text already reflect, and a backend must not report
// it as ModCtrl or ModAlt (the Win32 backend drops the fake left Ctrl that
// Windows sends with AltGr, as winit does). Lock states (Caps Lock, Num
// Lock) are not modifiers either: they are not held, and including them
// would make every comparison like Mods == ModCtrl fail while Num Lock is
// on.
//
// Pointer and scroll events report it as well: the state of the keyboard
// of the same seat (on Wayland, from wl_keyboard.modifiers).
type Modifiers uint8

const (
	ModShift Modifiers = 1 << iota
	ModCtrl
	ModAlt
	ModSuper // Windows / Command / Super key
)

// PointerEvent is a pointer enter, leave, move, press, release or cancel.
type PointerEvent struct {
	Action PointerAction
	Kind   PointerKind
	ID     PointerID
	// Pos is in logical pixels relative to the content area's top-left.
	// It may lie outside the window while a button is held.
	Pos Point
	// Motion is how far the mouse moved since the event before, in a PointerMove
	// while the pointer is locked ([PointerLockWindow]); zero otherwise. It is
	// the mouse's own, without the system's acceleration, where the system
	// tells it: Windows' counts, X11's raw values and Wayland's unaccelerated
	// distance, one unit of which is about a logical pixel at a low speed.
	// Elsewhere it is the accelerated distance in logical pixels.
	Motion Point
	// Button is the button that changed, for PointerDown and PointerUp;
	// ButtonNone otherwise.
	Button PointerButton
	// Buttons is the set of buttons held after this event.
	Buttons Buttons
	Mods    Modifiers
	// Time is when the event happened, in the time base of [Backend.Now].
	Time time.Duration
}

// CaptionClickEvent reports a primary click in a [HitCaption] region that
// the OS took and that neither moved nor maximized the window: the press
// was released before the pointer left the drag threshold, and it was not
// the second click of a double click (contract v7, ADR-252). The press and
// its release were the OS's (they are not delivered as PointerEvents); the
// app hears of the click only to treat it as a press outside its open
// overlays, as the browser treats a click on the page's background. It is
// delivered at the release, at the pointer's position then (logical
// pixels, as PointerEvent.Pos). Every backend sends it (contract v10,
// ADR-257), each telling a click from a drag its own way (see "Custom
// title bars" in the package documentation).
type CaptionClickEvent struct {
	Pos  Point
	Time time.Duration
}

// ScrollEvent is a mouse wheel or touchpad scroll. With ModCtrl in Mods it is a
// zoom, by the wheel or by a pinch on the touchpad ([PinchScroll]).
//
// Signs follow the DOM WheelEvent: positive Y scrolls down (toward the end
// of the content), positive X scrolls right. Backends normalize the OS
// convention (Win32 WM_MOUSEWHEEL and X11 button 4 are "up = positive").
type ScrollEvent struct {
	Kind PointerKind
	// Pos is the pointer position in logical pixels.
	Pos Point
	// Delta is the precise scroll distance in logical pixels, as reported
	// by touchpads and high-resolution devices (Wayland axis value, macOS
	// scrollingDelta with hasPreciseScrollingDeltas). Zero when the OS only
	// reports wheel steps (Win32, X11 core buttons).
	Delta Point
	// Steps is the distance in wheel notches. High-resolution wheels report
	// fractions (Wayland axis_value120 / 120, Win32 WHEEL_DELTA / 120).
	// Zero for touchpads. When non-zero, the layers above convert it to a
	// distance (lines × line height) instead of trusting Delta, so a notch
	// scrolls the same amount on every platform.
	Steps Point
	// Phase marks the gesture boundaries of touchpad scrolling, which the
	// layers above need for kinetic scrolling (a fling after the fingers
	// lift, as GTK and browsers do): see [ScrollPhase].
	Phase ScrollPhase
	Mods  Modifiers
	// Time is when the event happened, in the time base of [Backend.Now].
	Time time.Duration
}

// ScrollPhase says where a [ScrollEvent] is in a scroll gesture.
//
// Only devices whose gestures have a reported end use the phases: a
// touchpad on Wayland (wl_pointer.axis_source finger, ended by
// wl_pointer.axis_stop when the fingers lift), on macOS (NSEvent.phase;
// the momentum events that follow are not delivered) and on X11 when its
// driver ends finger scrolling with a zero-delta XInput2 scroll event
// (xf86-input-libinput; ADR-232). Wheels, and devices whose gestures have
// no reported end (an X11 touchpad on the Synaptics driver, any touchpad
// under Xwayland, which does not tell it from a wheel), report
// ScrollPhaseNone, so the layers above never start a fling for them.
type ScrollPhase uint8

const (
	// ScrollPhaseNone is an event outside a gesture: wheel notches, or a
	// device or backend without gesture boundaries.
	ScrollPhaseNone ScrollPhase = iota
	// ScrollPhaseUpdate is an event of a touchpad gesture in progress
	// (fingers on the pad): more events follow, and a ScrollPhaseEnd
	// event ends the gesture.
	ScrollPhaseUpdate
	// ScrollPhaseEnd ends a gesture: the fingers left the touchpad. Delta
	// is usually zero (the stop marker alone); when the backend received
	// a last movement together with the stop, Delta carries it.
	ScrollPhaseEnd
)

var scrollPhaseNames = [...]string{"none", "update", "end"}

func (p ScrollPhase) String() string {
	if int(p) < len(scrollPhaseNames) {
		return scrollPhaseNames[p]
	}
	return "ScrollPhase(invalid)"
}

// WindowStateEvent reports a change of the window's [WindowState]:
// maximized, fullscreen, minimized (where the OS tells), client-side
// decorations, position (where the OS tells). [Window.State] changes only
// when one is delivered, like Metrics with ConfigureEvent.
//
// It is never delivered before the window's first ConfigureEvent. A window
// whose initial state is not the zero WindowState (created maximized or
// frameless, or at a known position) gets one right after its first
// ConfigureEvent. When one OS notification changes both the state and the
// size (maximizing), the WindowStateEvent is queued before the
// ConfigureEvent, so the FrameEvent that follows sees both; after the
// window's first ConfigureEvent, a coalesced state is delivered before a
// coalesced ConfigureEvent even if the size was queued first, so a size
// never arrives ahead of the state it belongs to. Bursts coalesce (a
// window dragged across the screen yields position updates at the loop's
// pace, not per OS message), and a change back to the delivered state
// before delivery yields nothing. ConfigureEvent semantics are unchanged:
// size and scale arrive only there.
type WindowStateEvent struct {
	State WindowState
}

// NotificationEventKind is what happened to a notification.
type NotificationEventKind uint8

const (
	// NotificationActivated: the user clicked the notification itself.
	NotificationActivated NotificationEventKind = iota
	// NotificationActionInvoked: the user clicked one of its actions
	// (NotificationEvent.Action).
	NotificationActionInvoked
	// NotificationClosed: the notification went away (dismissed by the
	// user, expired, or replaced) as reported by the OS. Not delivered
	// for CloseNotification, nor where the OS does not report it.
	NotificationClosed
)

var notificationEventNames = [...]string{"activated", "action", "closed"}

func (k NotificationEventKind) String() string {
	if int(k) < len(notificationEventNames) {
		return notificationEventNames[k]
	}
	return "NotificationEventKind(invalid)"
}

// NotificationEvent is delivered, with a nil Window, when the user
// interacts with a notification shown by [Desktop.Notify].
type NotificationEvent struct {
	ID   NotificationID
	Kind NotificationEventKind
	// Action is the NotificationAction.ID for NotificationActionInvoked.
	Action string
	// Earlier marks a click on a notification an earlier process of the
	// app showed (contract v15, ADR-297): Win32's toasts stay in the
	// Action Center after the app exits, and a click on one starts the app
	// through its COM activator, or reaches the running one. ID and Action
	// are that process's, so they name none of this process's
	// notifications; Kind is NotificationActivated or
	// NotificationActionInvoked. Only Win32 sends it, and only for a
	// notification without a link (Notification.Open), or whose process
	// still runs and reports the click itself; the others are a
	// LaunchEvent (contract v25, ADR-400).
	Earlier bool
}

// TrayEventKind is what happened to a tray icon.
type TrayEventKind uint8

const (
	// TrayActivated: the primary activation of the icon (a primary click;
	// some Linux hosts open the menu instead and never send it).
	TrayActivated TrayEventKind = iota
	// TrayMenuItem: the user chose the menu item TrayEvent.Item.
	TrayMenuItem
)

var trayEventNames = [...]string{"activated", "menu-item"}

func (k TrayEventKind) String() string {
	if int(k) < len(trayEventNames) {
		return trayEventNames[k]
	}
	return "TrayEventKind(invalid)"
}

// TrayEvent is delivered, with a nil Window, when the user activates a tray
// icon added with [Desktop.NewTray] or one of its menu items.
type TrayEvent struct {
	Tray TrayID
	Kind TrayEventKind
	// Item is the activated MenuItem's ID for TrayMenuItem. Only enabled
	// items without a submenu are reported.
	Item MenuItemID
}

// MenuEvent is delivered to a window when the user chooses an item of its
// menu bar ([Window.SetMenu]). Only enabled items without a submenu are
// reported.
type MenuEvent struct {
	Item MenuItemID
}

// AppMenuEvent is delivered, with a nil Window, when the user chooses an
// item of the app's menu bar ([Desktop.SetAppMenu]), its app items
// included. Only enabled items without a submenu are reported, and not
// the role items the backend carries out itself (see [MenuRole]). The
// app menu bar belongs to the app, not to a window: the layers above act
// on the focused window where the item needs one.
type AppMenuEvent struct {
	Item MenuItemID
}

// QuitRequestedEvent is delivered, with a nil Window, when the user or
// the OS asks the app to quit: on macOS Cmd+Q, the app menu's Quit, the
// Dock's Quit, a logout or a shutdown. Like [CloseRequestedEvent] it is a
// request: the app keeps running, and quitting is its own policy (it
// calls [Backend.Quit] when it is done; the layers above run
// tela.App.OnQuit, or send every window a close request). Only the Cocoa
// backend sends it; the other OSes have no such app-wide request (a
// Windows logout is a later task).
type QuitRequestedEvent struct{}

// AccessibilityEvent reports that an assistive technology (AT: a screen
// reader, a magnifier, voice control) started or stopped looking at the
// window through the backend's accessibility bridge (contract v5,
// ADR-246; "Accessibility" in the package documentation). While Active,
// the app sends the window's tree with [Window.SetAccessibility]: every
// node first, then the changes. Events alternate: the first one has Active
// true. Backends without a bridge never send it.
type AccessibilityEvent struct {
	Active bool
}

// AccessActionEvent is an assistive technology asking node Node of the
// window's accessibility tree to perform Action. Only the fields of the
// action are set: Value for AccessActionSetValue, DX and DY (logical
// pixels, positive toward the right and down) for AccessActionScrollBy,
// Selection for AccessActionSetSelection (Range on the root), Number for
// AccessActionSetNumber, and Selection with HasSelection for the cut, copy,
// paste and delete of a range instead of the field's selection. It arrives only while the
// window's bridge is active; the node may be gone by then (the app
// ignores it), and an action the node does not support does nothing.
type AccessActionEvent struct {
	Node      AccessID
	Action    AccessAction
	Value     string
	DX, DY    float32
	Selection AccessSelection
	Number    float64

	HasSelection bool // Selection says what a clipboard action acts on

	// Range is the text outside fields to select, its zero value none
	// (contract v33).
	Range AccessTextRange
}

func (AccessibilityEvent) isEvent()  {}
func (AccessActionEvent) isEvent()   {}
func (CaptionClickEvent) isEvent()   {}
func (ConfigureEvent) isEvent()      {}
func (DragEvent) isEvent()           {}
func (DragDoneEvent) isEvent()       {}
func (MenuEvent) isEvent()           {}
func (ShortcutEvent) isEvent()       {}
func (ShortcutStatusEvent) isEvent() {}
func (LaunchEvent) isEvent()         {}
func (AppMenuEvent) isEvent()        {}
func (QuitRequestedEvent) isEvent()  {}
func (MediaSessionEvent) isEvent()   {}
func (WindowStateEvent) isEvent()    {}
func (NotificationEvent) isEvent()   {}
func (TrayEvent) isEvent()           {}
func (FrameEvent) isEvent()          {}
func (CloseRequestedEvent) isEvent() {}
func (FocusEvent) isEvent()          {}
func (WakeEvent) isEvent()           {}
func (SettingsEvent) isEvent()       {}
func (PointerEvent) isEvent()        {}
func (PointerLockEvent) isEvent()    {}
func (ScrollEvent) isEvent()         {}
func (KeyEvent) isEvent()            {}
