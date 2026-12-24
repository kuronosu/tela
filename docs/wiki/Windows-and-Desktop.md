# Windows and desktop services

An app is more than one window: a preferences window, a tool palette, a
message box, an icon in the tray, a title bar of its own, a file dialog, a
setting that survives a restart. Tela models the windows the way it models
everything else, as state in the component tree, and puts the services of the
operating system in a package of their own,
[`desktop`](API-Reference-desktop), that you import only when you need it.

For a complete app that uses all of this (a frameless main window with a title
bar, a Preferences window, a tray icon, open and save dialogs and a window that
reopens where it was), see
[`examples/notes`](https://github.com/kuronosu/tela/tree/main/examples/notes).

What makes an app part of the desktop beyond that (files dragged in from a file
manager, the clipboard, global shortcuts, one running instance, `notes:` links and
file types, secrets in the keyring, native menus and the system's high contrast and
text size) is in [Desktop Integration](Desktop-Integration).

- [Several windows](#several-windows)
- [The window handle and its state](#the-window-handle-and-its-state)
- [Quitting, hiding and opening things](#quitting-hiding-and-opening-things)
- [Custom title bars](#custom-title-bars)
- [Dialogs](#dialogs)
- [Message boxes](#message-boxes)
- [Notifications](#notifications)
- [The tray](#the-tray)
- [Settings](#settings)
- [Remembering where windows were](#remembering-where-windows-were)
- [Folders of the app](#folders-of-the-app)
- [When a service is missing](#when-a-service-is-missing)
- [Platform notes](#platform-notes)
- [Testing](#testing)

## Several windows

A [`tela.Window`](API-Reference-tela#type-window) is a component. It opens a
window while it is mounted and closes it when it unmounts, so whether a window
exists is state, like whether a dialog is shown (this is the model of Flutter's
multi-view). It draws nothing where it is declared; its `Root` is the content
of the new window.

```go
func Notes() tela.Node {
	prefsOpen, setPrefsOpen := tela.UseState(false)
	return Div(Class("p-4"),
		kit.Button{Children: Text("Preferences"), OnClick: func() { setPrefsOpen.Set(true) }},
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
  `AlwaysOnTop`, `Hidden`, `Icon`, `TitleBar`, `Backdrop` and `RootClass`. **Read when the window
  opens:** `FixedSize`, `Frameless`, `Modal` and `Placement`; give the `Window`
  a new key to open it again with others.
- **The main window** is the `tela.App`'s. It has the same window fields
  (`MinWidth`...`MaxHeight`, `FixedSize`, `Frameless`, `AlwaysOnTop`, `Hidden`,
  `Icon`, `TitleBar`, `Backdrop`, `Placement`, `AppID`) and an
  `OnClose func(tela.WindowHandle)`.

## Windows 11 look

On Windows 11 a window can take the colors of the system's own chrome. Both
fields exist on `tela.App` and on `tela.Window`, and Windows 10, Linux and the
headless backend ignore them.

- `TitleBar: tela.TitleBarColors{Background, Text, Border}` colors the native
  title bar and the window border (Windows 11, build 22000 and later). A zero
  `Color` keeps the system's. The dark or light title bar already follows the
  app's color scheme; these colors go on top of it. The border also applies to
  a `Frameless` window.
- `Backdrop` is `BackdropMica`, `BackdropMicaAlt`, `BackdropAcrylic`,
  `BackdropNone` or the zero `BackdropDefault` (Windows 11 22H2, build 22621).
  The material always shows in the native title bar. It shows in the content
  only where the app draws nothing: leave the root without a background
  (`RootClass: "text-foreground"`, not `bg-background`) or give it some
  transparency (`bg-background/60`), and the surfaces you draw over it cover it.
  Where the backdrop is missing (Windows 10, Linux) a transparent root is a
  white window, so keep a fallback background such as `bg-background/60`.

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
need the flyout. Under `tela dev` the title
bar colors and the backdrop of the title bar apply, but the content is opaque.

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
| `State()` | `Maximized`, `Fullscreen`, `Minimized`, `Focused`, `Hidden`, `Suspended` (out of sight: a browser's tab in the background, a window that a Wayland compositor does not show) and `ClientSideDecorations`; reading it in a component rebuilds it when the state changes |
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
- In a browser the user closes the tab, reloads it or goes to another page without
  a close request, and nobody waits for the app. `tela.UseUnsavedChanges(unsaved)`
  says that there is something to lose, and the browser asks then, in its own
  words. Pass it what your close handler looks at:

  ```go
  tela.UseUnsavedChanges(text != saved)
  ```

  It asks only while that is true, and only a user who did something in the page.
  On Linux the desktop is asked not to log out meanwhile, which GNOME does, and
  closing the window is still your close handler's to ask about. Windows holds a
  logout or a shutdown and says why; the user may go on anyway. On macOS the close
  button shows a dot, and a logout asks the app as Quit does. Tests read `app.UnsavedChanges()`.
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
			Title:    Text("Notes"),
			Leading:  kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Menu, AriaLabel: "Menu"},
			Trailing: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Settings, AriaLabel: "Settings"},
		},
		Div(Class("min-h-0 grow"), content),
	)
}
```

The bar is a drag area: the OS moves the window when it is dragged, maximizes
it on a double click and opens the window menu on a right click. Buttons,
fields and other interactive elements inside it stay clickable.

**Without `kit`:** build the bar from three `h` props. The kit components do
exactly this, so use them unless you want another design.

| Prop | Does |
|---|---|
| `h.WindowDrag()` | Marks a drag area. Interactive descendants (buttons, links, fields, anything with a press handler) are holes in it by themselves |
| `h.WindowNoDrag()` | Leaves a plain area out of the drag area around it |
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
The OS answers these regions natively: `WM_NCHITTEST` on Windows,
`xdg_toplevel.move`, `resize` and `show_window_menu` on Wayland,
`_NET_WM_MOVERESIZE` on X11.

To show the bar only where the OS draws none, test the state:
`If(tela.UseWindow().State().ClientSideDecorations, kit.TitleBar{...})`; it
replaces [the fallback title bar](#the-fallback-title-bar) there. A
fullscreen window usually has no bar either.

### A title bar with the OS's buttons

`TitleBarOverlay: true` (on `tela.App` or `tela.Window`; do not set `Frameless` too)
extends the content under a transparent title bar while the OS keeps its window
buttons over it, as Apple's apps do with the traffic lights. The window reports the
rectangle they cover as `State().TitleBarControls`, so the app's bar leaves it free:
`kit.TitleBar` keeps that room at the side the buttons are on (the leading slot
starts after the traffic lights) and draws no controls of its own, with the Plain
variant and the looks alike. Presses on the buttons are the OS's; the rest of the bar
is a drag area as usual. Where the OS cannot do this (Linux, Windows) the window
behaves as `Frameless`, `TitleBarControls` is empty, and `kit.TitleBar` draws its
controls as before.

In tests, `telatest.TitleBarOverlay()` (or `MountApp` with the App's field) opens
such a window; `telatest.PlatformKeys("darwin")` gives it the Mac's buttons
(`telatest.MacTitleBarControls`), `telatest.TitleBarControls(rect)` any others, and
`app.SetTitleBarControls(rect)` moves them while it runs.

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
page at the printer's resolution, off the UI thread too. Without a print
service (Linux without the portal's printing) `done` gets an error wrapping
`desktop.ErrUnsupported`. `tela snapshot --pdf out.pdf ./pkg` writes a screen
as a PDF.
[`examples/notes`](https://github.com/kuronosu/tela/tree/main/examples/notes) prints and exports a note this
way (`print.go`): a component of its own that takes the note as a prop, `kit.Markdown` under a
`kit.StyleProvider` whose recipe adds `break-after-avoid` to the headings and `break-inside-avoid` to code,
tables and list items, paper by the locale, page numbers in the footer, and a test of the PDF in poppler and
Ghostscript.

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

On Windows the box is the OS's. Linux has no portal for message boxes, so Tela
draws it: a modal window of its own with the app's theme, in the look of shadcn's
alert dialog (the GNOME order of the buttons). The drawn box's button labels are in
English only. `desktop.MessagePreview` renders the drawn box in a test or a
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
(`Close()` withdraws it; its callbacks are not called any more). On Windows 10
1809 and later a notification is a toast with its actions as buttons; older
Windows shows balloons without buttons, so keep every action reachable from the
app too.

The callbacks live as long as the process. On Windows a toast stays in the Action
Center after the app exits, and clicking it there starts the app again (through a
COM activator Tela registers for the current user with the app's ID; an MSIX
package declares it instead). The app starts as it always does: COM starts
it with `-ToastActivated` (and may add `-Embedding`), and Tela removes both from
`os.Args` before `main` runs, so an app that parses flags never sees them; the
earlier run's callbacks are not called. While
the app runs, a click on an old toast reaches the running process and starts
nothing.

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
text, pictures, sounds, videos and PDF. Desktop programs have it on macOS, and on
Windows 10 (1809) and later for a text and a URL, not files yet. Of the browsers, those
of phones do, and Safari, Chrome and Edge on Windows and macOS. Linux, Firefox and the
browsers of Linux answer `ErrUnsupported`, so keep the fallback.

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
`Separator`, `Checkbox`/`Checked`, `Disabled`, `Submenu` and `OnSelect`. Items
have no IDs: tests name them by label. Some Linux panels show the menu on any click
and never report `OnClick`. With `App.OnClose` hiding the main window, the app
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
state come back, plus the position on compositors that restore sessions
(`xdg-session-management-v1`). X11 and Windows restore the position too. A saved
position is not clamped to the monitors that are present at the next start.

## Folders of the app

`desktop.ConfigDir()`, `DataDir()`, `CacheDir()`, `StateDir()` and `LogDir()` return the
folders the app should use, following each OS's conventions (XDG on Linux, `%APPDATA%`
and `%LOCALAPPDATA%` on Windows), created on demand with mode 0700. They are named after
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

Calling a service when no app runs (in `tela snapshot`, or before `tela.Run`) returns an
error too. Tests make a service unsupported on purpose with `app.Unsupported(...)`.

## Platform notes

What is supported where (Linux is Wayland and X11 over the XDG Desktop Portal and the
freedesktop D-Bus services; on macOS the desktop services are the next phase and return `ErrUnsupported`):

| | Linux | Windows |
|---|---|---|
| File dialogs | Portal `FileChooser` (the `xdg-desktop-portal` service with a backend such as `xdg-desktop-portal-gtk`, `-kde`, `-gnome` or `-wlr`; minimal sessions and containers often lack it); `ErrUnsupported` without a portal, and there is no fallback dialog. On Wayland the dialog is not parented to the window (no exported handle yet) | Common item dialogs |
| Message boxes | Drawn by Tela (modal window) | The OS's (`MessageBoxW`) |
| Notifications | `org.freedesktop.Notifications`, with actions | Toasts with actions (Windows 10 1809 and later); a click after the app exited starts it. Before 1809, balloons without buttons, each adding a notification-area icon while it lives |
| Tray | StatusNotifierItem; `ErrUnsupported` on GNOME without the AppIndicator extension | `Shell_NotifyIconW`; icons are not redrawn on DPI changes |
| Window position | Wayland: cannot be set or restored without session restore. X11: yes | Yes |
| Always on top | Not on Wayland | Yes |
| Minimized state | Wayland cannot report it | Yes |
| Frameless windows | Resize edges by the backend; the move, the window menu and the double click go through the compositor | Aero Snap and Windows 11 snap layouts on the maximize button |

Smaller things worth knowing: an app icon for the title bar and taskbar is
`Icon: []image.Image` at several sizes (on Linux the default is the one of the
`.desktop` file of the `AppID`); a Wayland desktop with server-side decorations
draws its own title bar and `ClientSideDecorations` is false; some of these paths
(window maximize and menu on every compositor, X11 on every window manager) have been
checked live on a subset of desktops only.

**Under `tela dev`** the windows and services are the host's: window options, controls,
hit regions and icons are forwarded, a `tela.Window` that is open keeps its real window
across a reload (matched by its place in the tree), trays and notifications survive, and
a window closed to the tray stays hidden. A window that a new build opens only later (from an
effect) closes and reopens on reload, and a dialog opened at startup shows again.
**`tela snapshot` and `tela inspect`** render the main window's content only: they open no
windows and no services. `tela mcp` sees only the main window.

## In a browser

A web app (`tela build -web`) uses the same functions. The page keeps the app's
files in the browser's storage for its address:

- `os`, `UseSetting`, stores, the log and crash reports work as they are and are
  there after a reload. The page writes them behind the app, at once;
  only a rewrite of tens of MB can be lost by closing the tab during it.
- File dialogs open the browser's own and must start from a click or a key. The
  paths they return, and those of dropped files, are read and written with `os`.
  Where the browser cannot write to the user's disk (Firefox, Safari), a file
  saved is downloaded.
- `SetSecret` returns `ErrUnsupported`: a page has no safe place for a secret.
  Keep it on the server, with a session.
- `CurrentLocation` and `UseLocation` say where the device is, on pages over
  `https` ([more](Desktop-Integration#location)).
- The user can clear the storage, and a browser may when the disk is full, so
  keep what matters on a server too. The page asks the browser to keep the files
  once the app writes one because of something the user did (a cache, a log and
  the state folder do not count): Firefox asks the user, the others decide by
  themselves. Two tabs share the files, and the last
  write wins.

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
