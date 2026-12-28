package tela

import (
	"fmt"
	"image"
	"io"
	"os"

	"github.com/kuronosu/tela/internal/core"
)

// App describes an application window for [Run].
//
//	tela.Run(tela.App{
//	    Title:             "Files",
//	    Root:              Files{},          // a struct component; Files() for a function
//	    ClassicScrollbars: true, // always-visible classic bars (a Windows look)
//	    InstantScroll:     true, // no scroll animation, no inertia
//	})
//
// # The fallback title bar
//
// Where the OS draws no title bar for a framed window (one that is
// neither Frameless nor TitleBarOverlay; [WindowState].ClientSideDecorations,
// as on GNOME under Wayland, whose compositor leaves decorations to the
// apps), Tela draws a plain one, in the app's theme and color scheme: the
// window's Title centered, the minimize, maximize (restore) and close
// buttons in the order the desktop's button layout gives (GNOME's
// button-layout setting; minimize, maximize and close at the end without
// one), dimmed while the window is not focused. It moves the window when
// dragged, maximizes it on a double click and opens the window menu on a
// right click, and the window resizes from its edges. The main window and
// every [Window] get one; it hides in full screen. Nothing changes for
// apps elsewhere (Windows, macOS, X11 and compositors that draw title
// bars), in tela snapshot or in telatest (unless the test asks for
// telatest.NoServerDecorations).
//
// The window's content is laid out below the bar: the root (h-full,
// h-screen, 100vh, the breakpoints, fixed and portal content such as
// dialogs) sees the rest of the window as its viewport, so an app needs no
// change for it. The bar mirrors under the direction of the window's
// content: an h.Dir on the outermost element, or on the element that is
// the whole content inside it (a wrapper's only child). A click on it
// closes an open dialog or popover that closes on a press outside it; a
// drag moves the window and leaves them open.
//
// An app that draws its own title bar (an element with h.WindowDrag, such
// as kit.TitleBar) replaces it: while the window's content has a WindowDrag
// area the fallback is not shown, and it comes back when that area
// unmounts, in the same frame. Show your bar only where it is needed by
// reading State().ClientSideDecorations. A Frameless window gets no bar at
// all; there is no other switch.
type App struct {
	// Title is the window title.
	Title string
	// AppID identifies the application to the desktop environment (the
	// Wayland app_id, the X11 WM_CLASS). Use a reverse-DNS name such as
	// "com.example.notes". Empty lets the platform pick one.
	AppID string
	// Publisher is who publishes the app: a person or a company. It is
	// the MSIX publisher name, the CompanyName of the Windows
	// executable's version info and the vendor of the Linux metadata.
	// This field and the next ones up to Services are the app's
	// declaration: tela build and tela package read them from
	// the source without running the program, so each must be a constant
	// (a literal, a constant or a concatenation of them), and Run ignores
	// them.
	Publisher string
	// Description is a sentence that says what the app does: the .desktop
	// file's Comment and the AppStream summary, the MSIX description and
	// the Windows executable's FileDescription.
	Description string
	// Category is the app's main category, one of the freedesktop.org
	// main categories ("Utility", "Office", "Development", "Graphics",
	// "AudioVideo", "Network", "Game", "Education", "Science", "System",
	// "Settings"). It is the .desktop file's Categories, macOS's
	// LSApplicationCategoryType and the MSIX category.
	Category string
	// Schemes are the URL schemes the app opens, without ':' ("notes" for
	// notes:open?id=3): CFBundleURLTypes in the Info.plist, the .desktop
	// file's MimeType (x-scheme-handler/...), the MSIX manifest's
	// protocols. A standard scheme (http, mailto...) panics in dev mode.
	Schemes []string
	// FileTypes are the file types the app opens; see [FileType]. They go
	// to the Info.plist's CFBundleDocumentTypes, the MSIX manifest's file
	// type associations and a MIME package on Linux.
	FileTypes []FileType
	// Services are the parts of the system the app uses: the Info.plist's
	// usage strings and the macOS entitlements, the MSIX capabilities and
	// the flatpak permissions; see [Services].
	Services Services
	// Width and Height are the requested size of the window in logical
	// pixels. Zero means the platform's default size; set both or
	// neither.
	Width, Height float32
	// MinWidth, MinHeight, MaxWidth and MaxHeight limit the size the user
	// can give the window; zero is no limit on that side.
	MinWidth, MinHeight, MaxWidth, MaxHeight float32
	// FixedSize keeps the user from resizing the window.
	FixedSize bool
	// Frameless removes the OS title bar and borders: the app draws its
	// own title bar, marked with h.WindowDrag and h.WindowControl. The
	// window stays resizable at its edges (unless FixedSize).
	Frameless bool
	// TitleBarOverlay extends the content under a transparent title bar
	// while the OS keeps its window buttons over it: on macOS the traffic
	// lights, centered in the height of the app's drag area along the
	// top (the top-most h.WindowDrag area touching it, as in
	// kit.TitleBar), or where AppKit puts them without one; in full
	// screen they are in the OS's auto-hiding title bar and the rectangle
	// is empty. The app draws the rest of the title bar (kit.TitleBar
	// leaves room for the buttons: [WindowState].TitleBarControls is the
	// rectangle they cover). On Windows 11 DWM keeps its minimize,
	// maximize and close buttons (with snap layouts) at the end of the
	// bar, at the system's caption height, on the bar's own color
	// (TitleBar.Background when set, else the color the bar has just
	// left of them), and TitleBarControls is their rectangle. Elsewhere
	// it behaves as Frameless, and the
	// rectangle is empty. Set one of Frameless and TitleBarOverlay: Run
	// panics with both.
	TitleBarOverlay bool
	// Transparent makes the window's unpainted pixels show the desktop:
	// the root has no background (unless RootClass gives it one), so the
	// root's content floats over what is below the window with its own
	// background, radius and shadow-*, and clicks on the pixels the frame
	// leaves transparent (or nearly: alpha under a quarter, which the
	// shadows of shadow-* stay under) go to what is below. Make the
	// window larger than the content so its shadow fits, with padding on
	// the root (RootClass: "p-12 flex items-center justify-center").
	// It needs Frameless (Run panics without it); the OS draws no shadow,
	// border or rounded corners for it, and its edges are not resize
	// handles (the margin is transparent): size it with Width and Height,
	// and let the user resize it with h.WindowResize on the card. A
	// Backdrop is a vibrancy material behind the card's shape on macOS,
	// a blur behind it on Linux compositors that offer one (KWin, and
	// Wayland compositors with ext-background-effect-v1), and ignored
	// elsewhere. Where the OS cannot show transparency (X11 without a
	// compositing manager) the window is an opaque Frameless one, which
	// [WindowState].Transparent reports, read through [UseWindow]: an app
	// can give its root a background there. tela dev shows it as well.
	Transparent bool
	// AlwaysOnTop keeps the window above other windows (not on Wayland).
	AlwaysOnTop bool
	// Hidden starts the window hidden (an app that starts in the tray):
	// [WindowHandle].Show shows it.
	Hidden bool
	// Icon is the window's icon (title bar, task bar, alt-tab), the same
	// picture at several sizes (16 to 256 pixels; the OS picks). Empty is
	// the default icon (on Linux, the one of the .desktop file of AppID).
	Icon []image.Image
	// TitleBar sets the colors of the native title bar and border on
	// Windows 11; see [TitleBarColors]. The zero value keeps the
	// system's. Other platforms ignore it.
	TitleBar TitleBarColors
	// Backdrop is the system material behind the window (Mica, Mica Alt,
	// Acrylic): on Windows 11 22H2, as a vibrancy material on macOS, and
	// as a blur behind a Transparent window on some Linux compositors;
	// see [Backdrop]. The zero value is the system's choice.
	Backdrop Backdrop
	// Placement is where the window opens: a WindowPlacement saved from
	// [WindowHandle].Placement in an earlier run, so the window comes back
	// where the user left it. Its size, when set, wins over Width and
	// Height. A position on a monitor that is gone (a laptop undocked)
	// opens on the nearest monitor present instead. The zero value lets
	// the OS place the window.
	Placement WindowPlacement
	// OnClose runs when the user asks to close the main window (its close
	// button, Alt+F4, a WindowClose control, [WindowHandle].Close). Nil,
	// the default, quits the app. To keep running in the tray, hide the
	// window instead; [Quit] ends the app later:
	//
	//	OnClose: func(w tela.WindowHandle) { w.Hide() },
	//
	// When what closing does depends on state (a setting, unsaved
	// changes), answer the request inside the tree instead, with
	// [UseCloseRequest]; its handlers run first and can prevent OnClose.
	OnClose func(WindowHandle)
	// OnQuit runs when the user or the OS asks the app to quit: on macOS
	// Cmd+Q, the app menu's Quit, the Dock's Quit, a logout. Nil, the
	// default, sends every window a close request, as their close buttons
	// do, so an app whose main window has no OnClose quits; while a Modal
	// window is open over the main window, that request brings the modal
	// window forward instead and the app keeps running, as a Mac app with
	// a modal dialog does (macOS then cancels a logout). A close-to-tray
	// app (its OnClose hides the window) sets OnQuit to really quit:
	//
	//	OnQuit: tela.Quit,
	//
	// or to its own "ask about unsaved changes, then quit";
	// [UseQuitRequest] does that inside the tree, where the state is.
	OnQuit func()
	// RootClass are Tailwind classes for the root, which fills the
	// window. Use it to give the window a background ("bg-slate-900") or
	// a text style; without it the window is white and the text black.
	// The root is the viewport: content taller or wider than the window
	// scrolls, unless RootClass sets an overflow ("overflow-hidden" keeps
	// the window from scrolling; CSS's overflow propagation).
	RootClass string
	// Root is the root component: a struct component value (Root: Notes{})
	// or a function component made with [C] (Root: Notes(), where Notes
	// returns tela.C(notes)). It is a
	// component of its own, so it may use hooks. A [Node] works too, but a
	// root that uses hooks must be a component. A [Preview] works too, and
	// its Theme and ColorScheme win over this App's, when the Preview is
	// the Root itself: the theme and the color scheme belong to the window,
	// which is set up before anything builds, so a Preview that a component
	// returns applies its Wrap and not its Theme or ColorScheme (set them
	// on the App).
	Root Component
	// ClassicScrollbars draws always-visible classic scrollbars (a
	// Windows look) that take space next to the content, instead of the
	// default thin overlay bars that appear while scrolling. The classes
	// scrollbar-classic and scrollbar-overlay choose per element.
	ClassicScrollbars bool
	// InstantScroll makes wheel, keyboard and scrollbar scrolling jump
	// instead of animating, and touchpad and touch scrolling stop when
	// the fingers lift instead of flinging. Elements with scroll-smooth
	// still animate; the class scroll-instant does the same for one
	// element.
	InstantScroll bool
	// EdgeToEdge lays the content out under the bars of a phone's system
	// and the cutouts of its screen, as viewport-fit=cover does in a
	// browser. By default the content stays in the safe area between
	// them, h-full, h-screen, fixed elements and the breakpoints are the
	// safe area's, and only backgrounds (colors, gradients, images) reach
	// the edges of the screen: those of the root, of the elements that
	// cover the safe area, such as a page and the scrim of a dialog, and
	// of the bars along an edge of it, such as a header and tabs at the
	// bottom. An app that puts contents there, as a photo, sets it and
	// keeps its texts and buttons out of the bars with the classes
	// pt-safe, pb-safe, px-safe and the others (p-*, m-*, top-*,
	// inset-*), which are 0 without it and where nothing is over the
	// window, as on a desktop:
	//
	//	tela.App{EdgeToEdge: true, Root: Photos()}
	//
	//	Header(Class("sticky top-0 bg-card pt-safe"), Text("Photos"))
	//	Nav(Class("fixed inset-x-0 bottom-0 flex pb-safe-or-4"), tabs)
	//
	// pb-safe-or-4 is at least pb-4, and pb-safe-offset-4 adds pb-4. The
	// on-screen keyboard makes the content shorter either way.
	EdgeToEdge bool
	// NativeMenus makes kit's ContextMenu and Menubar use the OS's menus
	// where the platform has them, instead of drawing their own.
	// It is the app's default for every menu, and every child
	// [Window] follows it; a menu's own Native setting (kit.NativeOn,
	// kit.NativeOff) wins over it, so a menu can stay drawn while the
	// others are native. Windows has context menus, and menu bars on
	// windows with the OS's title bar; macOS has context menus and the
	// app's menu bar (a kit.Menubar with AppMenu; a window's own bar is
	// drawn there). Linux and browsers have neither. Where there is none,
	// the menu is drawn as if this were false.
	//
	// What a native menu cannot show (icons, descriptions, custom content,
	// the destructive color, keeping the menu open) is dropped; see
	// kit.ContextMenu and kit.Menubar. Off, the default, keeps one look on
	// every platform. Components read the setting with [UseNativeMenus].
	NativeMenus bool
	// IgnoreTextScale keeps 1rem at the theme's 16 px whatever text size
	// the user chose in the system's settings. By default Tela follows
	// it like a browser's default font size: 1rem grows with the
	// system's text scale, so text and rem-based spacing grow together
	// (see [UseTextScale]). Set it for a layout that cannot grow, such as
	// a fixed-size tool window.
	IgnoreTextScale bool
	// ThemeTransitions keeps the transitions when the theme, the color
	// scheme or the text scale changes. By default a change of
	// [SetColorScheme], [SetTheme], the system's dark mode or high
	// contrast (when the app follows it) or the text scale applies at
	// once, as next-themes' disableTransitionOnChange does: elements with
	// transition-colors show the new colors in the next frame, and the
	// transitions running toward a value the change replaces jump to their
	// end. Later changes, a hover for instance, transition as usual; an
	// element's Scheme prop is an ordinary prop change and transitions;
	// animate-* keyframes are not affected. Set it for an app that wants
	// its elements to fade to the new theme, as browsers do.
	ThemeTransitions bool
	// ColorScheme is the app's color scheme: Light or Dark override the
	// system's preference (the dark: classes, UseColorScheme); the zero
	// value, System, follows it. SetColorScheme changes it while the app
	// runs.
	ColorScheme ColorScheme
	// Theme holds the color tokens (bg-primary, text-muted-foreground),
	// the base radius and the fonts of the app; nil means DefaultTheme,
	// so the shadcn/ui tokens always resolve. SetTheme changes it while
	// the app runs. See [Theme].
	Theme *Theme
	// ClassAliases are class names that stand for class strings, for the
	// combinations an app repeats:
	//
	//	ClassAliases: map[string]string{
	//	    "text-muted": "text-sm text-muted-foreground",
	//	    "card-title": "text-lg font-semibold dark:text-white",
	//	}
	//
	// An alias expands where it appears, so later classes still win over
	// its classes and its classes over earlier ones. Its variants apply
	// to every class of the expansion: "hover:card-title" is "hover:text-lg
	// hover:font-semibold hover:dark:text-white". An alias may use other
	// aliases; a cycle is reported like an unknown class. An alias wins
	// over a class of the same name ("text-muted" is also the muted token
	// as a text color). A key is one class name without variants, spaces
	// or brackets; Run panics otherwise. Aliases are also suggested for
	// misspelled classes.
	ClassAliases map[string]string
	// Dev turns dev mode on or off. Dev mode reports the mistakes that
	// compile: unknown classes are printed on standard error; unknown
	// roles, input types and easings panic with the closest valid name;
	// hooks called in another order or outside their component panic
	// with the fix; likely mistakes (lists without keys, dependencies
	// that cannot be compared, a Value read while changes are queued...)
	// are printed as warnings. It costs some speed.
	//
	// Nil, the default, means on unless the program is a release build:
	// go run and go build in a source checkout give development builds,
	// while a binary built with -trimpath, or installed with go install
	// pkg@version, is a release build. The environment variable
	// TELA_DEV=1 or TELA_DEV=0 overrides both Dev and the default.
	//
	//	off := false
	//	tela.Main(tela.App{Title: "Notes", Root: Notes(), Dev: &off})
	Dev *bool
	// Fonts are the fonts the app brings, before the system's: made with
	// tela.FontData and tela.FontFS from font files, or taken from Tela's
	// packages fonts/inter, fonts/jetbrainsmono, fonts/notoemoji,
	// fonts/notoarabic, fonts/sourceserif and fonts/standard. Without them
	// the app draws with the installed fonts, as a browser does, and its
	// binary carries no font file. Run returns an error before
	// opening the window when a font cannot be used, such as a FontFS
	// pattern that matches no file. Child windows share the app's fonts.
	//
	//	tela.Main(tela.App{Title: "Notes", Fonts: []tela.Font{inter.Sans}, Root: Notes()})
	Fonts []Font
	// Hyphenation are the hyphenation dictionaries of the class
	// hyphens-auto, from Tela's packages hyphen/de, hyphen/en, hyphen/es
	// and hyphen/fr or tela.HyphenationPatterns. Without them no
	// word is hyphenated (soft hyphens still break) and the binary
	// carries no patterns. Text is hyphenated in its language (h.Lang,
	// else the app's default, tela.SetDefaultLang) when one of them is for
	// it. Child windows share them.
	//
	//	tela.Main(tela.App{Title: "Notes", Hyphenation: []tela.Hyphenation{en.US, es.Spanish}, Root: Notes()})
	Hyphenation []Hyphenation
	// DevState keeps state that lives outside the component tree across
	// the reloads of tela dev: package variables, controllers, the
	// settings of a connection. State in hooks, text fields, scroll
	// offsets and focus is kept without it. See [DevState]; the field is
	// ignored outside tela dev.
	DevState DevState
}

