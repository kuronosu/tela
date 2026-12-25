// Package uikit is the experimental backend of iOS (ADR-382).
//
// It is UIKit through purego's Objective-C, with Go 1.28's cgo bindings in
// place of a C compiler: `CGO_ENABLED=bindings`, build tag cgobindings.
// Without them the package is empty and package auto has no native backend.
//
// The program is an ordinary executable. Run gives the main thread to
// UIApplicationMain, which never returns, and every callback of UIKit pumps
// the loop there. Other goroutines wake it through the main dispatch queue.
// One view, as large as the screen, holds the pixels as its layer's contents,
// or under a CAMetalLayer that a GPU renderer draws on (layer_ios.go,
// ADR-384); a CADisplayLink paces the frames and stops when none is asked for.
//
// The window's Metrics carry the safe area and the keyboard (ADR-385), whose
// movement is an InsetsEvent on each of the display's frames
// (keysmove_ios.go): the view keeps its size.
//
// What the program prints goes to Documents/tela.log, which the Files app
// shows: a phone has no other place to read a panic without a Mac. Nor does
// it have a place to set an environment variable: the program takes those of
// the file tela.env in its bundle, where tela run writes its own (TELA_RENDERER
// and the like, one to a line).
//
// tela build -ios makes the app on any system (cmd/tela/ios_build.go, ADR-420),
// with stub libraries that name the system's functions in place of Apple's SDK
// (cmd/tela/lld_apple.go), and tela run -ios shows its log.
//
// The view is a UITextInput, so the keyboard reads the text around the caret,
// corrects words and composes (textinput_ios.go). Of a keyboard with keys, the
// app gets as keys what does not write, and the system types the rest
// (keys_ios.go).
//
// Of package desktop there are links, files that the system shows (Quick Look),
// the share sheet, the screen that stays on, whether there is a network
// (desktop_ios.go, share_ios.go), the dialogs of files (dialogs_ios.go), the
// notifications with the number on the icon (notify_ios.go), the secrets
// (secret_ios.go, ADR-390) and the location (location_ios.go, ADR-391).
// PickFolder, MoveToTrash, the tray, global shortcuts, menus, message boxes,
// printing and what registers an app with a desktop answer ErrUnsupported.
//
// The camera is a driver of its own, which does not need the backend
// (internal/camera/device/avcapture).
//
// The app draws the handles of a selection, and the system its edit menu
// (editmenu_ios.go, ADR-388), from iOS 16. The settings are the scheme, the
// text size, reduced motion and high contrast (readSettings).
//
// VoiceOver goes through the elements that the view has for each stop
// (access_ios.go, ADR-389).
//
// Missing: the media session, the magnifier of a selection, inline
// predictions, images in the pasteboard, UIScene, the accent color, and
// notifications that come at a time while the app does not run.
package uikit
