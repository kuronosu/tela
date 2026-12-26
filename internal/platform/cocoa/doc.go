// Package cocoa is the macOS platform backend. It talks to AppKit,
// QuartzCore, CoreGraphics and CoreFoundation through the Objective-C
// runtime and purego (via the leaf bindings package internal/darwin), with
// no cgo, and implements the platform contract documented in package
// platform ("Mapping onto each OS: Cocoa"). The code that touches the OS is
// built only on darwin; cursor.go (the cursor table), input.go (the
// pointer and scroll rules), ime.go (the IME rules), windowctl.go (the
// window control rules), dnd.go (the drag and drop rules) and menu.go
// (the menu plans and key equivalents) are pure and tested on every OS.
//
// # Status (phases 14 and 15, ADR-222, ADR-224)
//
// Implemented: the app and its event loop, windows, presentation, HiDPI,
// keyboard, pointer and scroll input, cursors, frame pacing with a display
// link, the clipboard (NSPasteboard with every Data type,
// clipboard_darwin.go over the pure mapping in pasteboard.go), the system
// settings with their change events (settings_darwin.go), the IME
// (NSTextInputClient, ime_darwin.go over the pure rules of ime.go),
// window control (windowctl_darwin.go over windowctl.go: minimize, zoom,
// native full screen, the floating level, size limits, positions,
// activation, frameless windows, custom title bars, child and modal
// windows, vibrancy backdrops), drag and drop in both directions
// (dnd_darwin.go over dnd.go; see "Drag and drop" below), the desktop
// services of phase 12 with the secrets and the trash (see "Desktop
// services" below), global shortcuts, single instance, the app ID and
// Launch Services' launches (see "Shortcuts, single instance and
// launches"), the registration of schemes and file types (package assoc,
// on the app's bundle; ADR-228), and the app's menu bar, popup menus and
// quit requests (see "Menus and quitting"): the whole platform contract
// of phases 12 and 13 (ADR-224). Phase 19 adds the accessibility bridge
// (NSAccessibility, access_darwin.go over the pure rules of access.go;
// see "Accessibility").
//
// # Loop
//
// The UI thread is the process's main thread: [New] must be called there
// (tela.Run is, since package tela locks the main goroutine in an init
// function), and it locks the calling goroutine to it until Run returns.
// Run calls [NSApp run], which owns the loop. The backend is called back
// from AppKit (the window delegate and the content view), from the display
// links, and from a version 0 CFRunLoopSource on the main run loop, in
// kCFRunLoopCommonModes so that it also fires inside AppKit's tracking
// loops (live resize). Wake and Quit signal the source from any goroutine
// (CFRunLoopSourceSignal + CFRunLoopWakeUp), and so does the pacing timer:
// a Go timer set to the shared loop's pacing deadline (Pace) for a frame no
// display link paces, or to the stand-in deadline of a link that has not
// ticked, and stopped otherwise, so an idle app never wakes up. The
// source's perform callback runs a delivery pass of the shared loop
// (internal/platform/internal/loop). A CFRunLoopTimer paced the base
// backend, but on the macOS CI runner it fired about every 100 ms whatever
// its fire date was (10 Hz animations); the Go timer runs on the backend's
// own clock, so the frame is due when it fires.
//
// Frames are paced by a display link per window (link_darwin.go): a frame
// request the loop does not deliver at once starts the window's link, each
// tick records the display signal and runs a pass, and a link nothing
// waits for is stopped after the pass (no ticks while idle). The link is
// -[NSView displayLinkWithTarget:selector:] on macOS 14 and later (a
// CADisplayLink on the main run loop that follows the view's screen), and
// a CVDisplayLink on macOS 13 (its callback, on a CoreVideo thread, only
// flags the window and signals the run loop source; it follows the
// window's screen through windowDidChangeScreen:). A window not on screen
// yet is paced by the timer, and so is everything when no link can be
// made; when a link stops ticking while a frame waits (an occluded window)
// the timer stands in for it after 100 ms, so frames slow down instead of
// stopping.
//
// A delegate callback that queues events (a resize, a close request, a
// focus change) runs a delivery pass itself, so a live resize delivers its
// ConfigureEvent and the forced FrameEvent, and the app presents, before
// AppKit continues. Quit stops the app with [NSApp stop:] and posts an
// application-defined event so that run returns. A panic in the handler
// cannot unwind through the Objective-C frames above the callbacks: the
// callback recovers it, stops the app and Run panics again with the value.
// Every callback runs inside its own autorelease pool.
//
// # Windows and presentation
//
// A window is an NSWindow (titled, closable, miniaturizable and, unless
// FixedSize, resizable; with a full-size content view and a hidden title
// bar when Frameless, see "Window control") whose content view is a plain
// layer-backed container holding TelaView, a registered NSView subclass
// that hosts a CALayer (the layer is set before wantsLayer, so AppKit
// never draws into it; the GPU backend will give the view a CAMetalLayer
// instead and nothing else changes), kept at the container's size; a
// backdrop's NSVisualEffectView goes under it in the container. The view
// is flipped, the layer's contentsScale follows backingScaleFactor, and
// its contentsGravity pins the frame to the top-left corner, pixel for
// pixel. Sizes are points (logical) and the scale is backingScaleFactor.
// Present keeps a copy of the frame (damage-only presents update it) and
// shows it through a swap chain of two or three IOSurfaces (BGRA, tagged
// sRGB; ADR-278): it writes into a surface the layer does not show only
// the rectangles that surface lacks (the damage and what it missed while
// the others were shown) and sets it as the layer's contents inside a
// CATransaction without implicit animations. Without IOSurface it falls
// back to a CGImage of the whole frame (kCGImageAlphaPremultipliedLast,
// Go's image.RGBA layout, sRGB). present_darwin.go lists the quirks.
// The window is ordered front at its first Present. Closing a window
// releases its objects at the next pass, outside any AppKit method that
// might still use them.
//
// # Window control
//
// windowctl_darwin.go, whose top comment lists the AppKit quirks handled
// (after winit's window_delegate.rs and Electron's native_window_mac.mm).
// The requests of package platform map onto AppKit, and the state comes
// back through the window delegate as WindowStateEvents (the shared
// loop's UpdateState; a notification that changes state and size queues
// the state first):
//
//   - Minimize is miniaturize: (a window never shown is miniaturized when
//     it shows) and Activate brings it back with deminiaturize:, then
//     unhides the app, activates it ([NSApp activate] on macOS 14 and
//     later, activateIgnoringOtherApps: on 13; the system may decline) and
//     makes the window key and front. Minimized windows get no frames.
//   - SetMaximized is zoom:, sent at the end of the pass when the zoom
//     differs. The zoom is tracked, not read from isZoomed, which also
//     holds for a window at its maximum size (the size limits clamp the
//     standard frame): every zoom is announced by windowShouldZoom:toFrame:
//     and ends when isZoomed reaches its side; any other resize keeps it
//     only while isZoomed holds. Maximizing a window already at its
//     standard frame only changes the state. FixedSize windows do not zoom
//     (AppKit disables their zoom button).
//   - SetFullscreen is native full screen (toggleFullScreen:, with the
//     FullScreenPrimary collection behavior; a FixedSize window is
//     resizable for its stay), applied at the end of the pass. A request
//     during a transition waits for windowDid…FullScreen: (or the Fail
//     notifications) and 300 ms of settling (a toggle sent from the Did
//     notification was lost on macOS 26), one AppKit ignores is given up
//     after a second, and transitions the user starts become the wanted
//     state. While in full screen and settling, State keeps the zoom,
//     position and minimization from before (isMiniaturized was seen true
//     around a transition) and reads them again after. A window that
//     comes back with another frame than it entered with (a frameless
//     one resized by the app came back at its creation frame on macOS
//     26) gets its frame back once settled.
//   - SetAlwaysOnTop is the floating window level. The size limits are
//     contentMinSize/contentMaxSize (minSize/maxSize of a frameless
//     window's frame, which is its content), with the maximum raised to
//     the minimum; a window outside new limits is resized into them.
//   - Positions are points, y down from the top-left corner of the
//     primary screen (CoreGraphics' global display space; windowctl.go):
//     the top-left of the content area, rounded to whole points, so a
//     reported position given back puts the window in the same place on
//     any screen whatever its scale. HasPosition is always true.
//     WindowOptions.Position is checked against the screens present at
//     creation: the window's frame (title bar included) and the
//     visibleFrame of every NSScreen (without the menu bar and the Dock;
//     NSScreen.screens lists the primary first) go to
//     platform.FitOnScreens, since AppKit only keeps a titled window's
//     title bar below the menu bar of the screen it is on. SetPosition is
//     not checked.
//   - Frameless windows are titled windows with a full-size content view,
//     a transparent title bar, no title, no separator and the standard
//     buttons hidden, as Electron's: the system's shadow, rounded corners
//     and edge resizing (unless FixedSize) come with the titled style, and
//     they become key and main; State reports ClientSideDecorations. The
//     content view covers the frame, so their sizes and limits are the
//     frame's (AppKit's content-rectangle conversions still count a title
//     bar there). The title bar strip sends presses to TelaView, which
//     never moves the window by itself (mouseDownCanMoveWindow).
//   - TitleBarOverlay windows (overlay_darwin.go) are frameless windows
//     with the standard buttons shown, and also report
//     ClientSideDecorations. The buttons are where AppKit puts them, or,
//     when a HitCaption region along the top spans them, centered
//     vertically in its height with AppKit's horizontal inset (Electron's
//     trafficLightPosition): the title bar container view and the views
//     down to the buttons are made as tall as the caption and the
//     buttons' frames moved, again at every pass and delegate
//     notification, since AppKit lays the title bar out anew.
//     TitleBarControls is the buttons' union in TelaView's coordinates
//     (where they are placed), reported with the state; it is empty in
//     full screen (AppKit's auto-hiding title bar holds the buttons, and
//     AppKit's place is restored before the window enters it). The
//     buttons sit above TelaView in the theme frame, so presses on them
//     are AppKit's: the close button asks through windowShouldClose:
//     (a CloseRequestedEvent), minimize and zoom are tracked as any.
//   - Hit regions: a primary press in a HitCaption region starts
//     performWindowDragWithEvent: (the window server moves the window and
//     may keep the release), a primary double click there by the shared
//     rule (platform.CaptionClicks) performs the user's title bar action
//     (AppleActionOnDoubleClick: Maximize and Fill zoom, Minimize
//     minimizes, None does nothing; the older AppleMiniaturizeOnDoubleClick
//     when unset), and other buttons and Control-clicks there are
//     swallowed (macOS has no window menu). Neither the press nor its
//     drags and release are delivered; a move without buttons ends the
//     sequence. performWindowDragWithEvent: returns at once and the
//     release may never come, so the drag's press is followed through
//     +[NSEvent pressedMouseButtons] and the cursor in the passes until
//     the primary button is up (resize_darwin.go): a press that never
//     left platform.CaptionDragThreshold and did not move the window is
//     a CaptionClickEvent (ADR-252, ADR-257). HitResize… regions (the
//     app's resize handles, ADR-257) start the backend's own resize loop
//     while the window can be resized (not FixedSize, zoomed or in full
//     screen): AppKit has no call that starts the window server's resize
//     from an event, so the press's drags set the frame from the press's
//     frame and the cursor's motion within the size limits (MinSize, else
//     platform.ResizeFloor at the press; no snapping to the screen's
//     edges, which only the window server's own resize does), and the
//     handles show the two-way resize cursors of AppKit's frame (the
//     diagonals from frameResizeCursorFromPosition:inDirections: on
//     macOS 15, the private _windowResize…Cursor class methods before,
//     both behind respondsToSelector:, as winit does; ADR-261).
//     HitMinimize, HitMaximize, HitClose and HitClient
//     regions are content; hover is delivered everywhere.
//   - A child window is an AppKit child window (addChildWindow:ordered:
//     NSWindowAbove) while it and its parent are shown, and is detached
//     when hidden or closed: AppKit keeps it above the parent, moves it
//     with the parent and hides it with the parent's minimization. One
//     without a position opens centered on its parent. Separate windows,
//     not sheets (ADR-224).
//   - A modal child, while shown, disables its parent's standard buttons
//     (EnableWindow(parent, FALSE) on Win32), and whenever the parent
//     becomes key (a click, Command-`, Mission Control), is clicked or is
//     asked to close, the child is brought forward with the focus instead
//     (the parent reports no focus and no close request). Hiding or
//     closing it enables the buttons again and gives the focus back to the
//     parent. Core drops the parent's input as on every backend.
//   - Backdrops: Mica, MicaAlt and Acrylic put an NSVisualEffectView
//     (behind-window blending, following the window's active state) with
//     the material of platform.Backdrop under TelaView, and make the
//     window non-opaque with a clear background and TelaView non-opaque,
//     so the frame's premultiplied alpha shows the material
//     (platform.AlphaPresenter); default and none remove it and make the
//     window opaque again. SetTitleBarColors does nothing.
//   - Transparent windows (ADR-249; transparent_darwin.go): the frameless
//     window non-opaque with a clear background, no shadow, not
//     resizable by AppKit (the app's resize handles are); ignoresMouseEvents
//     while the pointer is over a pixel under platform.InputAlpha, until
//     the cursor is over the input mask again, which a global monitor of
//     mouse moves signals (ADR-257; a slow poll beside it, the 16 ms one
//     without it); a resting cursor over such a pixel is let through at
//     Present, windowDidMove: and windowDidResize:, so a press no move
//     preceded is not swallowed. The handles' transparent pixels are
//     presented with platform.HandleAlpha, so the window server hit-tests
//     them (ADR-261). A backdrop is the material behind the input mask's
//     shape (NSVisualEffectView.maskImage).
//
// # Input
//
// The content view is the window's first responder and receives the
// NSResponder methods (input_darwin.go, whose top comment lists the AppKit
// quirks handled, following winit):
//
//   - Keyboard: keyDown:, keyUp: and flagsChanged: go through the macOS
//     half of internal/keyboard (virtual key codes, AppKit's characters,
//     the modifier keys from the change of modifierFlags) and the window's
//     held-key set: key events only while the window is key, synthetic
//     releases of the held keys before FocusEvent{false}, no release for a
//     key pressed before the focus came. ISO keyboards are read from
//     HIToolbox (KBGetLayoutType). Command and Control key downs are taken
//     in performKeyEquivalent:, where AppKit offers them first (some never
//     reach keyDown:), and the NSApplication subclass TelaApplication hands
//     the key window the releases of keys let go while Command is held,
//     which AppKit's sendEvent: swallows. Repeats are AppKit's (isARepeat).
//     While a text field has an IME session, key downs without Command go
//     through the input method first (next section).
//   - Pointer: the left, right and other buttons (buttonNumber 2 middle, 3
//     back, 4 forward), drags, moves and enter/leave from one tracking area
//     (active always, so hover works in inactive windows; enabled during
//     drags). Positions are points in the flipped view; a press keeps the
//     pointer (AppKit sends the drags and the release to the view that got
//     the press) and a leave during it waits for the release. The first
//     click on an inactive window reaches the app (acceptsFirstMouse:).
//     Clicks are counted by the layers above with the shared double-click
//     rule (ADR-192). A Control-click stays a primary press with ModCtrl,
//     as AppKit and Chromium's event builder report it; core makes it a
//     context click under the Mac flavor (OnContextMenu, no click).
//   - Scroll: precise deltas (touchpads, the Magic Mouse) are Delta in
//     points, other wheels Steps in lines, both with the DOM's signs (the
//     user's natural scrolling setting is already in AppKit's deltas); the
//     touchpad's gesture phases map to ScrollPhaseUpdate and End (an End
//     only after the window's gesture delivered an update: a touch that
//     never scrolled, mayBegin then cancelled, ends nothing), and the
//     momentum events AppKit adds after the fingers lift are dropped, since
//     the layers above fling from the gesture (ADR-057). A pinch
//     (magnifyWithEvent:) is the wheel with Ctrl (platform.PinchScroll).
//   - Cursors: cursor rectangles, and CursorNone hides the cursor while the
//     pointer is in the view (+[NSCursor hide], balanced by unhide).
//   - Pointer lock (pointerlock_darwin.go, ADR-404): the window server holds
//     the cursor still, hidden, and Motion is deltaX and deltaY, which have
//     the system's acceleration. A pointer outside the view, or at its edge,
//     is held in the middle and put back at the end. Losing the key window,
//     the Dock, hiding the window or the app, and an open menu end it.
//
// # IME
//
// TelaView conforms to NSTextInputClient (declared at class registration,
// so NSView gives it an NSTextInputContext; should the runtime lack the
// protocol, the view makes its own context). The session the app hears of
// (IMESessionEvent) is the window's key status plus a non-nil text input
// state whose purpose is not a password; the protocol calls are ignored
// outside it.
//
//   - Each protocol call that changes the composition is one IMEEvent:
//     setMarkedText:selectedRange:replacementRange: the Preedit, with the
//     selected range as its cursor (empty text: the composition ends);
//     insertText:replacementRange: a Commit, ending the composition;
//     unmarkText a Commit of the marked text (NSTextView keeps it). The
//     strings are NSString or NSAttributedString and the ranges UTF-16
//     code units of the document the IME sees, the committed text with
//     the preedit at the caret; ime.go converts them to the contract's
//     UTF-8 offsets (the selected range of setMarkedText: is mapped over
//     the NULs the backend drops), turns a replacement range that covers
//     the preedit or the selection into DeleteBefore/DeleteAfter, and
//     applies its own events to a copy of the surrounding text, so several
//     calls between two states of the app read a consistent document. As
//     soon as the app has handled the last queued event whose edit the
//     copy holds (the backend's handler wraps the app's), the copy is the
//     app's last reported state again, also when the app rejected the text
//     and reported the same state as before; edits that never reach the
//     app are forgotten at the end of a pass that leaves nothing queued.
//   - markedRange, selectedRange and attributedSubstringForProposedRange:
//     answer from that document (selectedRange is NSNotFound without
//     surrounding text, as in winit); firstRectForCharacterRange: is the
//     cursor area converted to screen coordinates for every range;
//     validAttributesForMarkedText is empty and characterIndexForPoint:
//     NSNotFound.
//   - Keys: during a session a key down without Command goes to
//     interpretKeyEvents: and its KeyEvent is decided when that returns
//     (imeInput.endKey): delivered after doCommandBySelector: (the IME
//     passed it on: Backspace, arrows, Return, also after a commit, as
//     Korean IMEs do), not delivered when the IME composed or a
//     composition was in progress (the release is then dropped too), and
//     delivered with its Text and no IMEEvent when insertText: brought
//     that same text without a composition, so typing with the US layout
//     gives the same events with and without a field. A dead key becomes
//     the marked accent and then a commit of the composed character.
//   - Calls outside a key event (a candidate clicked, the emoji picker, a
//     commit when the window resigns key) run a delivery pass.
//   - The session ends before FocusEvent{false} and starts after
//     FocusEvent{true}; SetTextInput(nil) ends it and a new state restarts
//     it. Ending it during a composition, and ResetTextInput, forget the
//     preedit first and then discardMarkedText, ignoring what the input
//     method calls back meanwhile. A cursor area change is
//     invalidateCharacterCoordinates at the end of the pass.
//   - A password field has no session (its keys never reach the input
//     method) and turns HIToolbox's secure event input on while the window
//     is key, as NSSecureTextField does. Purpose and Multiline change
//     nothing else.
//
// Not reported yet: pen and tablet fields (a pen moves the pointer as a
// mouse), and a PointerCancel when the OS takes a press away (other than
// a drag's).
//
// # Drag and drop
//
// dnd_darwin.go, whose top comment lists the AppKit quirks handled (after
// Chromium's web_drag_dest_mac and web_drag_source_mac); the Data mapping
// is the clipboard's (pasteboard.go).
//
//   - Target: TelaView is the window's NSDraggingDestination, registered
//     for the well-known pasteboard types, the file promise types, the
//     roots of the type hierarchy, the custom types of the app's own
//     drags and the types of other apps' drags, learned as each starts
//     (AppKit calls a view only for a drag offering one of its registered
//     types; ADR-237). A type without a MIME type is
//     "application/x-uti." and its identifier; file promises are
//     MIMEURIList, received into a drop folder before a DragDrop that
//     comes after performDragOperation: returned. draggingEntered: is DragEnter and
//     draggingUpdated: DragOver when the position (flipped view points),
//     the modifiers or the allowed effects changed; both deliver the event
//     synchronously (a pass inside the call; inside a running pass the
//     event waits and the previous answer is returned) and return the
//     sticky answer of SetDropEffect as an operation of the source's mask.
//     Allowed is draggingSourceOperationMask (generic counts as move);
//     Types are the dragging pasteboard's, normalized as the clipboard's.
//     draggingExited: is DragLeave; performDragOperation: reads the types
//     the app named (else the well-known ones) with the clipboard's
//     readers, delivers DragDrop and returns whether the final effect
//     accepts; nothing follows a drop. A pointer over the window leaves
//     before DragEnter, and no pointer events are delivered while the drag
//     is over it.
//   - Source: StartDrag needs a held press in the window (its NSEvent, or
//     its latest drag's, is kept for beginDraggingSessionWithItems:);
//     one drag at a time. The items are the clipboard's (one per URI, as
//     Finder writes files), the image the first item's contents at the
//     hotspot under the pointer; without an image every item shows its
//     file's or its type's icon. The window's sequence ends with a
//     PointerCancel and the rest of it is dropped; the view is the
//     NSDraggingSource, and draggingSession:endedAtPoint:operation: is the
//     DragDoneEvent. The app's own windows get the target events with
//     FromApp, and read its Data as it is.
//
// # Desktop services
//
// services_darwin.go has the overview; dialog.go and services.go are the
// pure halves, tested on every OS.
//
//   - OpenURI and OpenPath: -[NSWorkspace openURL:] (a folder opens in the
//     Finder).
//   - File dialogs: NSOpenPanel and NSSavePanel (dialog_darwin.go). With a
//     parent window on screen, a sheet on it; without one, a separate
//     modeless panel (beginWithCompletionHandler:), so the loop runs as
//     usual. Filters become allowed content types (UTType from "*.ext");
//     an open panel filters other globs with its delegate, a save panel
//     drops them; several filters get a "Format:" popup. done runs once,
//     from a later pass; cancel is nil and nil.
//   - Message boxes: NSAlert, a sheet on the parent, or without one a
//     modeless free-standing panel whose buttons answer through a helper
//     (no runModal: the app's other windows keep working; ADR-237).
//   - Trays: NSStatusItems (tray_darwin.go) with a 1x and 2x image, the
//     tooltip, and an NSMenu, which opens on any click; without a menu a
//     click is TrayActivated.
//   - Secrets: the login keychain's generic passwords, service the app ID
//     and account the name (secret_darwin.go); any goroutine.
//   - Trash: -[NSFileManager trashItemAtURL:resultingItemURL:error:]
//     (trash_darwin.go), which never deletes; any goroutine.
//   - Notifications: UNUserNotificationCenter, only from an app bundle with
//     a bundle identifier (notify_darwin.go); without one Notify returns
//     ErrUnsupported naming tela run. A click after the process ended is
//     the LaunchEvent of the notification's link (ADR-400).
//   - The desktop surfaces of contract v16 (surfaces_darwin.go): the
//     login item of SMAppService.mainAppService (a bundle, macOS 13+),
//     the Dock menu of the tasks (applicationDockMenu:, a click is a
//     LaunchForwarded LaunchEvent), NSDocumentController's recent
//     documents; any goroutine.
//   - The media session: MPNowPlayingInfoCenter and
//     MPRemoteCommandCenter (mediasession_darwin.go, ADR-340).
//   - The screen kept on: a power assertion of IOKit (awake_darwin.go,
//     ADR-375).
//   - The network: SystemConfiguration's reachability of 0.0.0.0
//     (network_darwin.go, ADR-375).
//   - The number on the icon: the badge of the Dock tile
//     (badge_darwin.go, ADR-375).
//   - Unsaved changes: the window's documentEdited (unsaved_darwin.go,
//     ADR-375).
//   - The share sheet: NSSharingServicePicker (share_darwin.go, ADR-375).
//   - The location: CoreLocation, only for a program whose Info.plist has
//     the text of the question (location_darwin.go, ADR-375); any
//     goroutine.
//
// # Shortcuts, single instance and launches
//
// shortcut_darwin.go and launch_darwin.go have the details and the quirks;
// shortcut.go, instance.go and instance_unix.go are the pure halves
// (instance_unix.go builds on Linux too, for its tests).
//
//   - Global shortcuts are Carbon hot keys (RegisterEventHotKey on the
//     application event target, with kEventHotKeyExclusive): no
//     permission prompt, presses and releases. Super is Command, Alt
//     Option; a named key has its fixed virtual key code, a character the
//     code of the key that types it in the current keyboard layout
//     (UCKeyTranslate over every key code, plain then with Shift, cached
//     per input source), else the ANSI layout's. When the user selects
//     another layout (the distributed notification
//     kTISNotifySelectedKeyboardInputSourceChanged), the hot keys whose
//     character another key types now are registered again on it, and a
//     status that changes with it is a new ShortcutStatusEvent (ADR-237).
//     The status is queued:
//     ShortcutBound with the trigger as macOS shows it ("⌃⌥⌘K"),
//     ShortcutTaken for eventHotKeyExistsErr (another app, or this one,
//     holds the combination), ShortcutFailed otherwise. One Carbon handler,
//     installed once per process, turns kEventHotKeyPressed and Released
//     into ShortcutEvents (a held hot key is one press). The hot keys are
//     unregistered when Run returns.
//   - SetAppID keeps the ID; no service needs it yet.
//   - Single instance: an exclusive flock on <TMPDIR>/tela-<app ID>.lock
//     (the per-user temporary folder; a hash of the ID when it is not a
//     plain name or the socket path would pass sun_path's 104 bytes) makes
//     the first process, which listens on tela-<app ID>.sock beside it
//     (mode 0600, a stale one removed first). A second process connects,
//     gets the first's PID, yields the activation to it
//     (yieldActivationToApplication:, macOS 14), sends its Launch and
//     waits for the ack (versioned frames, 1 MiB and 3 s at most), then
//     returns false. The first acknowledges a launch once the backend has
//     queued it for the main thread, where it becomes a LaunchEvent; after
//     Run returned it refuses it unacknowledged, so the second process
//     gets an error and runs on its own. Run's return closes the listener
//     (removing the socket) and releases the lock.
//   - Launches: the app delegate's application:openURLs: (the URLs and
//     files Launch Services hands a bundled app) is one LaunchEvent
//     (LaunchOpened), file URLs as paths, whether or not the app claimed
//     single instance; the URLs that start the app come the same way,
//     after the start's own Launch, and a second process's are
//     LaunchForwarded. Every launch is delivered when it arrives: core
//     holds the app-scoped events that come before the first commit
//     (ADR-253). NSTreatUnknownArgumentsAsOpen is registered as NO, so AppKit does
//     not turn the command-line arguments into launches too.
//
// # Menus and quitting
//
// menu_darwin.go and quit_darwin.go have the details; menu.go is the pure
// half.
//
//   - The menu bar is NSApp.mainMenu, the same for every window. Tela puts
//     the app menu first, titled with CFBundleName (else the process
//     name): About, the app items of SetAppMenu, Services
//     (NSApp.servicesMenu), Hide ⌘H, Hide Others ⌥⌘H, Show All, Quit ⌘Q;
//     the app's menus follow. Until SetAppMenu, and after
//     SetAppMenu(nil, nil), the default bar has the app menu, an Edit
//     menu (Undo, Redo, Cut, Copy, Paste, Select All) and a Window menu
//     (Minimize ⌘M, Zoom, Bring All to Front, then AppKit's window list),
//     so every Tela app has a working ⌘Q, ⌘H, ⌘M and edit keys. The
//     backend's own labels are English (an i18n gap).
//   - An app item's choice is an app-scoped AppMenuEvent. Role items send
//     AppKit's standard actions to the first responder and are not
//     reported: TelaView implements undo:, redo:, cut:, copy:, paste: and
//     selectAll: by delivering the role's standard key press under the Mac
//     flavor (⌘Z, ⇧⌘Z, ⌘X, ⌘C, ⌘V, ⌘A) as KeyEvents, so text fields
//     act on a menu click as on the key; the window roles are NSWindow's
//     performMiniaturize:, performZoom: and performClose:. The Window and
//     Help menu roles set NSApp.windowsMenu and helpMenu; AppKit finds the
//     Edit menu by its title. Automatic enabling grays out the edit items
//     unless a TelaView is key, and disabled items have no action.
//   - Accelerators are key equivalents (CmdOrCtrl is Command): the main
//     menu sees a key down first, so a key that chooses an item is not
//     delivered (its release is dropped too), and a key no item has is
//     delivered as before. An accelerator that does not parse, or whose
//     key has none (media keys), is not shown and does not fail the menu.
//   - Window.SetMenu returns ErrUnsupported: a window's own bar is drawn
//     by kit (ADR-224). Window.PopupMenu is an NSMenu shown at the window
//     point with popUpMenuPositioningItem:atLocation:inView: on TelaView,
//     started from a run loop block outside any pass, one at a time; the
//     chosen ID, or 0, goes through the loop, and Quit cancels the
//     tracking.
//   - Quitting: Cmd+Q, the app menu's Quit, the Dock and a logout or
//     restart end in -[NSApplication terminate:], whose own implementation
//     calls exit() (after the delegate's NSTerminateNow, or the YES of
//     replyToApplicationShouldTerminate: after NSTerminateLater, which
//     waits in NSModalPanelRunLoopMode inside terminate:): Run would never
//     return. TelaApplication overrides terminate:, as Chromium and
//     Electron do. It delivers a QuitRequestedEvent in a pass at once; if
//     the app quits, terminate: just returns (no exit(): Run returns, and
//     a logout goes on, since the quit Apple event is answered without an
//     error); if the pass ended with no Quit and nothing the app opened
//     meanwhile is pending (a dialog or alert, a modal window, an
//     undelivered answer), AppKit's terminate: is called with the delegate
//     answering NSTerminateCancel, which cancels a logout; while something
//     is pending (an unsaved-changes alert from OnQuit), terminate: runs
//     the app's events itself until the app decides. A request while one
//     waits, or terminate: from inside a pass, is delivered in the next
//     pass and accepted.
//
// # Accessibility
//
// The NSAccessibility bridge of contract v5 (ADR-246), after AccessKit's
// macOS adapter, with roles after W3C Core-AAM 1.2; access_darwin.go has
// the details and access.go the pure half.
//
//   - Activation: the first query of the tree that reaches TelaView or
//     TelaWindow (VoiceOver, Accessibility Inspector, any AX client): the
//     children (accessibilityChildren, the AXChildren attribute and its
//     array helpers), the focused element or a hit test, in either API,
//     queues AccessibilityEvent{Active: true}; until then nothing of the
//     bridge runs. The window answers these itself
//     (access_host_darwin.go): a client in another process did not reach
//     the view's methods through AppKit's own answers. The answer is what exists (nothing before the first
//     update, which posts a layout change). There is no deactivation:
//     AppKit does not say when the last client leaves, so the window
//     stays active until it closes (the contract allows it).
//   - Elements: TelaView, an ignored view, stands for the root, and its
//     accessibilityChildren are the root's exposed children. Every other
//     exposed node is a TelaAccessElement, an NSAccessibilityElement
//     subclass made at run time, created when AppKit first needs it and
//     kept by node ID. Nodes that AccessNode.Ignored reports give their
//     place to their children; the children of ARIA's "children
//     presentational" roles (button, checkbox, image, slider, tab...) and
//     of text fields are not exposed. An element whose node is gone or
//     no longer exposed posts AXUIElementDestroyed, is released and, while
//     an AT still holds it, answers as nothing. Answers come from the
//     latest tree (an immutable AccessTree, held atomically) on any
//     thread: an AT in another process is answered on the main thread,
//     but an AX client in the process itself may be answered on its own.
//     Off the main thread, coordinates come from the view's screen
//     rectangle recorded at each update and window move, and the
//     activation and actions reach the loop through a locked inbox.
//   - Attributes: role, subrole and role description (Core-AAM; AppKit's
//     localized description where it knows the subrole, and for the web
//     subroles it calls "group" the app's text (Desktop.SetStrings), else an
//     English one), the name as accessibilityLabel
//     (AXDescription), or as AXTitleUIElement when it is the text of a
//     control's only label, or as the value of an option, the description as
//     accessibilityHelp, the placeholder, the value (text, 0/1/2 for
//     toggles, a tab's selection, a heading's level, a range's number with
//     aria-valuetext as AXValueDescription, min and max), enabled, focused,
//     required, expanded, selected, modal, disclosed, disclosure level and
//     the rows above and below of tree items and the rows of treegrids
//     (AXOutlineRow is the subrole of tree items alone, as in Core-AAM,
//     Chromium and WebKit), the sort direction, AXIndex, AXRows of tables
//     and trees, selected children, rows and cells, the visible children of
//     a scroll container, the URL of links, the orientation, the frame in
//     screen points (window logical pixels are points), parent, children, window,
//     and hit testing (deepest exposed node, the last child on top).
//     A text that is an AXTitleUIElement names its controls in
//     AXServesAsTitleForUIElements.
//     isAccessibilitySelectorAllowed: offers only the methods that apply to
//     the node's role, states and actions.
//   - Tables (AccessTree.Table, computed when a client first asks): a cell's
//     AXRowIndexRange and AXColumnIndexRange count what is in the tree, from
//     0, as AXRows, AXRowCount, AXColumnCount and AXCellForColumnAndRow do;
//     AXARIARowIndex, AXARIAColumnIndex, AXARIARowCount and
//     AXARIAColumnCount count the whole table, from 1 (as Chromium). The
//     headers are AXColumnHeaderUIElements and AXRowHeaderUIElements. There
//     are no AXColumn elements and no AXHeader: the tree has no node for them.
//     Nor has it one for a scroll bar, so AXVerticalScrollBar is not there.
//   - Relations and the attributes of the web (AXWebConstants.h, macros
//     that WebKit and Chromium gave before the SDK had them), listed only
//     when a node has them: the elements a node controls
//     (AXLinkedUIElements), AXDescribedBy, AXErrorMessageElements of an
//     invalid node, AXInvalid, AXARIACurrent, AXKeyShortcutsValue and
//     AXLanguage (inherited). An ignored node named by a relation stands
//     for its exposed children; one that is not in the tree is left out.
//     The focused element is the active descendant of the focused node
//     when it has one (AXActiveElement too), as in Chromium and WebKit.
//   - The AX server reads elements through the older attribute API
//     (accessibilityAttributeNames, accessibilityAttributeValue:, the
//     parameterized and settable variants, accessibilityIsIgnored), and
//     AppKit's bridge from it does not see a run-time subclass's methods
//     (on macOS 26 every attribute but AXWindow read nil, and AX clients
//     saw no element). TelaAccessElement implements that API itself,
//     each attribute answered by its own method (access_attr_darwin.go),
//     as Chromium's and WebKit's elements do, and the name-based action
//     API too (NSAccessibilityElement does not implement it).
//   - Text (text fields, and texts as AXStaticText): the number of
//     characters, the selection and setting it, the selected text, strings
//     for ranges, lines, the insertion line and the visible range (the
//     whole text), in UTF-16 (the tree's selection is in code points).
//     Lines are those on the screen, soft wraps included, and ranges have
//     the frames of their characters and are found by position
//     (AccessNode.Layout, computed when a client first asks); without a
//     layout, lines are hard lines and a frame is the element's.
//     Attributed strings have the font, the colors, underline,
//     strikethrough and the language: the font's name is its family, as the
//     tree has no PostScript name. A text in the selection of the static
//     text answers its part of it, and setting it selects in that text.
//   - Actions, queued as AccessActionEvents: press (default action),
//     increment, decrement, show menu, setting the focus, a text field's
//     value and selection, the number of a slider, spinbutton or splitter
//     (a step toward it when the node only steps), expanded and disclosed (expand, collapse),
//     selecting an item (added to the selection where several can be, its
//     default action when it has no other) and unselecting it, the selected
//     children and rows of a container, and AXScrollToVisible
//     (scroll into view) through accessibilityActionNames and
//     accessibilityPerformAction:. Only the node's own actions run. There
//     is no AXConfirm nor AXCancel (the contract has no such action), and AX
//     has no action to scroll by a page.
//   - Notifications, from comparing the trees before and after each
//     update: UIElementDestroyed, LayoutChanged (the exposed structure
//     changed), RowCountChanged, ValueChanged, TitleChanged,
//     SelectedTextChanged (for the static text, on the texts at the two
//     ends of the selection), SelectedChildrenChanged (on the item's
//     container; SelectedRowsChanged or SelectedCellsChanged on a table),
//     RowExpanded and RowCollapsed for tree items and rows, AXExpandedChanged for others, AXInvalidStatusChanged,
//     AXCurrentStateChanged, AXSortDirectionChanged, FocusedUIElementChanged,
//     and AnnouncementRequested on the window with the announcement and
//     its priority (assertive: high, polite: medium).
package cocoa
