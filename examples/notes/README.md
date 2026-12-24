# notes

A notes app with the parts a desktop app needs around its interface: native
file dialogs, a second window, a tray icon, settings, a global shortcut, one
running instance with deep links, drag and drop, the system keyring, a SQLite
library, sign-in and sync, Markdown, printing and PDF export, and packaging
with updates. It runs on Linux, Windows and macOS.

![The notes example](testdata/notes_x1.png)

## Run it

Run everything from this folder. It is a module of its own, because its library
uses `modernc.org/sqlite` (pure Go), so it does not run in a browser and the
root's `go test ./...` does not reach it.

```sh
cd examples/notes
CGO_ENABLED=0 go run .
CGO_ENABLED=0 go build -o notes . && ./notes   # a program that can register itself (below)
CGO_ENABLED=0 go run github.com/kuronosu/tela/cmd/tela snapshot --size 960x640 [--dark] -o notes.png .
# the other screens: --preview "2 Overview", --preview "3 Preferences" --size 540x440
```

On a Mac, use `tela run .`: notifications, links and file types belong to an
app bundle, and `tela run` builds `Notes.app` and runs it with the terminal
attached. `tela build -o dist .` keeps one.

Sign in and sync work offline: with no server given, the app starts a fake OAuth
and notes server in its own process. `-server` and `-client-id` (or
`NOTES_SERVER` and `NOTES_CLIENT_ID`) point it at a real one with the same
endpoints (`/authorize`, `/token`, `/revoke`, `/api/me`, `/api/notes`).

## What it teaches

| Topic | What to look at | Where |
|---|---|---|
| [The structure of an app](../../docs/wiki/App-Structure.md) | A model in plain Go; four states with their actions (the notes, their files, their locks, the window); and views that get only the ones they use | `model.go`, `notebook.go`, `screen.go` |
| Title bar of its own | `TitleBarOverlay` with `kit.TitleBar`: the OS keeps its buttons on macOS and Windows 11; elsewhere the window is frameless and the bar draws them | `main.go`, `screen.go` |
| Native dialogs and message boxes | `desktop.OpenFile`, `SaveFile`, `ShowMessage`, modal with `desktop.Parent`; the answer comes on the UI thread, and cancel does nothing | `files.go`, `shell.go` |
| A second window | Preferences is a `tela.Window` in the main window's tree: it exists while the state says so, and shares that state | `screen.go`, `prefs.go` |
| Settings and window placement | `desktop.UseSetting` is state stored on disk; `desktop.PersistApp` and `SavedWindow` reopen windows where they were | `prefs.go`, `main.go`, `screen.go` |
| Theme at run time | `tela.SetColorScheme`, `tela.SetTheme`, and the stored values before the first frame | `theme.go` |
| Tray and hidden windows | `desktop.Tray`; a hidden window still builds, so the menu follows it | `screen.go` |
| Closing and quitting | `tela.UseCloseRequest` hides to the tray or asks about unsaved notes; `UseQuitRequest` quits for real | `shell.go` |
| Drop target | `h.OnDragEnter`, `OnDragOver`, `OnDragLeave`, `OnDrop`, counting enters and leaves | `drop.go`, `intake.go` |
| Global shortcut | `desktop.GlobalShortcut`, and what each desktop answers | `screen.go`, `prefs.go` |
| One instance and deep links | `desktop.SingleInstance`, `desktop.UseLaunch` | `main.go`, `shell.go`, `link.go` |
| Registering a scheme and a file type | `desktop.Register`, `RegisterApp`; never the default on its own | `link.go`, `links.go` |
| Keyring and trash | `desktop.SetSecret`, `MoveToTrash` | `locks.go`, `lock.go` |
| SQLite off the UI thread | WAL, migrations, one writer goroutine, `tela.UseAsync` to load ([SQLite](../../docs/wiki/SQLite.md)) | `store.go`, `library.go` |
| Sign-in and sync | `oauth.UseSession`, `tela.UseAsync`, `tela.UseDebounced` | `account.go`, `sync.go`, `demo.go` |
| Markdown | `kit.Markdown`, tasks toggled in the preview, links between notes | `editor.go`, `preview.go` |
| Back and forward | `router.Router`: mouse buttons, Alt+Left and Alt+Right (Cmd+[ and Cmd+] on a Mac) | `route.go` |
| Print and PDF | `desktop.Print`, `tela.ExportPDF`, a page tree of its own with print styles | `print.go` |
| macOS menu bar | `desktop.AppMenuBar`; its accelerators replace the window's key handler | `appmenu.go` |
| Start at login, tasks, recent files | `desktop.SetStartAtLogin`, `SetTasks`, `AddRecentDocument` | `prefs.go`, `shell.go`, `files.go` |
| Updates | package `update` | `updates.go` |

