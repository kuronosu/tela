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
	Form *tela.Value[Values]
	// Show reveals the password.
	Show    bool
	SetShow tela.Setter[bool]
	// Submitted means the user tried to sign in, so the errors show.
	Submitted bool
	// Loading is the request in flight; Failed a rejected one.
	Loading, Failed bool
	// OnSubmit is Enter in a field and the Sign in button; OnEdit any change
	// of a text field; SwitchMode the link to Create account.
	OnSubmit, OnEdit, SwitchMode func()
}

func (p SignInForm) Build() tela.Node {
	v := p.Form.Get()
	return Fragment(
		Header{Title: "Welcome back", Description: "Sign in to your account to continue."},
		If(p.Failed, kit.Alert{
			Variant: kit.Destructive, Icon: icons.CircleAlert,
			Class:       "border-destructive/30 bg-destructive/5 text-[oklch(0.55_0.235_27.3)] dark:bg-destructive/10 dark:text-destructive",
			Title:       "Incorrect e-mail or password",
			Description: "Check your details and try again. The demo password is " + demoPassword + ".",
		}),
		Form(Class("flex flex-col gap-5"),
			// Enter in a field and the Sign in button both land here. The
			// button is disabled while Loading, but a handler is the last line
			// of defense, not the button.
			OnSubmit(p.OnSubmit),
			// OnChange bubbles, so one handler sees every text field: editing
			// after a rejection takes the alert away.
			OnChange(p.OnEdit),

			EmailField{Email: p.Form.Field(email), Error: shown(p.Submitted, v.EmailError()), AutoFocus: true},
			PasswordField{Password: p.Form.Field(password), Error: shown(p.Submitted, v.PasswordError()), Show: p.Show, SetShow: p.SetShow},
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
	Form *tela.Value[Values]
	// Bio is the bio's text, not a field of Form (see BioField).
	Bio     *tela.Value[string]
	Show    bool
	SetShow tela.Setter[bool]
	// Touched means the e-mail field was left once, so its error shows.
	Touched    bool
	SetTouched tela.Setter[bool]
	Loading    bool
	// OnSubmit is Enter in a field and the Create account button; SwitchMode
	// the link back to Sign in.
	OnSubmit, SwitchMode func()
}

func (p CreateForm) Build() tela.Node {
	v := p.Form.Get()
	emailError := ""
	if p.Touched && v.Email != "" {
		emailError = v.EmailError()
	}
	canCreate := v.CanCreate()
	return Fragment(
		Header{Title: "Create your account"},
		Form(Class("flex flex-col gap-4"),
			OnSubmit(p.OnSubmit),

			NameField{Name: p.Form.Field(func(v *Values) *string { return &v.Name })},
			EmailField{Email: p.Form.Field(email), Error: emailError, SetTouched: p.SetTouched},
			PasswordField{Password: p.Form.Field(password), Show: p.Show, SetShow: p.SetShow, New: true},
			BioField{Bio: p.Bio},
			TermsField{On: p.Form.Field(func(v *Values) *bool { return &v.Terms })},
			Div(Class("flex flex-col gap-2"),
				SubmitButton{Label: "Create account", LoadingLabel: "Creating account…", Loading: p.Loading, Disabled: !canCreate},
				If(!canCreate && !p.Loading, P(Class("text-center text-xs text-muted-foreground"),
					Text("Fill in every field and accept the terms."))),
			),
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

// shown is the error message of a field once the user tried to send the
// form: nobody is scolded for a form they have not sent yet.
func shown(tried bool, message string) string {
	if tried {
		return message
	}
	return ""
}
