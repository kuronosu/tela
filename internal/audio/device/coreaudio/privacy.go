//go:build darwin || linux

package coreaudio

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/kuronosu/tela/internal/audio/device"
)

// AVAuthorizationStatus (AVCaptureDevice.h).
const (
	micNotDetermined = 0
	micRestricted    = 1
	micDenied        = 2
	micAuthorized    = 3
)

const micUsage = "NSMicrophoneUsageDescription"

// privacy is what the question about the microphone needs to know.
type privacy interface {
	// status is an AVAuthorizationStatus.
	status() int
	// bundled tells whether the program is the one of an .app, and usage its
	// text in the Info.plist for the microphone, which a program without a
	// bundle may have embedded.
	bundled() bool
	usage() string
	// responsible returns the .app that the system holds responsible for this
	// process, when it is another process, with its text, and "" for the path
	// when it is not an .app. ok is false when the system does not tell.
	responsible() (app, usage string, other, ok bool)
	// ask shows the question and waits for the answer.
	ask() bool
}

// askMicrophone waits until the app may capture. An app that asks without a
// text in the Info.plist is killed by the system (__TCC_CRASHING_DUE_TO_
// PRIVACY_VIOLATION__), so that is looked at first.
//
// The text is that of the process that TCC holds responsible for this one. For
// a program started from a terminal, also the one inside an .app, that is the
// terminal, which the question names and whose permission is used ("The Curious
// Case of the Responsible Process", qt.io/blog, 2020). Terminal and iTerm2 have
// a text; the integrated terminals of editors may not, and then a program that
// asks ends with "Abort trap: 6" (github.com/microsoft/vscode/issues/95062).
func askMicrophone(p privacy) error {
	if onPhone && p.usage() == "" {
		return fmt.Errorf("%w: its Info.plist has no %s, and iOS ends an app that asks without one; build it with MICROPHONE=\"why the app listens\"", device.ErrPermission, micUsage)
	}
	if p.bundled() && p.usage() == "" {
		return fmt.Errorf("%w: its bundle has no %s in the Info.plist, and macOS ends an app that asks without one; declare Services: tela.Services{Microphone: \"why the app listens\"} in the tela.App, which tela build, tela run and tela package write there", device.ErrPermission, micUsage)
	}
	switch s := p.status(); s {
	case micAuthorized:
		return nil
	case micRestricted:
		return fmt.Errorf("%w: a profile or the parental controls of this device forbid it", device.ErrPermission)
	case micNotDetermined:
	default: // micDenied
		return denied()
	}
	app, usage, other, ok := p.responsible()
	switch {
	case !ok && p.usage() == "":
		return fmt.Errorf("%w: a program without a bundle cannot ask here; start it with tela run", device.ErrPermission)
	case ok && other && app == "":
		return fmt.Errorf("%w: macOS asks in the name of the program that started this one, which is not an app; open the bundle that tela build makes", device.ErrPermission)
	case ok && other && usage == "":
		return fmt.Errorf("%w: macOS asks in the name of %s, which started this program and has no %s; start it from Terminal, or open the bundle that tela build makes", device.ErrPermission, app, micUsage)
	case ok && !other && p.usage() == "":
		return fmt.Errorf("%w: a program without a bundle has no %s to ask with; open the bundle that tela build makes", device.ErrPermission, micUsage)
	}
	if !p.ask() {
		return denied()
	}
	return nil
}

// onPhone tells iOS, whose output unit (RemoteIO) is an AUHAL without a choice
// of the device.
const onPhone = runtime.GOOS == "ios"

func denied() error {
	if onPhone {
		return fmt.Errorf("%w: the user said no (Settings, Privacy & Security, Microphone)", device.ErrPermission)
	}
	return fmt.Errorf("%w: the user said no (System Settings, Privacy & Security, Microphone)", device.ErrPermission)
}

// appOf returns the .app that a program is the main one of, "" if it is not in
// one. A helper has an .app of its own inside the one of the app.
func appOf(program string) string {
	i := strings.LastIndex(program, ".app/Contents/MacOS/")
	if i < 0 {
		return ""
	}
	return program[:i+len(".app")]
}