// DevState is the state of an app that lives outside its component tree,
// to keep across the reloads of tela dev: package variables, a controller
// object, the settings of a connection. tela dev rebuilds the app on every
// save and runs the new build as a new process; the state of hooks, text
// fields, scroll offsets and focus is carried over by Tela itself (it is
// in the tree), and DevState carries the rest.
//
// Before it stops the old process, tela dev calls Save and keeps the bytes
// (encode them with encoding/gob, JSON or anything else). In the new
// process it calls Restore with those bytes before the root mounts, so
// the first build already sees the restored values. A Save or Restore that
// returns an error or panics is reported as a warning and that state starts
// fresh; Restore is not called when Save returned no bytes, nor on the
// first start or after a restart with fresh state (the R key,
// --no-state). Both run on the UI thread, so they need no locking against
// the components.
//
// Outside tela dev (tela.Main, tela snapshot, tests, release builds)
// DevState is ignored and neither function is called.
//
// To keep the save and restore code, and encoding/gob, out of release
// builds, give the field a variable that only a file built with the
// teladev tag assigns:
//
//	// app.go
//	var devState tela.DevState
//
//	func main() {
//	    tela.Main(tela.App{Title: "Notes", Root: Notes{}, DevState: devState})
//	}
//
//	// devstate_dev.go
//	//go:build teladev
//
//	func init() {
//	    devState = tela.DevState{
//	        Save:    func() ([]byte, error) { return json.Marshal(current) },
//	        Restore: func(b []byte) error { return json.Unmarshal(b, &current) },
//	    }
//	}
//
// tela dev builds with that tag; go build and go install do not.
type DevState struct {
	// Save returns the state to keep. Nil keeps nothing.
	Save func() ([]byte, error)
	// Restore receives what Save returned in the previous process. Nil
	// ignores it.
	Restore func([]byte) error
}

