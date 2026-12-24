// Command login is a "Welcome back" screen: a card that is a sign-in form
// on one side and a brand panel with a quote on the other, on package kit in
// its default style. Below md: (768 px) the panel hides and the form takes
// the whole card. The link under the form turns the same card into a
// "Create your account" form, and back.
//
// Sign in: an e-mail and a password (with a show/hide button), "Remember
// me", a "Forgot password?" link, a Sign in button and three other ways in
// under "Or continue with". Submitting, with the button or with Enter in a
// field, checks the form: the Field errors show under the controls that need
// attention, and the first one takes the focus. A valid form starts a fake
// request: the button turns into a disabled "Signing in…" with a spinner, and
// 1.5 seconds later the sign-in is rejected, with an alert above the form, or
// accepted, with a welcome.
// The password the fake server knows is "weave-2026".
//
// Create account: a display name, an e-mail, a password with a strength
// meter, a bio that grows with its text and counts its characters, and the
// terms. The same fake request ends in a confirmation. Typing in the bio
// builds nothing: only its counter repaints.
//
// The request is tela.UseTimeout: it is on the frame clock, with no
// goroutine, so a test moves it with App.Advance. What the forms edit is one
// Values in a kit.UseForm, with the rules of the form on the card. It knows
// when an error shows: once its field was left, or the form sent. Each field of
// the screen takes its field of the form, for its value and its error, and
// typing builds that field and not the page.
//
// Where things are:
//
//   - The values, the rules and the fake server, which know nothing of the
//     screen: model.go.
//   - The state of the card and what can be done with it: state.go.
//   - The views: page.go (the screen), forms.go (the two forms), fields.go
//     (their controls), results.go (what a form ends in), panel.go (the brand
//     side) and parts.go (the small pieces).
//
// `tela snapshot ./examples/login` renders it without a window; pick a
// state with --preview ("1 Sign in", "2 Invalid", "3 Wrong password",
// "4 Signing in", "5 Signed in", "6 Create account", "7 Create account
// filled", "8 Create account invalid", "9 Account created") and add --dark
// for the dark theme.
package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

var theme = kit.Theme()

// App is the window. `tela snapshot` applies its theme and root class to
// the Previews below, and the tests mount the same.
var App = tela.App{
	Title:     "Tela — sign in",
	AppID:     "dev.telaui.login",
	Width:     1000,
	Height:    760,
	Theme:     &theme,
	RootClass: "bg-background text-foreground",
	Root:      Page{},
}

// Previews are the states the README and the goldens show.
var Previews = tela.Previews{
	"1 Sign in":        {Root: Page{}},
	"2 Invalid":        {Root: Page{Submitted: true, Initial: Values{Email: "mei@"}}},
	"3 Wrong password": {Root: Page{Status: Failed, Initial: Values{Email: "mei@telaui.dev", Password: "hunter2"}}},
	"4 Signing in":     {Root: Page{Status: Loading, Initial: valid}},
	"5 Signed in":      {Root: Page{Status: SignedIn, Initial: valid}},

	"6 Create account":         {Root: Page{Mode: CreateAccount}},
	"7 Create account filled":  {Root: Page{Mode: CreateAccount, Initial: filled}},
	"8 Create account invalid": {Root: Page{Mode: CreateAccount, Submitted: true, ShowPassword: true, Initial: Values{Name: "Ana García", Email: "ana@", Password: "hunter2", Bio: "Writes Go by day."}}},
	"9 Account created":        {Root: Page{Mode: CreateAccount, Status: Created, Initial: filled}},
}

// valid is a sign-in form the fake server accepts.
var valid = Values{Email: "mei@telaui.dev", Password: demoPassword, Remember: true}

// filled is a Create account form ready to submit.
var filled = Values{
	Name:     "Mei Tanaka",
	Email:    "taro@telaui.dev",
	Password: "Tela-weaves-2026",
	Bio:      "Building small desktop tools in Go. Coffee, ramen and tidy layouts.",
	Terms:    true,
}

func main() { tela.Main(App) }
