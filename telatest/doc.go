// Package telatest tests Tela UIs without a window: it mounts a tree in a
// headless window, simulates a user with real pointer and key events, finds
// elements by role and text like Playwright, and compares the pixels with
// goldens.
//
//	func TestCounter(t *testing.T) {
//	    app := telatest.Mount(t, Counter(), telatest.Size(400, 300))
//	    app.Click(telatest.ByRole("button", "Increment"))
//	    app.ExpectText("Count: 1")
//	    app.Golden("counter.png") // testdata/counter.png; TELA_UPDATE=1 regenerates
//	}
//
// # Locators
//
// [ByRole], [ByText] and [ByClass] describe an element by what a user (or
// an assistive technology) sees, resolved against the semantics tree each
// time they are used; [ByTestID] finds the element that carries an
// h.TestID, for those a user cannot name (like data-testid, it is not in
// the aria snapshot). A locator that matches none or several elements makes
// an action fail with the aria snapshot and the closest names; narrow it
// with [Locator.Filter] and [Locator.Nth]. Hidden elements are never
// matched.
//
// # Actions and auto-wait
//
// [App.Click] (with [Right] for the secondary button and [Delay] for a held
// one), [App.DoubleClick], [App.Tap], [App.LongPress], [App.Hover],
// [App.Focus], [App.Scroll], [App.Drag], [App.DragBy], [App.Press],
// [App.Type] and [App.Fill] act like a user. The pointer actions move the
// pointer to the element's center and send pointer events through
// hit-testing and the gesture arena (hover and :active states, focus on
// press, click counts, drags); Tap and LongPress use a touch pointer, and so do
// [App.Finger], which is moved by hand, and [App.PinchAt]. [App.TouchpadPinchAt]
// is the pinch of a touchpad, the wheel with Ctrl. The keyboard
// actions send key events to the focused element (typing into a focused
// text field; Fill replaces a field's value like Playwright's fill).
//
// Before acting, an action waits until the element is visible, enabled, in
// view and not covered by another element. Before and after, the app is
// settled: pending state updates are applied and frames run, advancing the
// app's clock to each one, until nothing is dirty and no animation or
// scroll fling is running: transitions (hover:, focus:, dark: changes with
// transition classes) and finite animations run to their end, so a
// screenshot after an action shows the settled state. Infinite animations
// (animate-spin, animate-pulse) are never waited for, and use [App.Advance]
// to step them. An app that never goes quiet otherwise (a goroutine that
// updates state all the time) is not waited for either: the first time it
// is logged, and actions then run only a few frames. Both are decided in
// app time ([Timeout] of it), so a slow machine never cuts a finite
// animation short. Settling also waits, in real time, for the
// tela.UseAsync runs in flight, so what loads is loaded by the time a
// query or an action returns; a run that has not returned within the
// [Timeout] fails the test, naming it ([NoSettle] is how a test looks at a
// loading state). Between two failed tries a wait moves the clock to the
// app's next deadline (a UseTimeout, say) when nothing else is due, and
// not at all when nothing is on the clock: what it waits for then comes
// from a goroutine, so a caret's blink phase never depends on the
// machine's speed.
//
// [App.Advance] moves the clock by hand: it is how a test waits for a
// long-press timer, an animation or a fade. To capture the frames of an
// animation, mount with [NoSettle]: actions, screenshots and the queries
// ([App.AriaSnapshot], [App.Count], [App.Bounds], [App.Stats],
// [App.Cursor]) then leave running animations where they are, and only
// Advance moves them. [App.Film] does it for one action: it
// returns the frames of the motion the action starts, on an app mounted
// either way.
//
// The expectations ([App.ExpectText], [App.ExpectNoText], [App.ExpectRole],
// [App.ExpectCount], [App.ExpectFocused], [App.ExpectValue],
// [App.ExpectAria] and [App.Expect]) retry until they hold or the [Timeout]
// expires, letting the app's clock run (a frame, or to its next deadline)
// when something is on it, and a moment of real time pass between tries,
// so state set by a goroutine arrives (under [NoSettle] the first try does
// not move the clock: it handles only the work due).
// [App.Expect] checks
// the states of an element ([Checked], [Disabled], [Expanded], [Selected],
// [Pressed], [Focused], [HasName], [HasValue]) without matching strings of
// the aria snapshot.
//
// [App.ClickAt] and [App.DragFromTo] act at window coordinates, for what a
// locator cannot name; [App.Bounds] returns an element's box as a tela.Rect.
// [App.PixelAt] reads the frame, [App.Measure] returns the work the tree
// did during some actions, and [MountFunc] is Mount for one component.
// [MountApp] mounts a tela.App's Root in the app's own window (its size,
// root class, color scheme, theme and class aliases, and the fields of the
// OS window: Title, size limits, Frameless, Hidden, Placement, OnClose...),
// the App that tela.Main runs and `tela snapshot` reads from the package;
// [FromApp] gives the settings that shape what is drawn to Mount, Render and
// the other entry points.
//
// # Windows
//
// An app has one window per tela.Window that is mounted, besides its main
// window. The headless backend plays a fake window manager: it
// grants every request at once, gives hidden and minimized windows no
// frames, and records parents, modality, hit regions and caption presses.
// The app still builds and runs the effects of a hidden or minimized
// window, as on a desktop: a tray item clicked while the main
// window is hidden updates its state, its tray menu and the windows it
// opens; settling waits for that work, and the window draws it when shown.
//
// An [App] is scoped to one window. Mount returns the one of the main
// window; [App.Windows] lists the open windows (in the order they opened,
// the main window first), [App.Window] selects one by title, [App.WindowAt]
// by index and [App.LastWindow] is the newest, and [App.WaitForWindow] runs
// a step and returns the window it opened, like Playwright's
// context.pages() and page.waitForEvent('popup'). Each returns an App with
// the same queries, actions, expectations, goldens and pixels as the main
// one, working on that window: it is always the same App for the same
// window.
//
//	settings := app.WaitForWindow(func() {
//	    app.Click(telatest.ByRole("button", "Settings"))
//	})
//	settings.ExpectText("Preferences")
//	settings.Golden("settings.png")
//
// Selecting a window waits for it to open, like a locator waits for its
// element; the clock, settling and the end of the app belong to the whole
// app, so an action in one window waits for the work it causes in the
// others. A pointer press or a key in a window that is not the active one
// activates it first, as the user clicking or typing there does.
//
// The window itself: [App.Title], [App.WindowState] (tela.WindowState, as
// UseWindow sees it), [App.WindowSize], [App.Placement], [App.Modal],
// [App.Parent], [App.Blocks], [App.BlockedBy] and [App.Closed]; the
// expectations [App.ExpectTitle], [App.ExpectWindowState] (with [Maximized],
// [Fullscreen], [Minimized], [Hidden], [Active] and [ClientDecorations]),
// [App.ExpectClosed], [App.ExpectWindowCount] and [App.ExpectNoWindow]. What
// the user does with the window manager: [App.RequestClose] (the close
// button), [App.Minimize], [App.Maximize], [App.Unmaximize],
// [App.SetFullscreen], [App.Restore], [App.MoveWindow], [App.Resize] and
// [App.BringToFront]. A window blocked by a modal one drops input.
//
// Custom title bars: [App.HitRegions] and [App.HitAt] read the regions
// h.WindowDrag and h.WindowControl send to the OS, a click on the drag area
// ([App.Click], [App.ClickAt], [App.DoubleClick]) is the OS's press
// ([App.CaptionDrags], [App.WindowMenus], a double click maximizes), and the
// controls are buttons that act on click. A [TitleBarOverlay] window keeps
// the OS's buttons over the content where the test says ([TitleBarControls],
// [App.SetTitleBarControls], [MacTitleBarControls] under [PlatformKeys]
// ("darwin")): [tela.WindowState].TitleBarControls reports them.
//
// Transparent windows: a [Transparent] window's screenshots and goldens
// keep the alpha of the frame (a PNG with transparent pixels where the app
// paints nothing), and pointer actions over its (nearly) transparent
// pixels go to what is below the window, as on the desktop: they reach
// nothing ([App.TakesInput]). [NoCompositing] and [App.SetCompositing]
// play a desktop that cannot show transparency (X11 without a compositing
// manager), where the window is opaque.
//
// The app's menu bar (desktop.AppMenuBar): [App.AppMenuBar],
// [App.AppMenuItems] and [App.ChooseAppMenuItem]. The headless desktop has
// the platform's app bar by default, as macOS; [WithUnsupported] and
// [App.Unsupported] with [AppMenu] play Windows (every framed window gets the
// bar) and, with [NativeMenus] too, Linux. kit's menus stay drawn unless
// [PreferNativeMenus].
//
// Quitting: [App.ExpectQuit] waits for tela.Quit or a close request of the
// main window without an OnClose; the app is then over, as when tela.Main
// returns: every window unmounted, the cleanups of the effects run, and
// further use fails the test. [App.HasQuit] and [App.ExpectRunning] check
// that it did or did not. [App.RequestQuit] plays the OS asking the app to
// quit (macOS's Cmd+Q: [OnQuit]). The window options ([Title], [MinSize],
// [MaxSize], [FixedSize], [Frameless], [TitleBarOverlay], [Transparent], [AlwaysOnTop], [TitleBar], [Backdrop], [StartHidden],
// [Icon], [Placement], [OnClose], [OnQuit], [Screen]) set the main window's fields
// for Mount.
//
// # Drag and drop
//
// The headless backend plays the operating system's part in HTML drag and
// drop. [App.DragTo] drags an h.Draggable element to another element,
// [App.DragToWindow] to one in another window of the app, and
// [App.DropOutside] ends a drag in another application; [App.DropFiles]
// and [App.DropData] drop what another application drags (build it with
// [DragFiles], [DragText], [DragHTML], [DragPNG], [DragType]). They return
// the effect the app accepted, tela.DropNone for a refusal. The steps they
// are made of can be used alone, to test drag-over styling or inspect the
// data: [App.StartDrag], [App.HoverDrag], [App.LeaveDrag],
// [App.CancelDrag], [App.DropOn] and [App.ActiveDrag]; the options
// [Carrying], [Allowed], [Modifiers] and [Steps] shape them.
//
//	app.DropFiles(telatest.ByTestID("upload"), filepath.Join(t.TempDir(), "photo.png"))
//	app.StartDrag(telatest.ByTestID("card-7"))
//	app.HoverDrag(telatest.ByTestID("column-done"))
//	app.ExpectText("Release to move here")
//	app.DropOn(telatest.ByTestID("column-done"))
//
// # System settings
//
// [App.SetDarkMode], [App.SetReducedMotion], [App.SetHighContrast],
// [App.SetCoarsePointer], [App.SetAccessKeyCues], [App.SetTextScale],
// [App.SetAccentColor] and [App.ClearAccentColor] change what the system
// says while the app is mounted, as the user does in the system's settings;
// the components that read the setting rebuild. The options [Dark],
// [ReducedMotion], [HighContrast], [CoarsePointer], [TextScale] and
// [AccentColor] set it at Mount.
//
// [PlatformKeys] gives the app another platform's key conventions (the text
// fields' bindings, the events' CmdOrCtrl, what "ControlOrMeta" presses),
// so a test of Command shortcuts runs on any OS.
//
// # Textures
//
// An element that shows a tela.Texture (h.Texture) is found like any other
// ([ByTestID], or [ByRole]("img", name) when it has an AriaLabel), and the
// test plays the application's producer. [App.SubmitTexture]
// shows a frame, which is on the screen when it returns, so goldens do not
// depend on timing; [App.TextureSize] says what size to render it at and
// [App.TextureStats] counts the frames; [App.Texture] returns the handle for
// every other call of the application's own.
//
//	app := telatest.Mount(t, Globe())
//	globe := telatest.ByTestID("globe")
//	size := app.TextureSize(globe) // device pixels, with the scale
//	app.SubmitTexture(globe, render(size.Width, size.Height))
//	app.Golden("globe.png")
//
// A producer that loops on tela.Texture.NextFrame renders at the window's
// pace, so it never stops asking for frames: settling does not wait for it
// (it is named by [PendingNextFrame], and counts for [App.ExpectIdle]), and
// the frames that settling runs leave it waiting. The frames of [App.Advance]
// and of the waits of the expectations let it go as often as the window runs
// one, so what it draws depends on how fast it runs; [App.StepTexture] runs
// one frame and waits until the producer rendered what it renders for that
// frame, which makes a loop deterministic.
//
// The code path of an application that renders with its own GPU and gives
// Tela dmabufs runs headless with a [FakeTextureDevice]
// ([WithTextureDevice]): the test gives the imported [FakeTextureBuffer]s the
// pixels that the application's renderer would draw, and signals the fences of
// the frames ([NewFakeFence]). A frame that waits for its fence is named by
// [PendingFence] and does not keep the app from being idle; settling waits
// for what follows the signal. [App.ExpectReleases] checks the Release
// functions that the application gave: every frame's is called exactly once,
// which the end of the test checks too.
//
// # Canvases
//
// An element that draws (h.Canvas) is found like any other ([ByTestID], or
// [ByRole]("img", name) when it has an AriaLabel), and its drawing is in the
// screenshots and goldens. One that animates with tela.Canvas.RequestFrame
// never stops asking for frames, as an endless animation: settling does not
// wait for it (it is named by [PendingCanvas], and counts for
// [App.ExpectIdle]), and [App.Advance] moves it, a draw per frame, with the
// app's clock:
//
//	app := telatest.Mount(t, Game())
//	app.Advance(500 * time.Millisecond)
//	app.Golden("game.png")
//
// The frames that settling runs for other work move it too, as they move the
// animations.
//
// # Sound
//
// Each app plays and captures on a fake speaker and microphone of its own,
// whose time is the app's clock: [App.Advance] plays, and what is
// heard does not depend on how fast the machine decodes it. [App.Audio] has what
// was heard, feeds the microphone, plugs devices in and out, and denies the
// permission; [WithAudioDevices] mounts the app in a computer with others, or
// without sound.
//
//	app.Click(telatest.ByRole("button", "Play"))
//	app.Advance(2 * time.Second)
//	app.ExpectText("0:02")
//	if !app.Audio().Sounds()[0].Playing {
//	    t.Error("the song does not play")
//	}
//
// Settling does not wait for a player that plays, and does not move the clock
// for it; it is named by [PendingSound] and counts for [App.ExpectIdle]. The
// waits of the expectations do, so one that a song does not meet plays it to its
// end. A wait lasts [Timeout] of real time, so how far into a long sound it gets
// depends on the machine: go to a late moment with [App.Advance], which plays the
// same everywhere. Settling does wait for the files of the players, and not for
// the data of an audio.Stream, which the test may control.
//
// # Cameras
//
// Each app has fake cameras of its own, for package camera: [App.Camera]
// shows them a picture, refuses the permission, unplugs them and tells which are
// on; [WithCameras] mounts the app in a computer with others, or with none.
//
//	app.Click(telatest.ByRole("button", "Scan"))
//	app.Camera().Show(ticket)
//	app.ExpectText("Ticket 1234")
//
// They give a picture when they are opened and at each Show, and settling waits
// for what camera.OnFrame does with it.
//
// # The clock
//
// The window's clock is manual: it starts at zero and moves only when the
// app waits or the test advances it, so animations, scroll flings and timers
// are deterministic. Frames are paced like a 60 Hz display.
//
// # Goldens and snapshots
//
// [App.Golden] compares the window's pixels with testdata/<name>, bit by bit
// unless a [Tolerance] is given (Tela renders the same pixels on every
// platform); [App.GoldenScales] makes one golden per display
// scale. TELA_UPDATE=1 go test regenerates goldens.
// [App.AriaSnapshot] returns the YAML that `tela inspect` prints, without
// its [src=...], and [App.ExpectAria] and [App.AriaGolden] compare it.
//
// # Debug overlays
//
// [Debug] turns on the overlays of TELA_DEBUG (layout, paint-flash, layers,
// fps, semantics) in a mounted app or a headless render, so a golden shows
// them. The environment variable itself is ignored: a test only gets
// overlays it asks for. A paint flash fades over 300 ms of app time and the
// fps meter redraws on every frame; neither keeps actions waiting, so use
// [App.Advance] to look at them, and [DebugClock] to script the frame
// times the meter shows.
//
// # Headless rendering without a test
//
// [Render], [AriaSnapshot] and [LayoutJSON] mount a tree, run frames until it
// is quiet and return the image, the aria snapshot or the layout JSON, for
// tools. `tela snapshot` and `tela inspect` are built on them.
package telatest
