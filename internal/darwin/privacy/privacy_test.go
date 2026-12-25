package privacy

import (
	"errors"
	"strings"
	"testing"
)

type fakeSystem struct {
	state        int
	bundle       bool
	text         string
	app, appText string
	other, knows bool
	answer       bool
	asked        bool
}

func (p *fakeSystem) status() int   { return p.state }
func (p *fakeSystem) bundled() bool { return p.bundle }
func (p *fakeSystem) usage() string { return p.text }
func (p *fakeSystem) ask() bool     { p.asked = true; return p.answer }
func (p *fakeSystem) responsible() (string, string, bool, bool) {
	return p.app, p.appText, p.other, p.knows
}

func TestAsk(t *testing.T) {
	const term, code = "/System/Applications/Utilities/Terminal.app", "/Applications/Code.app"
	for _, c := range []struct {
		name  string
		p     fakeSystem
		asked bool
		err   string // a part of it, "" for none
	}{
		{"an app, yes", fakeSystem{bundle: true, text: "t", knows: true, answer: true}, true, ""},
		{"an app, no", fakeSystem{bundle: true, text: "t", knows: true}, true, "said no"},
		{"an app, yes before", fakeSystem{state: Authorized, bundle: true, text: "t"}, false, ""},
		{"an app, no before", fakeSystem{state: Denied, bundle: true, text: "t"}, false, "said no"},
		{"an app, restricted", fakeSystem{state: Restricted, bundle: true, text: "t"}, false, "forbid"},
		{"an app without the text", fakeSystem{bundle: true, knows: true, answer: true}, false, "tela.Services{"},
		{"the same, allowed by the terminal", fakeSystem{state: Authorized, bundle: true}, false, "tela.Services{"},
		{"an app, the system does not tell who", fakeSystem{bundle: true, text: "t", answer: true}, true, ""},
		{"an app from a terminal", fakeSystem{bundle: true, text: "t", knows: true, other: true, app: term, appText: "t", answer: true}, true, ""},
		{"an app from a bad terminal", fakeSystem{bundle: true, text: "t", knows: true, other: true, app: code, answer: true}, false, code},
		{"a program from a terminal", fakeSystem{knows: true, other: true, app: term, appText: "t", answer: true}, true, ""},
		{"a program from a bad terminal", fakeSystem{knows: true, other: true, app: code}, false, code},
		{"a program from a daemon", fakeSystem{knows: true, other: true}, false, "not an app"},
		{"a program on its own", fakeSystem{knows: true}, false, "without a bundle"},
		{"a program on its own, with the text", fakeSystem{knows: true, text: "t", answer: true}, true, ""},
		{"a program, the system does not tell who", fakeSystem{}, false, "tela run"},
		{"a program, yes before", fakeSystem{state: Authorized}, false, ""},
	} {
		for _, s := range []Service{Microphone, Camera} {
			c.p.asked = false
			err := s.ask(&c.p)
			if c.p.asked != c.asked {
				t.Errorf("%s, %s: asked: %v", s.Name, c.name, c.p.asked)
			}
			if _, ok := errors.AsType[*Refusal](err); ok != (c.err != "") || ok && !strings.Contains(err.Error(), c.err) || !ok && err != nil {
				t.Errorf("%s, %s: %v", s.Name, c.name, err)
			}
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
