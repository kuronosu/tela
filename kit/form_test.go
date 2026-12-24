package kit_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	checks "github.com/kuronosu/tela/form"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

type signUp struct {
	Email    string `json:"email"`
	Password string
	Repeat   string
	Terms    bool
	Plan     string
	Day      aria.Date
}

func (a *signUp) Check(e *checks.Errors) {
	if !strings.Contains(a.Email, "@") {
		e.Add(&a.Email, "bad email")
	}
	if len(a.Password) < 8 {
		e.Add(&a.Password, "short password")
	}
	if a.Repeat != a.Password {
		e.Add(&a.Repeat, "different")
	}
	if !a.Terms {
		e.Add(&a.Terms, "not accepted")
	}
	if a.Plan == "" {
		e.Add(&a.Plan, "no plan")
	}
	if a.Day.Day == 13 {
		e.Add(&a.Day, "unlucky")
	}
}

// signUpForm is the screen of the tests, and what happened in it.
type signUpForm struct {
	*telatest.App
	f      *kit.Form[signUp]
	builds int
	sent   []signUp
	other  int
	prefix string // of every message, as a language would be
	redraw func()
}

func openSignUp(t testing.TB) *signUpForm {
	s := &signUpForm{}
	s.App = telatest.MountFunc(t, func() tela.Node {
		s.builds++
		_, rev := tela.UseState(0)
		s.redraw = func() { rev.Update(func(n int) int { return n + 1 }) }
		prefix := s.prefix
		s.f = kit.UseForm(signUp{}, func(a *signUp, e *checks.Errors) {
			if prefix != "" && a.Email == "" {
				e.Add(&a.Email, prefix)
			}
			a.Check(e)
		})
		email := s.f.Field(func(a *signUp) *string { return &a.Email })
		password := s.f.Field(func(a *signUp) *string { return &a.Password })
		repeat := s.f.Field(func(a *signUp) *string { return &a.Repeat })
		terms := s.f.Field(func(a *signUp) *bool { return &a.Terms })
		plan := s.f.Field(func(a *signUp) *string { return &a.Plan })
		day := s.f.Field(func(a *signUp) *aria.Date { return &a.Day })
		return h.Form(h.Class("flex flex-col gap-4 p-4"), s.f.OnSubmit(func(a signUp) { s.sent = append(s.sent, a) }),
			kit.Field{Label: "Email", Error: email.Error(), Children: kit.Input{Bind: email}},
			kit.Field{Label: "Password", Error: password.Error(), Children: kit.Input{Type: "password", Bind: password}},
			kit.Field{Label: "Repeat", Error: repeat.Error(), Children: kit.Input{Type: "password", Bind: repeat}},
			kit.Field{Label: "Plan", Error: plan.Error(), Children: kit.Select[string]{Bind: plan, Items: boundItems()}},
			kit.Field{Label: "Day", Error: day.Error(), Children: kit.DatePicker{Bind: day}},
			kit.Field{Orientation: kit.Horizontal, Label: "Terms", Error: terms.Error(), Children: kit.Checkbox{Bind: terms}},
			kit.Button{Type: "button", Text: "Other", OnClick: func() { s.other++ }},
			kit.Button{Type: "submit", Text: "Send"},
		)
	}, telatest.Theme(kit.Theme()), telatest.Size(420, 900))
	return s
}

var formMessages = []string{"bad email", "short password", "different", "no plan", "unlucky", "not accepted", "taken"}

