package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/login/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// SignInForm is the "Welcome back" form: an e-mail, a password, "Remember
// me", the Sign in button and the other ways in.
type SignInForm struct {
	// Form is what the user edits, which the two forms share: the e-mail
	// stays when the card switches mode.
	Form *kit.Form[Values]
	// Show reveals the password.
	Show    bool
	SetShow tela.Setter[bool]
	// Loading is the request in flight; Failed a rejected one.
	Loading, Failed bool
	// OnSubmit gets a form with nothing wrong, by Enter in a field or the Sign
	// in button; OnEdit is any change of a text field; SwitchMode the link to
	// Create account.
	OnSubmit           func(Values)
	OnEdit, SwitchMode func()
}

func (p SignInForm) Build() tela.Node {
	return Fragment(
		Header{Title: "Welcome back", Description: "Sign in to your account to continue."},
		If(p.Failed, kit.Alert{
			Variant: kit.Destructive, Icon: icons.CircleAlert,
			Class:       "border-destructive/30 bg-destructive/5 text-[oklch(0.55_0.235_27.3)] dark:bg-destructive/10 dark:text-destructive",
			Title:       "Incorrect e-mail or password",
			Description: "Check your details and try again. The demo password is " + demoPassword + ".",
		}),
		Form(Class("flex flex-col gap-5"),
			// Enter in a field and the Sign in button both land here, which
			// shows the errors or calls OnSubmit.
			p.Form.OnSubmit(p.OnSubmit),
			// OnChange bubbles, so one handler sees every text field: editing
			// after a rejection takes the alert away.
			OnChange(p.OnEdit),

			EmailField{Email: p.Form.Field(email), AutoFocus: true},
			PasswordField{Password: p.Form.Field(password), Show: p.Show, SetShow: p.SetShow},
			RememberRow{On: p.Form.Field(func(v *Values) *bool { return &v.Remember })},
			SubmitButton{Label: "Sign in", LoadingLabel: "Signing in…", Loading: p.Loading},
		),
		Alternatives{Disabled: p.Loading},
		ModeSwitch{
			Prompt: "Don't have an account? ", Label: "Sign up", AriaLabel: "Sign up for an account",
			OnClick: p.SwitchMode,
		},
	)
}

// CreateForm is the "Create your account" form: a display name, an e-mail, a
// password with a strength meter, a bio and the terms. The bio is a
// tela.Value of its own, so typing in it builds nothing else.
type CreateForm struct {
	Form *kit.Form[Values]
	// Bio is the bio's text, not a field of Form (see BioField).
	Bio     *tela.Value[string]
	Show    bool
	SetShow tela.Setter[bool]
	Loading bool
	// OnSubmit gets a form with nothing wrong; SwitchMode is the link back to
	// Sign in.
	OnSubmit   func(Values)
	SwitchMode func()
}

func (p CreateForm) Build() tela.Node {
	return Fragment(
		Header{Title: "Create your account"},
		Form(Class("flex flex-col gap-4"),
			p.Form.OnSubmit(p.OnSubmit),

			NameField{Name: p.Form.Field(func(v *Values) *string { return &v.Name })},
			EmailField{Email: p.Form.Field(email)},
			PasswordField{Password: p.Form.Field(password), Show: p.Show, SetShow: p.SetShow, New: true},
			BioField{Bio: p.Bio},
			TermsField{On: p.Form.Field(func(v *Values) *bool { return &v.Terms })},
			SubmitButton{Label: "Create account", LoadingLabel: "Creating account…", Loading: p.Loading},
		),
		ModeSwitch{
			Prompt: "Already have an account? ", Label: "Sign in", AriaLabel: "Sign in to your account",
			OnClick: p.SwitchMode,
		},
	)
}

// email and password are the fields that both forms edit.
func email(v *Values) *string    { return &v.Email }
func password(v *Values) *string { return &v.Password }