// Run opens a window, shows app.Root and runs the event loop until the app
// quits: the main window is closed (unless App.OnClose says otherwise) or
// [Quit] is called. The windows unmount before Run returns, running the
// cleanups of their effects. It must be called from the main goroutine,
// normally from main. The window is drawn by Tela's own renderer on the
// native backend: Wayland or X11 on Linux, Win32 on Windows and Cocoa on
// macOS 13 or later; [Window] components open more windows. In a browser
// (GOOS=js) the app runs in the page. On Android and iOS, which are
// experimental, it fills the screen of an app that "tela build" makes.
//
// Run returns an error when the platform cannot open a window (for
// example, no display is available). It panics when app.Root is nil, and
// in dev mode when App.Schemes or App.FileTypes has a malformed entry.
// [Main] runs it and handles the error.
func Run(app App) error {
	if app.Root == nil {
		panic("tela: Run(App{...}) needs a Root component; for example tela.Run(tela.App{Title: \"Demo\", Root: tela.C(Counter)}) where Counter is a func() tela.Node, or Root: Counter{} for a struct component with a Build method")
	}
	if core.ResolveDev(app.Dev) {
		app.checkDeclaration()
	}
	return core.Run(app.options())
}

// Main runs app with [Run] and, when Run returns an error (no display,
// for example), prints it on standard error and exits with status 1. It
// is the usual body of main:
//
//	func main() {
//	    tela.Main(tela.App{Title: "Demo", Width: 800, Height: 600, Root: Counter()})
//	}
//
// where Counter is a function that returns tela.C(counter). Main returns
// when the app quits, as Run does. Like Run, it must be called from the main
// goroutine, and it panics when app.Root is nil.
func Main(app App) {
	if err := mainRun(app); err != nil {
		fmt.Fprintf(mainStderr, "tela: %v\n", err)
		mainExit(1)
	}
}

