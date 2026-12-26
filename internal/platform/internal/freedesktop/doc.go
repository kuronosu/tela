//go:build linux

// Package freedesktop implements the desktop services of the Linux
// backends (platform.Desktop, ADR-178, ADR-179) over the D-Bus session
// bus with github.com/godbus/dbus/v5. The Wayland and X11 backends share
// it; they differ only in the identifiers they give portal requests: the
// parent window ("x11:<hex XID>" at once from Options.Parent, or
// "wayland:<handle>" of a toplevel exported with xdg-foreign, which
// Options.Prepare gets with a round trip) and, on Wayland, an XDG
// activation token for the application OpenURI and OpenPath start. A
// request that needs them is sent once they are known (ADR-233).
//
// # Services
//
//   - OpenURI, OpenPath: the XDG Desktop Portal org.freedesktop.portal.OpenURI
//     interface (OpenURI; OpenFile with an O_PATH file descriptor, which
//     opens folders in the file manager too), falling back to running
//     xdg-open when there is no portal (or no session bus at all). An
//     xdg-open that cannot start once the call has returned (after the
//     portal refused, or a Prepare that answers later) is printed on
//     standard error, as the contract returns no error then.
//   - OpenFiles, SaveFile, PickFolder: org.freedesktop.portal.FileChooser
//     (OpenFile with multiple/directory/filters, SaveFile with
//     current_name/current_folder). The answer is the Response signal of
//     the portal's Request object, subscribed to before the call at the
//     predictable handle path, as the portal documentation requires.
//   - MessageBox: unsupported (the portal has none; package desktop draws one).
//   - Notify, CloseNotification: org.freedesktop.Notifications (actions,
//     the "default" action for a click on the notification, the icon as the
//     image-data hint). ActionInvoked and NotificationClosed become
//     NotificationEvents; the token of ActivationToken is kept for the
//     backend (TakeActivationToken), whose Activate uses it. One with a link
//     goes through org.freedesktop.portal.Notification instead when D-Bus can
//     start the app for a click on it (notifyportal.go, ADR-432).
//   - NewTray, UpdateTray, RemoveTray: a StatusNotifierItem per tray, on its
//     own connection under the well-known name
//     org.kde.StatusNotifierItem-<pid>-<id>, registered with
//     org.kde.StatusNotifierWatcher, with a com.canonical.dbusmenu menu.
//     The item has no unregister method: removing a tray closes its
//     connection, and the watcher drops the item when its name vanishes
//     (which is why every tray has its own connection). Trays are registered
//     again when a new watcher appears (the panel restarted).
//   - SystemSettings (the backends' Settings): org.freedesktop.portal.Settings,
//     read once and followed with SettingChanged (settings.go).
//   - RegisterShortcut, UnregisterShortcut: org.freedesktop.portal.GlobalShortcuts
//     on a worker goroutine with its own connection, registered with
//     org.freedesktop.host.portal.Registry first (shortcuts.go).
//   - ClaimInstance: a well-known bus name per app ID on its own
//     connection, with a Launch method and org.freedesktop.Application
//     (instance.go). SetAppID takes the name of an app that D-Bus can start.
//   - SetSecret, Secret, DeleteSecret: the Secret Service
//     (org.freedesktop.secrets) over an encrypted session, each call on a
//     connection of its own (secret.go). Unlike the other services they
//     block and are safe from any goroutine.
//   - MoveToTrash: org.freedesktop.portal.Trash on a connection of its
//     own, else the home trash of the freedesktop Trash specification
//     written in Go (trash.go). It blocks and is safe from any goroutine.
//   - The desktop surfaces of contract v16 (surfaces.go): the autostart
//     entry, the actions of the app's desktop entry and
//     recently-used.xbel, written by package assoc; in a Flatpak sandbox
//     start at login goes through org.freedesktop.portal.Background on a
//     connection of its own. They block and are safe from any goroutine.
//   - SetMediaSession: an MPRIS player (org.mpris.MediaPlayer2) on a
//     connection of its own (mpris.go).
//
// # Threading
//
// The platform.Desktop methods, Dispatch and Close run on the UI thread,
// except the secret methods, MoveToTrash, the surfaces of contract v16
// and Associations (see the contract).
// godbus delivers replies, signals and incoming method calls on its own
// goroutines; they never call the app. They put callbacks and events in an
// inbox guarded by a mutex and call Options.Wake, and the backend's loop
// calls Dispatch, which moves them to the loop (Options.Post and
// Options.Event) on the UI thread. So every answer arrives through the loop,
// never from inside the call that asked for it. The tray state that
// incoming calls read (icon, tooltip, menu layout) is an immutable snapshot
// replaced under the tray's lock.
//
// # Laziness
//
// New does no I/O. The session bus is connected on the first call that
// needs it, so an app that never uses a service makes no D-Bus traffic. A
// missing bus or service is platform.ErrUnsupported, synchronously;
// presence checks ask the bus daemon (NameHasOwner, the activatable names)
// and, for portal interfaces, read their version property once.
package freedesktop
