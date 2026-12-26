//go:build linux

// Package x11 is the X11 platform backend, the Linux fallback when no
// Wayland compositor is available. It speaks the X11 protocol through a
// vendored copy of github.com/jezek/xgb (pure Go; internal/xgb, with its
// core, xproto and bigreq packages, ADR-025) and implements the platform
// contract documented in package platform. The vendored reader is patched
// to read GenericEvents whole and to deliver the events and errors it
// cannot decode (XInput2, XKB, Present) raw instead of dropping them, and
// the connection to pass file descriptors with requests and replies
// (DRI3; xgb's fd.go); the XInput2, XKB, XFixes, DRI3, Present and RENDER
// requests this package needs are encoded by hand (ext.go, xi2.go,
// xkbext.go, xfixes.go, dri3.go, render.go).
//
// # Input
//
// Pointer: XInput2 2.1 or later when the server has it (xi2.go: motion,
// buttons, enter/leave of the master pointers, and smooth scrolling from
// scroll valuators: Delta for touchpads, fractional Steps for wheels; and
// with 2.4 a touchpad's pinch, as the wheel with Ctrl),
// the core pointer events otherwise. Both go through the same helpers
// (events.go), including the implicit-grab rules for leave.
//
// Cursors (cursor.go) are those of the user's Xcursor theme, animated ones too,
// at the size of XCURSOR_SIZE, XSETTINGS or the resources, and change with
// them; the core cursor font's where there is no theme or no RENDER extension.
//
// Fingers (touch.go): the touch events of XInput2 2.2 or later, as the
// contract's "Touch screens" says. Without them a finger is the mouse that
// the server makes of it. SystemSettings.Pointers comes from the server's list of
// devices (pointers.go).
//
// The lock of the pointer (pointerlock.go) is a grab with an invisible cursor
// and a pointer kept near the middle of the window; its motion comes from
// XInput2's raw events, or from the positions without XInput2.
//
// Keyboard (keyboard.go): core KeyPress/KeyRelease translated with a
// keymap built from the core keyboard mapping (xkb.NewCoreKeymap) and the
// same internal/xkb lookups, Compose and keyboard.Held as the Wayland
// backend, so KeyEvents follow the same contract. The XKB extension
// (xkbext.go) is used for state only: detectable auto-repeat, the group
// in core event states, StateNotify for the modifiers after a key, and
// MapNotify/NewKeyboardNotify to rebuild the keymap. Pointer and scroll
// Mods come from the real modifier mapping (Alt and Super are where their
// keys are bound; AltGr is never Alt).
//
// # Input methods
//
// ime.go is an XIM client (ADR-231) for the input method XMODIFIERS names
// ("@im=fcitx"; none means no input method). It is asynchronous: the
// protocol's messages are read by the loop like other events and nothing
// waits for a reply. Its wire format and the COMPOUND_TEXT decoding are
// the package internal/xim. While a window's text field (a non-password
// TextInputState) has the keyboard focus, its input context has the XIM
// focus and keys go to the server, which consumes them or sends them back
// to the keyboard above; commits and preedit updates become IMEEvents
// (one per read), the focus IMESessionEvents. A server that starts later
// or restarts is picked up from XIM_SERVERS; one that quits ends the
// sessions and keys go to the keyboard again.
//
// # Window control
//
// windowctl.go implements the phase 12 requests (ADR-178, ADR-179) with
// ICCCM and EWMH:
//
//   - A withdrawn window (not mapped yet, or hidden with SetVisible) is
//     not managed, so requests only update the wanted state, which is
//     written right before every MapWindow: _NET_WM_STATE (maximized,
//     fullscreen, above, modal), WM_HINTS initial state (Iconic after a
//     Minimize), the position (WM_NORMAL_HINTS USPosition and the
//     window's own x, y). The window manager removes _NET_WM_STATE when it
//     withdraws a window, so hide/show keeps the state this way, as GTK
//     does. Hiding is UnmapWindow plus the synthetic UnmapNotify of ICCCM
//     4.1.4.
//   - A managed window gets client messages to the root window:
//     _NET_WM_STATE add/remove (source indication 1), WM_CHANGE_STATE
//     IconicState for Minimize, _NET_ACTIVE_WINDOW with the X time of the
//     latest key or button press and the app's focused window. An
//     iconified window comes back by MapWindow (ICCCM), which Activate,
//     SetMaximized and SetFullscreen do. Requests equal to the wanted
//     state, which follows what the window manager reports, are free.
//   - State is read back at every PropertyNotify of _NET_WM_STATE (only
//     when _NET_SUPPORTED lists it: maximized needs both MAXIMIZED_VERT
//     and _HORZ, as in GTK; fullscreen; HIDDEN is minimized) and WM_STATE
//     (Iconic is minimized), and queued with internal/loop UpdateState.
//     Minimized or unmapped windows get no frames.
//   - Positions are the content area's root coordinates. WM_NORMAL_HINTS
//     always has StaticGravity, so positions given to the window manager
//     are the client window's. They are reported from ConfigureNotify
//     while the parent is the root, and with one TranslateCoordinates per
//     batch once a reparenting window manager put the window in a frame
//     (xgb drops the SendEvent bit, so synthetic events cannot be told
//     apart; GTK translates the same way).
//   - WindowOptions.Position is checked against the monitors present at
//     the first map (screens.go): RandR 1.5 RRGetMonitors on a hand-written
//     request (active monitors, the primary first; the root window's
//     geometry without RandR 1.5), cut to mutter's per-monitor
//     _GTK_WORKAREAS_D<desktop> when _NET_SUPPORTED lists _GTK_WORKAREAS,
//     else with the primary one cut to _NET_WORKAREA of the current
//     desktop as GTK 3 does (the property is one rectangle for every
//     monitor), and the frame go to platform.FitOnScreens. The frame is
//     the content grown by _NET_FRAME_EXTENTS, which the window manager
//     sets before map in answer to _NET_REQUEST_FRAME_EXTENTS, sent at
//     creation when _NET_SUPPORTED lists it and the window is not
//     frameless; the first map waits for it at most 100 ms after the
//     request, then fits the content alone. After one such timeout no
//     window waits: each is fitted with the last extents the window
//     manager gave for its kind (dialog or not), else by its content
//     (ADR-262). SetPosition is not checked,
//     and one before the first map cancels the fit.
//   - Size limits are PMinSize/PMaxSize in WM_NORMAL_HINTS (a zero
//     component is 1 or 32767); the icon is _NET_WM_ICON with every
//     size, sent as one BIG-REQUESTS ChangeProperty (or Replace plus
//     Appends) because xgb's request has a 16-bit length.
//   - Frameless windows (TitleBarOverlay ones too, which are Frameless
//     here) set _MOTIF_WM_HINTS without decorations and report
//     ClientSideDecorations. Unless maximized, fullscreen or FixedSize, the
//     band of platform.ResizeEdge, shared with Wayland (5 logical pixels
//     along their edges, inside the content as there is no shadow margin
//     to put it in; 16 along each edge from a corner resizes diagonally),
//     shows the resize cursor and a press there starts _NET_WM_MOVERESIZE
//     with the edge.
//   - Hit regions: a press of any button in a HitCaption region, when the
//     app holds no button, is the OS's: primary starts _NET_WM_MOVERESIZE
//     move once the pointer leaves platform.CaptionDragThreshold, from
//     the press's root position (the implicit grab of the press brings
//     the moves meanwhile; GTK 3's client-side title bars wait the same
//     way), and a release before that with no other button is a
//     CaptionClickEvent (ADR-252, ADR-257); a second press within
//     content's double-click rule (platform.CaptionClicks: 500 ms, as the
//     backend does not read XSETTINGS for it, and 5 logical pixels) toggles
//     maximize; secondary sends
//     _GTK_SHOW_WINDOW_MENU (mutter, KWin, Xfwm4, Openbox) when
//     _NET_SUPPORTED lists it. Before a move or menu request the implicit
//     grab is released with UngrabPointer and XIUngrabDevice (an XI2
//     press holds an XI2 grab, which the core request does not release).
//     The rest of the sequence is not delivered; the window manager's
//     grab yields a plain PointerLeave (no cancel: the app saw no press),
//     and buttons the server no longer reports held end the sequence.
//     Without _NET_WM_MOVERESIZE nothing moves, but the press is still
//     not delivered. HitResize… regions (the app's resize handles,
//     ADR-257) act as the band does, after it, on any window that can be
//     resized: the resize cursor, _NET_WM_MOVERESIZE with their edge.
//     During a resize the minimum of WM_NORMAL_HINTS is
//     platform.ResizeMinSize; the first pointer event without the primary
//     button brings MinSize back. A finger does what the primary button
//     does, with the limits of a double tap, but moves and resizes the window
//     with ConfigureWindow (touch.go).
//   - Parents are WM_TRANSIENT_FOR; modal children also have
//     _NET_WM_WINDOW_TYPE_DIALOG and _NET_WM_STATE_MODAL. Close closes the
//     children first. RestoreToken is "": X11 restores by position.
//
// The requests and the two queries go through a small interface
// (wmServer), so unit tests check them without a server.
//
// Transparent windows (ADR-249; transparent.go) have the ARGB visual and
// the input shape of the mask of their frames and the app's resize
// handles (ADR-261), and are transparent while a compositing manager
// runs, which the backend follows; a material backdrop sets KWin's
// _KDE_NET_WM_BLUR_BEHIND_REGION to the mask.
//
// # Desktop integration (phase 13)
//
//   - Clipboard (clipboard.go, selection.go): CLIPBOARD owned by a hidden
//     selection window, served with TARGETS, TIMESTAMP, MULTIPLE and INCR
//     above 255 KiB; reads convert TARGETS, then the best target of the
//     type, one conversion at a time with a 3 s timeout (INCR too).
//     PRIMARY (platform.PrimarySelection) goes the same way.
//   - Drag and drop, XDND version 5: target side in dnd.go (XdndAware on
//     every window, XdndStatus sent after the handler saw each position),
//     source side in dragsource.go (core pointer and keyboard grabs, a
//     walk down the window tree with TranslateCoordinates, the app's own
//     windows served directly, XdndActionAsk with the action descriptions
//     when the user asks for a choice), and the drag image in an
//     override-redirect window with an empty input shape (dragicon.go:
//     ARGB with a compositing manager, shaped otherwise).
//   - Global shortcuts (shortcuts.go): the portal first, else XGrabKey on
//     the root window per Lock/NumLock combination.
//   - ActivateWithToken (phase13.go): _NET_STARTUP_ID, _NET_ACTIVE_WINDOW
//     with the token's _TIME, and the startup notification "remove".
//
// The requests go through dataServer (xconn.go), so unit tests run the
// protocols against a fake server.
//
// # Loop
//
// xgb runs its own reader goroutine and only exposes events through a
// blocking WaitForEvent, so the UI thread cannot poll the socket itself. A
// pump goroutine calls WaitForEvent and forwards every event on a channel.
// Run blocks in a select over that channel, a notify channel (buffer 1,
// non-blocking sends from Wake and Quit) and a frame timer that is armed only
// while a frame is requested but not yet due. Nothing ticks while the app is
// idle (0% CPU): the pump is parked in a channel receive and xgb's reader in
// a socket read.
//
// Each loop iteration drains every event already available, translates
// them (coalescing consecutive pointer motion and repeated ConfigureNotify),
// answers Expose and _NET_WM_PING without involving the app, and then
// delivers, in order: a WakeEvent if Wake was called, the queued events,
// and the FrameEvents that are due. The queue, the coalescing primitives,
// the delivery pass and the pacing deadline are the shared internal/loop;
// this package only reads X events and arms the timer.
//
// # Frames
//
// The core protocol has no frame callbacks, so frames are paced by a timer
// at the refresh interval of the window, the FrameEvent.Refresh of its last
// frame: that of the RandR CRTC that shows most of it (refresh.go), or
// 60 Hz (FrameInterval) when unknown. A requested frame is delivered on the
// next iteration if the window has not had a frame in the last interval,
// otherwise when the interval elapses. A ConfigureEvent's frame is
// delivered immediately. The timer follows the rate, not the phase, of the
// display: nothing tells when a CRTC's vertical blank comes.
// The Present extension's PresentCompleteNotify, which windows that
// present dmabufs receive, is not used as a display signal: it comes once
// a second for a window Xwayland does not draw, the loop's gate has no
// timeout for a signal that never comes, and the PutImage path has none
// (dmabuf.go).
//
// # Sizes and scale
//
// X11 sizes are physical pixels. The scale is Xft.dpi / 96, read from the
// RESOURCE_MANAGER property of the root window (the X resource database set
// by xrdb, GTK and Qt settings daemons), and 1 when Xft.dpi is not set.
// Logical sizes are platform.LogicalSize(physical, scale). A change of
// Xft.dpi at runtime (PropertyNotify on the root window) re-delivers a
// ConfigureEvent with the new scale to every window.
//
// # Present
//
// Present converts the damaged pixels to the server's 32-bpp ZPixmap layout
// (B, G, R, X bytes: depth 24 TrueColor with LSBFirst image byte order,
// checked by New) into a retained copy, and sends them with PutImage
// requests split to the maximum request length (BIG-REQUESTS is enabled
// when the server has it). The retained copy answers Expose. A window is
// mapped at its first Present; the pixels of that Present reach the screen
// through the Expose that follows the map. MIT-SHM is a later optimization.
//
// # Presenting dmabufs
//
// Windows implement platform.DmabufPresenter (contract v13, ADR-283), the
// zero-copy path of the GPU renderer, on a server with DRI3 1.2 and the
// Present extension reached over a unix socket; dmabuf.go has the whole of
// it and dri3.go the wire side. Nothing is asked of the server before a
// window's first DmabufFeedback or CreateDmabuf.
//
//   - Feedback: the device of DRI3 Open (the node of the descriptor in its
//     reply), and XRGB8888, the format of a depth-24 pixmap at 32 bits per
//     pixel, with the modifiers of DRI3 GetSupportedModifiers, the
//     window's first; asked again after the window's size changed.
//   - Buffers: DRI3 PixmapFromBuffers, checked, so a failed import is the
//     error of CreateDmabuf. The dmabufs' descriptors go with the request
//     and stay the caller's.
//   - Presents: PresentPixmap at the next vertical blank, with an XFixes
//     region of the damage as update unless an earlier present is still
//     waiting (the server replaces a waiting present only by one without
//     a region). PresentIdleNotify frees a buffer.
//   - The front buffer: the latest buffer presented stays busy until
//     another frame replaces it. Expose is answered with a CopyArea from
//     its pixmap, and a window is mapped with it: the first present maps
//     the window and is painted at the Expose that follows, and a window
//     hidden and shown comes back with it. A hidden window drops its
//     presents and asks for a frame when it is shown.
//   - A dmabuf present drops the retained copy and a Present drops the
//     front buffer: the first present of a kind is a full one.
//   - Transparent windows report no feedback: their input shape is
//     computed from the frames Present receives.
//
// Measured on Xwayland 24.1 (Hyprland 0.56, NVIDIA 615): DRI3 1.4 and
// Present 1.4; the device is the render node; the server lists the
// driver's tiled modifiers and the implicit one, not the linear one, and
// no window modifiers; presents are flips, except the first after the
// window was mapped or resized, which is a copy; on a workspace no
// monitor shows a present is answered after a second or two; GetImage
// reads the frames back from the window and from the buffers' pixmaps;
// buffers of the other GPU (linear, under the implicit modifier) are
// refused with BadAlloc.
package x11
