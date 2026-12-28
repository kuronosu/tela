# Windows and desktop services

An app is more than one window: a preferences window, a tool palette, a
message box, an icon in the tray, a title bar of its own, a file dialog, a
setting that survives a restart. Tela models the windows the way it models
everything else, as state in the component tree, and puts the services of the
operating system in a package of their own,
[`desktop`](API-Reference-desktop), that you import only when you need it.

For a complete app that uses all of this (a main window with a title bar of its
own, a Preferences window, a tray icon, open and save dialogs and a window that
reopens where it was), see
[`examples/notes`](https://github.com/kuronosu/tela/tree/main/examples/notes).

What makes an app part of the desktop beyond that (files dragged in from a file
manager, the clipboard, global shortcuts, one running instance, `notes:` links and
file types, secrets in the keyring, native menus and the system's high contrast and
text size) is in [Desktop Integration](Desktop-Integration). What each system
(Linux, Windows, macOS, the browser) supports is in one table:
[Platform Support](Platform-Support). Phones, an experiment, have some of these
services: [Phones](Phones#what-works).

- [Several windows](#several-windows)
- [The window handle and its state](#the-window-handle-and-its-state)
- [Quitting, hiding and opening things](#quitting-hiding-and-opening-things)
- [Title bar colors and backdrops](#title-bar-colors-and-backdrops)
- [Custom title bars](#custom-title-bars)
- [Transparent windows](#transparent-windows)
- [Dialogs](#dialogs)
- [Printing and PDF](#printing-and-pdf)
- [Message boxes](#message-boxes)
- [Notifications](#notifications)
- [Sharing](#sharing)
- [Keeping the screen on](#keeping-the-screen-on)
- [Whether there is a network](#whether-there-is-a-network)
- [A number on the app's icon](#a-number-on-the-apps-icon)
- [The tray](#the-tray)
- [Settings](#settings)
- [Remembering where windows were](#remembering-where-windows-were)
- [Folders of the app](#folders-of-the-app)
- [Logs and crash reports](#logs-and-crash-reports)
- [When a service is missing](#when-a-service-is-missing)
- [Platform notes](#platform-notes)
- [In a browser](#in-a-browser)
- [Testing](#testing)

## Several windows

A [`tela.Window`](API-Reference-tela#type-window) is a component. It opens a
window while it is mounted and closes it when it unmounts, so whether a window
exists is state, like whether a dialog is shown. It draws nothing where it is declared; its `Root` is the content
of the new window.

```go
func Notes() tela.Node {
	prefsOpen, setPrefsOpen := tela.UseState(false)
	return Div(Class("p-4"),
		kit.Button{Text: "Preferences", OnClick: func() { setPrefsOpen.Set(true) }},
		If(prefsOpen, tela.Window{
			Title: "Preferences", Width: 420, Height: 320,
			Modal:   true,
			OnClose: func() { setPrefsOpen.Set(false) },
			Root:    Preferences{},
		}),
	)
}
```

All windows are **one tree**. `Root` is built by the component that declares the
`Window`, so it sees that component's state and props, the contexts above it
reach the new window (`UseContext`, the theme, the locale), and a `Value` read
there rebuilds it. Each window has its own layout, focus, hover, overlays
(`h.Portal`, menus, tooltips), cursor and scale.

- **Closing.** When the user asks to close the window (its close button,
  Alt+F4, a window control, `Close()`), `OnClose` runs. It should update the
  state that renders the `Window`, which unmounts it. **A `Window` without
  `OnClose` ignores the request** and stays open (dev mode warns when it opens),
  because the state owns whether the window exists, like a controlled input.
- **Hiding.** To keep a window and its state while it is out of sight, set
  `Hidden: true` instead of unmounting it.
- **Modal.** `Modal: true` makes the window modal to the window it is declared
  in: that one takes no input while this one is visible, a press on it brings
  the modal window forward, and its close button is refused.
- **Applied on change:** `Title`, `Width` and `Height`, the size limits,
  `AlwaysOnTop` (which does nothing on Wayland), `Hidden`, `Icon`, `TitleBar`,
  `Backdrop` and `RootClass`. **Read when the window opens:** `FixedSize`,
  `Frameless`, `TitleBarOverlay`, `Transparent`, `Modal` and `Placement`; give
  the `Window` a new key to open it again with others.
- **The main window** is the `tela.App`'s. It has the same window fields
  (`MinWidth`...`MaxHeight`, `FixedSize`, `Frameless`, `TitleBarOverlay`,
  `Transparent`, `AlwaysOnTop`, `Hidden`, `Icon`, `TitleBar`, `Backdrop`,
  `Placement`, `AppID`) and an `OnClose func(tela.WindowHandle)`.

## Title bar colors and backdrops

A window can take the look of the system's own chrome. Both fields exist on
`tela.App` and on `tela.Window`. Title bar colors are for Windows 11; in a
browser the box of a `tela.Window` takes the background and the text. Backdrops
are for Windows 11 and macOS, and for [transparent windows](#transparent-windows)
on some Linux compositors. Elsewhere the fields are ignored.

- `TitleBar: tela.TitleBarColors{Background, Text, Border}` colors the native
  title bar and the window border (Windows 11, build 22000 and later). A zero
  `Color` keeps the system's. The dark or light title bar already follows the
  app's color scheme; these colors go on top of it. The border also applies to
  a `Frameless` window.
- `Backdrop` is `BackdropMica`, `BackdropMicaAlt`, `BackdropAcrylic`,
  `BackdropNone` or the zero `BackdropDefault` (Windows 11 22H2, build 22621;
  on macOS `BackdropMica`, `BackdropMicaAlt` and `BackdropAcrylic` are
  translucent macOS materials). On Windows the material always shows in the
  native title bar. It shows in the content
  only where the app draws nothing: leave the root without a background
  (`RootClass: "text-foreground"`, not `bg-background`) or give it some
  transparency (`bg-background/60`), and the surfaces you draw over it cover it.
  Where the backdrop is missing (Windows 10, Linux) a root without a background
  is a white window, so keep a fallback background such as `bg-background/60`.

```go
tela.Run(tela.App{
    Title:     "Notes",
    TitleBar:  tela.TitleBarColors{Background: tela.Hex("#1e1b4b"), Text: tela.Hex("#e0e7ff")},
    Backdrop:  tela.BackdropMica,
    RootClass: "bg-background/60 text-foreground",
    Root:      Notes{},
})
```

A `Frameless` window with a client-area backdrop extends the window frame over
its content, and Windows 11 may then stop showing the snap layouts flyout over
the app's maximize button. Keep a frameless window without a backdrop if you
need the flyout.

## The window handle and its state

[`tela.UseWindow()`](API-Reference-tela#func-usewindow) returns a
[`tela.WindowHandle`](API-Reference-tela#type-windowhandle) for the window the
component renders in (the main window, or the `tela.Window` it is inside of). It
is a small comparable value, the same for the window's whole life.

| Method | Does |
|---|---|
| `Minimize`, `Maximize`, `Unmaximize`, `ToggleMaximize`, `SetFullscreen(bool)` | Ask the OS to change the state |
| `Hide`, `Show` | Hide the window (it stays open, with its state) and show it again, activated |
| `Focus` | Raise the window and give it the keyboard focus, bringing it back from minimized |
| `Close` | Ask to close it, as its close button does: `OnClose` runs |
| `Destroy` | Close it without asking the `UseCloseRequest` handlers: what they call once the user has answered |
| `ActiveElement()` | The element that has the focus, as an `ElementRef`, and whether there is one |
| `State()` | `Maximized`, `Fullscreen`, `Minimized`, `Focused`, `Hidden`, `Suspended` (out of sight: a browser's tab in the background, a window that a Wayland compositor does not show), `ClientSideDecorations`, `TitleBarControls` and `Transparent`; reading it in a component rebuilds it when the state changes |
| `Placement()` | Where the window is: size, position, maximized, fullscreen, a restore token |

```go
func MaximizeButton() tela.Node {
	win := tela.UseWindow()
	label := "Maximize"
	if win.State().Maximized { // the component rebuilds when it changes
		label = "Restore"
	}
	return Button(OnClick(win.ToggleMaximize), Text(label))
}
```

The requests are made on the UI thread in order with state updates and are safe
from any goroutine. They are requests: a tiling window manager does not
maximize, Wayland cannot report a minimized window. `State()` says what
happened. The handle of a closed window does nothing, and so does the handle in
`tela snapshot` (there is no window).

## Quitting, hiding and opening things

- `tela.Quit()` ends the app from any goroutine: `tela.Run` returns after
  unmounting every window, which runs the cleanups of the effects.
- When the main window is asked to close, `App.OnClose` decides. Nil quits;
  hiding the window keeps the app running (close to tray):

  ```go
  tela.App{
  	Title: "Notes", Root: Notes(),
  	OnClose: func(w tela.WindowHandle) { w.Hide() }, // keep running; the tray brings it back
  }
  ```

  Only do this when something can show the window again, a
  [tray icon](#the-tray) or a notification. See
  [When a service is missing](#when-a-service-is-missing).
- `App.OnQuit` runs when the user or the OS asks the app to quit: on macOS Cmd+Q,
  the app menu's Quit, the Dock's Quit and a logout. Nil sends every window a close
  request, as the close buttons do, so an app whose main window has no `OnClose`
  quits. A close-to-tray app, whose `OnClose` hides the window, sets
  `OnQuit: tela.Quit`, or its own "ask about unsaved changes, then quit". Tests play
  it with `app.RequestQuit()`.
- When the answer depends on state (a setting, unsaved changes), answer inside the
  tree instead: `tela.UseCloseRequest(func(e tela.CloseRequestEvent))` runs for the
  window the component renders in, before `App.OnClose` (or a `tela.Window`'s
  `OnClose`), and `e.PreventDefault()` keeps that default from running;
  `tela.UseQuitRequest` does the same for the app's quit request and `App.OnQuit`
  (Tauri's `onCloseRequested`, Electron's `close` and `before-quit`):

  ```go
  tela.UseCloseRequest(func(e tela.CloseRequestEvent) {
  	if keepInTray {
  		e.PreventDefault()
  		e.Window.Hide()
  	} else if unsaved > 0 {
  		e.PreventDefault()
  		askThenQuit() // tela.Quit() once the user answers
  	}
  })
  ```
- `tela.UseUnsavedChanges(unsaved)` tells the system that there is something to
  lose, for the endings that your close handlers do not see. Pass it what your
  close handler looks at:

  ```go
  tela.UseUnsavedChanges(text != saved)
  ```

  In a browser the user closes the tab, reloads it or goes to another page without
  a close request, and nobody waits for the app: the browser asks then, in its own
  words, only while the value is true and only a user who did something in the
  page. On Linux the desktop is asked not to log out meanwhile, which GNOME does
  and others refuse without telling the app. Windows holds a logout or a shutdown
  and says why; the user may go on anyway. On macOS the close button shows a dot,
  and a logout asks the app as Quit does. Closing the window is still your close
  handler's to ask about. Tests read `app.UnsavedChanges()`.
- `tela.OpenURL("https://example.com")` opens a URL in the default application
  for its scheme (a web page, a `mailto:` address) and `tela.OpenPath(path)`
  opens a file in its default application or a folder in the file manager. Both
  return an error, and run on the UI thread (from a goroutine, wrap them in
  `tela.Post`).

## Custom title bars

Set `Frameless: true` on the `tela.App` or the `tela.Window` and the OS draws
no title bar or borders; the window is still resizable at its edges (unless
`FixedSize`). The content draws its own bar. On a Wayland desktop whose
compositor draws no title bars (GNOME), every window is in this situation and
`State().ClientSideDecorations` is true.

### The fallback title bar

On such a desktop a framed window (neither `Frameless` nor `TitleBarOverlay`)
would have no title bar at all, so Tela draws a plain one for it: 36 px in the
app's `bg-background` with a hairline under it, the window's `Title` centered,
flat minimize, maximize (restore) and close buttons that tint on hover (close in
the destructive color), dimmed while the window is not focused. It follows the
app's theme and color scheme, mirrors under `Dir("rtl")` on the app's outermost
element (or on the element that is its whole content, a wrapper's only child),
and orders its buttons by the desktop's button layout (GNOME's
`button-layout`, as GNOME Tweaks sets it; minimize, maximize and close at the
end without one). A modal `tela.Window` has only close, a `FixedSize` window no
maximize. Dragging it moves the window, a double click maximizes it, a right
click opens the window menu, and the window resizes from its edges; the buttons
work while a dialog is open, as the OS's would. A click on it is a press outside
an open dialog or popover, which closes if a press outside closes it; a drag
moves the window and leaves it open. It hides in full screen.

The content is laid out below it: the root's `h-full`, `h-screen`, `100vh`, the
breakpoints, fixed elements and dialogs see the rest of the window as the
viewport, so an app needs no change. Everywhere else (Windows, macOS, X11, a
compositor that draws title bars) nothing changes, and neither does `tela
snapshot` or a telatest app unless it mounts with `telatest.NoServerDecorations()`.

An app with a title bar of its own replaces it: while the window's content has
an `h.WindowDrag` area (`kit.TitleBar` is one) the fallback is not drawn, and it
comes back if that area unmounts, in the same frame, so the window never shows
two bars or none. That, or a `Frameless` window, is the only way to turn it off.

**With `kit`:** [`kit.TitleBar`](Kit#title-bars) is the whole bar, with
[`kit.WindowControls`](Kit#title-bars) (minimize, maximize or restore, close) in
the look of the OS:

```go
func Notes() tela.Node {
	return Div(Class("flex h-screen flex-col"),
		kit.TitleBar{
			Title:    "Notes",
			Leading:  kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Menu, AriaLabel: "Menu"},
			Trailing: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Settings, AriaLabel: "Settings"},
		},
		Div(Class("min-h-0 grow"), content),
	)
}
```

The bar is a drag area: the OS moves the window when it is dragged, maximizes
it on a double click and opens the window menu on a right click. macOS has no
window menu, and a double click there does what System Settings says (zoom,
minimize or nothing). Buttons, fields and other interactive elements inside the
bar stay clickable.

**Without `kit`:** build the bar from three `h` props. The kit components do
exactly this, so use them unless you want another design.

| Prop | Does |
|---|---|
| `h.WindowDrag()` | Marks a drag area. Interactive descendants (buttons, links, fields, anything with a press handler) are holes in it by themselves |
| `h.WindowNoDrag()` | Leaves a plain area out of the drag area around it, and takes the press from an `h.WindowResize` band that it is painted over |
| `h.WindowControl(tela.WindowMinimize)` (also `WindowMaximize`, `WindowClose`) | Makes a button a window control: a click acts with no handler, and Windows 11 shows its snap layouts over the maximize button |

```go
Div(Class("flex h-10 items-center"), WindowDrag(),
	Span(Class("grow px-3 text-sm"), Text("Notes")),
	Button(WindowControl(tela.WindowMinimize), AriaLabel("Minimize"), Text("–")),
	Button(WindowControl(tela.WindowMaximize), AriaLabel("Maximize"), Text("□")),
	Button(WindowControl(tela.WindowClose), AriaLabel("Close"), Text("×")),
)
```

Give the buttons an `AriaLabel` (and a real `Button`, so the keyboard works).

To show the bar only where the OS draws none, test the state:
`If(tela.UseWindow().State().ClientSideDecorations, kit.TitleBar{...})`; it
replaces [the fallback title bar](#the-fallback-title-bar) there. A
fullscreen window usually has no bar either.

### A title bar with the OS's buttons

`TitleBarOverlay: true` (on `tela.App` or `tela.Window`; do not set `Frameless`
too, or it panics) extends the content under a transparent title bar while the OS
keeps its window buttons over it. On macOS they are the traffic lights, centered in
the height of the app's drag area along the top. On Windows 11 they are minimize,
maximize and close (with snap layouts) at the end of the bar, on the bar's own color
(`TitleBar.Background` when set). The window reports the rectangle they cover as
`State().TitleBarControls`, so the app's bar leaves it free: `kit.TitleBar` keeps
that room at the side the buttons are on and draws no controls of its own, in every
variant. Presses on the buttons are the OS's; the rest of the bar is a drag area as
usual. Where the OS cannot do this (Linux, Windows 10) the window behaves as
`Frameless`, `TitleBarControls` is empty, and `kit.TitleBar` draws its controls.

In tests, `telatest.TitleBarOverlay()` (or `MountApp` with the App's field) opens
such a window; `telatest.PlatformKeys("darwin")` gives it the Mac's buttons
(`telatest.MacTitleBarControls`), `telatest.TitleBarControls(rect)` any others, and
`app.SetTitleBarControls(rect)` moves them while it runs.

## Transparent windows

`Transparent: true` with `Frameless: true` (on `tela.App` or `tela.Window`; it
panics without `Frameless`) shows the desktop through every pixel that nothing
paints. Leave the root without a background, so that its first element floats with
its own `rounded-*` and `shadow-*`, and pad the root so that the shadow fits
(`RootClass: "flex items-center justify-center p-12"`). The OS draws no frame,
shadow or corners, a click on a transparent pixel goes to what is below, and
`h.WindowResize` on the card lets the user resize it.

Where the OS cannot show it (X11 without a compositing manager) the window is
opaque and `State().Transparent` is false: give the root a background then. A
`Backdrop` here is a material behind the card's shape on macOS and a blur on Linux
compositors that offer one (KWin, `ext-background-effect-v1`); Windows ignores it.
In tests, `telatest.Transparent()` keeps the alpha in goldens and
`telatest.NoCompositing()` plays the opaque fallback. The recipe
[`llms/windows.md`](https://github.com/kuronosu/tela/blob/main/docs/llms/windows.md)
has a complete floating card.

## Dialogs

`desktop.OpenFile`, `OpenFiles`, `SaveFile` and `PickFolder` show the OS's
dialogs. They are asynchronous like a browser's APIs: the call returns at once
and `done` runs once, later, **on the UI thread**, so it may set state.

```go
open := func() {
	err := desktop.OpenFile(func(path string, err error) {
		if err == nil && path != "" { // "" is cancel: not an error
			setPath.Set(path)
		}
	}, desktop.Title("Open a note"), desktop.Filter("Notes", "*.md", "*.txt"))
	if errors.Is(err, desktop.ErrUnsupported) {
		setTyping.Set(true) // no portal in this session: let the user type the path
	}
}
```

| Option | Does |
|---|---|
| `desktop.Title(s)` | The dialog's title |
| `desktop.Directory(dir)` | The folder it starts in |
| `desktop.DefaultName(name)` | The suggested name of a save dialog |
| `desktop.Filter(name, patterns...)`, `desktop.Filters(...)` | File types, as `"*.md"` patterns |
| `desktop.Parent(win)` | The window the dialog is modal to. By default it is the window the call comes from (the one whose handler or effect runs), else the focused one, else the main window |

The returned error says the dialog could not be shown (and then `done` never
runs): no running app, or a desktop without the service. Cancel is not an error:
`done` gets `""` (or nil paths) and a nil error. `SaveFile` returns a path and
the OS has asked about overwriting; the app writes the file. Call these from
handlers and effects; from a goroutine, wrap the call in `tela.Post`.

On Linux the dialogs are the XDG Desktop Portal's: they need the
`xdg-desktop-portal` service with a backend (`-gtk`, `-kde`, `-gnome` or `-wlr`),
which minimal sessions and containers often lack. Without it the call returns
`ErrUnsupported`; Tela draws no dialog of its own. On macOS a dialog is a sheet on
its window, and a filter other than `*.ext` (`README*`, `*.tar.gz`) filters an open
dialog but not a save dialog.

## Printing and PDF

A component prints as a browser prints a page. `tela.Paginate` lays it out on
pages, in a tree of its own, and returns a `*tela.Document`; `tela.ExportPDF`
writes it as a PDF (text you can select and search, vectors, the fonts
embedded); `desktop.Print` shows the OS's print dialog for it.

```go
var a4 = tela.PDFOptions{Format: "A4", Margin: tela.PDFMargin{Top: 48, Right: 48, Bottom: 48, Left: 48}, Title: "Invoice"}

printIt := func() {
	doc, err := tela.Paginate(Invoice(order), a4)
	if err == nil {
		err = desktop.Print(doc, func(r desktop.PrintResult, err error) {
			switch {
			case err != nil: // desktop.ErrUnsupported: no print service
				setStatus.Set(err.Error())
			case r.Printed: // false with a nil error: canceled
				setStatus.Set("Sent to the printer")
			}
		})
	}
	if err != nil {
		setStatus.Set(err.Error())
	}
}
```

| `PDFOptions` | Does |
|---|---|
| `Format` | The paper: `"Letter"` (the default, as Puppeteer's), `"Legal"`, `"Tabloid"`, `"Ledger"`, `"A0"` to `"A6"` |
| `Width`, `Height` | A paper of another size, in px (96 per inch) |
| `Landscape` | Turns the paper |
| `Margin` | `tela.PDFMargin{Top, Right, Bottom, Left}` in px (none by default) |
| `Scale` | Scales the content, 0.1 to 2 |
| `Title`, `Author`, `Subject`, `Keywords` | The document's metadata; `Title` names the print job |
| `Header`, `Footer` | `func(page, pages int) tela.Node`: a tree drawn in each page's top or bottom margin, such as "Page 2 of 5" (give the pages that margin) |
| `Fonts`, `Theme`, `ClassAliases`, `RootClass` | The look; by default the running app's (on its UI thread), else Tela's defaults |
| `ColorScheme` | The default prints light whatever the window shows, as browsers do; `tela.Dark` prints dark, margins included; `tela.UseColorScheme()`'s value prints as the window is |

The tree is laid out at the paper's width less the margins, and `h-screen` is
the height of a page's content area. It is built from its first state: the
props carry the data (`Invoice(order)`), not the window. To print the window
as it shows, its state and what the user typed included, give
`tela.Snapshot(ref)`, in a handler, for the element `ref` is on: a frozen copy
of what the components rendered, scroll offsets and open popovers included
(hover and focus are not), so none of them runs again and the window does not
change. It prints light unless `ColorScheme` says otherwise. In the classes:

- `print:` applies on pages only: `print:hidden` drops a toolbar (put it after
  the classes it overrides: a later `flex` wins).
- `break-before-page` and `break-after-page` start a new page;
  `break-inside-avoid` keeps a card or a table row whole;
  `break-before-avoid` and `break-after-avoid` keep a heading with what follows.
- Pages break between lines of text (leaving two lines of a paragraph on each
  side when they can) and between boxes. A box taller than a page is cut at
  the page's end. The items of a flex row or a grid row break each on its
  own, as in a browser: a short column ends on the page, a long one goes on,
  and what follows the row starts below the longest column on the next page.
  Backgrounds and borders of a box split across pages are cut
  at the break, and the box's part on a page fills the page below the break
  (a gradient or image spans its parts put together, as in a browser); the
  margins at a break are dropped. A box's bottom padding and border stay
  with its last line: a table row whose padding does not fit goes on whole to
  the next page, as in a browser.
- Fixed elements are on every page (a footer, a letterhead); sticky ones stay
  where they are. A scroll container prints what it shows: in one piece, with
  its sticky elements stuck, when it scrolls vertically; one that overflows
  only sideways, such as a wide table, breaks across pages like any box, cut
  at its edge.
- `table-header-group` and `table-footer-group` mark a table's header and
  footer rows (they are `display: contents`): they repeat at the top and the
  bottom of every page the table goes on, as a browser repeats `<thead>`,
  unless they are taller than a quarter of the page. kit's `Table` uses them.

`desktop.Print` writes the PDF on a goroutine of its own (the window keeps
running) and then shows the dialog, starting with the document's paper and
orientation; `desktop.Title` names the job and `desktop.Parent` picks the
window. On Linux and macOS the OS prints the PDF; on Windows Tela draws each
page at the printer's resolution, off the UI thread too. A browser shows its own
dialog and does not tell the answer, so `Printed` is true there even if the user
canceled. Without a print service (Linux without the portal's printing, a browser
without a PDF viewer) `done` gets an error wrapping `desktop.ErrUnsupported`.
`tela snapshot --pdf out.pdf ./pkg` writes a screen as a PDF.
[`examples/notes`](https://github.com/kuronosu/tela/tree/main/examples/notes)
prints and exports a note this way (`print.go`), with `kit.Markdown`, paper by the
locale and page numbers in the footer.

## Message boxes

`desktop.ShowMessage` shows a message box with a fixed set of buttons and calls
back with the one the user chose.

```go
desktop.ShowMessage(desktop.Message{
	Kind:    desktop.MessageQuestion, // Info, Warning, Error, Question
	Title:   "Unsaved changes",
	Text:    "Save the changes before closing?",
	Buttons: desktop.ButtonsYesNoCancel, // OK, OKCancel, YesNo, YesNoCancel
}, func(a desktop.Answer) {
	if a != desktop.AnswerCancel {
		win.Close()
	}
})
```

Answers are `AnswerOK`, `AnswerCancel`, `AnswerYes` and `AnswerNo`. Escape or the
close button answers `Buttons.DismissAnswer()` (Cancel when the set has it, No for
Yes/No, OK for OK) and Enter chooses `Buttons.DefaultAnswer()`.

On Windows and macOS the box is the OS's. Linux has no portal for message boxes,
and a browser has none either, so Tela draws it there: a modal window of its own
with the app's theme, in the look of shadcn's alert dialog (the GNOME order of the
buttons). Its button labels and default titles are built-in labels that your
catalogs can
[translate](Internationalization#telas-own-texts). `desktop.MessagePreview` renders the drawn box in a test or a
gallery. For a message in the middle of your UI, use `kit.AlertDialog`; a message
box is for the moments the OS's own would be used.

## Notifications

```go
win := tela.UseWindow()
// ...
_, err := desktop.Notify(desktop.Notification{
	Title:   "Export finished", // required
	Body:    "notes.pdf was saved in Documents.",
	OnClick: func() { win.Show() },
	Actions: []desktop.NotificationAction{
		{Label: "Open", OnClick: func() { tela.OpenPath(pdf) }},
	},
	OnClose: func() { /* dismissed or expired */ },
})
if err != nil {
	// no notification service: show the news in the window instead
}
```

The callbacks run on the UI thread. `Notify` returns the `ShownNotification`
(`Close()` withdraws it; its callbacks are not called any more). By system:

- **Linux** needs a notification daemon (`org.freedesktop.Notifications`), or the
  notification portal for one with an [`Open`](#a-click-after-the-app-ended).
- **Windows** 10 1809 and later shows a toast with the actions as buttons; older
  Windows shows balloons without buttons, so keep every action reachable from the
  app too.
- **macOS** shows notifications only for an app bundle: run it with `tela run` or
  `tela build`, not `go run`. The first `Notify` asks the user for permission.
- A **browser** shows no `Icon`, and actions only in a site of
  `tela build -web -offline`. The first `Notify` asks the user for permission, so call it in a click or a key; if they say no, `OnClose` runs.
- Where the user turned the app's notifications off in Windows, macOS or the browser,
  `Notify` returns `ErrUnsupported`.

### A click after the app ended

The callbacks live as long as the process, but the notification may stay longer. Give
it a link of the app in `Open`, and the link says what a later click is about:

```go
desktop.Notify(desktop.Notification{
	Title: "Call Ana",
	Open:  "notes:open?id=" + url.QueryEscape(id),
	Actions: []desktop.NotificationAction{
		{Label: "Snooze", Open: "notes:snooze?id=" + url.QueryEscape(id)},
	},
})
// ...
desktop.UseLaunch(func(l desktop.Launch) {
	for _, u := range l.URLs() {
		openLink(u)
	}
})
```

The click starts the app, or reaches the one that runs, and the link arrives in
[`UseLaunch`](Desktop-Integration#one-instance-and-launches) with the source
`LaunchNotification`, and with `AtStart` when it started the app. With
`desktop.SingleInstance` the main window comes to the front. While the process that
showed the notification runs, `OnClick` runs as always; without an `OnClick` the
link goes to `UseLaunch` then too, so an app can have one path for every click. An
action uses its own `Open`, never the notification's. Without an `Open`, a click
after the process ended starts the app on Windows and macOS, and says nothing to it.
On Linux that click does nothing.

- The link is a URL with a scheme (not `file:`), at most 512 bytes and without
  control characters; `Notify` returns an error for another. The scheme needs no
  registration.
- It comes back from outside the process: check what it names, as with any link, and
  never do because of it what cannot be undone.
- **Windows** keeps the toasts in the Action Center. Tela registers a COM activator
  for the current user with the app's ID, so a plain executable works too; an MSIX
  package declares it instead. A click in the moment when the app is starting, before
  its window opens, only brings the window forward.
- **macOS** keeps them in Notification Center.
- **Linux** keeps them where the app is installed: from a [deb or a
  flatpak](CLI#deb), or with [`desktop.RegisterApp`](API-Reference-desktop#func-registerapp)
  at start, which an AppImage needs. The app needs an `AppID` with a period, and the
  system xdg-desktop-portal 1.19 or later (any version in a flatpak). The portal does not
  tell when a notification goes away, so one with an `OnClose` ends with the process
  instead. With `go run` everything works while the app runs, and a later click does
  nothing. Where several processes of the app run at once, only those of the first
  one stay.
- In the **browser** they outlive the page in a site built with
  [`tela build -web -offline`](Web-Apps#offline-use): its service worker shows them,
  and a click after the page closed gives `Open` to another open page of the app, or
  opens one for it. It shows the buttons too, two in Chromium's browsers. In any other
  site, and under `tela dev -web`, a click reaches only the page that showed the
  notification: `Open` works while it is open, and later nothing happens.

## Sharing

`desktop.Share` shows the system's share sheet, where the user sends a link, a text
or files to a person or to another program:

```go
func share() {
	err := desktop.Share(desktop.ShareData{Title: "Trip to Lisbon", URL: link}, func(shared bool, err error) {
		if err != nil {
			toast.Error("Could not share it", kit.ToastDescription(err.Error()))
		}
	})
	if errors.Is(err, desktop.ErrUnsupported) {
		desktop.WriteClipboardText(link)
		toast.Show("Link copied")
	}
}
```

Call it in the handler of a click or a key: a browser refuses it elsewhere. When the
user cancels, `shared` is false and `err` is nil. `Files` are paths; a browser takes
text, pictures, sounds, videos and PDF. Desktop programs have it on macOS and on
Windows 10 (1809) and later, where a folder may be among the files. No sheet shows for
a file that is not there: `Share` returns the error or, on Windows, `done` gets it. Of
the browsers, those of phones do, and Safari, Chrome and Edge on Windows and macOS.
Linux, Firefox and the browsers of Linux answer `ErrUnsupported`, so keep the fallback.
On macOS a program that the user picks may not say how it ended (Copy): `done` then
runs, with true, when the next sheet is asked for.

## Keeping the screen on

`desktop.UseKeepAwake(on)` keeps the screen on while `on` is true and the component
is mounted: a recipe that is read, a presentation, a timer. The system turns it off
as always once the last component that asks unmounts.

```go
desktop.UseKeepAwake(presenting)
```

It returns nil, or an error that wraps `ErrUnsupported` where the system cannot.
Browsers can on a page with https: there it holds while the user sees the page, and
again when they come back to it. Windows and macOS always can. Linux asks the
desktop portal, else the screen saver's service, else Wayland, where it holds while a
window is seen; the answer may come a moment later, and the component builds again if
it is an error. A [video](Video#playing) that plays asks by itself.

## Whether there is a network

`desktop.UseOnline()` is false while the computer has no network, and builds the
component again when that changes:

```go
if !desktop.UseOnline() {
	return Banner("You are offline. What you write is kept here.")
}
```

False is certain and true is not: the network may not reach your server, which only a
request tells. Browsers tell it, and so do Windows, macOS and Linux, where the desktop
portal or NetworkManager is asked (it is true for a moment at first). The
[queries](Web-Apps#functions) of package `web` ask again by themselves when the
network is back.

## A number on the app's icon

`desktop.SetBadge(n)` shows how many messages are not read, or what else waits for the
user, on the app's icon; 0 takes it away:

```go
tela.UseEffectDo(func() { _ = desktop.SetBadge(unread) }, unread)
```

Chrome, Edge and Safari show it once the user installed the page as an app, and do not
tell whether they did. On Linux, KDE's task bar and docks such as Ubuntu's show it, for
an app with a [desktop entry](Desktop-Integration#links-and-file-types)
named after its app ID; GNOME's own dash and most bars do not, and nobody tells. So show
the number in the window or its title too. macOS shows it on the icon in the Dock and
Windows over the task bar buttons, unless the user turned them off. Firefox answers
`ErrUnsupported`.

## The tray

`desktop.Tray` is a component: the icon is in the tray while it is mounted,
follows its fields and goes away when it unmounts. Put it anywhere in the tree.

```go
func (n Notes) Build() tela.Node {
	win := tela.UseWindow()
	muted, setMuted := tela.UseState(false)
	return Div(
		desktop.Tray{
			Icon:    appIcon, // []image.Image: the same picture at 16, 24 and 32 px
			Tooltip: "Notes",
			OnClick: func() { win.Show() },
			OnError: func(err error) { /* the tray is unavailable */ },
			Menu: []desktop.MenuItem{
				{Label: "Show Notes", OnSelect: func() { win.Show() }},
				{Label: "Mute reminders", Checkbox: true, Checked: muted,
					OnSelect: func() { setMuted.Set(!muted) }}, // the backend never toggles it
				{Separator: true},
				{Label: "Quit", OnSelect: tela.Quit},
			},
		},
		// ...the window's content
	)
}
```

`Icon` is required (dev mode panics without one). `MenuItem` has `Label`,
`Separator`, `Checkbox`/`Checked`, `Disabled`, `Submenu`, `OnSelect` and the
[`Role`, `Accelerator` and `AccessKey`](Desktop-Integration#native-menus) that every
native menu takes. Items
have no IDs: tests name them by label. Some Linux panels show the menu on any click
and never report `OnClick`, and GNOME shows no tray icons without the AppIndicator
extension. On macOS the icon is in the menu bar, and a click opens the menu:
`OnClick` runs only for a tray without one. `Template: true` makes the icon a
template image there, which the menu bar tints. With `App.OnClose` hiding the main window, the app
lives in the tray until `tela.Quit`.

## Settings

`desktop.UseSetting(key, default)` is `tela.UseState` whose value lives in the
app's settings file. It returns the value and a real `tela.Setter`; the setting
is saved when you set it and changes made elsewhere (another component with the
same key, `desktop.Settings().Set`) update every reader.

```go
func ThemeToggle() tela.Node {
	dark, setDark := desktop.UseSetting("dark", false)
	return kit.Switch{Checked: &dark, OnCheckedChange: setDark.Set, AriaLabel: "Dark mode"}
}
```

`T` must encode as JSON. A stored value that no longer decodes (the setting
changed type between versions of your app) reads as the default; the key must stay
the same for the life of the component. Writes are coalesced and atomic, and a
corrupt file is kept aside rather than overwritten.

Behind it is a `desktop.Store`: a small JSON key-value file with `Get(key, &v)`,
`Set`, `Has`, `Keys`, `Delete`, `Watch(key, f)` and `Flush`. `desktop.Settings()` is
the app's (`settings.json` in `ConfigDir`); `desktop.OpenStore(path)` opens another,
and `desktop.UseStoreSetting(store, key, default)` is `UseSetting` for it. While a
store has watchers (a mounted `UseSetting`), changes other programs make to its file
are read back and the components follow. Keys merge one by one: a change of this app
not yet written wins over the file's, otherwise the file's value does, and a write
never drops a key another program added.

## Remembering where windows were

`desktop.PersistApp` wraps your `tela.App` so the main window reopens where the user
left it: size, maximized or fullscreen state and, where the OS allows, position.
`desktop.SavedWindow` does the same for a `tela.Window`, under a key:

```go
var App = desktop.PersistApp(tela.App{
	AppID: "com.example.notes", Title: "Notes", Width: 900, Height: 640, Root: Notes(),
})

// in a component:
If(inspectorOpen, tela.Component(desktop.SavedWindow{
	Key: "inspector", // unique in the app
	Window: tela.Window{
		Title: "Inspector", Width: 360, Height: 600,
		OnClose: func() { setInspectorOpen.Set(false) },
		Root:    Inspector{},
	},
}))
```

The placement is saved when it changes (debounced by half a second) and when the window
closes, in `windows.json` in `StateDir`. The parts are public if you want your own:
`desktop.LoadPlacement(key)`, `SavePlacement(key, p)` and the hook
`desktop.UseSavePlacement(key)`; a `tela.Window` takes the result as `Placement`.
**Wayland clients cannot place windows:** there only the size, maximized and fullscreen
state come back, plus the position on compositors that restore sessions. X11,
Windows and macOS restore the position too, and a browser that of a `SavedWindow`. A
position on a monitor that is gone (a laptop undocked) opens on the nearest one
instead.

## Folders of the app

`desktop.ConfigDir()`, `DataDir()`, `CacheDir()`, `StateDir()` and `LogDir()` return the
folders the app should use, following each OS's conventions (XDG on Linux, `%APPDATA%`
and `%LOCALAPPDATA%` on Windows, `~/Library` on macOS), created on demand with mode 0700. They are named after
the app ID: `desktop.SetAppID("com.example.notes")`, else `tela.App.AppID`, else the
executable's name. Call `SetAppID` at the start of `main`, before anything reads a
folder or a setting (`PersistApp` does it for you). The `TELA_DESKTOP_DIR` environment
variable (`desktop.DirEnv`) moves every folder under one directory, for tests and
portable installs.

## Logs and crash reports

`desktop.Logger()` is the app's `log/slog` logger. It writes JSON lines to
`LogDir()/<app ID>.log`, opening the file on the first record and rotating it at 5 MB (three
old files are kept: `.log.1` to `.log.3`), and text to the standard error when the process
has one. A Windows GUI program (`-ldflags=-H=windowsgui`) has none, so the file is its log.
`desktop.SetLogLevel(slog.LevelDebug)` changes the level (Info at first). Tela's own dev
warnings and logged errors are written to the file too, marked `component=tela`.

```go
desktop.SetAppID("com.example.notes")
desktop.Logger().Info("note saved", "id", note.ID)
```

A release build (dev mode off) also writes **crash reports**: a panic on the UI thread
(handlers, builds, effects, `tela.Post`) or in a `UseGo` goroutine, and a fatal error of the
Go runtime, produce `LogDir()/crash-<UTC time>.txt` with the version, OS and stack, and the
program still crashes as before. On the next start, after the first frame, `desktop.OnCrash`
receives each report not handled yet, once, on the UI thread; the report is then renamed
`.handled`. Tela sends nothing: the callback decides.

```go
desktop.OnCrash(func(c desktop.Crash) {
    // c.Time, c.Version, c.Report (the text), c.Path
    offerToSend(c.Report)
})
tela.Main(app)
```

## When a service is missing

Not every desktop has every service. A minimal Linux session has no XDG Desktop Portal
(no file dialogs) or no notification daemon, and GNOME shows no tray icons without the
AppIndicator extension. The calls then return an error wrapping
**`desktop.ErrUnsupported`** (it also satisfies `errors.Is(err, errors.ErrUnsupported)`);
`Tray` reports it to `OnError`. Write the fallback:

| Service | Fallback |
|---|---|
| File dialogs | A text field for the path |
| Notifications | A message in the window |
| Tray | Do not hide the window on close, so the app can still be reached |
| Global shortcuts | Offer the same action inside the app; `OnStatus` gets `ShortcutFailed` |
| Share sheet | Copy the link |
| A number on the icon | The number in the window's title |
| Secrets | Turn the feature off, with a reason the user can read |
| Native menus | Nothing to do: kit draws its own (`kit.NativeOn` falls back by itself) |
| `tela.OpenURL`, `tela.OpenPath` | Show the URL or path to copy |

Calling a service when no app runs (before `tela.Run`) returns an error too; in
`tela snapshot` and `tela inspect` the fakes of `telatest` answer. Tests make a service unsupported on purpose with `app.Unsupported(...)`.

## Platform notes

What each service does on each system is in [Platform Support](Platform-Support);
the sections above say what changes in your code.

An app icon for the title bar and task bar is `Icon: []image.Image` at several
sizes (on Linux the default is the one of the `.desktop` file of the `AppID`). A
Wayland desktop with server-side decorations draws its own title bar, and
`ClientSideDecorations` is false there.

**Under [`tela dev`](CLI#tela-dev)** the windows and services are the host's, so
they survive a reload. **`tela snapshot` and `tela inspect`** render the main
window's content only: they open no windows and no services. `tela mcp` sees only
the main window, and every window of a running `tela dev` with `--attach`.

## In a browser

A web app (`tela build -web`) uses the same functions. The page keeps the app's
files in the browser's storage for its address:

- `os`, `UseSetting`, stores, the log and crash reports work as they are and are
  there after a reload. The page writes them behind the app, at once;
  only a rewrite of tens of MB can be lost by closing the tab during it.
- File dialogs open the browser's own and must start from a click or a key. The
  paths they return, and those of dropped files, are read and written with `os`
  (a picked folder can only be read).
  Where the browser cannot write to the user's disk (Firefox, Safari), a file
  saved is downloaded.
- The page is the main window: the others are boxes inside it, which the user moves
  and resizes.
- `SetSecret` returns `ErrUnsupported`: a page has no safe place for a secret.
  Keep it on the server, with a session.
- `CurrentLocation` and `UseLocation` work on pages over `https`
  ([Location](Desktop-Integration#location)).
- The user can clear the storage, and a browser may when the disk is full, so
  keep what matters on a server too. The page asks the browser to keep the files
  once the app writes one because of something the user did (a cache, a log and
  the state folder do not count): Firefox asks the user, the others decide by
  themselves. Two tabs share the files, and the last
  change wins.

## Testing

`telatest` plays a fake window manager and a fake desktop, so none of this opens a window
or touches the real system. See [Testing](Testing#several-windows) for the windows
(`app.Windows()`, `WaitForWindow`, `ExpectWindowState`, `ExpectQuit`, `HitRegions`),
[the desktop services](Testing#desktop-services) (`TempDesktopDirs`, `AnswerFileDialog`,
`AnswerMessage`, `Notifications`, `ClickTrayItem`, `Unsupported`) and, for
[Desktop Integration](Desktop-Integration), [drag and drop](Testing#drag-and-drop) and
[its services](Testing#desktop-integration-in-tests):

```go
func TestOpen(t *testing.T) {
	telatest.TempDesktopDirs(t) // settings and placements go to a temporary folder
	app := telatest.MountApp(t, App)

	app.Click(telatest.ByRole("button", "Open…"))
	app.AnswerFileDialog("/home/ana/ideas.md")
	app.ExpectText("ideas.md")
}
```
