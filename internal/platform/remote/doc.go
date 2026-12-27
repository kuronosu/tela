// Package remote is a platform backend that runs over IPC: an app (the
// child) uses a [Backend] whose windows live in another process (the
// host), which shows them on the windows of a real backend through a
// [Host]. It is the transport of the dev loop, tela dev (ADR-111): the
// supervisor owns the real window and never restarts, and each rebuild of
// the app is a new child that takes over that window without a visible
// close and reopen. The protocol is a general "remote app" protocol
// (ADR-112): it carries window IDs, so several windows can be mapped, and
// an opaque control channel, so later tools (tela mcp, DevTools) can
// reuse it; only what tela dev needs is implemented.
//
// Dev-loop code only: nothing in a release build imports this package
// (ADR-111). It imports only package platform, its internal packages, the
// standard library and golang.org/x/sys.
//
// # Transport
//
// An AF_UNIX stream socket (Go supports AF_UNIX on Windows 10 and later),
// at a path in $XDG_RUNTIME_DIR or the temporary directory
// ([DefaultAddr]). Messages are length-prefixed frames with a
// hand-written little-endian encoding (protocol.go), opened by a version
// handshake: the child's hello names the protocol version, its process ID
// and a tag; the host's welcome carries its clock and system settings, or
// a rejection. Each side writes from a goroutine fed by a queue (senders
// never block on the socket) and reads on another.
//
// Pixels never go through the socket. Each child window has a shared
// memory segment per framebuffer size (a memfd on Linux and an unlinked
// temporary file on macOS, passed with SCM_RIGHTS; a named file mapping
// on Windows), split into two frame slots; Present copies only the damage
// into a free slot, and the host copies the same damage out into its
// retained frame and releases the slot (see childwindow.go for the
// buffering rules that keep the host from showing a torn frame).
//
// # Child side
//
// [Dial] (or [DialEnv], reading $TELA_REMOTE) returns a Backend that
// implements the platform contract (package platform's documentation) on
// top of the host's backend:
//
//   - NewWindow asks the host for a window with the next ID (1, 2, ...)
//     and every option (the parent as its ID); [Backend.NewKeyedWindow]
//     adds a key. On a swap the host gives the new child's window the
//     real window the old child had under the same key (by ID without
//     one), if it was opened with the same creation-only options
//     (frameless, title bar overlay, fixed size, modal, parent); it keeps
//     its size, position and maximized or fullscreen state. Real windows
//     the new child does not take over close at the promotion (ADR-184).
//     WindowOptions.Position travels as given: the host's backend checks
//     it against the monitors when it creates the real window, and the
//     WindowStateEvent forwarded reports where it went.
//   - Events of the sealed set are forwarded by the host: ConfigureEvent,
//     InsetsEvent, WindowStateEvent, FrameEvent (the real window's, paced by its
//     display), focus, close requests, pointer, scroll, key, IME and IME
//     session events, DragEvent, DragDoneEvent (to the window that
//     started the drag) and MenuEvent, SettingsEvent (with the accent
//     color, high contrast and text scale), and the app-scoped
//     NotificationEvent, TrayEvent, ShortcutEvent, LaunchEvent,
//     AppMenuEvent, MediaSessionEvent and QuitRequestedEvent (to the
//     active child) and
//     ShortcutStatusEvent (to the children holding the shortcut). WakeEvent, Wake and Quit are local. Event times and FrameEvent.Time are the host's clock, and
//     [Backend.Now] equals it: the handshake measures the offset between
//     the two processes' monotonic clocks (to within half a round trip).
//   - RequestFrame, SetTitle, SetCursor, SetSize, SetTextInput,
//     ResetTextInput, Close (children first) and every window control
//     request (windowctl.go) are forwarded, ActivateWithToken with its
//     token; RestoreToken is the real window's, which the host sends.
//     Clipboard reads are an asynchronous round trip (done runs on the
//     child's UI thread), writes are forwarded; Data reads and writes
//     too (ReadTypes and Read answer like dialogs). Desktop services are
//     the host's (services.go): calls are round trips on the control
//     channel, dialogs answer later on the UI thread, and tray icons and
//     notifications are held by the host for its children so a swap
//     neither duplicates nor drops them.
//   - Phase 13 (protocol 5, ADR-214; phase13.go): drag and drop both
//     ways, the drop's data read by the host's backend; SetDropEffect is
//     a message whose answer reaches the OS one round trip late (Win32
//     answers inside IDropTarget with the latest answer the host has).
//     StartDrag, SetMenu and PopupMenu run on the real window. Global
//     shortcuts are held by the host like trays, so a reload that
//     registers the same ones does not register them again (the Wayland
//     portal would ask the user each time). ClaimInstance makes the host
//     claim the app ID, so it lasts across reloads; a second tela dev of
//     the app is a second instance and exits. Secrets, associations and
//     MoveToTrash (added to protocol 5 before its release, ADR-216) are
//     the host backend's too, served off its UI thread.
//   - Platform contract v4 (protocol 6, ADR-225; appmenu.go): the host's
//     quit requests go to the active child; SetAppMenu sets the host
//     backend's app menu bar like a window's SetMenu (a reload's at its
//     promotion), and its choices go to the active child; menu roles,
//     TitleBarOverlay and the controls' rectangle travel with the menus,
//     the options and the window state.
//   - Protocol 7 (ADR-237): TrayOptions.Template travels with the tray's
//     options.
//   - Platform contract v5 (protocol 9, ADR-246; access.go):
//     SetAccessibility goes to the real window while its bridge is active
//     and the child is its active one, with the child's serial number in
//     the node IDs, but for the nodes of a reload that the old build had,
//     which keep theirs (accessreload.go);
//     AccessibilityEvent goes to the active child window (a promoted
//     build is told at its promotion) and AccessActionEvent too, mapped
//     back to its IDs, held while input is frozen and until a promoted
//     build sent its tree, and dropped when its node is gone.
//   - Platform contract v6 (protocol 10, ADR-249): WindowOptions.Transparent
//     is a creation-only option like Frameless (a reload keeps the real
//     window only when it is unchanged), and WindowState.Transparent
//     travels with the window state, so the child renders a transparent
//     canvas while the host's real window shows its alpha. The real
//     window computes its input region from the frames the host presents
//     on it, so it follows the child's pixels.
//   - Platform contract v7 (protocol 11, ADR-252): CaptionClickEvent is
//     input like a pointer event, for the active child window.
//   - Platform contract v9 (protocol 13, ADR-253): LaunchEvent.Source (a
//     launch forwarded by
//     another process, or links and files the OS opened with the app)
//     and Association.Role.
//   - Platform contract v10 (protocol 14, ADR-257): the resize kinds of
//     hit regions travel with the others; the host's real window starts
//     the OS's resize from them.
//   - Platform contract v11 (protocol 15, ADR-259): LaunchEvent.AtStart,
//     MenuItem.AccessKey and AssociationStatus.Role travel with the
//     rest.
//   - Platform contract v15 (protocol 16, ADR-297):
//     NotificationEvent.Earlier travels with the rest. The Win32 toast
//     activator belongs to the host's backend; [NewHost] tells a backend
//     that has SetDevHost (Win32) that it hosts tela dev children, so it
//     never registers its own executable, tela's, as the app's activator.
//   - Platform contract v16 (protocol 17, ADR-298; surfaces.go): start at
//     login, the tasks and the recent documents are the host backend's,
//     served off its UI thread like the secrets, with the child's
//     HandlerApp (its ID and executable, never the host's). A Dock menu
//     task is a LaunchEvent for the active child.
//   - Desktop services across reloads (protocol 19, ADR-310; reload.go):
//     the effect a child sets while it handles a drop is the drop's final
//     effect (the host waits for it); a shortcut the OS did not bind is
//     registered again by the next build; a real window the new build has
//     no window for at its promotion waits for one it opens later
//     ([HostOptions.ReloadGrace]); a dialog opened at a build's start is
//     taken over by the next build's start instead of shown again; a
//     starting build under a suspended window, or one that gets no
//     frames, gets its frame offscreen; and the real window's alpha
//     (platform.AlphaPresenter) reaches the child windows.
//   - Platform contract v20 (protocol 22, ADR-340; mediasession.go): the
//     media session is the host backend's, which holds it across reloads:
//     a starting build's is set at its promotion, and a replaced build's
//     stays until the next one sets its own, at most
//     HostOptions.ReloadGrace.
//   - The optional services of platform contract v22 and the location
//     (protocol 23, ADR-375; optional.go): the host backend's, or
//     ErrUnsupported and a network where it has none. The screen kept on, a
//     logout held and the location end with the build that asked; the badge
//     stays for the next one, as the media session does.
//   - Platform contract v25 (protocol 26, ADR-400): the links of the
//     notifications travel with them. A click on a notification only a
//     replaced build showed is the LaunchEvent (LaunchNotification) of its
//     link for the active child, as if that build's process were an app's
//     that ended.
//   - Platform contract v27 (protocol 28, ADR-404; optional.go): the lock of
//     the pointer is the active child's, and the host ends it when another
//     takes the window or the child goes.
//   - Run returns an error when the connection is lost.
//
// The child's loop is internal/loop's (queue, coalesced wake, quit,
// re-entrancy guard), without its frame pacing: the windows are not
// registered with it, since FrameEvents come from the host.
//
// # Host side
//
// [NewHost] listens for children; the Host is the platform.Handler of the
// real backend (it must see every event: run the backend with
// [Host.Run], or pass every event to [Host.HandleEvent]). It works on the
// backend's UI thread; its goroutines (accept, and a reader and a writer
// per child) hand work to it with Wake. [Host.Post] runs a supervisor's
// code there.
//
// Children are active, pending or detached. The first child that connects
// while none is active and input is not frozen becomes active: its frames
// are shown and it receives input. Others are pending: they get their
// windows' ConfigureEvents (the real metrics), FrameEvents when they ask,
// focus changes and settings, and render offscreen; their frames are kept,
// not shown. A swap is:
//
//  1. [Host.Freeze]: input to the real windows is queued from now on.
//  2. [Child.Request] to the active child, for its state (the kinds and
//     payloads belong to the layers above).
//  3. Start the next child; it connects as pending and renders; wait for
//     [Child.FirstFrame] (or for its loop to run with every window
//     hidden).
//  4. [Host.Promote]: the new child's latest frame is presented in full,
//     its title, cursor, text input state and window state requests are
//     applied, its tray icons replace the old child's, it gets the queued
//     input in order, and the old child is detached (the caller stops
//     it). [Host.Unfreeze] instead resumes the old child.
//
// A pending child's actions on the windows (minimize, maximize,
// fullscreen, position, activate) are dropped, so a starting build never
// moves the window under the shown one; the real window's state reaches
// it as WindowStateEvents, the latest one right after its ConfigureEvent.
//
// Each child window has a view of the real window (focus, held keys, IME
// session) through which every event passes, so a child that missed
// events while pending still receives a valid sequence: no release
// without its press, no IME event outside a session, no event before its
// ConfigureEvent.
//
// The IME session is the real window's, and the platform's IME holds a
// composition in progress in it, so a promotion does not end it when the
// new child's window shows the same field (the same purpose, multiline
// flag and surrounding text: tela dev restored it, its composition
// included): the session goes on, its state updated, and the new child
// joins it with an IMESessionEvent. For another field the session restarts,
// and a child that took over an active session is first told it ended
// (ADR-309).
//
// [HostOptions.Scale] forces the scale children render at (tela dev
// --scale): their ConfigureEvents carry it, with the real logical size,
// and the host resamples their frames to the real physical size with
// nearest-neighbor sampling (damage mapped exactly). Input coordinates
// are logical and need no change. [HostOptions.WindowOptions] rewrites the
// options of a new real window (--size), and [HostOptions.Settings] the
// system settings children see (--dark).
//
// [Host.SetOverlay] installs a hook that draws over each frame right
// before it is presented (tela dev's error overlay, drawn over the last
// good frame: a detached or disconnected child's last frame stays on its
// window). [HostOptions.Input] lets the supervisor consume input events
// (the clicks on that overlay's panel, Escape) before any child sees them;
// the pointer's hover in the child ends and resumes around them.
// [Host.Frame] returns a copy of a window's current frame.
//
// # Control channel
//
// Both sides send requests ([Child.Request], [Backend.Request]: a kind, a
// payload, one reply) and notifications ([Child.Notify],
// [Backend.Notify]) and register handlers ([Host.Handle],
// [Backend.Handle]) that run on their UI thread. This package gives the
// kinds no meaning, except the "tela.remote." kinds it reserves for the
// desktop services: saving and restoring state, panic reports and asset
// roots are defined by the layers above.
package remote