// shows checks which errors are on the screen.
func (s *signUpForm) shows(t testing.TB, when string, want ...string) {
	t.Helper()
	var got []string
	for _, m := range formMessages {
		if s.Count(telatest.ByText(m)) > 0 {
			got = append(got, m)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: shows %q, want %q", when, got, want)
	}
}

func box(name string) telatest.Locator    { return telatest.ByRole("textbox", name) }
func button(name string) telatest.Locator { return telatest.ByRole("button", name) }

func TestFormShowsWhenLeft(t *testing.T) {
	t.Parallel()
	s := openSignUp(t)
	s.Click(box("Email"))
	s.Press("Tab")
	s.shows(t, "left without a change")
	s.Click(box("Email"))
	builds := s.builds
	s.Type("ana")
	s.shows(t, "typing")
	if s.builds != builds {
		t.Errorf("typing built the form %d times", s.builds-builds)
	}
	s.Press("Tab")
	s.shows(t, "left", "bad email")
	s.Expect(box("Email"), telatest.Invalid(true))
	s.Click(box("Email"))
	s.Press("End")
	s.Type("@telaui.dev")
	s.shows(t, "made right")
	s.Press("Control+a")
	s.Press("Backspace")
	s.shows(t, "made wrong again", "bad email")
}

func TestFormSubmit(t *testing.T) {
	t.Parallel()
	s := openSignUp(t)
	s.Click(button("Send"))
	s.shows(t, "sent empty", "bad email", "short password", "no plan", "not accepted")
	s.ExpectFocused(box("Email"))
	s.Type("a@b")
	s.Click(box("Password"))
	s.Type("12345678")
	s.shows(t, "two fields", "different", "no plan", "not accepted")
	s.Press("Enter")
	s.ExpectFocused(box("Repeat"))
	s.Type("12345678")
	s.Click(telatest.ByRole("checkbox", "Terms"))
	s.shows(t, "but for the plan", "no plan")
	s.Click(button("Send"))
	s.ExpectFocused(telatest.ByRole("button", "Plan"))
	if len(s.sent) != 0 {
		t.Fatalf("sent %+v", s.sent)
	}
	s.f.Update(func(a signUp) signUp { a.Plan = "pro"; return a })
	s.Advance(0)
	s.shows(t, "all right")
	s.Click(button("Send"))
	want := signUp{Email: "a@b", Password: "12345678", Repeat: "12345678", Terms: true, Plan: "pro"}
	if !slices.Equal(s.sent, []signUp{want}) {
		t.Errorf("sent %+v, want %+v", s.sent, want)
	}

	s.f.Reset(signUp{Email: "x"})
	s.Advance(0)
	s.shows(t, "reset")
	s.Expect(box("Email"), telatest.HasValue("x"))
}

// The error that comes when the pointer takes the focus moves what is below,
// and the click still counts.
func TestFormClickBesideAnError(t *testing.T) {
	t.Parallel()
	s := openSignUp(t)
	s.Click(box("Email"))
	s.Type("ana")
	s.Click(button("Other"))
	s.shows(t, "left", "bad email")
	if s.other != 1 {
		t.Errorf("the button heard %d clicks, want 1", s.other)
	}
}

// A control with a popup is left when the focus is in neither.
func TestFormPopupIsInside(t *testing.T) {
	t.Parallel()
	s := openSignUp(t)
	s.f.Update(func(a signUp) signUp { a.Day = aria.Date{Year: 2026, Month: 12, Day: 14}; return a })
	s.Advance(0)
	s.Click(button("Day, December 14, 2026"))
	s.Press("ArrowLeft")
	s.Press("Enter")
	if d := s.f.Latest().Day.Day; d != 13 {
		t.Fatalf("day %d, want 13", d)
	}
	s.shows(t, "chosen")
	s.Press("Tab")
	s.shows(t, "left", "unlucky")
}

type refusal map[string]string

func (refusal) Error() string                    { return "refused" }
func (r refusal) FieldErrors() map[string]string { return r }

func TestFormRefuse(t *testing.T) {
	t.Parallel()
	s := openSignUp(t)
	if err := s.f.Refuse(nil); err != nil {
		t.Errorf("Refuse(nil) = %v", err)
	}
	plain := errors.New("no connection")
	if err := s.f.Refuse(plain); err != plain {
		t.Errorf("Refuse(plain) = %v", err)
	}
	if err := s.f.Refuse(fmt.Errorf("save: %w", refusal{"EMAIL": "taken"})); err != nil {
		t.Errorf("Refuse of a field = %v", err)
	}
	s.Advance(0)
	s.shows(t, "refused", "taken")
	s.Click(box("Email"))
	s.Type("a@b")
	s.shows(t, "edited after it")
	if err := s.f.Refuse(refusal{"email": "taken", "elsewhere": "x"}); err == nil {
		t.Error("Refuse lost a message of no field")
	}
	s.f.Field(func(a *signUp) *string { return &a.Email }).Refuse("taken")
	s.Advance(0)
	s.shows(t, "by the field", "taken")
	s.f.Update(func(signUp) signUp {
		return signUp{Email: "a@b", Password: "12345678", Repeat: "12345678", Terms: true, Plan: "pro"}
	})
	s.Click(button("Send"))
	s.shows(t, "sent again")
	if len(s.sent) != 1 {
		t.Errorf("sent %d times, want 1: what was refused may be tried again", len(s.sent))
	}
}

// What check captures is that of the last build, such as the language.
func TestFormCheckFollowsTheBuild(t *testing.T) {
	t.Parallel()
	s := openSignUp(t)
	s.Click(button("Send"))
	s.prefix = "falta el correo"
	s.redraw()
	s.Advance(0)
	s.ExpectText("falta el correo")
	s.ExpectNoText("bad email")
}

func TestFormWarnsOfAnErrorNobodyShows(t *testing.T) {
	t.Parallel()
	var logs []string
	app := telatest.MountFunc(logTB{t, &logs}, func() tela.Node {
		f := kit.UseForm(signUp{}, func(a *signUp, e *checks.Errors) {
			e.Add(&a.Email, "seen")
			e.Add(&a.Plan, "no plan")
			e.Add(&a.Repeat, "different")
		})
		email := f.Field(func(a *signUp) *string { return &a.Email })
		repeat := f.Field(func(a *signUp) *string { return &a.Repeat })
		return h.Form(f.OnSubmit(func(signUp) {}),
			kit.Field{Label: "Email", Error: email.Error(), Children: kit.Input{Bind: email}},
			kit.Field{Label: "Repeat", Children: kit.Input{Bind: repeat}},
			kit.Button{Type: "submit", Text: "Send"})
	}, telatest.Theme(kit.Theme()))
	app.Click(button("Send"))
	app.Click(button("Send"))
	slices.Sort(logs)
	if len(logs) != 2 || !strings.Contains(logs[0], "Plan (\"no plan\")") || !strings.Contains(logs[1], "Repeat (\"different\")") {
		t.Errorf("logs %q", logs)
	}
}

// A message for a field that shows no error is still to be told.
func TestFormRefuseUnseen(t *testing.T) {
	t.Parallel()
	var f *kit.Form[signUp]
	telatest.MountFunc(t, func() tela.Node {
		f = kit.UseForm(signUp{}, nil)
		return h.Form(f.OnSubmit(func(signUp) {}),
			kit.Input{AriaLabel: "Email", Bind: f.Field(func(a *signUp) *string { return &a.Email })})
	}, telatest.Theme(kit.Theme()))
	if err := f.Refuse(refusal{"email": "taken"}); err == nil {
		t.Error("Refuse said that a message shows, and nothing shows it")
	}
}

func TestFormFieldIsTheSame(t *testing.T) {
	t.Parallel()
	s := openSignUp(t)
	email := func(a *signUp) *string { return &a.Email }
	if a, b := s.f.Field(email), s.f.Field(email); a != b {
		t.Error("two fields for one")
	}
	defer func() {
		if r := recover(); r == nil {
			t.Error("no panic for an address outside")
		}
	}()
	s.f.Field(func(*signUp) *string { return new(string) })
}

// Values may be set from other goroutines.
func TestFormSetFromGoroutines(t *testing.T) {
	t.Parallel()
	s := openSignUp(t)
	s.Click(button("Send"))
	email := s.f.Field(func(a *signUp) *string { return &a.Email })
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() { email.Set(fmt.Sprint(i, "@")) })
	}
	wg.Wait()
	s.Advance(0)
	s.shows(t, "set", "short password", "no plan", "not accepted")
}
