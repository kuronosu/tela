// Package desktop gives a Tela app the services of the desktop it runs on:
// file and folder dialogs, message boxes, notifications, a tray icon, the
// app's own folders, a settings store and windows that open where the user
// left them. It has one API on Linux (Wayland and X11, through the XDG
// Desktop Portal and the freedesktop D-Bus services), Windows and macOS,
// and in the headless backend of telatest and tela snapshot. A browser has
// no tray, native menus, global shortcuts, single instance, links and file
// types, secrets, trash, tasks, recent documents or start at login: they
// report [ErrUnsupported] there. Android and iOS, which are experimental, have
// the dialogs for files, notifications, secrets, sharing, the location, the
// network's state and [UseKeepAwake]; what belongs to a computer, such as the
// tray, reports [ErrUnsupported].
//
// # Dialogs
//
// [OpenFile], [OpenFiles], [SaveFile] and [PickFolder] show the OS's
// dialogs; [Title], [Directory], [DefaultName], [Filter] and [Parent]
// configure them. [ShowMessage] shows a message box with a fixed set of
// buttons: the OS's on Windows and macOS, and drawn by Tela with the app's
// theme on Linux, whose portal has none, and in a browser. They are
// asynchronous like a browser's
// APIs: the call returns at once, and the callback runs later on the UI
// thread, so it may set state. Cancel is not an error: a dialog answers
// "" (or nil paths) and a nil error.
//
//	Button(OnClick(func() {
//	    desktop.OpenFile(func(path string, err error) {
//	        if err == nil && path != "" {
//	            setPath.Set(path)
//	        }
//	    }, desktop.Filter("Notes", "*.md", "*.txt"))
//	}), Text("Open…"))
//
// The calls run on the UI thread: from event handlers and effects, or
// from a goroutine through tela.Post. The dialog is modal to the window
// the call comes from ([Parent] chooses another).
//
// # Notifications and the tray
//
// [Notify] shows a notification whose OnClick, action and OnClose
// callbacks run on the UI thread. [Tray] is a component: the icon is in
// the tray while it is mounted and follows its fields, like any other
// element; its [MenuItem] values run OnSelect. With App.OnClose hiding the
// main window, the app lives in the tray until tela.Quit.
//
// # Folders, settings and window placement
//
// [ConfigDir], [DataDir], [CacheDir], [StateDir] and [LogDir] return the
// app's folders, following each OS's conventions (XDG on Linux,
// %APPDATA% and %LOCALAPPDATA% on Windows, ~/Library on macOS), named
// after the app ID ([SetAppID], else App.AppID, else the executable) and
// created on demand. [Store] is a small JSON key-value file written
// atomically; [Settings] is the app's, and [UseSetting] is a useState
// whose value lives there:
//
//	theme, setTheme := desktop.UseSetting("theme", "system")
//
// [PersistApp] makes the main window open where it was closed;
// [SavedWindow] does the same for a tela.Window, and [LoadPlacement] with
// [UseSavePlacement] are the parts they are made of.
//
// # Clipboard, shortcuts, launches, registration, secrets, menus and the trash
//
// [ReadClipboard] and [WriteClipboard] copy and paste a tela.DataTransfer
// (text, HTML, images, files, custom types). [GlobalShortcut] is a
// component that registers a system-wide shortcut while mounted.
// [SingleInstance] keeps one process per app: a second start hands its
// [Launch] to the first, whose [UseLaunch] handlers open its files and
// links. [Register] makes the app a handler of a [URLScheme] or a
// [FileType] for the user, without a running app too (an installer);
// [MakeDefault] is a separate, explicit request. [SetSecret], [Secret]
// and [DeleteSecret] keep small secrets in the OS's keyring, from a
// goroutine. [PopupMenu] and [MenuBar] are the OS's menus where it has
// them, for kit's menus to use. [AppMenuBar] is the app's one menu bar
// (macOS's, or every framed window's on Windows), and a [Role] marks a
// [MenuItem] as a standard one (Copy, the Edit menu) that the OS or this
// package performs. [MoveToTrash] moves a file where the user
// can restore it, never deleting it, also from a goroutine. [Share] shows the
// share sheet, where the system has one (not Linux), and [UseKeepAwake] keeps the
// screen on. [UseOnline] tells whether there is a network, and
// [SetBadge] shows a number on the app's icon.
//
// # Location
//
// [CurrentLocation] asks once where the device is and [UseLocation] follows
// it. The user may be asked the first time: call them in answer to an action, and
// say why.
//
// # Logs and crash reports
//
// [Logger] is the app's [log/slog] logger: JSON lines in [LogDir] (rotated
// by size) and text on the standard error when the process has one, which
// a Windows GUI program does not; [SetLogLevel] sets its level, and Tela's
// own warnings and errors reach the file too. A panic on the UI thread or
// in a UseGo goroutine, and a fatal error of the Go runtime, are written
// as crash reports in [LogDir] by a release build, and the program still
// crashes; on the next start [OnCrash] receives each report, once, so the
// app can offer it to the user. Tela sends nothing anywhere.
//
// # When a service is missing
//
// Not every desktop has every service: GNOME shows no tray icons without
// an extension, a minimal Linux session may have no portal (no file
// dialogs) and no notification daemon. The calls then return an error
// wrapping [ErrUnsupported] (errors.Is), and the app falls back: a path
// field instead of a dialog, a message in the window instead of a
// notification, a window that does not hide itself on close without a
// tray.
//
// # Tests
//
// telatest answers dialogs (App.AnswerFileDialog, App.AnswerMessage),
// reads and clicks notifications and the tray (App.Notifications,
// App.ClickNotification, App.Tray, App.ClickTrayItem), and points the
// folders at a temporary directory (telatest.TempDesktopDirs, which sets
// the [DirEnv] variable).
package desktop
