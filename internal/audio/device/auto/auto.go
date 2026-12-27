// Package auto opens the audio driver of the system (ADR-338). It is apart
// from package device, which the drivers import, as internal/platform/auto
// is from internal/platform.
package auto

import "github.com/kuronosu/tela/internal/audio/device"

// Open connects to the system's audio: the PulseAudio protocol on Linux
// (PipeWire serves it too), WASAPI on Windows, CoreAudio on macOS, the Web Audio
// API in a browser, RemoteIO on iOS, AAudio on Android. app is the app's name for
// people, in the system's mixer, and appID its ID, for its icon; both may be
// empty. The error wraps [device.ErrNoDevice] on a system without sound.
func Open(app, appID string) (device.Driver, error) { return open(app, appID) }

// Await, after an Open that failed, calls changed when another may not: where
// the system's sound is a server that starts. It returns nil elsewhere.
func Await(changed func()) (stop func()) { return await(changed) }
