// Package android is the experimental backend of Android phones (ADR-382).
//
// The program is a library, libapp.so, that an Activity loads. The Activity
// (shim/dev/telaui) is the only Java there is, and it leads: it owns the
// surface, the touches, the keyboard and the display's clock, and calls the
// functions exported here. Go never calls Java. When it wants something (a
// frame, the keyboard) it sets a flag and signals an eventfd that the
// Activity's looper watches, and the Activity asks with poll.
//
// The app's main runs on a goroutine with a thread of its own, which is the
// UI thread of the platform contract; Android's main thread only leaves work
// in a queue. The surface is the one thing both touch: Android destroys it
// when its callback returns, so the main thread waits there for whoever draws
// on it (surface_android.go): the CPU, or the GPU's swapchain with the build
// tag telagpu, which tela build -android sets (ADR-383).
//
// The surface is as large as the screen, under the system's bars. The Activity
// tells what they cover of it, and the keyboard, on each frame of its movement
// (the Metrics of the window, ADR-385), and Go tells the Activity what color
// is under the bars, for their icons.
//
// The keyboard edits a copy of the text field that the Activity has, and Go
// keeps the copy in step with the app's (textsync.go).
//
// Back goes to the app as Escape, then as BrowserBack, and an app that uses
// neither goes to the background (goBack).
//
// It builds only with Go 1.28 and CGO_ENABLED=bindings, which gives the build
// tag cgobindings: Go's own runtime/cgo, no C source and no C compiler. tela
// build -android does it (cmd/tela/android_build.go, ADR-420), with the classes
// of the Activity compiled in package shim: after a change to them run
// go generate ./internal/platform/android/shim.
//
// The sound is the audio driver's (internal/audio/device/coreaudio), which asks
// the Activity for the audio focus and the microphone (Sound.java) through
// internal/androidsound. The camera is the NDK's (internal/camera/device/camera2),
// with the permission from Camera.java through internal/androidcamera.
//
// Of package desktop there are links and files that other apps open, the share
// sheet, the screen that stays on, whether there is a network
// (desktop_android.go, Services.java), the dialogs of files
// (dialogs_android.go), the notifications (notify_android.go) and the secrets
// (secret_android.go, ADR-390), and the location (location_android.go,
// Locate.java, ADR-391). PickFolder, MoveToTrash, SetBadge, the tray, global
// shortcuts, menus, message boxes, printing and what registers an app with a
// desktop answer ErrUnsupported. net's resolver asks the system for the
// names of hosts, in every package of the app (dns_android.go).
//
// The app draws the handles of a selection, and the system its floating toolbar
// (editmenu_android.go, ADR-388). The settings are the scheme, the text size,
// whether there are animations and, from Android 14, high contrast.
//
// TalkBack goes through virtual views, which it asks the Activity for and the
// Activity asks Go (Access.java, access_android.go, ADR-389).
//
// What is missing: sound in the background and the media session, notifications
// that come at a time while the app does not run, passwords that the system
// fills in, the accent color, the magnifier of a selection, and images in the
// clipboard.
package android
