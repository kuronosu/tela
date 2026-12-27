package devloop

import (
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"testing"
)

const session = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

func TestPhoneText(t *testing.T) {
	for _, p := range []Phone{
		{Session: session, Build: 3, Port: 23456},
		{Session: session, Build: 1, Fresh: true},
		{Session: session, Build: 12, NoState: true},
	} {
		if got, err := ParsePhone(p.String()); err != nil || got != p {
			t.Errorf("%q: %+v, %v", p, got, err)
		}
	}
	for _, s := range []string{"", "short:1:2:keep", session + ":1:70000:keep", session + ":x:1:keep"} {
		if _, err := ParsePhone(s); err == nil {
			t.Errorf("%q was read", s)
		}
	}
}

func TestPhoneState(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config", "tela-dev.state")
	first := Phone{Session: session, Build: 1}
	next := Phone{Session: session, Build: 2}
	fresh := next
	fresh.Fresh = true
	other := next
	other.Session = "another session of tela dev"
	for _, tc := range []struct {
		name string
		by   Phone
		want string
	}{
		{"the next build", next, "a\nb"},
		{"the same one, opened again", first, ""},
		{"after R", fresh, ""},
		{"another session", other, ""},
	} {
		if err := first.KeepState(file, []byte("a\nb")); err != nil {
			t.Fatal(err)
		}
		if got := string(tc.by.TakeState(file)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
		if got := next.TakeState(file); got != nil {
			t.Errorf("%s: the state is still there: %q", tc.name, got)
		}
	}
}

// call greets the app with the session, and returns the two ends of the call.
func call(t *testing.T, a *PhoneApp, session string) (to *json.Encoder, from *json.Decoder) {
	t.Helper()
	c, app := net.Pipe()
	t.Cleanup(func() { c.Close() })
	go a.answer(app)
	to, from = json.NewEncoder(c), json.NewDecoder(c)
	if err := to.Encode(PhoneMessage{Kind: PhoneHello, Session: session}); err != nil {
		t.Fatal(err)
	}
	return to, from
}

func TestPhoneApp(t *testing.T) {
	var failure error
	a := NewPhoneApp(Phone{Session: session, Build: 4}, true, func(done func(error)) { done(failure) })
	next := func(from *json.Decoder) (m PhoneMessage) {
		t.Helper()
		if err := from.Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	if _, from := call(t, a, "not the session"); from.Decode(&PhoneMessage{}) == nil {
		t.Error("the app answered to another session")
	}

	to, from := call(t, a, session)
	if m := next(from); m.Kind != PhoneHello || m.Build != 4 || !m.Seeded {
		t.Errorf("hello: %+v", m)
	}
	for _, failure = range []error{nil, errors.New("no room")} {
		if err := to.Encode(PhoneMessage{Kind: PhoneSave}); err != nil {
			t.Fatal(err)
		}
		if m := next(from); m.Kind != PhoneSaved || (m.Error != "") != (failure != nil) {
			t.Errorf("saved with %v: %+v", failure, m)
		}
	}
	shown := make(chan Problem, 1)
	a.Problem = func(p Problem) { shown <- p }
	if err := to.Encode(PhoneMessage{Kind: PhoneProblem, Problem: &Problem{Title: "Build failed"}}); err != nil {
		t.Fatal(err)
	}
	if p := <-shown; p.Title != "Build failed" {
		t.Errorf("problem: %+v", p)
	}
	quit := make(chan bool, 1)
	a.Quit = func() { quit <- true }
	if err := to.Encode(PhoneMessage{Kind: PhoneQuit}); err != nil {
		t.Fatal(err)
	}
	<-quit
	go a.SetReport(StateReport{Kept: 7})
	if m := next(from); m.Kind != PhoneReport || m.Report.Kept != 7 {
		t.Errorf("report: %+v", m)
	}
	// Who calls later hears it too.
	_, from = call(t, a, session)
	next(from)
	if m := next(from); m.Kind != PhoneReport || m.Report.Kept != 7 {
		t.Errorf("report to a later call: %+v", m)
	}
}
