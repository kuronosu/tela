// Package wayland is Tela's Wayland platform backend: a pure-Go client of the
// compositor that implements the platform contract (see package platform)
// over the wire runtime and the generated protocol bindings.
//
// # What it uses
//
//   - wl_compositor (version 4+ for damage_buffer, 6 for
//     preferred_buffer_scale), wl_shm (memfd buffers), xdg_wm_base and
//     xdg_toplevel: required.
//   - wl_seat + wl_pointer: pointer input, grouped by wl_pointer.frame.
//   - wl_seat + wl_touch: the fingers on a touch screen (touch.go), grouped
//     by wl_touch.frame, as the contract's "Touch screens" says.
//   - wl_seat + wl_keyboard: key input. The compositor's XKB keymap is
//     parsed by internal/xkb (pure Go, no libxkbcommon); dead keys and
//     the Compose key use the user's or locale's Compose file; key repeat
//     is client-side (keyboard.go). Pointer and scroll events carry the
//     seat's keyboard modifiers.
//   - wl_output: integer scale fallback when the compositor has no
//     wl_surface.preferred_buffer_scale, and the refresh rate of the
//     current mode: FrameEvent.Refresh is that of the fastest output the
//     surface is on (refreshFor), 0 before it enters one, and after it
//     left all of them or they were removed.
//   - wp_fractional_scale_manager_v1 and wp_viewporter (optional, version
//     1, used only together): fractional scales (see Scale).
//   - wp_cursor_shape_manager_v1 (optional): cursors. Without it they are
//     the images of the user's Xcursor theme, on a surface of ours
//     (cursor.go); without a theme the cursor is left to the compositor.
//   - zwp_pointer_gestures_v1 (optional, version up to 2): the pinch of a
//     touchpad, delivered as the wheel with Ctrl (pinch.go). Without it a
//     pinch does not reach the app.
//   - zwp_pointer_constraints_v1 and zwp_relative_pointer_manager_v1
//     (optional, version 1, used only together): the lock of the pointer
//     (pointerlock.go). Without them LockPointer is refused. Without
//     wp_cursor_shape_manager_v1 nor a cursor theme the cursor stays visible.
//   - zxdg_decoration_manager_v1 (optional): server-side decorations are
//     requested for decorated windows, client-side ones for frameless
//     windows. Without it, or when the compositor picks client-side,
//     the window reports ClientSideDecorations (see Window control).
//   - wl_data_device_manager (optional, version up to 3): the clipboard
//     (clipboard.go) and drag and drop (dnd.go; StartDrag needs version
//     3). Without it Clipboard reports an error wrapping ErrUnsupported
//     and no drag reaches the windows.
//   - zwp_primary_selection_device_manager_v1 (optional): the primary
//     selection (primary.go).
//   - zwp_text_input_manager_v3 (optional, version 1): the IME
//     (textinput.go). Without it SetTextInput only records the state and
//     no IME events arrive (an IME is then reachable only through the
//     keys it forwards).
//   - Window control, all optional (windowctl.go, see Window control):
//     xdg_activation_v1 (Activate, ActivateWithToken), xdg_wm_dialog_v1
//     (modal windows), xdg_toplevel_icon_manager_v1 (SetIcon) and
//     xdg_session_manager_v1 (RestoreToken), version 1, from
//     wayland-protocols 1.49 (staging).
//   - zxdg_exporter_v2 (optional, version 1; xdg-foreign-unstable-v2):
//     the parent window of portal dialogs, "wayland:<handle>", and
//     xdg_activation_v1 tokens for the applications OpenURI and OpenPath
//     start (foreign.go, see Desktop services). Without it portal
//     dialogs have no parent.
//   - zwp_idle_inhibit_manager_v1 (optional, version 1, bound at its first
//     use): KeepAwake in a session where nothing on the bus does it
//     (idle.go).
//   - xdg_wm_base version 6: the suspended state (see Frame pacing).
//   - zwp_linux_dmabuf_v1 (optional, version up to 4, bound at its first
//     use): windows show dmabufs the GPU renderer exported, without a copy
//     (platform.DmabufPresenter, contract v13, ADR-283). dmabuf.go has
//     the whole of it: the feedback and its format table, registering
//     buffers with create and a round trip, PresentDmabuf beside Present,
//     and what happens at a hide, a resize and a change of kind. Without
//     the global, and for transparent windows, the window reports no
//     feedback and frames go through wl_shm.
//   - wp_linux_drm_syncobj_manager_v1 (optional, version 1, bound with the
//     first dmabuf buffer): the compositor says on a timeline when its GPU
//     has finished reading a buffer (dmabufsync.go, ADR-447).
//
// # Loop
//
// Run is a single-threaded poll loop on the UI goroutine: deliver queued
// events, deliver due frames, pace the frame requests that are not due yet,
// flush requests, then poll(2) on the display socket and an eventfd (Wake,
// Quit) with no timeout when nothing is due. Protocol callbacks never call
// the app: they update state and queue events, which the loop delivers after
// Dispatch returns, so the handler is never called re-entrantly. While a
// key is held, its next repeat is one more deadline of the same poll
// timeout, and clipboard and drop transfers add their pipes to the same
// poll(2). Answers to drags over the windows (SetDropEffect) are sent
// after each delivery pass, before the flush.
// Nothing runs while idle (0% CPU).
//
// The queue, the delivery pass and the frame-due rule are the shared
// internal/loop. What is specific to Wayland is the display signal: frame
// callbacks gate requested frames (WindowState.VsyncRequested / VsyncDone),
// and the loop's Pace hook (Window.paceFrame) requests one for a frame that
// is not due yet.
//
// # Frame pacing
//
// Frames follow wl_surface.frame callbacks, so the compositor paces them to
// the display and stops them while the window is hidden. Present requests a
// callback with the buffer it commits. A requested frame is due when no
// callback is outstanding and either a callback fired since the last
// FrameEvent or the window has not had a FrameEvent for one interval
// (1/60 s; the "not drawn recently" fast path).
//
// A FrameEvent handler may skip Present (an animation tick that changes no
// pixel) and request the next frame. Then no callback is outstanding, and
// delivering the request on the next iteration would spin the loop at 100%
// CPU. Instead the backend requests a frame callback with a commit that
// attaches no buffer: the surface keeps its current buffer and state, and
// the FrameEvent arrives with the callback's done, at vsync. Frame
// callbacks are double-buffered surface state, so a commit without a new
// buffer is valid and only applies the callback (plus any pending size
// hints, which are harmless to apply early). Gio, by contrast, requests
// the callback before drawing and relies on the buffer commit of the draw
// to carry it. This needs a buffer on screen (a
// surface without one is not mapped and gets no callbacks) and no configure
// waiting for the buffer that acks it; in those cases requests are paced by
// a 1/60 s timer in the poll timeout instead, like the X11 backend.
//
// A suspended toplevel (the xdg-shell 6 suspended state: minimized, on a
// hidden workspace, occluded, the screen locked) gets no frame callbacks.
// While the compositor's configure says so, the window's frames pause like
// a hidden window's (internal/loop SetHidden; an outstanding callback is
// not waited for, and is ignored if it fires late), and its state reports
// Suspended, so core commits its work without frames (ADR-185, ADR-233).
// The configure that clears the state resumes them: a frame requested
// meanwhile is due at once and, the tree having committed without
// rasterizing, renders in full. Without the state (xdg_wm_base older than
// 6) a minimized window's work waits for the compositor's next frame
// callback, as before.
//
// # Scale
//
// scaleFor in output.go is the one place that decides the scale, in this
// order: the surface's wp_fractional_scale_v1 preferred_scale (n/120,
// computed as float64(n)/120), wl_surface.preferred_buffer_scale
// (wl_compositor 6+), the largest scale of the outputs the surface is on,
// and before any of them the largest output scale (the initial guess).
// Once a fractional scale arrived, the integer sources are ignored, like
// winit does: compositors send them rounded up (2 for 1.5) for older
// clients.
//
// With both wp_fractional_scale_manager_v1 and wp_viewporter, each window
// gets a wp_fractional_scale_v1 and a wp_viewport when it is created
// (before its initial commit, so a scale sent at once is not missed), and
// every scale, integer or not, is applied the same way: the buffer is
// PhysicalSize(logical, scale) (logical × scale rounded half away from
// zero, the protocol's rule), wl_surface.set_buffer_scale stays 1, and the
// viewport's destination is the logical size. The destination is
// double-buffered like the buffer and is set right before the commit of
// the first buffer of a new size, so the surface never shows a buffer at
// the wrong size (without a destination it would be the buffer's physical
// size). Without either global the backend uses integer scales and
// set_buffer_scale, as in phase 1.
//
// A scale change keeps the logical size: it is announced with a
// ConfigureEvent (the app redraws at the new physical size) and needs no
// ack. A scale may arrive before the first configure (the first
// ConfigureEvent carries it), after it, or while a resize waits for its
// frame; in every case the next buffer has the latest size and scale and
// acks the latest configure. Damage stays in buffer pixels
// (damage_buffer); on a wl_compositor older than 4, wl_surface.damage is
// mapped to surface pixels by the ratio of the logical and buffer sizes,
// rounded outward. Pointer positions and the text-input cursor rectangle
// are surface-local, which with a viewport are logical pixels: nothing
// else changes. Cursors come from wp_cursor_shape_v1, which the compositor
// draws at the output's scale, or from the theme at the scale of the cursor's
// own surface, rounded up (cursor.go).
//
// # Clipboard
//
// Clipboard is the wl_data_device selection of the seat whose keyboard
// focuses one of our windows (else the first seat). The primary selection
// (middle-click paste) is in primary.go.
//
// Write (and WriteText, which is Write of TextData) creates a
// wl_data_source offering every entry under each of its
// platform.SelectionTargets, in the data's order: text as
// text/plain;charset=utf-8, UTF8_STRING, text/plain, TEXT and STRING
// (ISO 8859-1, '?' for other characters; the rest UTF-8), URI lists also
// as x-special/gnome-copied-files ("copy" and the URIs), other types as
// themselves; plus a private type that names the source. It calls
// set_selection with the seat's newest input serial (pointer enter, leave
// or button; keyboard enter, leave or key). Compositors accept it only
// from the client with keyboard focus, and only with a serial not older
// than the current selection's; a refused request is silent. The source
// answers wl_data_source.send until it is cancelled (another client took
// the selection) or replaced by the next Write. Empty data clears the
// selection (set_selection with no source).
//
// ReadText, ReadTypes and Read answer our own selection from memory
// without a round trip, as GTK does. A selection event whose offer
// carries the private type of our latest source confirms that the
// compositor accepted it; any other selection event (another client's
// offer, or none) ends our ownership, so after a refused Write the next
// selection event (at the latest, the one before the next keyboard enter)
// restores the real owner. Another client's selection reports its targets
// normalized (platform.SelectionType: aliases merged, meta targets and
// private markers left out), and a type is read by wl_data_offer.receive
// into a pipe from its best target: for text
// text/plain;charset=utf-8, then UTF8_STRING, text/plain, TEXT, STRING
// (ReadText's order); for URI lists text/uri-list before
// x-special/gnome-copied-files, which is converted. Declared UTF-8
// replaces invalid sequences with U+FFFD; the other text types are UTF-8
// when valid, ISO 8859-1 otherwise; trailing NULs are dropped. An empty
// selection or one without text gives "" and no error.
//
// Transfers never block the UI thread: the pipes are non-blocking and the
// poll loop does their I/O (no goroutines; done is posted to the loop
// queue). A transfer that makes no progress for 5 s ends: a read with an
// error, a write by closing the pipe. Data over 256 MiB is refused. When
// Run returns, transfers in progress are dropped without calling done.
//
// Keyboard focus: the compositor announces the selection only to the
// focused client, right before keyboard enter and whenever it changes
// while focused. A window without focus therefore reads the selection as
// it was at its last focus (which may be stale, or empty if its owner has
// gone), and its WriteText is likely refused. Text editing copies and
// pastes from key and pointer handlers, which run with focus.
//
// # Drag and drop
//
// Drags use the same wl_data_device (dnd.go). Over a window, enter,
// motion, leave and drop are DragEvents (motion coalesced by the loop);
// the offer's source_actions give Allowed (copy and move; Wayland has no
// link) and the seat's modifiers Mods. The app's answer goes out after
// the delivery pass: accept with the first wanted target (null to
// refuse) and set_actions. A drop reads the wanted types through pipes,
// delivers DragDrop with them, then finishes the offer with the effect
// the window holds after handling it (none: destroyed without finish).
// The leave compositors send after a drop is not reported. StartDrag
// offers the data like Write, with set_actions(Allowed), and calls
// start_drag with the serial of the seat's held press or finger (else
// ErrNoGrab) and an icon surface (ARGB8888 at the window's scale, offset by
// -Hotspot); the window gets PointerCancel, and PointerLeave for a mouse,
// at once, and
// DragDoneEvent when the source gets dnd_finished (the last action) or
// cancelled (DropNone). Drags of our own are FromApp on the target side,
// and their drops read the data from memory.
//
// # Text input and IME
//
// Each seat gets one zwp_text_input_v3. It follows the seat's keyboard
// focus (enter, leave). Once it has entered a window whose app set a text
// input state, the loop sends enable, the state (surrounding text,
// content type, cursor rectangle) and commit; later changes send only the
// parts that changed, with one commit per loop iteration at most, and
// nothing while the state stays equal. A nil state sends disable and
// commit; a new field (nil then a state) or a new content type restarts
// with disable, commit, enable, state, commit. IMESessionEvents follow the
// enabled state; leave ends the session without requests.
//
// preedit_string, commit_string and delete_surrounding_text are latched
// and delivered as one IMEEvent at done, when they change something. The
// serial of done is compared with our commit count, but a stale done is
// applied like a current one (the protocol's rule; see textinput.go for
// why the state is never held back). Surrounding text longer than the
// protocol's 4000 bytes is cut to a window around the selection.
//
// # Window control
//
// Requests are fire-and-forget; the compositor's xdg_toplevel.configure
// states are the outcome. The configure that ends a sequence reports
// maximized, fullscreen and client-side decorations with the loop's
// UpdateState: after the first ConfigureEvent, and before the
// ConfigureEvent of the same configure afterwards (maximizing changes
// both). A request equal to the last one asked (or to the latest
// configure) sends nothing.
//
//   - Minimize is set_minimized; Wayland cannot report or undo it, but
//     compositors suspend a minimized window, and State.Suspended follows
//     the suspended state (also set on hidden workspaces; see Frame
//     pacing); Activate brings the window back.
//     SetAlwaysOnTop and SetPosition do nothing: there is no protocol.
//     WindowOptions.Position is ignored too, so there is nothing to check
//     against the outputs: the compositor places the window (and
//     xdg-session-management restores it, see Session restore).
//   - SetMaximized and SetFullscreen (no output: the compositor picks)
//     map to set_/unset_maximized and set_/unset_fullscreen; Maximized and
//     Fullscreen options are asked before the initial commit. Hyprland says
//     that every window is maximized: there it is one that asked and got
//     another size (untold).
//   - Size limits are set_min_size/set_max_size, committed at once when
//     the window is shown (they are double-buffered); a maximum below the
//     minimum is sent as the minimum (xdg_toplevel rejects the opposite).
//     A floating window outside new limits picks the clamped size, like
//     SetSize; imposed (maximized, fullscreen, tiled) sizes are kept.
//     During a resize that started on the window's own edges or handles,
//     the minimum is platform.ResizeMinSize.
//   - SetVisible(false) commits a null buffer, which unmaps the toplevel,
//     then destroys the role objects (decoration, dialog, toplevel
//     session, xdg_toplevel, xdg_surface), as GTK 4 and Qt do; the
//     wl_surface and its viewport and fractional scale stay. A new
//     initial commit on a kept toplevel is legal, but Hyprland never
//     answers it with a configure. SetVisible(true) creates new role
//     objects on the surface with the window's attributes (title, app id,
//     size limits, parent, maximized and fullscreen requests, decoration
//     mode, modality, icon), adds the toplevel to the session under a
//     fresh name (the old one is removed; the restore token changes), and
//     makes the initial commit; at its configure, a window of the size
//     it had is mapped with its retained buffer (the swapchain's newest),
//     otherwise the app's ConfigureEvent and next Present map it, and its
//     children are re-parented to the new toplevel. Present while hidden,
//     or before that configure, draws nothing; requests while hidden are
//     recorded and sent at the show. A window that was never mapped
//     (Hidden, or hidden before its first Present or before the configure
//     of a show) keeps its role objects and only resumes frames. Frame
//     callbacks pending at the unmap are not waited for. Unmapping clears
//     the activated state (no configure follows).
//   - Activate asks xdg_activation_v1 for a token with the latest input
//     serial and its seat (none before any input, like winit), the
//     focused window of ours as the requesting surface (else the window)
//     and the app id, then activates with it. Focus stealing prevention
//     may turn it into an attention request (sway marks the window
//     urgent). Hidden windows are not activated; a window shown but not
//     mapped yet is activated when it maps.
//   - SetIcon sends every image as a square ARGB8888 wl_shm buffer at
//     scale 1 (non-square images centered), then destroys the icon and
//     its buffers right after set_icon, which the protocol allows.
//   - Parent is set_parent, sent only while the parent is mapped (an
//     unmapped parent counts as none, and unmapping drops the relation):
//     at creation, when the parent maps (again), and when the child is
//     shown again. Modal windows get an xdg_dialog_v1 with set_modal.
//     Close closes the children first, in creation order.
//
// Client-side decorations. A frameless window (TitleBarOverlay ones are
// Frameless here: no compositor keeps buttons over a client), or any
// window when the compositor has no xdg-decoration or configured the
// client-side mode,
// has resize edges while mapped and neither maximized, fullscreen nor
// FixedSize: platform.ResizeEdge, shared with X11 (a band of 5 logical
// pixels inside each edge, with corners reaching 16 pixels along the
// edges, Chromium's Linux frame sizes), left out along the edges the
// window is tiled against (GTK). The pointer
// shows the matching resize cursor there (over the app's SetCursor), and a
// press there starts xdg_toplevel.resize (primary button) and is not
// delivered. The whole surface is the window (no shadow is drawn outside
// it), so the default window geometry is exact and set_window_geometry is
// not sent.
//
// Hit regions. A press in a HitCaption region (with no app button held)
// is the compositor's, as is the rest of its sequence up to the release of
// the last button (motion included; a pointer leave ends it silently).
// Primary: a double click (platform.CaptionClicks: content's double-click
// rule, the DoubleClickInterval setting or 500 ms, within 5 logical
// pixels) toggles maximize; otherwise
// xdg_toplevel.move starts with the press serial once the pointer has
// moved 8 logical pixels, GTK's drag threshold (GtkWindowHandle does the
// same), so a click that does not move never starts a compositor grab;
// such a click (no other button pressed with it) is delivered at its
// release as a CaptionClickEvent (ADR-252).
// Secondary: show_window_menu at the pointer. A finger does what the primary
// button does, with the serial of its down and the limits of a double tap.
// HitResize… regions (the
// app's resize handles, ADR-257) act as the band does, after it and on any
// mapped window that can be resized (not maximized, fullscreen or
// FixedSize), tiled sides included. Other regions, the window button
// regions included, are the app's.
//
// Session restore. With xdg_session_manager_v1 the backend opens one
// xdg_session_v1 per process at the first NewWindow (reason launch; the
// session id of that window's restore token, or a new session), and adds
// every window before its initial commit: restore_toplevel for a token of
// this session (the compositor then restores the window and its first
// configure carries the size), add_toplevel with a random 128-bit name
// otherwise. A name is given to one toplevel per process at most (a window
// reopened in the same run gets a new name): name_in_use is a protocol
// error, and whether a closed toplevel's name still counts is not
// specified. RestoreToken is "wayland-session-v1:" + the session id in
// unpadded base64url + ":" + the name, "" until created or restored
// arrives and after replaced (the session is destroyed then). Tokens of
// any other form, or with an id the compositor would reject, are ignored.
// At exit the session is destroyed, not removed, so the next run can
// restore from it.
//
// Transparent windows (ADR-249; transparent.go) have ARGB8888 or ABGR8888
// buffers, no opaque region, no resize edges, and the input region of the
// mask of their frames and the app's resize handles (ADR-261), set before
// the commit that shows them; a material backdrop blurs behind the mask
// with ext-background-effect-v1 where the compositor offers it.
//
// # Desktop services
//
// Desktop is the D-Bus services shared with X11
// (internal/platform/internal/freedesktop). What a portal request needs
// from the compositor comes from foreign.go (ADR-233): the parent window,
// "wayland:<handle>" of the toplevel exported with
// zxdg_exporter_v2.export_toplevel at the first request that names it,
// kept until the toplevel is destroyed (hidden or closed) and exported
// again after a show; and, for OpenURI and OpenPath, an xdg_activation_v1
// token (the latest input serial and its seat, our focused surface, no app
// id) that the portal hands to the application it starts. Both are
// events: the request waits for them on the UI thread, bounded by a
// wl_display.sync round trip, and goes without what did not come. Hidden,
// unmapped and closed windows give no parent. The GlobalShortcuts
// portal's BindShortcuts is parented to the focused window. Activate uses
// the activation token the notification server or the tray host sent
// with the click being handled (at most 10 s old) instead of asking for
// one, so a window raised from a notification gets the focus.
//
// Every file but this one is only built on Linux.
package wayland
