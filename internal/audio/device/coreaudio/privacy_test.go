//go:build darwin || linux

package coreaudio

import (
	"errors"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/audio/device"
)

type fakePrivacy struct {
	state        int
	bundle       bool
	text         string
	app, appText string
	other, knows bool
	answer       bool
	asked        bool
}

func (p *fakePrivacy) status() int   { return p.state }
func (p *fakePrivacy) bundled() bool { return p.bundle }
func (p *fakePrivacy) usage() string { return p.text }
func (p *fakePrivacy) ask() bool     { p.asked = true; return p.answer }
func (p *fakePrivacy) responsible() (string, string, bool, bool) {
	return p.app, p.appText, p.other, p.knows
}

func TestAskMicrophone(t *testing.T) {
	const term, code = "/System/Applications/Utilities/Terminal.app", "/Applications/Code.app"
	for _, c := range []struct {
		name  string
		p     fakePrivacy
		asked bool
		err   string // a part of it, "" for none
	}{
		{"an app, yes", fakePrivacy{bundle: true, text: "t", knows: true, answer: true}, true, ""},
		{"an app, no", fakePrivacy{bundle: true, text: "t", knows: true}, true, "said no"},
		{"an app, yes before", fakePrivacy{state: micAuthorized, bundle: true, text: "t"}, false, ""},
		{"an app, no before", fakePrivacy{state: micDenied, bundle: true, text: "t"}, false, "said no"},
		{"an app, restricted", fakePrivacy{state: micRestricted, bundle: true, text: "t"}, false, "forbid"},
		{"an app without the text", fakePrivacy{bundle: true, knows: true, answer: true}, false, "tela.Services"},
		{"the same, allowed by the terminal", fakePrivacy{state: micAuthorized, bundle: true}, false, "tela.Services"},
		{"an app, the system does not tell who", fakePrivacy{bundle: true, text: "t", answer: true}, true, ""},
		{"an app from a terminal", fakePrivacy{bundle: true, text: "t", knows: true, other: true, app: term, appText: "t", answer: true}, true, ""},
		{"an app from a bad terminal", fakePrivacy{bundle: true, text: "t", knows: true, other: true, app: code, answer: true}, false, code},
		{"a program from a terminal", fakePrivacy{knows: true, other: true, app: term, appText: "t", answer: true}, true, ""},
		{"a program from a bad terminal", fakePrivacy{knows: true, other: true, app: code}, false, code},
		{"a program from a daemon", fakePrivacy{knows: true, other: true}, false, "not an app"},
		{"a program on its own", fakePrivacy{knows: true}, false, "without a bundle"},
		{"a program on its own, with the text", fakePrivacy{knows: true, text: "t", answer: true}, true, ""},
		{"a program, the system does not tell who", fakePrivacy{}, false, "tela run"},
		{"a program, yes before", fakePrivacy{state: micAuthorized}, false, ""},
	} {
		err := askMicrophone(&c.p)
		if c.p.asked != c.asked {
			t.Errorf("%s: asked: %v", c.name, c.p.asked)
		}
		if (err == nil) != (c.err == "") || err != nil && (!errors.Is(err, device.ErrPermission) || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestAppOf(t *testing.T) {
	for program, want := range map[string]string{
		"/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal":                   "/System/Applications/Utilities/Terminal.app",
		"/Applications/Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper": "/Applications/Code.app/Contents/Frameworks/Code Helper.app",
		"/usr/sbin/sshd": "",
		"":               "",
	} {
		if got := appOf(program); got != want {
			t.Errorf("%s: %q, want %q", program, got, want)
		}
	}
}