What each system supports is in
[Platform Support](../../docs/wiki/Platform-Support.md).

## Try the desktop features

- **Drop:** drag a `.md` or `.txt` file from the file manager onto the window.
- **Quick note:** press `Ctrl+Alt+N` (`Control+Option+N` on a Mac) in another
  application. GNOME and KDE ask the first time and may bind other keys.
  Hyprland binds none: add the line Preferences shows to `hyprland.conf`.
- **Deep links**, once Notes is registered (below):
  - Linux: `xdg-open 'tela-notes://new?title=Call&text=hi'`
  - Windows: `start tela-notes://new?text=hi` (cmd) or
    `Start-Process 'tela-notes://new?text=hi'` (PowerShell)
  - macOS: `open 'tela-notes://open?id=3'`
  - Without registering: `./notes 'tela-notes://new?text=hi'` or
    `./notes todo.md`. A second process hands its arguments to the running one
    and exits.
- **Registration:** Preferences, General, "Links and files". Notes makes itself
  a candidate for `tela-notes:` links, and for `.md` files when you ask; it
  becomes the default only from the "Make default" button (on Windows that opens
  the Default apps settings). On Linux check it with
  `xdg-mime query default x-scheme-handler/tela-notes`.
- **Locked notes:** press the lock in a note's header.

## Things worth copying

- **Register only a program that stays.** The OS keeps the path it is given, so
  Notes does not register under `go run`, `tela dev`, or outside its bundle on a
  Mac.
- **The Linux shortcuts portal needs the app's desktop entry**, so `main` calls
  `desktop.RegisterApp` before `tela.Main`.
- **Locking** encrypts title and text with AES-256-GCM under a key kept in the
  keyring. A locked note is detached from its file and Notes offers to move that
  file to the Trash, because it still holds the text in the clear. A dismissed
  keyring prompt, a lost key and a desktop with no keyring are three different
  errors (`lock.go`).
- **Saving never blocks typing:** `store.Put` returns at once and a goroutine
  writes what changed. A database that does not open is kept as
  `notes.db.corrupt` and the app says so.
- **Sync** is last writer wins by an updated time, deletions leave tombstones,
  and locked notes stay on the device.
- **Print what you mean, not the window.** The printed note is a small component
  given to `tela.Paginate`, with page break classes set through a
  `kit.StyleProvider`.

The library is `notes.db` in `desktop.DataDir()`. `TELA_DESKTOP_DIR=/tmp/notes`
moves every folder of the app.

## Package and update it

`App` declares what the packages need, and `icon.svg` is the icon. A build given
an update URL and key checks for updates and offers a restart:
`-ldflags "-X main.updateURL=https://... -X main.updateKey=ed25519:..."`. The
walkthrough is "Ship it" in [Updates](../../docs/wiki/Updates.md).

## Test it

```sh
CGO_ENABLED=0 go test ./...                  # in this folder
TELA_UPDATE=1 CGO_ENABLED=0 go test ./...    # rewrite the goldens in testdata/, then look at them
```

The tests use `telatest.TempDesktopDirs` and the headless desktop, so they never
touch your files, keyring, registry or clipboard. They are a good place to see
how to test each desktop feature (`drop_test.go`, `shortcut_test.go`,
`launch_test.go`, `register_test.go`, `lock_test.go`, `trash_test.go`,
`sync_test.go`, `print_test.go`, `macos_test.go`, which plays a Mac on any
system). `TestExportedPDFInTwoViewers` compares the exported PDF in poppler and
Ghostscript, and skips where one is missing.

From the repository root, `CGO_ENABLED=0 go test -run TestNotesPackage ./cmd/tela/`
packages Notes, and on a Mac `-run TestNotesMacOS` builds the bundle and checks
its registration and a deep link.
