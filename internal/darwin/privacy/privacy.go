// Package privacy asks the user of a Mac for the microphone or the camera, for the
// drivers of both. The question is the same (TCC's), and so is what goes wrong with
// it: macOS ends a program that asks without a text to show.
package privacy

import (
	"fmt"
	"strings"
)

// Service is what the user is asked for.
type Service struct {
	Name  string // the page of System Settings, Privacy & Security, and the field of tela.Services
	Usage string // the key of its text in the Info.plist
	media string // the symbol of its AVMediaType (AVMediaFormat.h)
	why   string // an example of the text
}

// The services.
var (
	Microphone = Service{"Microphone", "NSMicrophoneUsageDescription", "AVMediaTypeAudio", "why the app listens"}
	Camera     = Service{"Camera", "NSCameraUsageDescription", "AVMediaTypeVideo", "why the app looks"}
)

// Refusal is the error of a program that may not use a service. Do is what helps, and
// empty when it is only to allow it in System Settings.
type Refusal struct{ Why, Do string }

func (r *Refusal) Error() string {
	if r.Do == "" {
		return r.Why
	}
	return r.Why + "; " + r.Do
}

// AVAuthorizationStatus (AVCaptureDevice.h).
const (
	NotDetermined = 0
	Restricted    = 1
	Denied        = 2
	Authorized    = 3
)

// system is what the question needs to know.
type system interface {
	// status is an AVAuthorizationStatus.
	status() int
	// bundled tells whether the program is the one of an .app, and usage its
	// text in the Info.plist for the service, which a program without a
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

// ask waits until the program may use the service, or returns a [Refusal]. An app
// that asks without a text in the Info.plist is killed by the system
// (__TCC_CRASHING_DUE_TO_PRIVACY_VIOLATION__), so that is looked at first.
//
// The text is that of the process that TCC holds responsible for this one. For
// a program started from a terminal, also the one inside an .app, that is the
// terminal, which the question names and whose permission is used ("The Curious
// Case of the Responsible Process", qt.io/blog, 2020). Terminal and iTerm2 have
// a text; the integrated terminals of editors may not, and then a program that
// asks ends with "Abort trap: 6" (github.com/microsoft/vscode/issues/95062).
func (s Service) ask(p system) error {
	if p.bundled() && p.usage() == "" {
		return &Refusal{
			fmt.Sprintf("its bundle has no %s in the Info.plist, and macOS ends an app that asks without one", s.Usage),
			fmt.Sprintf("declare Services: tela.Services{%s: %q} in the tela.App, which tela build, tela run and tela package write there", s.Name, s.why),
		}
	}
	switch p.status() {
	case Authorized:
		return nil
	case Restricted:
		return &Refusal{Why: "a profile or the parental controls of this Mac forbid it"}
	case NotDetermined:
	default: // Denied
		return s.denied()
	}
	const bundle = "open the bundle that tela build makes"
	app, usage, other, ok := p.responsible()
	switch {
	case !ok && p.usage() == "":
		return &Refusal{"a program without a bundle cannot ask here", "start it with tela run"}
	case ok && other && app == "":
		return &Refusal{"macOS asks in the name of the program that started this one, which is not an app", bundle}
	case ok && other && usage == "":
		return &Refusal{fmt.Sprintf("macOS asks in the name of %s, which started this program and has no %s", app, s.Usage), "start it from Terminal, or " + bundle}
	case ok && !other && p.usage() == "":
		return &Refusal{fmt.Sprintf("a program without a bundle has no %s to ask with", s.Usage), bundle}
	}
	if !p.ask() {
		return s.denied()
	}
	return nil
}

func (s Service) denied() error {
	return &Refusal{Why: fmt.Sprintf("the user said no (System Settings, Privacy & Security, %s)", s.Name)}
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