// What Main calls, replaced by its tests.
var (
	mainRun              = Run
	mainExit             = os.Exit
	mainStderr io.Writer = os.Stderr
)

// options returns the core options of the app: its window fields become
// Options.Window, a core.WindowSpec (TestWindowFieldsReachCore checks that
// none is left out).
func (app App) options() core.Options {
	// A Preview as the root keeps its own theme and color scheme, which win
	// over the app's, as in `tela snapshot` and telatest (ADR-256).
	theme, scheme := app.Theme, app.ColorScheme
	if p, ok := app.Root.(Preview); ok {
		if p.Theme != nil {
			theme = p.Theme
		}
		if p.ColorScheme == Light || p.ColorScheme == Dark {
			scheme = p.ColorScheme
		}
	}
	return core.Options{
		Config: core.Config{
			RootClass:         app.RootClass,
			ClassicScrollbars: app.ClassicScrollbars,
			InstantScroll:     app.InstantScroll,
			EdgeToEdge:        app.EdgeToEdge,
			NativeMenus:       app.NativeMenus,
			IgnoreTextScale:   app.IgnoreTextScale,
			ThemeTransitions:  app.ThemeTransitions,
			ColorScheme:       scheme,
			Theme:             (*core.Theme)(theme),
			ClassAliases:      app.ClassAliases,
			Dev:               core.ResolveDev(app.Dev),
		},
		AppFonts:       coreFonts(app.Fonts),
		AppHyphenation: coreHyphenation(app.Hyphenation),
		Window: core.WindowSpec{
			Title:           app.Title,
			Width:           app.Width,
			Height:          app.Height,
			MinWidth:        app.MinWidth,
			MinHeight:       app.MinHeight,
			MaxWidth:        app.MaxWidth,
			MaxHeight:       app.MaxHeight,
			FixedSize:       app.FixedSize,
			Frameless:       app.Frameless,
			AlwaysOnTop:     app.AlwaysOnTop,
			Hidden:          app.Hidden,
			Icon:            app.Icon,
			TitleBar:        app.TitleBar,
			Backdrop:        app.Backdrop,
			Placement:       app.Placement,
			TitleBarOverlay: app.TitleBarOverlay,
			Transparent:     app.Transparent,
		},
		AppID:      app.AppID,
		OnClose:    app.OnClose,
		OnQuit:     app.OnQuit,
		Root:       core.NodeOf(app.Root),
		DevSave:    app.DevState.Save,
		DevRestore: app.DevState.Restore,
	}
}
