// Package uikit is the experimental backend of iOS (ADR-378).
//
// It is UIKit through purego's Objective-C, with Go 1.28's cgo bindings in
// place of a C compiler: `CGO_ENABLED=bindings`, build tag cgobindings.
// Without them the package is empty and package auto has no native backend.
//
// The program is an ordinary executable. Run gives the main thread to
// UIApplicationMain, which never returns, and every callback of UIKit pumps
// the loop there. Other goroutines wake it through the main dispatch queue.
// One view, inside the safe area and above the keyboard, holds the pixels as
// its layer's contents; a CADisplayLink paces the frames and stops when none
// is asked for.
//
// What the program prints goes to Documents/tela.log, which the Files app
// shows: a phone has no other place to read a panic without a Mac.
//
// build.sh makes an unsigned .ipa on any system, with stub libraries that
// name the system's functions (iosld) in place of Apple's SDK.
//
// Missing: composition and autocorrection (the keyboard gets UIKeyInput, not
// UITextInput), hardware keys, VoiceOver, Metal, UIScene, insets in the
// contract, the text size of the system, links and sharing.
package uikit
